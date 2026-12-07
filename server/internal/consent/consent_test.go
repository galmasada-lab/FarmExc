package consent

import (
	"context"
	"math/rand"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func open(t *testing.T) *Store {
	t.Helper()
	l, err := ledger.Open(context.Background(), pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	return &Store{DB: l.DB, Now: func() time.Time { mu.Lock(); defer mu.Unlock(); at = at.Add(time.Second); return at }}
}

func TestDefaultsOffAndHistory(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	c, err := s.Get(ctx, "farmer-ana")
	if err != nil || c != (Choices{}) {
		t.Fatalf("default: %+v %v", c, err)
	}
	if s.Allowed(ctx, "farmer-ana", ShareWithBuyers) || s.Allowed(ctx, "farmer-ana", ContactByPartners) {
		t.Fatal("opt-in must be off by default")
	}
	if _, err := s.Set(ctx, "farmer-ana", Choices{ShareWithBuyers: true}); err != nil {
		t.Fatal(err)
	}
	if !s.Allowed(ctx, "farmer-ana", ShareWithBuyers) || s.Allowed(ctx, "farmer-ana", ContactByPartners) {
		t.Fatal("only the chosen purpose is allowed")
	}
	if s.Allowed(ctx, "farmer-bob", ShareWithBuyers) {
		t.Fatal("another account's choice leaked")
	}
	// The same choice again adds no history; a change does.
	if _, err := s.Set(ctx, "farmer-ana", Choices{ShareWithBuyers: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set(ctx, "farmer-ana", Choices{ContactByPartners: true}); err != nil {
		t.Fatal(err)
	}
	h, _ := s.History(ctx, "farmer-ana")
	if len(h) != 2 || !h[0].ShareWithBuyers || h[1].ShareWithBuyers || !h[1].ContactByPartners || h[1].TsMs <= h[0].TsMs {
		t.Fatalf("history %+v", h)
	}
	if s.Allowed(ctx, "farmer-ana", Purpose(99)) {
		t.Fatal("unknown purpose allowed")
	}
	// The history cannot be rewritten.
	if _, err := s.DB.ExecContext(ctx, `UPDATE consent_events SET share_with_buyers = true`); err == nil {
		t.Fatal("consent history was changed")
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM consent_events`); err == nil {
		t.Fatal("consent history was deleted")
	}
}

// Random concurrent changes: the stored choice is always the last one in the history.
func TestConcurrentChanges(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			r := rand.New(rand.NewSource(seed))
			for i := 0; i < 25; i++ {
				if _, err := s.Set(ctx, "farmer-cy", Choices{ShareWithBuyers: r.Intn(2) == 0, ContactByPartners: r.Intn(2) == 0}); err != nil {
					t.Error(err)
				}
			}
		}(int64(g))
	}
	wg.Wait()
	c, _ := s.Get(ctx, "farmer-cy")
	h, _ := s.History(ctx, "farmer-cy")
	last := h[len(h)-1]
	if c.ShareWithBuyers != last.ShareWithBuyers || c.ContactByPartners != last.ContactByPartners {
		t.Fatalf("stored %+v, last history %+v", c, last)
	}
	for i := 1; i < len(h); i++ {
		if h[i].ShareWithBuyers == h[i-1].ShareWithBuyers && h[i].ContactByPartners == h[i-1].ContactByPartners {
			t.Fatalf("history entry %d repeats the previous choice", i)
		}
	}
}

// Many first saves of the same choice at once: exactly one history entry.
func TestConcurrentFirstSave(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for g := 0; g < 12; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Set(ctx, "farmer-dee", Choices{ShareWithBuyers: true}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if h, _ := s.History(ctx, "farmer-dee"); len(h) != 1 {
		t.Fatalf("history has %d entries, want 1", len(h))
	}
}
