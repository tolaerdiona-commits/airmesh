// Package brokertest starts a real broker on 127.0.0.1 for tests in other
// packages. It is only imported from _test.go files.
package brokertest

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/auth"
	"github.com/tolaerdiona-commits/airmesh/internal/broker"
	"github.com/tolaerdiona-commits/airmesh/internal/tlsutil"
)

// Key is the token signing key used by test brokers. Never use it elsewhere.
var Key = bytes.Repeat([]byte("b"), 32) // test-only-key

// Broker is a running test broker. Clients connect to Addr, a TCP proxy
// that forwards to the current broker instance, so restarts never need to
// rebind the same port (which the OS may briefly refuse).
type Broker struct {
	t       *testing.T
	Addr    string
	CertDir string
	DataDir string
	cfg     broker.Config
	srv     *broker.Server
	pool    *x509.CertPool
	proxy   net.Listener

	mu      sync.Mutex
	backend string // current broker address, "" while stopped
}

// Start runs a broker until the test ends. mod may change the config.
func Start(t *testing.T, mod func(*broker.Config)) *Broker {
	t.Helper()
	b := &Broker{t: t, CertDir: t.TempDir(), DataDir: t.TempDir()}
	certs, err := tlsutil.GenerateDev([]string{"localhost", "127.0.0.1"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := certs.WriteDir(b.CertDir); err != nil {
		t.Fatal(err)
	}
	b.pool = x509.NewCertPool()
	b.pool.AppendCertsFromPEM(certs.CACertPEM)
	tlsCfg, err := tlsutil.ServerConfig(filepath.Join(b.CertDir, "server.crt"), filepath.Join(b.CertDir, "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	b.cfg = broker.Config{TLS: tlsCfg, DataDir: b.DataDir, TokenKey: Key, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if mod != nil {
		mod(&b.cfg)
	}
	b.proxy, err = (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b.Addr = b.proxy.Addr().String()
	go b.serveProxy()
	b.start()
	t.Cleanup(func() { b.Stop(); _ = b.proxy.Close() })
	return b
}

func (b *Broker) serveProxy() {
	for {
		c, err := b.proxy.Accept()
		if err != nil {
			return
		}
		b.mu.Lock()
		backend := b.backend
		b.mu.Unlock()
		if backend == "" {
			_ = c.Close()
			continue
		}
		go pipe(c, backend)
	}
}

func pipe(c net.Conn, backend string) {
	defer func() { _ = c.Close() }()
	u, err := (&net.Dialer{Timeout: time.Second}).DialContext(context.Background(), "tcp", backend)
	if err != nil {
		return
	}
	defer func() { _ = u.Close() }()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(u, c); done <- struct{}{} }()
	go func() { _, _ = io.Copy(c, u); done <- struct{}{} }()
	<-done
}

func (b *Broker) start() {
	srv, err := broker.New(b.cfg)
	if err != nil {
		b.t.Fatal(err)
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		b.t.Fatal(err)
	}
	b.srv = srv
	b.mu.Lock()
	b.backend = ln.Addr().String()
	b.mu.Unlock()
	go func() { _ = srv.Serve(ln) }()
}

// Stop shuts the broker down; the proxy then refuses connections.
func (b *Broker) Stop() {
	if b.srv == nil {
		return
	}
	b.mu.Lock()
	b.backend = ""
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = b.srv.Shutdown(ctx)
	b.srv = nil
}

// Pause stops the broker; clients see refused connections until Restart.
func (b *Broker) Pause() { b.Stop() }

// Restart stops the broker if running and starts a new instance on the same
// data directory.
func (b *Broker) Restart() {
	b.Stop()
	b.cfg.Metrics = nil
	b.start()
}

// Server returns the running server.
func (b *Broker) Server() *broker.Server { return b.srv }

// ClientTLS returns a client config that trusts the test CA.
func (b *Broker) ClientTLS() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: b.pool, ServerName: "localhost"}
}

// Token mints a one-hour token.
func (b *Broker) Token(sub string, pub, subscribe []string) string {
	tok, err := auth.Mint(Key, auth.Claims{Subject: sub, Publish: pub, Subscribe: subscribe, Expires: time.Now().Add(time.Hour).Unix()}, time.Now())
	if err != nil {
		b.t.Fatal(err)
	}
	return tok
}
