package broker

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/auth"
	"github.com/tolaerdiona-commits/airmesh/internal/protocol"
	"github.com/tolaerdiona-commits/airmesh/internal/ratelimit"
)

const maxRateStrikes = 10

type conn struct {
	s      *Server
	nc     net.Conn
	reader *protocol.Reader
	ip     string
	claims auth.Claims

	out    chan *protocol.Frame
	ctx    context.Context
	cancel context.CancelFunc

	mu   sync.Mutex
	subs map[string]*subscription

	limiter *ratelimit.Bucket
	strikes int

	closeOnce  sync.Once
	writerDone chan struct{}
}

func newConn(s *Server, nc net.Conn, ip string) *conn {
	ctx, cancel := context.WithCancel(context.Background())
	return &conn{
		s: s, nc: nc, ip: ip,
		out: make(chan *protocol.Frame, s.cfg.SendQueue),
		ctx: ctx, cancel: cancel,
		subs:       map[string]*subscription{},
		writerDone: make(chan struct{}),
	}
}

func (c *conn) serve() {
	defer c.s.removeConn(c)
	defer c.abort()
	if !c.handshake() {
		return
	}
	c.s.m.connsTotal.Inc()
	c.s.m.connsActive.Add(1)
	defer c.s.m.connsActive.Add(-1)

	go c.writeLoop()
	c.send(&protocol.Frame{Type: protocol.TypeConnAck, Payload: heartbeatPayload(c.s.cfg.Heartbeat)})
	c.readLoop()
	c.cancelSubs()
	// Give the writer a moment to flush a final ERROR or DISCONNECT.
	select {
	case <-c.writerDone:
	case <-time.After(c.s.cfg.WriteTimeout):
	}
}

func heartbeatPayload(d time.Duration) []byte {
	secs := int(d / time.Second)
	secs = max(1, min(secs, 65535))
	return binary.BigEndian.AppendUint16(nil, uint16(secs)) //nolint:gosec // clamped above
}

// handshake completes TLS and reads CONNECT, all within ConnectTimeout.
func (c *conn) handshake() bool {
	deadline := time.Now().Add(c.s.cfg.ConnectTimeout)
	_ = c.nc.SetDeadline(deadline)
	tc := tls.Server(c.nc, c.s.cfg.TLS)
	ctx, cancel := context.WithDeadline(c.ctx, deadline)
	defer cancel()
	if err := tc.HandshakeContext(ctx); err != nil {
		c.s.m.connsRejected.Inc("tls")
		return false
	}
	c.nc = tc
	r := protocol.NewReader(tc, c.s.cfg.MaxFrame)
	f, err := r.ReadFrame()
	if err != nil {
		c.s.m.connsRejected.Inc("connect_read")
		c.writeDirect(errorFor(err))
		return false
	}
	if f.Type != protocol.TypeConnect {
		c.s.m.connsRejected.Inc("not_connect")
		c.writeDirect(protocol.ErrorFrame(protocol.ErrCodeProtocol, 0, true, "first frame must be CONNECT"))
		return false
	}
	claims, err := auth.Verify(c.s.cfg.TokenKey, string(f.Payload), time.Now())
	if err != nil {
		c.s.m.connsRejected.Inc("auth")
		c.writeDirect(protocol.ErrorFrame(protocol.ErrCodeUnauthorized, 0, true, "authentication failed"))
		return false
	}
	c.claims = claims
	c.limiter = ratelimit.NewBucket(c.s.cfg.PublishRate, c.s.cfg.PublishBurst, time.Now())
	c.reader = r
	_ = c.nc.SetDeadline(time.Time{})
	return true
}

// errorFor maps a read error to the fatal ERROR frame to send, or nil when
// the peer is gone.
func errorFor(err error) *protocol.Frame {
	switch {
	case errors.Is(err, protocol.ErrFrameTooLarge):
		return protocol.ErrorFrame(protocol.ErrCodeTooLarge, 0, true, "frame too large")
	case errors.Is(err, protocol.ErrUnsupportedVersion):
		return protocol.ErrorFrame(protocol.ErrCodeUnsupportedVersion, 0, true, "unsupported version")
	case isProtocolErr(err):
		return protocol.ErrorFrame(protocol.ErrCodeProtocol, 0, true, err.Error())
	default:
		return nil
	}
}

func isProtocolErr(err error) bool {
	for _, e := range []error{protocol.ErrFrameTooShort, protocol.ErrUnknownType, protocol.ErrBadFlags,
		protocol.ErrBadTopic, protocol.ErrBadPayload, protocol.ErrBadID, protocol.ErrTrailing} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// writeDirect writes one frame synchronously, used before the writer starts.
func (c *conn) writeDirect(f *protocol.Frame) {
	if f == nil {
		return
	}
	_ = c.nc.SetWriteDeadline(time.Now().Add(c.s.cfg.WriteTimeout))
	w := protocol.NewWriter(c.nc)
	if w.WriteFrame(f) == nil {
		_ = w.Flush()
	}
}

func (c *conn) readLoop() {
	idle := 3 * c.s.cfg.Heartbeat
	for {
		_ = c.nc.SetReadDeadline(time.Now().Add(idle))
		f, err := c.reader.ReadFrame()
		if err != nil {
			if ef := errorFor(err); ef != nil {
				c.s.m.protocolErrs.Inc()
				c.s.log.Warn("closing connection after bad frame", "subject", c.claims.Subject, "ip", c.ip, "err", err)
				c.closeWith(ef)
			}
			return
		}
		c.s.m.framesIn.Inc()
		if !c.handle(&f) {
			return
		}
	}
}

// handle processes one frame and reports whether the connection stays open.
func (c *conn) handle(f *protocol.Frame) bool {
	switch f.Type {
	case protocol.TypePublish:
		return c.publish(f)
	case protocol.TypeSubscribe:
		return c.subscribe(f)
	case protocol.TypeAck:
		c.mu.Lock()
		sub := c.subs[f.Topic]
		c.mu.Unlock()
		if sub == nil || !sub.ack(f.ID) {
			return c.fatal(protocol.ErrCodeProtocol, f.ID, "ACK for an offset that was not delivered")
		}
		return true
	case protocol.TypeUnsubscribe:
		c.mu.Lock()
		sub := c.subs[f.Topic]
		delete(c.subs, f.Topic)
		c.mu.Unlock()
		if sub != nil {
			sub.stop()
		}
		return true
	case protocol.TypePing:
		return c.send(&protocol.Frame{Type: protocol.TypePong, ID: f.ID})
	case protocol.TypePong:
		return true
	case protocol.TypeDisconnect:
		return false
	default:
		return c.fatal(protocol.ErrCodeProtocol, f.ID, "unexpected frame type "+f.Type.String())
	}
}

func (c *conn) fatal(code protocol.ErrorCode, id uint64, msg string) bool {
	c.s.m.protocolErrs.Inc()
	c.s.log.Warn("closing connection", "subject", c.claims.Subject, "ip", c.ip, "code", int(code), "reason", msg)
	c.closeWith(protocol.ErrorFrame(code, id, true, msg))
	return false
}

func (c *conn) publish(f *protocol.Frame) bool {
	if !c.claims.CanPublish(f.Topic) {
		return c.send(protocol.ErrorFrame(protocol.ErrCodeForbiddenTopic, f.ID, false, "not allowed to publish to "+f.Topic))
	}
	if !c.limiter.Allow(time.Now()) {
		c.s.m.rateLimited.Inc()
		c.strikes++
		if c.strikes > maxRateStrikes {
			return c.fatal(protocol.ErrCodeRateLimited, f.ID, "publish rate limit exceeded repeatedly")
		}
		return c.send(protocol.ErrorFrame(protocol.ErrCodeRateLimited, f.ID, false, "publish rate limit exceeded"))
	}
	c.strikes = 0
	tl, err := c.s.topic(f.Topic)
	if err != nil {
		return c.send(protocol.ErrorFrame(protocol.ErrCodeForbiddenTopic, f.ID, false, "topic unavailable"))
	}
	start := time.Now()
	off, err := tl.Append(f.Payload, start)
	if err != nil {
		c.s.log.Error("append failed", "topic", f.Topic, "err", err)
		return c.fatal(protocol.ErrCodeInternal, f.ID, "could not store message")
	}
	c.s.m.appendLatency.Observe(time.Since(start).Seconds())
	c.s.m.published.Inc()
	return c.send(&protocol.Frame{Type: protocol.TypePubAck, ID: f.ID, Topic: f.Topic, Payload: protocol.Uint64Payload(off)})
}

func (c *conn) subscribe(f *protocol.Frame) bool {
	if !c.claims.CanSubscribe(f.Topic) {
		return c.send(protocol.ErrorFrame(protocol.ErrCodeForbiddenTopic, f.ID, false, "not allowed to subscribe to "+f.Topic))
	}
	c.mu.Lock()
	_, dup := c.subs[f.Topic]
	n := len(c.subs)
	c.mu.Unlock()
	if dup {
		return c.fatal(protocol.ErrCodeProtocol, f.ID, "already subscribed to "+f.Topic)
	}
	if n >= c.s.cfg.MaxSubsPerConn {
		return c.fatal(protocol.ErrCodeProtocol, f.ID, "too many subscriptions")
	}
	tl, err := c.s.topic(f.Topic)
	if err != nil {
		return c.send(protocol.ErrorFrame(protocol.ErrCodeForbiddenTopic, f.ID, false, "topic unavailable"))
	}
	sub := newSubscription(c, f.Topic, string(f.Payload), tl, f.Flags&protocol.FlagFromEarliest != 0)
	c.mu.Lock()
	c.subs[f.Topic] = sub
	c.mu.Unlock()
	if !c.send(&protocol.Frame{Type: protocol.TypeSubAck, ID: f.ID, Topic: f.Topic, Payload: protocol.Uint64Payload(sub.start)}) {
		return false
	}
	go sub.run()
	return true
}

// send queues f for the writer. If the queue stays full for SendTimeout the
// client is a slow consumer and is disconnected; the broker never blocks on
// it for longer than that.
func (c *conn) send(f *protocol.Frame) bool {
	select {
	case c.out <- f:
		return true
	case <-c.ctx.Done():
		return false
	default:
	}
	t := time.NewTimer(c.s.cfg.SendTimeout)
	defer t.Stop()
	select {
	case c.out <- f:
		return true
	case <-c.ctx.Done():
		return false
	case <-t.C:
		c.s.m.slowDropped.Inc()
		c.s.log.Warn("dropping slow consumer", "subject", c.claims.Subject, "ip", c.ip)
		c.abort()
		return false
	}
}

// closeWith queues a final frame; the writer closes the connection after
// sending it. If the queue is full the connection is closed at once.
func (c *conn) closeWith(f *protocol.Frame) {
	if f.Type == protocol.TypeError {
		f.Flags |= protocol.FlagFatal
	}
	select {
	case c.out <- f:
	default:
		c.abort()
	}
	// Stop reading; the writer still drains the queue.
	_ = c.nc.SetReadDeadline(time.Now())
}

// abort closes the connection immediately.
func (c *conn) abort() {
	c.closeOnce.Do(func() {
		c.cancel()
		_ = c.nc.Close()
	})
}

func (c *conn) cancelSubs() {
	c.mu.Lock()
	subs := c.subs
	c.subs = map[string]*subscription{}
	c.mu.Unlock()
	for _, s := range subs {
		s.stop()
	}
}

func (c *conn) writeLoop() {
	defer close(c.writerDone)
	defer c.abort()
	w := protocol.NewWriter(c.nc)
	hb := time.NewTicker(c.s.cfg.Heartbeat)
	defer hb.Stop()
	lastWrite := time.Now()
	var pingID uint64
	write := func(f *protocol.Frame) (last bool, err error) {
		if err := w.WriteFrame(f); err != nil {
			return true, err
		}
		c.s.m.framesOut.Inc()
		last = f.Type == protocol.TypeDisconnect || (f.Type == protocol.TypeError && f.Flags&protocol.FlagFatal != 0)
		return last, nil
	}
	for {
		select {
		case <-c.ctx.Done():
			return
		case f := <-c.out:
			_ = c.nc.SetWriteDeadline(time.Now().Add(c.s.cfg.WriteTimeout))
			last, err := write(f)
			// Batch whatever else is queued into the same flush.
			for !last && err == nil && w.Buffered() < 32<<10 {
				select {
				case f = <-c.out:
					last, err = write(f)
					continue
				default:
				}
				break
			}
			if err == nil {
				err = w.Flush()
			}
			lastWrite = time.Now()
			if err != nil || last {
				return
			}
		case <-hb.C:
			if time.Since(lastWrite) < c.s.cfg.Heartbeat {
				continue
			}
			pingID++
			_ = c.nc.SetWriteDeadline(time.Now().Add(c.s.cfg.WriteTimeout))
			if _, err := write(&protocol.Frame{Type: protocol.TypePing, ID: pingID}); err != nil {
				return
			}
			if err := w.Flush(); err != nil {
				return
			}
			lastWrite = time.Now()
		}
	}
}
