package surveillance

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func openStore(t *testing.T) *Store {
	t.Helper()
	l, err := ledger.Open(context.Background(), pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return &Store{DB: l.DB, Now: func() time.Time { return t0.Add(time.Hour) }}
}

func TestStoreRaiseListReview(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	s.Start()
	for i := 0; i < 30; i++ {
		s.Raise(Alert{Ref: fmt.Sprintf("s0:t%d:wash_trade", i%20), Kind: Wash, Symbol: sym, Accounts: []string{"a", "b"},
			TimeMs: t0.UnixMilli() + int64(i), Summary: "a bought 1 from b", Detail: map[string]int64{"qty": int64(i)}})
	}
	s.Raise(Alert{Ref: "otr:x:2026-12-07", Kind: OrderToTrade, Accounts: []string{"x"}, TimeMs: t0.UnixMilli() + 100, Summary: "x cancelled"})
	s.Close()
	s.Close() // idempotent
	all, err := s.List(ctx, "")
	if err != nil || len(all) != 21 {
		t.Fatalf("%d alerts, %v (raising is idempotent by ref)", len(all), err)
	}
	if all[0].Kind != OrderToTrade || all[0].Status != Open || all[0].Detail == nil || all[1].Detail["qty"] != 19 {
		t.Fatalf("newest first: %+v %+v", all[0], all[1])
	}
	id := all[1].ID
	for _, c := range []struct {
		id            int64
		outcome, note string
		want          error
	}{
		{id, "ignore", "fine", ErrInvalid},
		{id, Dismissed, "x", ErrInvalid},
		{id, Dismissed, "<b>no</b>", ErrInvalid},
		{99999, Dismissed, "Same family, approved hedging", ErrNotFound},
	} {
		if _, err := s.Review(ctx, "ops", c.id, c.outcome, c.note); !errors.Is(err, c.want) {
			t.Fatalf("%+v: %v", c, err)
		}
	}
	a, err := s.Review(ctx, "ops", id, Escalated, "Referred to compliance for a call")
	if err != nil || a.Status != Escalated || a.ClosedBy != "ops" || a.ClosedMs != t0.Add(time.Hour).UnixMilli() || a.Note == "" {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := s.Review(ctx, "ops", id, Dismissed, "Second thoughts"); !errors.Is(err, ErrState) {
		t.Fatalf("second review: %v", err)
	}
	open, _ := s.List(ctx, Open)
	closed, _ := s.List(ctx, "closed")
	esc, _ := s.List(ctx, Escalated)
	if len(open) != 20 || len(closed) != 1 || len(esc) != 1 || esc[0].ID != id {
		t.Fatalf("open %d closed %d escalated %d", len(open), len(closed), len(esc))
	}
	if _, err := s.List(ctx, "bogus"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	// The facts of an alert never change, a review cannot be undone, alerts are never deleted.
	for _, q := range []string{
		`UPDATE surveillance_alerts SET summary = 'nothing' WHERE id = ` + fmt.Sprint(open[0].ID),
		`UPDATE surveillance_alerts SET status = 'open' WHERE id = ` + fmt.Sprint(id),
		`UPDATE surveillance_alerts SET status = 'dismissed', note = 'x' WHERE id = ` + fmt.Sprint(id),
		`DELETE FROM surveillance_alerts`,
	} {
		if _, err := s.DB.Exec(q); err == nil {
			t.Fatalf("allowed: %s", q)
		}
	}
	// Raising after Close or without Start never blocks; the alert is counted as dropped.
	s.Raise(Alert{Ref: "late", Kind: Wash})
	var s2 Store
	s2.Raise(Alert{Ref: "late", Kind: Wash})
	if s.Dropped() != 1 || s2.Dropped() != 1 {
		t.Fatalf("dropped %d %d", s.Dropped(), s2.Dropped())
	}
}
