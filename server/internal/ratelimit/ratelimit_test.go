package ratelimit

import (
	"fmt"
	"math/rand"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func newAt(c *clock, ps float64, b int) *Limiter {
	l := New(ps, b)
	l.Now = c.now
	return l
}

func TestBurstThenRefill(t *testing.T) {
	c := &clock{time.Unix(1_800_000_000, 0)}
	l := newAt(c, 2, 5)
	for i := 0; i < 5; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("request %d refused inside the burst", i)
		}
	}
	ok, wait := l.Allow("a")
	if ok || wait != 500*time.Millisecond {
		t.Fatalf("6th request: ok=%v wait=%v, want refused with 500ms", ok, wait)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("another key shares the bucket")
	}
	c.add(500 * time.Millisecond)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("not refilled after 500ms at 2/s")
	}
	c.add(time.Hour)
	for i := 0; i < 5; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatal("burst not restored (and must not exceed Burst)")
		}
	}
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("refill exceeded the burst")
	}
}

// Over any run of random arrivals, a key never gets more than burst + rate × elapsed requests.
func TestNeverExceedsRateRandomised(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		r := rand.New(rand.NewSource(seed))
		c := &clock{time.Unix(1_800_000_000, 0)}
		start := c.t
		ps, burst := float64(1+r.Intn(20)), 1+r.Intn(30)
		l := newAt(c, ps, burst)
		allowed := 0
		for i := 0; i < 5000; i++ {
			c.add(time.Duration(r.Intn(200)) * time.Millisecond)
			if ok, wait := l.Allow("k"); ok {
				allowed++
			} else if wait <= 0 {
				t.Fatalf("seed %d: refused without a wait", seed)
			}
		}
		limit := float64(burst) + c.t.Sub(start).Seconds()*ps
		if float64(allowed) > limit+1e-9 {
			t.Fatalf("seed %d: allowed %d > %.1f", seed, allowed, limit)
		}
	}
}

func TestNilAllowsAndSweepBoundsMemory(t *testing.T) {
	var l *Limiter
	if ok, _ := l.Allow("x"); !ok {
		t.Fatal("nil limiter must allow")
	}
	c := &clock{time.Unix(1_800_000_000, 0)}
	m := newAt(c, 1000, 1)
	for i := 0; i < maxKeys+10; i++ {
		m.Allow(fmt.Sprint(i))
		c.add(time.Millisecond)
	}
	if m.Len() > maxKeys {
		t.Fatalf("tracking %d keys, over the bound", m.Len())
	}
}
