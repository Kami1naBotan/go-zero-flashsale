package stability

import (
	"testing"
	"time"
)

func TestGateFailsFastWhenFull(t *testing.T) {
	g := NewGate(1)
	if !g.TryAcquire() {
		t.Fatal("first acquire should succeed")
	}
	if g.TryAcquire() {
		t.Fatal("second acquire should fail while the gate is full")
	}
	g.Release()
	if !g.TryAcquire() {
		t.Fatal("acquire should succeed after release")
	}
}

func TestBreakerOpenAndHalfOpen(t *testing.T) {
	b := NewBreaker(2, time.Second)
	now := time.Unix(100, 0)
	b.Failure(now)
	if !b.Allow(now) {
		t.Fatal("breaker should still be closed after one failure")
	}
	b.Failure(now)
	if b.Allow(now) {
		t.Fatal("breaker should be open after threshold failures")
	}
	later := now.Add(2 * time.Second)
	if !b.Allow(later) {
		t.Fatal("one half-open probe should be allowed")
	}
	if b.Allow(later) {
		t.Fatal("only one half-open probe should be in flight")
	}
	b.Success()
	if !b.Allow(later) {
		t.Fatal("success should close the breaker")
	}
}
