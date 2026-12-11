package ratelimit

import (
	"testing"
	"time"
)

func TestBucket(t *testing.T) {
	now := time.Unix(0, 0)
	b := NewBucket(10, 5, now)
	for i := 0; i < 5; i++ {
		if !b.Allow(now) {
			t.Fatalf("burst token %d refused", i)
		}
	}
	if b.Allow(now) {
		t.Fatal("allowed beyond burst")
	}
	if !b.Allow(now.Add(100 * time.Millisecond)) {
		t.Fatal("refill after 100ms at 10/s failed")
	}
	if b.Allow(now.Add(100 * time.Millisecond)) {
		t.Fatal("allowed two tokens after one refill")
	}
	// Refill never exceeds burst.
	later := now.Add(time.Hour)
	n := 0
	for b.Allow(later) {
		n++
	}
	if n != 5 {
		t.Fatalf("refilled to %d, want 5", n)
	}
}

func TestKeyed(t *testing.T) {
	now := time.Unix(0, 0)
	k := NewKeyed(1, 1, time.Minute, 2)
	if !k.Allow("a", now) || k.Allow("a", now) {
		t.Fatal("per-key burst wrong")
	}
	if !k.Allow("b", now) {
		t.Fatal("second key refused")
	}
	if k.Allow("c", now) {
		t.Fatal("key beyond maxKeys accepted")
	}
	if !k.Allow("c", now.Add(2*time.Minute)) {
		t.Fatal("idle keys not swept")
	}
}
