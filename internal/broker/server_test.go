package broker

import (
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"testing"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/protocol"
)

func TestPublishSubscribe(t *testing.T) {
	e := newEnv(t, nil)
	sub := e.connect(t, token(t, "dash", nil, []string{"readings"}, time.Hour))
	pub := e.connect(t, token(t, "s1", []string{"readings"}, nil, time.Hour))
	if start := sub.subscribe(1, "readings", "", 0); start != 0 {
		t.Fatalf("start %d", start)
	}
	for i := 0; i < 20; i++ {
		if off := pub.publish(uint64(i+1), "readings", []byte(fmt.Sprintf("r%d", i))); off != uint64(i) {
			t.Fatalf("offset %d for message %d", off, i)
		}
	}
	for i := 0; i < 20; i++ {
		f := sub.read()
		if f.Type != protocol.TypeDeliver || f.ID != uint64(i) || string(f.Payload) != fmt.Sprintf("r%d", i) {
			t.Fatalf("delivery %d: %s id %d %q", i, f.Type, f.ID, f.Payload)
		}
		sub.send(&protocol.Frame{Type: protocol.TypeAck, ID: f.ID, Topic: "readings"})
	}
	// PING is answered with PONG carrying the same id.
	pub.send(&protocol.Frame{Type: protocol.TypePing, ID: 99})
	if f := pub.read(); f.Type != protocol.TypePong || f.ID != 99 {
		t.Fatalf("want PONG 99, got %s %d", f.Type, f.ID)
	}
}

func TestTLS12Refused(t *testing.T) {
	e := newEnv(t, nil)
	_, err := e.dialTLS(t, &tls.Config{MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12, RootCAs: e.pool, ServerName: "localhost"})
	if err == nil {
		t.Fatal("TLS 1.2 handshake succeeded")
	}
}

func TestUntrustedClientCertCheck(t *testing.T) {
	e := newEnv(t, nil)
	// A client that does not trust the dev CA must fail verification.
	if _, err := e.dialTLS(t, &tls.Config{MinVersion: tls.VersionTLS13, ServerName: "localhost"}); err == nil {
		t.Fatal("handshake with unknown CA succeeded")
	}
}

func TestAuthFailures(t *testing.T) {
	e := newEnv(t, nil)
	cases := map[string]*protocol.Frame{
		"bad token":     {Type: protocol.TypeConnect, Payload: []byte("not.atoken")},
		"expired token": {Type: protocol.TypeConnect, Payload: []byte(token(t, "x", []string{"readings"}, nil, -10*time.Minute))},
		"no connect":    {Type: protocol.TypePing, ID: 1},
	}
	codes := map[string]protocol.ErrorCode{"bad token": protocol.ErrCodeUnauthorized, "expired token": protocol.ErrCodeUnauthorized, "no connect": protocol.ErrCodeProtocol}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			c, err := e.dialTLS(t, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer c.nc.Close()
			c.send(f)
			c.expectError(codes[name], true)
			c.expectClosed()
		})
	}
	waitFor(t, "auth rejection metric", func() bool { return e.srv.m.connsRejected.Value("auth") == 2 })
}

func TestConnectTimeout(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.ConnectTimeout = 200 * time.Millisecond })
	c, err := e.dialTLS(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.nc.Close()
	start := time.Now()
	c.expectClosed()
	if time.Since(start) > 3*time.Second {
		t.Fatal("silent client was not dropped promptly")
	}
}

func TestTopicACL(t *testing.T) {
	e := newEnv(t, nil)
	c := e.connect(t, token(t, "s1", []string{"readings"}, nil, time.Hour))
	c.send(&protocol.Frame{Type: protocol.TypePublish, ID: 1, Topic: "alerts", Payload: []byte("x")})
	c.expectError(protocol.ErrCodeForbiddenTopic, false)
	c.send(&protocol.Frame{Type: protocol.TypeSubscribe, ID: 2, Topic: "readings"})
	c.expectError(protocol.ErrCodeForbiddenTopic, false)
	// Connection is still usable.
	if off := c.publish(3, "readings", []byte("ok")); off != 0 {
		t.Fatalf("offset %d", off)
	}
}

func TestMalformedFramesCloseConnection(t *testing.T) {
	e := newEnv(t, nil)
	tok := token(t, "s1", []string{"readings"}, []string{"readings"}, time.Hour)
	t.Run("bad topic", func(t *testing.T) {
		c := e.connect(t, tok)
		b, _ := protocol.AppendFrame(nil, &protocol.Frame{Type: protocol.TypePublish, ID: 1, Topic: "readings"})
		b[len(b)-1] = 'X' // uppercase byte in topic
		c.sendRaw(b)
		c.expectError(protocol.ErrCodeProtocol, true)
		c.expectClosed()
	})
	t.Run("oversize length", func(t *testing.T) {
		c := e.connect(t, tok)
		c.sendRaw(binary.BigEndian.AppendUint32(nil, 10<<20))
		c.expectError(protocol.ErrCodeTooLarge, true)
		c.expectClosed()
	})
	t.Run("bad version", func(t *testing.T) {
		c := e.connect(t, tok)
		b, _ := protocol.AppendFrame(nil, &protocol.Frame{Type: protocol.TypePing, ID: 1})
		b[4] = 9
		c.sendRaw(b)
		c.expectError(protocol.ErrCodeUnsupportedVersion, true)
		c.expectClosed()
	})
	t.Run("server-only frame type", func(t *testing.T) {
		c := e.connect(t, tok)
		c.send(&protocol.Frame{Type: protocol.TypeDeliver, ID: 1, Topic: "readings"})
		c.expectError(protocol.ErrCodeProtocol, true)
		c.expectClosed()
	})
	t.Run("ack never delivered", func(t *testing.T) {
		c := e.connect(t, tok)
		c.subscribe(1, "readings", "", 0)
		c.send(&protocol.Frame{Type: protocol.TypeAck, ID: 5000, Topic: "readings"})
		c.expectError(protocol.ErrCodeProtocol, true)
		c.expectClosed()
	})
}

func TestConnLimitPerIP(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.MaxConnsPerIP = 2 })
	tok := token(t, "s", []string{"readings"}, nil, time.Hour)
	e.connect(t, tok)
	e.connect(t, tok)
	c, err := e.dialTLS(t, nil)
	if err == nil {
		// Closed before or right after the handshake.
		c.send(&protocol.Frame{Type: protocol.TypeConnect, Payload: []byte(tok)})
		c.expectClosed()
	}
	if e.srv.m.connsRejected.Value("ip_limit") != 1 {
		t.Fatalf("ip_limit rejections %d", e.srv.m.connsRejected.Value("ip_limit"))
	}
}

func TestPublishRateLimit(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.PublishRate = 1; c.PublishBurst = 3 })
	c := e.connect(t, token(t, "s", []string{"readings"}, nil, time.Hour))
	for i := 1; i <= 3; i++ {
		c.publish(uint64(i), "readings", []byte("x"))
	}
	c.send(&protocol.Frame{Type: protocol.TypePublish, ID: 4, Topic: "readings", Payload: []byte("x")})
	c.expectError(protocol.ErrCodeRateLimited, false)
	// Keep hammering: after maxRateStrikes more the connection is closed.
	for i := 5; i < 5+maxRateStrikes+1; i++ {
		c.send(&protocol.Frame{Type: protocol.TypePublish, ID: uint64(i), Topic: "readings", Payload: []byte("x")})
	}
	for {
		f, err := c.tryRead(5 * time.Second)
		if err != nil {
			break
		}
		if code, _ := protocol.ParseError(f.Payload); f.Type == protocol.TypeError && f.Flags&protocol.FlagFatal != 0 {
			if code != protocol.ErrCodeRateLimited {
				t.Fatalf("fatal error code %d", code)
			}
			c.expectClosed()
			return
		}
	}
	t.Fatal("no fatal rate-limit error")
}

func TestHeartbeatDropsSilentClient(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.Heartbeat = time.Second })
	c := e.connect(t, token(t, "s", []string{"readings"}, nil, time.Hour))
	// Read without answering PINGs and without sending anything.
	_ = c.nc.SetReadDeadline(time.Now().Add(6 * time.Second))
	sawPing := false
	for {
		f, err := c.r.ReadFrame()
		if err != nil {
			break
		}
		if f.Type == protocol.TypePing {
			sawPing = true
		}
	}
	if !sawPing {
		t.Fatal("server never sent PING to an idle client")
	}
	waitFor(t, "silent connection to be dropped", func() bool { return e.srv.m.connsActive.Value() == 0 })
}

func TestGracefulShutdownSendsDisconnect(t *testing.T) {
	e := newEnv(t, nil)
	c := e.connect(t, token(t, "s", []string{"readings"}, nil, time.Hour))
	srv := e.srv
	go func() { _ = srv.Shutdown(t.Context()) }()
	if f := c.read(); f.Type != protocol.TypeDisconnect {
		t.Fatalf("want DISCONNECT, got %s", f.Type)
	}
	c.expectClosed()
}
