// Package ratelimit provides token buckets, singly and keyed.
package ratelimit

import (
	"sync"
	"time"
)

// Bucket is a token bucket. It is not safe for concurrent use; Keyed wraps
// buckets with a lock.
type Bucket struct {
	rate   float64 // tokens per second
	burst  float64
	tokens float64
	last   time.Time
}

// NewBucket returns a full bucket.
func NewBucket(rate float64, burst int, now time.Time) *Bucket {
	return &Bucket{rate: rate, burst: float64(burst), tokens: float64(burst), last: now}
}

// Allow takes one token if available.
func (b *Bucket) Allow(now time.Time) bool {
	if el := now.Sub(b.last).Seconds(); el > 0 {
		b.tokens = min(b.burst, b.tokens+el*b.rate)
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true
	}
	return false
}

// Keyed holds one bucket per key and forgets keys idle for longer than ttl.
type Keyed struct {
	mu      sync.Mutex
	rate    float64
	burst   int
	ttl     time.Duration
	buckets map[string]*keyedBucket
	sweep   time.Time
	maxKeys int
}

type keyedBucket struct {
	b    *Bucket
	seen time.Time
}

// NewKeyed returns a keyed limiter. maxKeys bounds memory: when full, new keys
// are refused until idle keys expire.
func NewKeyed(rate float64, burst int, ttl time.Duration, maxKeys int) *Keyed {
	return &Keyed{rate: rate, burst: burst, ttl: ttl, maxKeys: maxKeys, buckets: map[string]*keyedBucket{}}
}

// Allow takes one token for key.
func (k *Keyed) Allow(key string, now time.Time) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if now.Sub(k.sweep) > k.ttl {
		for key, kb := range k.buckets {
			if now.Sub(kb.seen) > k.ttl {
				delete(k.buckets, key)
			}
		}
		k.sweep = now
	}
	kb, ok := k.buckets[key]
	if !ok {
		if len(k.buckets) >= k.maxKeys {
			return false
		}
		kb = &keyedBucket{b: NewBucket(k.rate, k.burst, now)}
		k.buckets[key] = kb
	}
	kb.seen = now
	return kb.b.Allow(now)
}
