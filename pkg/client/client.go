// Package client is the Go client for the AirMesh broker. It keeps one TLS
// connection open, reconnecting with exponential backoff and full jitter,
// resends unacknowledged publishes after a reconnect (at-least-once), and
// re-establishes subscriptions, acknowledging each message after its handler
// returns.
package client

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/protocol"
)

// Config configures a Client.
type Config struct {
	Addr  string
	TLS   *tls.Config            // must verify the broker; MinVersion is forced to TLS 1.3
	Token func() (string, error) // called on every (re)connect so rotated tokens are picked up
	Name  string                 // for logs

	DialTimeout  time.Duration // default 5s
	WriteTimeout time.Duration // default 5s
	MinBackoff   time.Duration // default 100ms
	MaxBackoff   time.Duration // default 10s
	MaxFrame     int           // default protocol.DefaultMaxFrame
	Logger       *slog.Logger

	// OnConnect, if set, is called after each successful CONNACK.
	OnConnect func()
	// OnDisconnect, if set, is called when a connection ends.
	OnDisconnect func(error)
}

// Message is one delivered message.
type Message struct {
	Topic       string
	Offset      uint64
	Payload     []byte
	Redelivered bool
}

// Handler processes a message. The message is acknowledged after the
// handler returns, whatever it returns: errors are logged, not retried, so a
// poison message cannot block a subscription forever.
type Handler func(context.Context, Message) error

// Errors returned by Publish.
var (
	ErrForbidden   = errors.New("client: topic not allowed for this token")
	ErrRateLimited = errors.New("client: publish rate limited")
	ErrClosed      = errors.New("client: closed")
)

type pubResult struct {
	offset uint64
	err    error
}

type pending struct {
	id      uint64
	topic   string
	payload []byte
	done    chan pubResult
}

type subscription struct {
	topic, durable string
	fromEarliest   bool
	handler        Handler
	ch             chan delivery
}

type delivery struct {
	msg Message
	gen uint64
}

// Client is safe for concurrent use.
type Client struct {
	cfg Config
	log *slog.Logger

	mu      sync.Mutex
	pending map[uint64]*pending
	subs    []*subscription
	out     chan *protocol.Frame // current connection's queue, nil when down
	gen     uint64

	nextID     atomic.Uint64
	connected  atomic.Bool
	reconnects atomic.Uint64
	closed     chan struct{}
	closeOnce  sync.Once
}

// New returns a Client; call Run to connect.
func New(cfg Config) (*Client, error) {
	if cfg.Addr == "" || cfg.TLS == nil || cfg.Token == nil {
		return nil, errors.New("client: Addr, TLS and Token are required")
	}
	t := cfg.TLS.Clone()
	t.MinVersion = tls.VersionTLS13
	cfg.TLS = t
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 5 * time.Second
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 5 * time.Second
	}
	if cfg.MinBackoff <= 0 {
		cfg.MinBackoff = 100 * time.Millisecond
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 10 * time.Second
	}
	if cfg.MaxFrame <= 0 {
		cfg.MaxFrame = protocol.DefaultMaxFrame
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Client{cfg: cfg, log: cfg.Logger.With("client", cfg.Name), pending: map[uint64]*pending{}, closed: make(chan struct{})}, nil
}

// Connected reports whether a broker session is currently established.
func (c *Client) Connected() bool { return c.connected.Load() }

// Reconnects returns how many times the client has reconnected after the
// first successful session.
func (c *Client) Reconnects() uint64 { return c.reconnects.Load() }

// Backoff returns the full-jitter delay before reconnect attempt n (0-based):
// a uniform random duration in [0, min(max, base*2^n)].
func Backoff(n int, base, maxD time.Duration) time.Duration {
	ceil := maxD
	if n < 32 {
		if d := base << uint(n); d > 0 && d < maxD { //nolint:gosec // n bounded above
			ceil = d
		}
	}
	return time.Duration(rand.Int64N(int64(ceil) + 1)) //nolint:gosec // jitter does not need a CSPRNG
}

// Run connects and keeps the session alive until ctx is cancelled.
func (c *Client) Run(ctx context.Context) error {
	defer c.closeOnce.Do(func() { close(c.closed) })
	defer c.failPending(ErrClosed)
	attempt := 0
	everConnected := false
	for {
		start := time.Now()
		err := c.session(ctx, func() {
			if everConnected {
				c.reconnects.Add(1)
			}
			everConnected = true
			attempt = 0
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Since(start) > c.cfg.MaxBackoff {
			attempt = 0
		}
		d := Backoff(attempt, c.cfg.MinBackoff, c.cfg.MaxBackoff)
		attempt++
		c.log.Debug("connection ended, retrying", "err", err, "in", d)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
}

func (c *Client) session(ctx context.Context, onUp func()) (err error) {
	tok, err := c.cfg.Token()
	if err != nil {
		return fmt.Errorf("token: %w", err)
	}
	d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: c.cfg.DialTimeout}, Config: c.cfg.TLS}
	nc, err := d.DialContext(ctx, "tcp", c.cfg.Addr)
	if err != nil {
		return err
	}
	defer func() { _ = nc.Close() }()
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { <-sctx.Done(); _ = nc.Close() }()

	r := protocol.NewReader(nc, c.cfg.MaxFrame)
	w := protocol.NewWriter(nc)
	_ = nc.SetDeadline(time.Now().Add(c.cfg.DialTimeout))
	if err := w.WriteFrame(&protocol.Frame{Type: protocol.TypeConnect, Payload: []byte(tok)}); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	f, err := r.ReadFrame()
	if err != nil {
		return err
	}
	if f.Type == protocol.TypeError {
		code, text := protocol.ParseError(f.Payload)
		return fmt.Errorf("broker refused connection: code %d: %s", code, text)
	}
	if f.Type != protocol.TypeConnAck {
		return fmt.Errorf("unexpected %s before CONNACK", f.Type)
	}
	_ = nc.SetDeadline(time.Time{})
	hb := time.Duration(int(f.Payload[0])<<8|int(f.Payload[1])) * time.Second

	out := make(chan *protocol.Frame, 1024)
	c.mu.Lock()
	c.gen++
	gen := c.gen
	c.out = out
	resend := make([]*pending, 0, len(c.pending))
	for _, p := range c.pending {
		resend = append(resend, p)
	}
	subs := append([]*subscription(nil), c.subs...)
	c.mu.Unlock()
	c.connected.Store(true)
	defer func() {
		c.connected.Store(false)
		c.mu.Lock()
		if c.out == out {
			c.out = nil
		}
		c.mu.Unlock()
		if c.cfg.OnDisconnect != nil {
			c.cfg.OnDisconnect(err)
		}
	}()
	onUp()
	if c.cfg.OnConnect != nil {
		c.cfg.OnConnect()
	}

	writeErr := make(chan error, 1)
	go func() { writeErr <- c.writeLoop(sctx, nc, w, out, hb) }()

	// Subscriptions first, then resend pending publishes in id order.
	for _, s := range subs {
		f := &protocol.Frame{Type: protocol.TypeSubscribe, ID: c.nextID.Add(1), Topic: s.topic, Payload: []byte(s.durable)}
		if s.fromEarliest {
			f.Flags = protocol.FlagFromEarliest
		}
		out <- f
	}
	sort.Slice(resend, func(i, j int) bool { return resend[i].id < resend[j].id })
	go func() {
		for _, p := range resend {
			select {
			case out <- &protocol.Frame{Type: protocol.TypePublish, ID: p.id, Topic: p.topic, Payload: p.payload}:
			case <-sctx.Done():
				return
			}
		}
	}()

	// readLoop always ends with an error; the writer stops when cancelled.
	readErr := c.readLoop(nc, r, hb, gen, subs)
	cancel()
	if werr := <-writeErr; werr != nil {
		c.log.Debug("writer stopped", "err", werr)
	}
	return readErr
}

func (c *Client) readLoop(nc net.Conn, r *protocol.Reader, hb time.Duration, gen uint64, subs []*subscription) error {
	byTopic := map[string]*subscription{}
	for _, s := range subs {
		byTopic[s.topic] = s
	}
	idle := 3 * hb
	for {
		_ = nc.SetReadDeadline(time.Now().Add(idle))
		f, err := r.ReadFrame()
		if err != nil {
			return err
		}
		switch f.Type {
		case protocol.TypePubAck:
			c.complete(f.ID, pubResult{offset: protocol.PayloadUint64(f.Payload)})
		case protocol.TypeDeliver:
			s := byTopic[f.Topic]
			if s == nil {
				continue
			}
			m := Message{Topic: f.Topic, Offset: f.ID, Payload: append([]byte(nil), f.Payload...), Redelivered: f.Flags&protocol.FlagRedelivery != 0}
			s.ch <- delivery{msg: m, gen: gen}
		case protocol.TypePing:
			c.enqueue(&protocol.Frame{Type: protocol.TypePong, ID: f.ID})
		case protocol.TypeError:
			code, text := protocol.ParseError(f.Payload)
			if f.Flags&protocol.FlagFatal != 0 {
				return fmt.Errorf("broker error %d: %s", code, text)
			}
			switch code {
			case protocol.ErrCodeForbiddenTopic:
				if !c.complete(f.ID, pubResult{err: ErrForbidden}) {
					c.log.Error("subscription refused", "text", text)
				}
			case protocol.ErrCodeRateLimited:
				c.complete(f.ID, pubResult{err: ErrRateLimited})
			default:
				c.log.Warn("broker error", "code", code, "text", text)
			}
		case protocol.TypeDisconnect:
			return errors.New("broker sent DISCONNECT")
		}
	}
}

func (c *Client) writeLoop(ctx context.Context, nc net.Conn, w *protocol.Writer, out chan *protocol.Frame, hb time.Duration) error {
	t := time.NewTicker(hb)
	defer t.Stop()
	last := time.Now()
	var ping uint64
	for {
		var f *protocol.Frame
		select {
		case <-ctx.Done():
			return nil
		case f = <-out:
		case <-t.C:
			if time.Since(last) < hb {
				continue
			}
			ping++
			f = &protocol.Frame{Type: protocol.TypePing, ID: ping}
		}
		_ = nc.SetWriteDeadline(time.Now().Add(c.cfg.WriteTimeout))
		if err := w.WriteFrame(f); err != nil {
			return err
		}
	drain:
		for w.Buffered() < 32<<10 {
			select {
			case f = <-out:
				if err := w.WriteFrame(f); err != nil {
					return err
				}
			default:
				break drain
			}
		}
		if err := w.Flush(); err != nil {
			return err
		}
		last = time.Now()
	}
}

func (c *Client) enqueue(f *protocol.Frame) bool {
	c.mu.Lock()
	out := c.out
	c.mu.Unlock()
	if out == nil {
		return false
	}
	select {
	case out <- f:
		return true
	case <-time.After(c.cfg.WriteTimeout):
		return false
	}
}

func (c *Client) complete(id uint64, r pubResult) bool {
	c.mu.Lock()
	p, ok := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if ok {
		p.done <- r
	}
	return ok
}

func (c *Client) failPending(err error) {
	c.mu.Lock()
	ps := c.pending
	c.pending = map[uint64]*pending{}
	c.mu.Unlock()
	for _, p := range ps {
		p.done <- pubResult{err: err}
	}
}

// Publish stores payload on topic and waits for the broker's acknowledgement,
// resending across reconnects until ctx ends. It returns the log offset.
func (c *Client) Publish(ctx context.Context, topic string, payload []byte) (uint64, error) {
	if err := protocol.ValidateTopic(topic); err != nil {
		return 0, err
	}
	select {
	case <-c.closed:
		return 0, ErrClosed
	default:
	}
	p := &pending{id: c.nextID.Add(1), topic: topic, payload: payload, done: make(chan pubResult, 1)}
	c.mu.Lock()
	c.pending[p.id] = p
	out := c.out
	c.mu.Unlock()
	if out != nil {
		select {
		case out <- &protocol.Frame{Type: protocol.TypePublish, ID: p.id, Topic: topic, Payload: payload}:
		case <-ctx.Done():
		}
	}
	// If the connection is down, the next session resends p.
	select {
	case r := <-p.done:
		return r.offset, r.err
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, p.id)
		c.mu.Unlock()
		return 0, ctx.Err()
	}
}

// Subscribe registers a handler for topic. A non-empty durable name makes the
// broker keep a cursor, so messages published while the client was away are
// delivered after it reconnects. Call before Run, or the subscription starts
// at the next reconnect.
func (c *Client) Subscribe(ctx context.Context, topic, durable string, fromEarliest bool, h Handler) error {
	if err := protocol.ValidateTopic(topic); err != nil {
		return err
	}
	if durable != "" && !protocol.ValidDurableName(durable) {
		return errors.New("client: invalid durable name")
	}
	s := &subscription{topic: topic, durable: durable, fromEarliest: fromEarliest, handler: h, ch: make(chan delivery, 512)}
	c.mu.Lock()
	for _, o := range c.subs {
		if o.topic == topic {
			c.mu.Unlock()
			return fmt.Errorf("client: already subscribed to %s", topic)
		}
	}
	c.subs = append(c.subs, s)
	c.mu.Unlock()
	go c.dispatch(ctx, s)
	return nil
}

func (c *Client) dispatch(ctx context.Context, s *subscription) {
	for {
		select {
		case <-ctx.Done():
			return
		case d := <-s.ch:
			c.mu.Lock()
			current := d.gen == c.gen
			c.mu.Unlock()
			if !current {
				continue // from a previous connection; the broker redelivers it
			}
			if err := s.handler(ctx, d.msg); err != nil {
				c.log.Warn("handler failed", "topic", s.topic, "offset", d.msg.Offset, "err", err)
			}
			c.mu.Lock()
			current = d.gen == c.gen
			c.mu.Unlock()
			if current {
				c.enqueue(&protocol.Frame{Type: protocol.TypeAck, ID: d.msg.Offset, Topic: s.topic})
			}
		}
	}
}
