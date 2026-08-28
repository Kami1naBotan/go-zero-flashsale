package stability

import (
	"sync"
	"time"
)

type Gate struct {
	tokens chan struct{}
}

func NewGate(maxInflight int) *Gate {
	if maxInflight <= 0 {
		maxInflight = 128
	}
	return &Gate{tokens: make(chan struct{}, maxInflight)}
}

func (g *Gate) TryAcquire() bool {
	if g == nil {
		return true
	}
	select {
	case g.tokens <- struct{}{}:
		return true
	default:
		return false
	}
}

func (g *Gate) Release() {
	if g == nil {
		return
	}
	select {
	case <-g.tokens:
	default:
	}
}

type Breaker struct {
	mu sync.Mutex

	threshold int
	openFor   time.Duration

	failures int
	openUtil time.Time
	halfOpen bool
}

func NewBreaker(threshold int, openFor time.Duration) *Breaker {
	if threshold <= 0 {
		threshold = 5
	}
	if openFor <= 0 {
		openFor = 5 * time.Second
	}
	return &Breaker{
		threshold: threshold,
		openFor:   openFor,
	}
}

func (b *Breaker) Allow(now time.Time) bool {
	if b == nil {
		return true
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.openUtil.IsZero() {
		return true
	}

	if now.Before(b.openUtil) {
		return false
	}

	if b.halfOpen {
		return false
	}

	b.halfOpen = true
	return true
}

func (b *Breaker) Success() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.openUtil.IsZero() && time.Now().Before(b.openUtil) && !b.halfOpen {
		return
	}

	b.failures = 0
	b.openUtil = time.Time{}
	b.halfOpen = false
}

func (b *Breaker) Failure(now time.Time) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.openUtil.IsZero() && now.Before(b.openUtil) && !b.halfOpen {
		return
	}

	if b.halfOpen {
		b.halfOpen = false
		b.failures = 0
		b.openUtil = now.Add(b.openFor)
		return
	}

	b.failures++
	if b.failures >= b.threshold {
		b.failures = 0
		b.openUtil = now.Add(b.openFor)
	}
}
