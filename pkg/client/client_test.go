package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/brokertest"
)

func newClient(t *testing.T, b *brokertest.Broker, tok string, calls *atomic.Int32) *Client {
	t.Helper()
	c, err := New(Config{
		Addr: b.Addr, TLS: b.ClientTLS(), Name: t.Name(),
		Token: func() (string, error) {
			if calls != nil {
				calls.Add(1)
			}
			return tok, nil
		},
		MinBackoff: 20 * time.Millisecond, MaxBackoff: 200 * time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func run(t *testing.T, c *Client) context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = c.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(5 * time.Second)
	for !c.Connected() {
		if time.Now().After(deadline) {
			t.Fatal("client did not connect")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cancel
}

func TestPublishSubscribe(t *testing.T) {
	b := brokertest.Start(t, nil)
	sub := newClient(t, b, b.Token("ai", nil, []string{"readings"}), nil)
	got := make(chan Message, 100)
	if err := sub.Subscribe(context.Background(), "readings", "ai", true, func(_ context.Context, m Message) error {
		got <- m
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	run(t, sub)
	pub := newClient(t, b, b.Token("s", []string{"readings"}, nil), nil)
	run(t, pub)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := 0; i < 50; i++ {
		off, err := pub.Publish(ctx, "readings", []byte(fmt.Sprintf("m%d", i)))
		if err != nil || off != uint64(i) {
			t.Fatalf("publish %d: off %d err %v", i, off, err)
		}
	}
	for i := 0; i < 50; i++ {
		select {
		case m := <-got:
			if string(m.Payload) != fmt.Sprintf("m%d", i) || m.Offset != uint64(i) {
				t.Fatalf("got %q at %d", m.Payload, m.Offset)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out at %d", i)
		}
	}
}

func TestForbiddenPublish(t *testing.T) {
	b := brokertest.Start(t, nil)
	c := newClient(t, b, b.Token("s", []string{"readings"}, nil), nil)
	run(t, c)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.Publish(ctx, "alerts", []byte("x")); !errors.Is(err, ErrForbidden) {
		t.Fatalf("got %v", err)
	}
}

// TestReconnectAcrossBrokerRestart publishes continuously while the broker
// restarts twice. Every Publish must succeed and the durable subscriber must
// see every message at least once.
func TestReconnectAcrossBrokerRestart(t *testing.T) {
	b := brokertest.Start(t, nil)
	var tokenCalls atomic.Int32
	pub := newClient(t, b, b.Token("s", []string{"readings"}, nil), &tokenCalls)
	sub := newClient(t, b, b.Token("ai", nil, []string{"readings"}), nil)
	var mu sync.Mutex
	seen := map[string]int{}
	if err := sub.Subscribe(context.Background(), "readings", "ai", true, func(_ context.Context, m Message) error {
		mu.Lock()
		seen[string(m.Payload)]++
		mu.Unlock()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	run(t, pub)
	run(t, sub)

	const n = 600
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := w; i < n; i += 4 {
				if _, err := pub.Publish(ctx, "readings", []byte(fmt.Sprintf("m%d", i))); err != nil {
					errs <- err
					return
				}
				time.Sleep(time.Millisecond)
			}
		}(w)
	}
	time.Sleep(50 * time.Millisecond)
	b.Restart()
	time.Sleep(100 * time.Millisecond)
	b.Restart()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("publish failed: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		count := len(seen)
		mu.Unlock()
		if count == n {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("subscriber saw %d/%d distinct messages", count, n)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pub.Reconnects() < 2 || sub.Reconnects() < 2 {
		t.Fatalf("reconnects pub=%d sub=%d, want >= 2", pub.Reconnects(), sub.Reconnects())
	}
	if tokenCalls.Load() < 3 {
		t.Fatalf("token source called %d times, want once per connect", tokenCalls.Load())
	}
}

func TestBackoffFullJitter(t *testing.T) {
	base, maxD := 100*time.Millisecond, 2*time.Second
	for n := 0; n < 40; n++ {
		ceil := maxD
		if n < 5 {
			ceil = base << uint(n)
		}
		for i := 0; i < 200; i++ {
			d := Backoff(n, base, maxD)
			if d < 0 || d > ceil {
				t.Fatalf("attempt %d: %v outside [0, %v]", n, d, ceil)
			}
		}
	}
	// Jitter: values must spread out, not collapse onto the ceiling.
	var hi int
	for i := 0; i < 1000; i++ {
		if Backoff(10, base, maxD) > maxD/2 {
			hi++
		}
	}
	if hi < 300 || hi > 700 {
		t.Fatalf("jitter looks wrong: %d/1000 above half", hi)
	}
}

func TestPublishWhileDisconnectedResendsOnConnect(t *testing.T) {
	b := brokertest.Start(t, nil)
	b.Pause()
	c := newClient(t, b, b.Token("s", []string{"readings"}, nil), nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	res := make(chan error, 1)
	go func() {
		pctx, pcancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer pcancel()
		_, err := c.Publish(pctx, "readings", []byte("queued"))
		res <- err
	}()
	time.Sleep(200 * time.Millisecond)
	b.Restart()
	if err := <-res; err != nil {
		t.Fatalf("publish queued while broker was down: %v", err)
	}
}
