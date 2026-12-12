package broker

import (
	"context"
	"sync/atomic"

	"github.com/tolaerdiona-commits/airmesh/internal/protocol"
)

// subscription delivers one topic to one connection, in offset order, with
// at most MaxInflight unacknowledged messages.
type subscription struct {
	c       *conn
	topic   string
	durable string
	key     string
	log     *TopicLog
	start   uint64

	sent      atomic.Uint64 // offset after the last message sent
	committed atomic.Uint64 // offset after the highest acked message
	mark      *atomic.Uint64
	redeliver uint64 // offsets below this were delivered before

	ackCh  chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
}

func newSubscription(c *conn, topic, durable string, tl *TopicLog, fromEarliest bool) *subscription {
	ctx, cancel := context.WithCancel(c.ctx)
	sub := &subscription{
		c: c, topic: topic, durable: durable, log: tl,
		ackCh: make(chan struct{}, 1), ctx: ctx, cancel: cancel,
	}
	next := tl.Next()
	switch {
	case durable != "":
		sub.key = topic + "/" + durable
		if cur, ok := c.s.cursors.get(sub.key); ok {
			sub.start = min(cur, next)
		} else if fromEarliest {
			sub.start = 0
		} else {
			sub.start = next
		}
		c.s.cursors.init(sub.key, sub.start)
		sub.mark = c.s.deliveredMark(sub.key)
		sub.redeliver = sub.mark.Load()
		c.s.claimDurable(sub)
	case fromEarliest:
		sub.start = 0
	default:
		sub.start = next
	}
	sub.sent.Store(sub.start)
	sub.committed.Store(sub.start)
	return sub
}

func (s *subscription) run() {
	defer s.stop()
	next := s.start
	maxIn := uint64(s.c.s.cfg.MaxInflight) //nolint:gosec // positive by construction
	for {
		changed := s.log.Changed()
		for next < s.log.Next() && next-s.committed.Load() < maxIn {
			if s.ctx.Err() != nil {
				return
			}
			p, _, err := s.log.Read(next)
			if err != nil {
				s.c.s.log.Error("log read failed", "topic", s.topic, "offset", next, "err", err)
				s.c.fatal(protocol.ErrCodeInternal, 0, "could not read topic log")
				return
			}
			f := &protocol.Frame{Type: protocol.TypeDeliver, ID: next, Topic: s.topic, Payload: p}
			if next < s.redeliver {
				f.Flags = protocol.FlagRedelivery
				s.c.s.m.redelivered.Inc()
			}
			// Record the send before queueing: the client may ACK this offset
			// before send returns.
			next++
			s.sent.Store(next)
			if s.mark != nil {
				storeMax(s.mark, next)
			}
			if !s.c.send(f) {
				return
			}
			s.c.s.m.delivered.Inc()
		}
		select {
		case <-s.ctx.Done():
			return
		case <-changed:
		case <-s.ackCh:
		}
	}
}

// ack records a cumulative acknowledgement of offset off. It returns false
// if off was never delivered on this subscription.
func (s *subscription) ack(off uint64) bool {
	if off >= s.sent.Load() {
		return false
	}
	if storeMax(&s.committed, off+1) && s.key != "" {
		s.c.s.cursors.advance(s.key, off+1)
	}
	select {
	case s.ackCh <- struct{}{}:
	default:
	}
	return true
}

func (s *subscription) stop() {
	s.cancel()
	if s.key != "" {
		s.c.s.releaseDurable(s)
	}
}

// storeMax sets v to x if x is larger and reports whether it changed.
func storeMax(v *atomic.Uint64, x uint64) bool {
	for {
		cur := v.Load()
		if x <= cur {
			return false
		}
		if v.CompareAndSwap(cur, x) {
			return true
		}
	}
}
