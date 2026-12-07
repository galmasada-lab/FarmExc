package waitlist

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func good() Input {
	return Input{Email: " Ana.Perez@Example.COM ", Name: "Ana  Pérez", Country: "ES", Role: "farmer", Produce: "olives, almonds", Consent: true}
}

func TestValidate(t *testing.T) {
	out, bot, err := Validate(good())
	if err != nil || bot {
		t.Fatal(err, bot)
	}
	if out.Email != "ana.perez@example.com" || out.Name != "Ana Pérez" {
		t.Fatalf("not normalised: %+v", out)
	}
	bad := map[string]func(*Input){
		"no consent":      func(i *Input) { i.Consent = false },
		"no at":           func(i *Input) { i.Email = "ana.example.com" },
		"no dot":          func(i *Input) { i.Email = "ana@example" },
		"double dot":      func(i *Input) { i.Email = "ana..p@example.com" },
		"space":           func(i *Input) { i.Email = "ana p@example.com" },
		"angle":           func(i *Input) { i.Email = "<ana@example.com>" },
		"too long":        func(i *Input) { i.Email = strings.Repeat("a", 250) + "@ex.com" },
		"newline":         func(i *Input) { i.Email = "ana@example.com\nBcc: x@y.z" },
		"short name":      func(i *Input) { i.Name = "A" },
		"html name":       func(i *Input) { i.Name = "<script>" },
		"unknown country": func(i *Input) { i.Country = "XX" },
		"lower country":   func(i *Input) { i.Country = "es" },
		"role":            func(i *Input) { i.Role = "admin" },
		"long produce":    func(i *Input) { i.Produce = strings.Repeat("a", 121) },
		"produce tags":    func(i *Input) { i.Produce = "<b>" },
		"bad utf8":        func(i *Input) { i.Name = "Ana \xff" },
	}
	for name, f := range bad {
		in := good()
		f(&in)
		if _, bot, err := Validate(in); !errors.Is(err, ErrInvalid) || bot {
			t.Errorf("%s: want ErrInvalid, got %v (bot %v)", name, err, bot)
		}
	}
	in := Input{Website: "http://spam"}
	if _, bot, err := Validate(in); !bot || err != nil {
		t.Fatalf("honeypot: bot=%v err=%v", bot, err)
	}
	for _, r := range Roles {
		in := good()
		in.Role = r
		if _, _, err := Validate(in); err != nil {
			t.Fatalf("role %s: %v", r, err)
		}
	}
}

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

func TestStore(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	if n, err := s.Join(ctx, good()); !n || err != nil {
		t.Fatal(n, err)
	}
	// Same email in another case: nothing changes, no error.
	again := good()
	again.Email = "ANA.PEREZ@example.com"
	again.Name = "Someone Else"
	if n, err := s.Join(ctx, again); n || err != nil {
		t.Fatalf("repeat: %v %v", n, err)
	}
	// A bot is dropped without an error.
	if n, err := s.Join(ctx, Input{Website: "x", Email: "bot@spam.com"}); n || err != nil {
		t.Fatal(n, err)
	}
	// Invalid input never reaches the table.
	if _, err := s.Join(ctx, Input{Email: "x"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	b := good()
	b.Email, b.Name, b.Country, b.Role, b.Produce = "coop@agri.ke", "Nyeri Coffee Growers", "KE", "cooperative", ""
	if n, err := s.Join(ctx, b); !n || err != nil {
		t.Fatal(n, err)
	}
	xs, err := s.List(ctx)
	if err != nil || len(xs) != 2 {
		t.Fatalf("list %v %v", xs, err)
	}
	if xs[0].Email != "coop@agri.ke" || xs[1].Name != "Ana Pérez" || xs[1].CreatedMs >= xs[0].CreatedMs {
		t.Fatalf("order or content: %+v", xs)
	}
	if err := s.Delete(ctx, xs[1].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, xs[1].ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	// Removed people can join again.
	if n, err := s.Join(ctx, good()); !n || err != nil {
		t.Fatal(n, err)
	}
	// The table refuses what Validate would refuse, even if code is bypassed.
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO waitlist_signups (email, name, country, role, created_ms) VALUES ('Up@x.com', 'Ab', 'ES', 'farmer', 1)`); err == nil {
		t.Fatal("upper-case email accepted by the table")
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO waitlist_signups (email, name, country, role, created_ms) VALUES ('a@x.com', 'Ab', 'ES', 'admin', 1)`); err == nil {
		t.Fatal("unknown role accepted by the table")
	}
}

func TestConcurrentJoins(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	var mu sync.Mutex
	created := 0
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			in := good()
			in.Email = fmt.Sprintf("p%d@example.com", i%10) // 10 people, each 4 times
			n, err := s.Join(ctx, in)
			if err != nil {
				t.Error(err)
			}
			if n {
				mu.Lock()
				created++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	xs, _ := s.List(ctx)
	if created != 10 || len(xs) != 10 {
		t.Fatalf("created %d, rows %d; want 10", created, len(xs))
	}
}
