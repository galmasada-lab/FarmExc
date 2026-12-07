// Package ratelimit is a keyed token-bucket rate limiter (per client address or per account).
// Rates are request counts, not money, so floating point is fine here.
package ratelimit

import (
	"math"
	"sync"
	"time"
)

// maxKeys bounds memory: past it, full (idle) buckets are dropped on the next insert.
const maxKeys = 100_000

type bucket struct {
	tokens float64
	last   time.Time
}

// Limiter allows Burst requests at once per key, refilled at PerSecond.
type Limiter struct {
	PerSecond float64
	Burst     float64
	Now       func() time.Time

	mu sync.Mutex
	m  map[string]*bucket
}

// New returns a limiter of perSecond requests per second with the given burst.
func New(perSecond float64, burst int) *Limiter {
	return &Limiter{PerSecond: perSecond, Burst: float64(burst), Now: time.Now, m: map[string]*bucket{}}
}

// Allow takes one token for key. When none is left it returns false and how long until one is.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.Now()
	b, ok := l.m[key]
	if !ok {
		if len(l.m) >= maxKeys {
			l.sweep(now)
		}
		b = &bucket{tokens: l.Burst, last: now}
		l.m[key] = b
	} else if el := now.Sub(b.last).Seconds(); el > 0 {
		b.tokens = math.Min(l.Burst, b.tokens+el*l.PerSecond)
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait := time.Duration(math.Ceil((1-b.tokens)/l.PerSecond*1000)) * time.Millisecond
	return false, wait
}

func (l *Limiter) sweep(now time.Time) {
	for k, b := range l.m {
		if b.tokens+now.Sub(b.last).Seconds()*l.PerSecond >= l.Burst {
			delete(l.m, k)
		}
	}
}

// Len is the number of keys tracked (for tests).
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.m)
}
