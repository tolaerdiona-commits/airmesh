package broker

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/auth"
	"github.com/tolaerdiona-commits/airmesh/internal/protocol"
	"github.com/tolaerdiona-commits/airmesh/internal/tlsutil"
)

var testKey = bytes.Repeat([]byte("t"), 32) // test-only-key

type testEnv struct {
	t       *testing.T
	certDir string
	dataDir string
	srv     *Server
	addr    string
	pool    *x509.CertPool
	cfg     Config
}

// newEnv starts a broker on 127.0.0.1 with fresh certificates. mod may
// adjust the config before start.
func newEnv(t *testing.T, mod func(*Config)) *testEnv {
	t.Helper()
	certDir := t.TempDir()
	certs, err := tlsutil.GenerateDev([]string{"localhost", "127.0.0.1"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := certs.WriteDir(certDir); err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(certs.CACertPEM)
	e := &testEnv{t: t, certDir: certDir, dataDir: t.TempDir(), pool: pool}
	tlsCfg, err := tlsutil.ServerConfig(filepath.Join(certDir, "server.crt"), filepath.Join(certDir, "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	e.cfg = Config{
		TLS: tlsCfg, DataDir: e.dataDir, TokenKey: testKey,
		Logger: slog.New(slog.NewTextHandler(testLogOut(), nil)),
	}
	if mod != nil {
		mod(&e.cfg)
	}
	e.start()
	return e
}

func (e *testEnv) start() {
	e.t.Helper()
	srv, err := New(e.cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		e.t.Fatal(err)
	}
	e.srv, e.addr = srv, ln.Addr().String()
	go func() { _ = srv.Serve(ln) }()
	e.t.Cleanup(func() { e.stop() })
}

func (e *testEnv) stop() {
	if e.srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = e.srv.Shutdown(ctx)
	e.srv = nil
}

// restart shuts the broker down cleanly and starts a new one on the same data.
func (e *testEnv) restart() {
	e.stop()
	e.cfg.Metrics = nil
	e.start()
}

func token(t *testing.T, sub string, pub, subTopics []string, ttl time.Duration) string {
	t.Helper()
	tok, err := auth.Mint(testKey, auth.Claims{Subject: sub, Publish: pub, Subscribe: subTopics, Expires: time.Now().Add(ttl).Unix()}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// rawClient speaks AMP frame by frame so tests control every byte.
type rawClient struct {
	t  *testing.T
	nc net.Conn
	r  *protocol.Reader
	w  *protocol.Writer
}

func (e *testEnv) dialTLS(t *testing.T, cfg *tls.Config) (*rawClient, error) {
	if cfg == nil {
		cfg = &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: e.pool, ServerName: "localhost"}
	}
	d := &net.Dialer{Timeout: 2 * time.Second}
	nc, err := tls.DialWithDialer(d, "tcp", e.addr, cfg)
	if err != nil {
		return nil, err
	}
	return &rawClient{t: t, nc: nc, r: protocol.NewReader(nc, protocol.DefaultMaxFrame), w: protocol.NewWriter(nc)}, nil
}

// connect dials and authenticates, failing the test unless CONNACK arrives.
func (e *testEnv) connect(t *testing.T, tok string) *rawClient {
	t.Helper()
	c, err := e.dialTLS(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.send(&protocol.Frame{Type: protocol.TypeConnect, Payload: []byte(tok)})
	f := c.read()
	if f.Type != protocol.TypeConnAck {
		t.Fatalf("want CONNACK, got %s %q", f.Type, f.Payload)
	}
	t.Cleanup(func() { _ = c.nc.Close() })
	return c
}

func (c *rawClient) send(f *protocol.Frame) {
	c.t.Helper()
	if err := c.w.WriteFrame(f); err != nil {
		c.t.Fatal(err)
	}
	if err := c.w.Flush(); err != nil {
		c.t.Fatal(err)
	}
}

func (c *rawClient) sendRaw(b []byte) {
	c.t.Helper()
	if _, err := c.nc.Write(b); err != nil {
		c.t.Fatal(err)
	}
}

// read returns the next non-PING frame, answering PINGs.
func (c *rawClient) read() protocol.Frame {
	c.t.Helper()
	f, err := c.tryRead(5 * time.Second)
	if err != nil {
		c.t.Fatalf("read: %v", err)
	}
	return f
}

func (c *rawClient) tryRead(timeout time.Duration) (protocol.Frame, error) {
	for {
		_ = c.nc.SetReadDeadline(time.Now().Add(timeout))
		f, err := c.r.ReadFrame()
		if err != nil {
			return f, err
		}
		if f.Type == protocol.TypePing {
			_ = c.w.WriteFrame(&protocol.Frame{Type: protocol.TypePong, ID: f.ID})
			_ = c.w.Flush()
			continue
		}
		f.Payload = append([]byte(nil), f.Payload...)
		return f, nil
	}
}

func (c *rawClient) publish(id uint64, topic string, payload []byte) uint64 {
	c.t.Helper()
	c.send(&protocol.Frame{Type: protocol.TypePublish, ID: id, Topic: topic, Payload: payload})
	f := c.read()
	if f.Type != protocol.TypePubAck || f.ID != id {
		c.t.Fatalf("want PUBACK %d, got %s id %d %q", id, f.Type, f.ID, f.Payload)
	}
	return protocol.PayloadUint64(f.Payload)
}

func (c *rawClient) subscribe(id uint64, topic, durable string, flags uint16) uint64 {
	c.t.Helper()
	c.send(&protocol.Frame{Type: protocol.TypeSubscribe, ID: id, Topic: topic, Flags: flags, Payload: []byte(durable)})
	f := c.read()
	if f.Type != protocol.TypeSubAck || f.ID != id {
		c.t.Fatalf("want SUBACK, got %s %q", f.Type, f.Payload)
	}
	return protocol.PayloadUint64(f.Payload)
}

func (c *rawClient) expectError(code protocol.ErrorCode, fatal bool) {
	c.t.Helper()
	f := c.read()
	if f.Type != protocol.TypeError {
		c.t.Fatalf("want ERROR, got %s", f.Type)
	}
	got, text := protocol.ParseError(f.Payload)
	if got != code || (f.Flags&protocol.FlagFatal != 0) != fatal {
		c.t.Fatalf("want error %d fatal=%v, got %d fatal=%v %q", code, fatal, got, f.Flags&protocol.FlagFatal != 0, text)
	}
}

func (c *rawClient) expectClosed() {
	c.t.Helper()
	for {
		_, err := c.tryRead(5 * time.Second)
		if err == nil {
			continue
		}
		var ne net.Error
		if ok := asNetErr(err, &ne); ok && ne.Timeout() {
			c.t.Fatal("connection still open")
		}
		return
	}
}

func asNetErr(err error, target *net.Error) bool {
	ne, ok := err.(net.Error) //nolint:errorlint // direct check is enough here
	if ok {
		*target = ne
	}
	return ok
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func testLogOut() io.Writer {
	if os.Getenv("AIRMESH_TEST_LOG") != "" {
		return os.Stderr
	}
	return io.Discard
}

// syncPong sends a PING and reads until its PONG, skipping deliveries, so every
// frame sent before it has been processed by the broker.
func (c *rawClient) syncPong(t *testing.T) {
	t.Helper()
	const nonce = 0xfeed
	c.send(&protocol.Frame{Type: protocol.TypePing, ID: nonce})
	for {
		f, err := c.tryRead(5 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if f.Type == protocol.TypePong && f.ID == nonce {
			return
		}
	}
}
