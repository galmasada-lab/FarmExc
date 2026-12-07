package rescue

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func openStore(t *testing.T, now time.Time) *Service {
	t.Helper()
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := NewService(db, func() time.Time { return now })
	ctx := context.Background()
	if err := s.Init(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(ctx, true); err != nil { // idempotent, demo loaded once
		t.Fatal(err)
	}
	return s
}

func bdInput(grade string, kg int64, tempC int64) LotInput {
	return LotInput{Product: "potato", Variety: "Diamant", Grade: grade, Kg: kg, Location: bogura, Storage: Cold,
		StorageTempC: tempC, HarvestedOn: "2026-03-15", SellBy: "2026-12-31"}
}

func TestStoreLifecycle(t *testing.T) {
	s := openStore(t, bdNow)
	ctx := context.Background()
	ds, err := s.Destinations(ctx)
	if err != nil || len(ds) != len(DemoDestinations()) {
		t.Fatalf("demo destinations %d %v", len(ds), err)
	}
	a, err := s.Submit(ctx, "farmer-a", bdInput("A", 52000, 3))
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "lot-1" || a.Status != LotOpen || a.DaysLeft != 23 || a.Owner != "farmer-a" || !a.Simulated {
		t.Fatalf("%+v", a)
	}
	b, _ := s.Submit(ctx, "farmer-b", bdInput("C", 30000, 3))

	// Options: owner only; others get not-found, the operator ("") may look.
	v, err := s.Options(ctx, "farmer-a", a.ID)
	if err != nil || v.Options[0].DestID != "sim-my-importer-potato" || len(v.Rejections) == 0 {
		t.Fatalf("%v %+v", err, v.Options)
	}
	if _, err := s.Options(ctx, "farmer-b", a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("other farmer saw options")
	}
	if _, err := s.Options(ctx, "", a.ID); err != nil {
		t.Fatal(err)
	}
	// Feed hides owner and exact location; most urgent first.
	feed, err := s.Feed(ctx, "")
	if err != nil || len(feed) != 2 || feed[0].Country != "BD" {
		t.Fatalf("%v %+v", err, feed)
	}
	if f, _ := s.Feed(ctx, "tomato"); len(f) != 0 {
		t.Fatal("filter")
	}
	// Plan + impact.
	p, im, err := s.RunPlan(ctx, "op")
	if err != nil || p.TotalKg != 82000 || im.RescuedKg != 82000 {
		t.Fatalf("%v %+v", err, im)
	}
	pub, err := s.LatestImpact(ctx)
	if err != nil || pub.RescuedKg != 82000 || pub.OpenLots != 2 || pub.PlanMs == 0 || !pub.Simulated {
		t.Fatalf("%v %+v", err, pub)
	}
	// Withdraw: owner only, once.
	if _, err := s.Withdraw(ctx, "farmer-a", b.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("withdrew another farmer's lot")
	}
	if w, err := s.Withdraw(ctx, "farmer-b", b.ID); err != nil || w.Status != LotWithdrawn {
		t.Fatal(err)
	}
	if _, err := s.Withdraw(ctx, "farmer-b", b.ID); !errors.Is(err, ErrState) {
		t.Fatal("double withdraw")
	}
	if mine, _ := s.Mine(ctx, "farmer-b"); len(mine) != 1 || mine[0].Status != LotWithdrawn {
		t.Fatalf("%+v", mine)
	}
	if feed, _ := s.Feed(ctx, ""); len(feed) != 1 {
		t.Fatal("withdrawn lot in feed")
	}
	// Events are append-only.
	if _, err := s.DB.Exec(`UPDATE rescue_events SET kind = 'x'`); err == nil {
		t.Fatal("events must be append-only")
	}
	if _, err := s.DB.Exec(`DELETE FROM rescue_events`); err == nil {
		t.Fatal("events must be append-only")
	}
	var n int
	_ = s.DB.QueryRow(`SELECT count(*) FROM rescue_events WHERE kind IN ('lot_submitted','lot_withdrawn','plan')`).Scan(&n)
	if n != 4 {
		t.Fatalf("events %d", n)
	}
}

func TestValidateLot(t *testing.T) {
	s := NewService(nil, func() time.Time { return bdNow })
	ok := bdInput("A", 1000, 3)
	if _, err := s.Validate(ok); err != nil {
		t.Fatal(err)
	}
	bad := []func(*LotInput){
		func(i *LotInput) { i.Product = "x" },
		func(i *LotInput) { i.Grade = "" },
		func(i *LotInput) { i.Grade = "AAAAAAAAA" },
		func(i *LotInput) { i.Kg = 50 },
		func(i *LotInput) { i.Location.Country = "XX" },
		func(i *LotInput) { i.Location.Name = "a\nb" },
		func(i *LotInput) { i.Location.Point.LatE6 = 91_000_000 },
		func(i *LotInput) { i.Storage = "frozen" },
		func(i *LotInput) { i.StorageTempC = 99 },
		func(i *LotInput) { i.HarvestedOn = "2027-01-01" },
		func(i *LotInput) { i.HarvestedOn = "15/03/2026" },
		func(i *LotInput) { i.SellBy = "2026-12-01" },
		func(i *LotInput) { i.FloorCentsPerT = -1 },
	}
	for k, f := range bad {
		in := ok
		f(&in)
		if _, err := s.Validate(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d accepted", k)
		}
	}
	d := DemoDestinations()[0]
	if s.ValidateDestination(d) != nil {
		t.Fatal("demo destination invalid")
	}
	for k, f := range []func(*Destination){
		func(d *Destination) { d.ID = "fallback:x" },
		func(d *Destination) { d.Pathway = "juice" },
		func(d *Destination) { d.Kind = FoodBank; d.Pathway = "fresh" },
		func(d *Destination) { d.RiskBps = 20000 },
		func(d *Destination) { d.Location.Country = "" },
	} {
		x := d
		f(&x)
		if !errors.Is(s.ValidateDestination(x), ErrInvalid) {
			t.Errorf("destination case %d accepted", k)
		}
	}
}
