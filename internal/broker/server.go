// Package broker implements the AirMesh message broker: TLS 1.3 connections
// speaking AMP, token auth with topic ACLs, durable at-least-once
// subscriptions backed by per-topic append-only logs, and backpressure that
// disconnects slow consumers instead of stalling the broker.
package broker

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/metrics"
	"github.com/tolaerdiona-commits/airmesh/internal/protocol"
)

// Config configures a Server. Zero values get defaults from withDefaults.
type Config struct {
	TLS      *tls.Config // required; MinVersion is forced to TLS 1.3
	DataDir  string      // required
	TokenKey []byte      // required, at least 32 bytes

	MaxFrame       int           // total frame size limit (default 64 KiB)
	Heartbeat      time.Duration // PING interval when idle (default 10s); peers silent for 3x are dropped
	ConnectTimeout time.Duration // TLS handshake + CONNECT (default 5s)
	WriteTimeout   time.Duration // per write batch (default 5s)
	SendTimeout    time.Duration // max wait on a full send queue before dropping a slow consumer (default 2s)
	SendQueue      int           // frames buffered per connection (default 1024)
	MaxInflight    int           // unacked deliveries per subscription (default 256)
	MaxConnsPerIP  int           // default 64
	MaxSubsPerConn int           // default 16
	MaxTopics      int           // default 64
	PublishRate    float64       // per connection, messages/s (default 500)
	PublishBurst   int           // default 1000
	FsyncInterval  time.Duration // 0 means default 100ms; negative means fsync every append

	Logger  *slog.Logger
	Metrics *metrics.Registry
}

func (c *Config) withDefaults() error {
	if c.TLS == nil {
		return errors.New("broker: TLS config is required")
	}
	if c.DataDir == "" {
		return errors.New("broker: DataDir is required")
	}
	if len(c.TokenKey) < 32 {
		return errors.New("broker: token key must be at least 32 bytes")
	}
	tlsCfg := c.TLS.Clone()
	tlsCfg.MinVersion = tls.VersionTLS13
	c.TLS = tlsCfg
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	defD := func(v *time.Duration, d time.Duration) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&c.MaxFrame, protocol.DefaultMaxFrame)
	if c.MaxFrame < protocol.MinMaxFrame {
		c.MaxFrame = protocol.MinMaxFrame
	}
	defD(&c.Heartbeat, 10*time.Second)
	defD(&c.ConnectTimeout, 5*time.Second)
	defD(&c.WriteTimeout, 5*time.Second)
	defD(&c.SendTimeout, 2*time.Second)
	def(&c.SendQueue, 1024)
	def(&c.MaxInflight, 256)
	def(&c.MaxConnsPerIP, 64)
	def(&c.MaxSubsPerConn, 16)
	def(&c.MaxTopics, 64)
	def(&c.PublishBurst, 1000)
	if c.PublishRate <= 0 {
		c.PublishRate = 500
	}
	if c.FsyncInterval == 0 {
		c.FsyncInterval = 100 * time.Millisecond
	}
	if c.Logger == nil {
		c.Logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	if c.Metrics == nil {
		c.Metrics = metrics.NewRegistry()
	}
	return nil
}

type brokerMetrics struct {
	connsActive   *metrics.Gauge
	connsTotal    *metrics.Counter
	connsRejected *metrics.CounterVec
	framesIn      *metrics.Counter
	framesOut     *metrics.Counter
	published     *metrics.Counter
	delivered     *metrics.Counter
	redelivered   *metrics.Counter
	slowDropped   *metrics.Counter
	rateLimited   *metrics.Counter
	protocolErrs  *metrics.Counter
	appendLatency *metrics.Histogram
	logBytes      *metrics.Gauge
}

func newBrokerMetrics(r *metrics.Registry) *brokerMetrics {
	return &brokerMetrics{
		connsActive:   r.NewGauge("amp_connections_active", "Open client connections."),
		connsTotal:    r.NewCounter("amp_connections_total", "Accepted and authenticated connections."),
		connsRejected: r.NewCounterVec("amp_connections_rejected_total", "Connections closed before or during CONNECT.", "reason"),
		framesIn:      r.NewCounter("amp_frames_received_total", "Frames received from clients."),
		framesOut:     r.NewCounter("amp_frames_sent_total", "Frames written to clients."),
		published:     r.NewCounter("amp_messages_published_total", "Messages appended to topic logs."),
		delivered:     r.NewCounter("amp_messages_delivered_total", "DELIVER frames queued to subscribers."),
		redelivered:   r.NewCounter("amp_messages_redelivered_total", "Deliveries flagged as redelivery."),
		slowDropped:   r.NewCounter("amp_slow_consumer_disconnects_total", "Connections dropped because their send queue stayed full."),
		rateLimited:   r.NewCounter("amp_publish_rate_limited_total", "Publishes refused by the per-connection rate limit."),
		protocolErrs:  r.NewCounter("amp_protocol_errors_total", "Connections closed for protocol violations."),
		appendLatency: r.NewHistogram("amp_log_append_seconds", "Time to append one message to a topic log.", metrics.LatencyBuckets),
		logBytes:      r.NewGauge("amp_log_bytes", "Total size of all topic logs."),
	}
}

// Server is an AMP broker.
type Server struct {
	cfg Config
	log *slog.Logger
	m   *brokerMetrics

	mu        sync.Mutex
	ln        net.Listener
	conns     map[*conn]struct{}
	perIP     map[string]int
	topics    map[string]*TopicLog
	durables  map[string]*subscription // active subscription per durable key
	delivered map[string]*atomic.Uint64

	cursors  *cursorStore
	closing  atomic.Bool
	connWG   sync.WaitGroup
	bgCancel context.CancelFunc
	bgDone   chan struct{}
}

// New creates a Server, opening existing topic logs and cursors in DataDir.
func New(cfg Config) (*Server, error) {
	if err := cfg.withDefaults(); err != nil {
		return nil, err
	}
	topicDir := filepath.Join(cfg.DataDir, "topics")
	if err := os.MkdirAll(topicDir, 0o750); err != nil {
		return nil, err
	}
	cs, err := openCursorStore(filepath.Join(cfg.DataDir, "cursors.json"))
	if err != nil {
		return nil, fmt.Errorf("broker: load cursors: %w", err)
	}
	s := &Server{
		cfg: cfg, log: cfg.Logger, m: newBrokerMetrics(cfg.Metrics),
		conns: map[*conn]struct{}{}, perIP: map[string]int{}, topics: map[string]*TopicLog{},
		durables: map[string]*subscription{}, delivered: map[string]*atomic.Uint64{},
		cursors: cs, bgDone: make(chan struct{}),
	}
	entries, err := os.ReadDir(topicDir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		name, ok := cutSuffix(e.Name(), ".log")
		if !ok || protocol.ValidateTopic(name) != nil {
			continue
		}
		if _, err := s.topic(name); err != nil {
			_ = s.closeLogs()
			return nil, err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.bgCancel = cancel
	go s.background(ctx)
	return s, nil
}

func cutSuffix(s, suf string) (string, bool) {
	if len(s) > len(suf) && s[len(s)-len(suf):] == suf {
		return s[:len(s)-len(suf)], true
	}
	return "", false
}

// Metrics returns the registry the server reports into.
func (s *Server) Metrics() *metrics.Registry { return s.cfg.Metrics }

// topic returns the log for name, opening or creating it.
func (s *Server) topic(name string) (*TopicLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.topics[name]; ok {
		return l, nil
	}
	if len(s.topics) >= s.cfg.MaxTopics {
		return nil, errors.New("broker: topic limit reached")
	}
	l, err := OpenTopicLog(filepath.Join(s.cfg.DataDir, "topics", name+".log"), s.cfg.MaxFrame, s.cfg.FsyncInterval < 0)
	if err != nil {
		return nil, err
	}
	s.topics[name] = l
	return l, nil
}

func (s *Server) background(ctx context.Context) {
	defer close(s.bgDone)
	interval := s.cfg.FsyncInterval
	if interval < 0 {
		interval = time.Second
	}
	syncT := time.NewTicker(interval)
	cursorT := time.NewTicker(time.Second)
	defer syncT.Stop()
	defer cursorT.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-syncT.C:
			var total int64
			for _, l := range s.logsSnapshot() {
				if err := l.Sync(); err != nil {
					s.log.Error("log sync failed", "err", err)
				}
				total += l.Size()
			}
			s.m.logBytes.Set(total)
		case <-cursorT.C:
			if err := s.cursors.flush(); err != nil {
				s.log.Error("cursor flush failed", "err", err)
			}
		}
	}
}

func (s *Server) logsSnapshot() []*TopicLog {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*TopicLog, 0, len(s.topics))
	for _, l := range s.topics {
		out = append(out, l)
	}
	return out
}

// Serve accepts connections on ln until Shutdown is called.
func (s *Server) Serve(ln net.Listener) error {
	s.mu.Lock()
	s.ln = ln
	s.mu.Unlock()
	var backoff time.Duration
	for {
		nc, err := ln.Accept()
		if err != nil {
			if s.closing.Load() {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				backoff = min(max(2*backoff, 5*time.Millisecond), time.Second)
				time.Sleep(backoff)
				continue
			}
			return err
		}
		backoff = 0
		s.accept(nc)
	}
}

// Addr returns the listener address once Serve has started.
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return nil
	}
	return s.ln.Addr()
}

func (s *Server) accept(nc net.Conn) {
	ip := remoteIP(nc.RemoteAddr())
	s.mu.Lock()
	if s.closing.Load() || s.perIP[ip] >= s.cfg.MaxConnsPerIP {
		s.mu.Unlock()
		s.m.connsRejected.Inc("ip_limit")
		_ = nc.Close()
		return
	}
	s.perIP[ip]++
	c := newConn(s, nc, ip)
	s.conns[c] = struct{}{}
	s.connWG.Add(1)
	s.mu.Unlock()
	go c.serve()
}

func (s *Server) removeConn(c *conn) {
	s.mu.Lock()
	delete(s.conns, c)
	if s.perIP[c.ip]--; s.perIP[c.ip] <= 0 {
		delete(s.perIP, c.ip)
	}
	s.mu.Unlock()
	s.connWG.Done()
}

func remoteIP(a net.Addr) string {
	if ta, ok := a.(*net.TCPAddr); ok {
		return ta.IP.String()
	}
	host, _, err := net.SplitHostPort(a.String())
	if err != nil {
		return a.String()
	}
	return host
}

// Shutdown stops accepting, asks clients to disconnect, waits for them until
// ctx is done, then flushes cursors and closes logs.
func (s *Server) Shutdown(ctx context.Context) error {
	if !s.closing.CompareAndSwap(false, true) {
		return errors.New("broker: already shut down")
	}
	s.mu.Lock()
	if s.ln != nil {
		_ = s.ln.Close()
	}
	conns := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		c.closeWith(&protocol.Frame{Type: protocol.TypeDisconnect})
	}
	done := make(chan struct{})
	go func() { s.connWG.Wait(); close(done) }()
	var err error
	select {
	case <-done:
	case <-ctx.Done():
		err = ctx.Err()
		for _, c := range conns {
			c.abort()
		}
		<-done
	}
	s.bgCancel()
	<-s.bgDone
	if ferr := s.cursors.flush(); ferr != nil && err == nil {
		err = ferr
	}
	if cerr := s.closeLogs(); cerr != nil && err == nil {
		err = cerr
	}
	return err
}

func (s *Server) closeLogs() error {
	var first error
	for _, l := range s.logsSnapshot() {
		if err := l.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// deliveredMark tracks, per durable key, the highest offset ever sent, so a
// new subscription can flag redeliveries.
func (s *Server) deliveredMark(key string) *atomic.Uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.delivered[key]
	if !ok {
		v = new(atomic.Uint64)
		s.delivered[key] = v
	}
	return v
}

// claimDurable makes sub the active subscription for its key, cancelling a
// previous holder (typically a stale connection from before a reconnect).
func (s *Server) claimDurable(sub *subscription) {
	s.mu.Lock()
	old := s.durables[sub.key]
	s.durables[sub.key] = sub
	s.mu.Unlock()
	if old != nil {
		old.cancel()
	}
}

func (s *Server) releaseDurable(sub *subscription) {
	s.mu.Lock()
	if s.durables[sub.key] == sub {
		delete(s.durables, sub.key)
	}
	s.mu.Unlock()
}
