package broker

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/protocol"
)

func readDeliveries(t *testing.T, c *rawClient, n int) []protocol.Frame {
	t.Helper()
	out := make([]protocol.Frame, 0, n)
	for len(out) < n {
		f := c.read()
		if f.Type != protocol.TypeDeliver {
			t.Fatalf("want DELIVER, got %s", f.Type)
		}
		out = append(out, f)
	}
	return out
}

func TestDurableResumeWithRedelivery(t *testing.T) {
	e := newEnv(t, nil)
	pub := e.connect(t, token(t, "s", []string{"alerts"}, nil, time.Hour))
	for i := 1; i <= 5; i++ {
		pub.publish(uint64(i), "alerts", []byte(fmt.Sprintf("a%d", i-1)))
	}
	subTok := token(t, "gw", nil, []string{"alerts"}, time.Hour)
	c1 := e.connect(t, subTok)
	if start := c1.subscribe(1, "alerts", "gateway", protocol.FlagFromEarliest); start != 0 {
		t.Fatalf("start %d", start)
	}
	got := readDeliveries(t, c1, 5)
	c1.send(&protocol.Frame{Type: protocol.TypeAck, ID: got[2].ID, Topic: "alerts"}) // acks 0..2
	c1.send(&protocol.Frame{Type: protocol.TypePing, ID: 1})
	c1.read() // PONG: ACK was processed
	_ = c1.nc.Close()

	c2 := e.connect(t, subTok)
	if start := c2.subscribe(1, "alerts", "gateway", 0); start != 3 {
		t.Fatalf("resume start %d, want 3", start)
	}
	got = readDeliveries(t, c2, 2)
	for i, f := range got {
		if f.ID != uint64(3+i) || f.Flags&protocol.FlagRedelivery == 0 {
			t.Fatalf("redelivery %d: id %d flags %#x", i, f.ID, f.Flags)
		}
	}
	// A new message is not flagged as a redelivery.
	pub.publish(6, "alerts", []byte("a5"))
	if f := c2.read(); f.ID != 5 || f.Flags != 0 {
		t.Fatalf("new message: id %d flags %#x", f.ID, f.Flags)
	}
}

func TestNewDurableStartsAtEnd(t *testing.T) {
	e := newEnv(t, nil)
	pub := e.connect(t, token(t, "s", []string{"alerts"}, nil, time.Hour))
	pub.publish(1, "alerts", []byte("old"))
	c := e.connect(t, token(t, "gw", nil, []string{"alerts"}, time.Hour))
	if start := c.subscribe(1, "alerts", "late", 0); start != 1 {
		t.Fatalf("start %d, want 1", start)
	}
}

func TestInflightWindow(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.MaxInflight = 5 })
	pub := e.connect(t, token(t, "s", []string{"readings"}, nil, time.Hour))
	for i := 1; i <= 20; i++ {
		pub.publish(uint64(i), "readings", []byte("x"))
	}
	c := e.connect(t, token(t, "d", nil, []string{"readings"}, time.Hour))
	c.subscribe(1, "readings", "", protocol.FlagFromEarliest)
	got := readDeliveries(t, c, 5)
	if _, err := c.tryRead(300 * time.Millisecond); err == nil {
		t.Fatal("received more than MaxInflight unacked messages")
	}
	c.send(&protocol.Frame{Type: protocol.TypeAck, ID: got[3].ID, Topic: "readings"}) // 0..3 acked, 1 in flight
	got = readDeliveries(t, c, 4)
	if got[0].ID != 5 || got[3].ID != 8 {
		t.Fatalf("window resumed at %d..%d", got[0].ID, got[3].ID)
	}
}

func TestRestartReplaysLogAndCursor(t *testing.T) {
	e := newEnv(t, nil)
	pubTok := token(t, "s", []string{"readings"}, nil, time.Hour)
	subTok := token(t, "ai", nil, []string{"readings"}, time.Hour)
	pub := e.connect(t, pubTok)
	for i := 0; i < 50; i++ {
		pub.publish(uint64(i+1), "readings", []byte(fmt.Sprintf("m%d", i)))
	}
	c := e.connect(t, subTok)
	c.subscribe(1, "readings", "ai", protocol.FlagFromEarliest)
	got := readDeliveries(t, c, 30)
	c.send(&protocol.Frame{Type: protocol.TypeAck, ID: got[29].ID, Topic: "readings"})
	c.syncPong(t) // the ACK is processed once the PONG comes back

	e.restart()

	pub = e.connect(t, pubTok)
	if off := pub.publish(1, "readings", []byte("m50")); off != 50 {
		t.Fatalf("offset after restart %d, want 50", off)
	}
	c = e.connect(t, subTok)
	if start := c.subscribe(1, "readings", "ai", 0); start != 30 {
		t.Fatalf("cursor after restart %d, want 30", start)
	}
	got = readDeliveries(t, c, 21)
	for i, f := range got {
		if want := fmt.Sprintf("m%d", 30+i); string(f.Payload) != want {
			t.Fatalf("replay %d: %q want %q", i, f.Payload, want)
		}
	}
	// A fresh durable can replay everything from the start.
	c3 := e.connect(t, subTok)
	c3.subscribe(1, "readings", "audit", protocol.FlagFromEarliest)
	if got := readDeliveries(t, c3, 51); string(got[0].Payload) != "m0" {
		t.Fatalf("first replayed %q", got[0].Payload)
	}
}

func TestSlowConsumerIsDroppedOthersKeepUp(t *testing.T) {
	const n = 20000
	e := newEnv(t, func(c *Config) {
		c.SendQueue = 64
		c.SendTimeout = time.Second
		c.MaxInflight = 1 << 20
		c.PublishRate = 1e6
		c.PublishBurst = 1e6
	})
	subTok := token(t, "d", nil, []string{"readings"}, time.Hour)
	slow := e.connect(t, subTok)
	slow.subscribe(1, "readings", "", 0) // never reads again
	fast := e.connect(t, subTok)
	fast.subscribe(1, "readings", "", 0)

	payload := bytes.Repeat([]byte("p"), 2048)
	pub := e.connect(t, token(t, "s", []string{"readings"}, nil, time.Hour))
	var wg sync.WaitGroup
	wg.Add(2)
	acks := 0
	go func() {
		defer wg.Done()
		for acks < n {
			f, err := pub.tryRead(10 * time.Second)
			if err != nil {
				return
			}
			if f.Type == protocol.TypePubAck {
				acks++
			}
		}
	}()
	// The fast consumer reads while the publisher writes. Reading only after
	// all writes finished made it look slow on small CI machines.
	received := 0
	var fastErr error
	go func() {
		defer wg.Done()
		for received < n {
			f, err := fast.tryRead(10 * time.Second)
			if err != nil {
				fastErr = err
				return
			}
			if f.Type != protocol.TypeDeliver {
				continue
			}
			if f.ID != uint64(received) {
				fastErr = fmt.Errorf("out of order: got %d want %d", f.ID, received)
				return
			}
			received++
			if received%256 == 0 {
				_ = fast.w.WriteFrame(&protocol.Frame{Type: protocol.TypeAck, ID: f.ID, Topic: "readings"})
				_ = fast.w.Flush()
			}
		}
	}()
	for i := 1; i <= n; i++ {
		if err := pub.w.WriteFrame(&protocol.Frame{Type: protocol.TypePublish, ID: uint64(i), Topic: "readings", Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	if err := pub.w.Flush(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if fastErr != nil || received != n {
		t.Fatalf("fast consumer got %d/%d: %v", received, n, fastErr)
	}
	if acks != n {
		t.Fatalf("publisher got %d/%d acks", acks, n)
	}
	waitFor(t, "slow consumer drop", func() bool { return e.srv.m.slowDropped.Value() >= 1 })
}

// TestSIGKILLLosesNoAckedMessage runs the real broker binary, publishes with
// acks, kills it with SIGKILL mid-stream, restarts it and checks that every
// acknowledged message is still in the log.
func TestSIGKILLLosesNoAckedMessage(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the broker binary")
	}
	bin := filepath.Join(t.TempDir(), "broker")
	build := exec.Command("go", "build", "-o", bin, "../../cmd/broker")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	env := newEnv(t, nil) // only for certificates and helpers
	env.stop()
	dataDir := t.TempDir()
	addr := freeAddr(t)
	start := func() *exec.Cmd {
		cmd := exec.Command(bin, "-addr", addr, "-metrics-addr", "", "-data", dataDir,
			"-tls-cert", filepath.Join(env.certDir, "server.crt"), "-tls-key", filepath.Join(env.certDir, "server.key"),
			"-publish-rate", "100000", "-publish-burst", "100000")
		cmd.Env = append(os.Environ(), "AIRMESH_TOKEN_KEY="+base64.StdEncoding.EncodeToString(testKey))
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "broker to listen", func() bool {
			c, err := (&net.Dialer{Timeout: 100 * time.Millisecond}).DialContext(context.Background(), "tcp", addr)
			if err == nil {
				_ = c.Close()
			}
			return err == nil
		})
		return cmd
	}
	env.addr = addr
	cmd := start()
	pubTok := token(t, "s", []string{"readings"}, nil, time.Hour)
	pub := env.connect(t, pubTok)

	// Publish in a pipeline; record which ids were acked before the kill.
	acked := map[uint64]uint64{} // publish id -> offset
	var mu sync.Mutex
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			f, err := pub.tryRead(5 * time.Second)
			if err != nil {
				return
			}
			if f.Type == protocol.TypePubAck {
				mu.Lock()
				acked[f.ID] = protocol.PayloadUint64(f.Payload)
				mu.Unlock()
			}
		}
	}()
	sent := 0
	for i := 1; i <= 200000; i++ {
		if err := pub.w.WriteFrame(&protocol.Frame{Type: protocol.TypePublish, ID: uint64(i), Topic: "readings", Payload: []byte(fmt.Sprintf("msg-%d", i))}); err != nil {
			break
		}
		if i%100 == 0 {
			if pub.w.Flush() != nil {
				break
			}
		}
		sent = i
		mu.Lock()
		n := len(acked)
		mu.Unlock()
		if n >= 5000 {
			break
		}
	}
	_ = cmd.Process.Signal(syscall.SIGKILL)
	_ = cmd.Wait()
	<-done
	mu.Lock()
	ackedCount := len(acked)
	mu.Unlock()
	if ackedCount < 5000 {
		t.Fatalf("only %d acks before kill (sent %d)", ackedCount, sent)
	}

	cmd = start()
	defer func() { _ = cmd.Process.Signal(syscall.SIGTERM); _ = cmd.Wait() }()
	c := env.connect(t, token(t, "audit", nil, []string{"readings"}, time.Hour))
	c.subscribe(1, "readings", "", protocol.FlagFromEarliest)
	stored := map[string]bool{}
	for {
		f, err := c.tryRead(2 * time.Second)
		if err != nil {
			break
		}
		if f.Type == protocol.TypeDeliver {
			stored[string(f.Payload)] = true
			if len(stored)%200 == 0 {
				c.send(&protocol.Frame{Type: protocol.TypeAck, ID: f.ID, Topic: "readings"})
			}
		}
	}
	for id := range acked {
		if !stored[fmt.Sprintf("msg-%d", id)] {
			t.Fatalf("acked message %d missing after SIGKILL (stored %d, acked %d)", id, len(stored), ackedCount)
		}
	}
	t.Logf("acked before kill: %d, stored after restart: %d", ackedCount, len(stored))
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// TestAckRightAfterQueueing is a regression test for a race found by the load
// generator: the broker recorded a delivery only after queueing it, so a client
// that ACKed quickly could be told it acked an offset that was never sent. Here
// the connection queue is unbuffered and the reader ACKs each frame the moment
// it takes it, which hits that window almost every time without the fix.
func TestAckRightAfterQueueing(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.MaxInflight = 2 })
	const n = 20000
	tl, err := e.srv.topic("readings")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if _, err := tl.Append([]byte("x"), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := &conn{s: e.srv, out: make(chan *protocol.Frame), ctx: ctx, cancel: cancel}
	sub := newSubscription(c, "readings", "", tl, true)
	go sub.run()
	for i := 0; i < n; i++ {
		f := <-c.out
		if !sub.ack(f.ID) {
			t.Fatalf("ACK for delivered offset %d was rejected", f.ID)
		}
	}
}
