package rescue

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/logistics"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

// openMarket is a store with the demo destinations, two of them on FarmExc with buyer accounts.
func openMarket(t *testing.T) (*Service, *clock) {
	t.Helper()
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	c := &clock{t: bdNow}
	s := NewService(db, c.now)
	ctx := context.Background()
	if err := s.Init(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(ctx, true); err != nil { // schema changes are idempotent
		t.Fatal(err)
	}
	for _, d := range DemoDestinations() {
		switch d.ID {
		case "sim-my-importer-potato":
			d.Account = "buyer-my"
		case "sim-bd-crisps":
			d.Account = "buyer-crisps"
		default:
			continue
		}
		if err := s.PutDestination(ctx, "op", d); err != nil {
			t.Fatal(err)
		}
	}
	bad := DemoDestinations()[0]
	bad.Account = "Not An Account"
	if err := s.PutDestination(ctx, "op", bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad account name: %v", err)
	}
	return s, c
}

func TestInstantOfferAndClockAuction(t *testing.T) {
	s, c := openMarket(t)
	ctx := context.Background()
	lot, err := s.Submit(ctx, "farmer-a", bdInput("A", 52000, 3))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateOffer(ctx, "farmer-b", lot.ID, OfferInput{Kind: KindInstant}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("only the owner offers: %v", err)
	}
	for _, in := range []OfferInput{{Kind: "auction"}, {Kind: KindInstant, Kg: 60000}, {Kind: KindInstant, TTLMinutes: 2},
		{Kind: KindInstant, TopN: 11}, {Kind: KindClock, StartCentsPerT: -1}, {Kind: KindClock, Kg: -5}} {
		if _, err := s.CreateOffer(ctx, "farmer-a", lot.ID, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: want invalid, got %v", in, err)
		}
	}

	// Instant offer: only buyers on FarmExc that can take the lot (cold-stored at 3 °C keeps the
	// crisps plant out; the importer qualifies).
	o, err := s.CreateOffer(ctx, "farmer-a", lot.ID, OfferInput{Kind: KindInstant, Kg: 26000})
	if err != nil {
		t.Fatal(err)
	}
	if o.ID != "offer-1" || o.State != OfferOpen || o.Kg != 26000 || len(o.Buyers) != 1 || o.Buyers[0].DestID != "sim-my-importer-potato" ||
		o.PriceCentsPerT != 29000 || !o.Simulated || o.Lot.ID != lot.ID {
		t.Fatalf("offer %+v", o)
	}
	if bs, _ := s.OpenOffers(ctx, "buyer-my"); len(bs) != 1 || bs[0].PriceCentsPerT != 29000 || bs[0].Buyers != nil {
		t.Fatalf("buyer view: %+v", bs)
	}
	for _, acc := range []string{"buyer-crisps", "farmer-a"} {
		if bs, _ := s.OpenOffers(ctx, acc); len(bs) != 0 {
			t.Fatalf("%s must not see the instant offer: %+v", acc, bs)
		}
	}
	if _, err := s.Accept(ctx, "buyer-crisps", o.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("not offered: %v", err)
	}
	d, err := s.Accept(ctx, "buyer-my", o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Kg != 26000 || d.PriceCentsPerT != 29000 || d.Buyer != "buyer-my" || d.Shipment.State != logistics.Booked ||
		d.Shipment.Farmer != "farmer-a" || d.Shipment.Quote.Mode != logistics.Ocean || !d.Shipment.Simulated {
		t.Fatalf("deal %+v", d)
	}
	if _, err := s.Accept(ctx, "buyer-my", o.ID); !errors.Is(err, ErrState) {
		t.Fatalf("second accept: %v", err)
	}
	if l, _ := s.Get(ctx, lot.ID); l.Kg != 26000 || l.SoldKg != 26000 || l.Status != LotOpen {
		t.Fatalf("lot after sale %+v", l)
	}
	if os, _ := s.LotOffers(ctx, "farmer-a", lot.ID); len(os) != 1 || os[0].State != OfferAccepted || os[0].Winner != "sim-my-importer-potato" {
		t.Fatalf("lot offers %+v", os)
	}

	// Clock auction on the rest: anyone else may bid; the price falls with time; one winner.
	ca, err := s.CreateOffer(ctx, "farmer-a", lot.ID, OfferInput{Kind: KindClock, TTLMinutes: 60})
	if err != nil {
		t.Fatal(err)
	}
	if ca.Kg != 26000 || ca.FloorCents < 0 || ca.PriceCentsPerT <= ca.FloorCents {
		t.Fatalf("clock %+v", ca)
	}
	start := ca.PriceCentsPerT
	c.add(30 * time.Minute)
	if bs, _ := s.OpenOffers(ctx, "farmer-b"); len(bs) != 1 || bs[0].PriceCentsPerT >= start || bs[0].FloorCents != 0 {
		t.Fatalf("clock seen by others: %+v", bs)
	}
	var wg sync.WaitGroup
	wins := make(chan Deal, 2)
	errs := make(chan error, 2)
	for _, b := range []string{"farmer-b", "buyer-crisps"} {
		wg.Add(1)
		go func(b string) {
			defer wg.Done()
			d, err := s.Accept(ctx, b, ca.ID)
			if err != nil {
				errs <- err
				return
			}
			wins <- d
		}(b)
	}
	wg.Wait()
	close(wins)
	close(errs)
	if len(wins) != 1 || len(errs) != 1 {
		t.Fatalf("exactly one bidder wins: %d wins, %d errors", len(wins), len(errs))
	}
	w := <-wins
	if e := <-errs; !errors.Is(e, ErrState) {
		t.Fatalf("loser: %v", e)
	}
	if w.PriceCentsPerT >= start || w.PriceCentsPerT < ca.FloorCents || w.Shipment.Carrier != "buyer collects" {
		t.Fatalf("clock deal %+v", w)
	}
	if l, _ := s.Get(ctx, lot.ID); l.Kg != 0 || l.Status != LotSold {
		t.Fatalf("sold out: %+v", l)
	}
	if _, err := s.CreateOffer(ctx, "farmer-a", lot.ID, OfferInput{Kind: KindInstant}); !errors.Is(err, ErrState) {
		t.Fatalf("offer on a sold lot: %v", err)
	}
	if _, err := s.Withdraw(ctx, "farmer-a", lot.ID); !errors.Is(err, ErrState) {
		t.Fatalf("withdraw a sold lot: %v", err)
	}
	if f, _ := s.Feed(ctx, ""); len(f) != 0 {
		t.Fatalf("sold lot in the feed: %+v", f)
	}
}

func TestOfferExpiryAndWithdrawnLot(t *testing.T) {
	s, c := openMarket(t)
	ctx := context.Background()
	lot, _ := s.Submit(ctx, "farmer-a", bdInput("A", 26000, 3))
	o, err := s.CreateOffer(ctx, "farmer-a", lot.ID, OfferInput{Kind: KindInstant, TTLMinutes: 5})
	if err != nil {
		t.Fatal(err)
	}
	c.add(6 * time.Minute)
	if bs, _ := s.OpenOffers(ctx, "buyer-my"); len(bs) != 0 {
		t.Fatal("expired offer listed")
	}
	if _, err := s.Accept(ctx, "buyer-my", o.ID); !errors.Is(err, ErrState) {
		t.Fatalf("expired: %v", err)
	}
	if os, _ := s.LotOffers(ctx, "farmer-a", lot.ID); os[0].State != OfferExpired {
		t.Fatalf("%+v", os)
	}
	// A withdrawn lot closes its offers.
	o2, _ := s.CreateOffer(ctx, "farmer-a", lot.ID, OfferInput{Kind: KindInstant})
	if _, err := s.Withdraw(ctx, "farmer-a", lot.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(ctx, "buyer-my", o2.ID); !errors.Is(err, ErrState) {
		t.Fatalf("withdrawn lot: %v", err)
	}
	if os, _ := s.LotOffers(ctx, "farmer-a", lot.ID); os[0].State != OfferWithdrawn {
		t.Fatalf("%+v", os)
	}
	if _, err := s.LotOffers(ctx, "farmer-b", lot.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("other farmer listed offers")
	}
	// No buyer on FarmExc for a grade C lot: honest refusal, the plan still routes it.
	c3, _ := s.Submit(ctx, "farmer-c", bdInput("C", 10000, 3))
	if _, err := s.CreateOffer(ctx, "farmer-c", c3.ID, OfferInput{Kind: KindInstant}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no buyer: %v", err)
	}
}

func TestStandingOrdersAndShipments(t *testing.T) {
	s, _ := openMarket(t)
	ctx := context.Background()
	if _, err := s.PlaceStanding(ctx, "buyer-my", StandingInput{DestinationID: "sim-bd-crisps", Kg: 1000}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("someone else's destination: %v", err)
	}
	for _, in := range []StandingInput{{DestinationID: "sim-bd-crisps"}, {DestinationID: "sim-bd-crisps", Kg: 1, DiscountBps: 10000}} {
		if _, err := s.PlaceStanding(ctx, "buyer-crisps", in); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	so, err := s.PlaceStanding(ctx, "buyer-crisps", StandingInput{DestinationID: "sim-bd-crisps", DiscountBps: 500, Kg: 20000})
	if err != nil || so.ID != "so-1" || !so.Active || so.RemainingKg != 20000 {
		t.Fatalf("%+v %v", so, err)
	}
	lot, _ := s.Submit(ctx, "farmer-a", bdInput("A", 30000, 8)) // 8 °C store: crisps-fit
	v, _ := s.Options(ctx, "farmer-a", lot.ID)
	var opt *Option
	for i := range v.Options {
		if v.Options[i].DestID == "standing:so-1" {
			opt = &v.Options[i]
		}
	}
	if opt == nil || opt.PriceCentsPerT != 14*tk-14*tk*500/10000 {
		t.Fatalf("standing order in the options: %+v", v.Options)
	}
	if _, err := s.SellToStanding(ctx, "farmer-a", lot.ID, SellInput{DestID: "sim-bd-crisps"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("not a standing order")
	}
	if _, err := s.SellToStanding(ctx, "farmer-b", lot.ID, SellInput{DestID: "standing:so-1"}); !errors.Is(err, ErrNotFound) {
		t.Fatal("not the owner")
	}
	d, err := s.SellToStanding(ctx, "farmer-a", lot.ID, SellInput{DestID: "standing:so-1"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Kg != 20000 || d.Buyer != "buyer-crisps" || d.PriceCentsPerT != opt.PriceCentsPerT || d.Source != "so-1" {
		t.Fatalf("deal %+v", d)
	}
	if sos, _ := s.MyStanding(ctx, "buyer-crisps"); len(sos) != 1 || sos[0].Active || sos[0].RemainingKg != 0 {
		t.Fatalf("filled order %+v", sos)
	}
	if _, err := s.SellToStanding(ctx, "farmer-a", lot.ID, SellInput{DestID: "standing:so-1"}); err == nil {
		t.Fatal("a filled order takes no more")
	}
	so2, _ := s.PlaceStanding(ctx, "buyer-crisps", StandingInput{DestinationID: "sim-bd-crisps", Kg: 5000})
	if _, err := s.CancelStanding(ctx, "buyer-my", so2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("cancel someone else's order")
	}
	if c, err := s.CancelStanding(ctx, "buyer-crisps", so2.ID); err != nil || c.Active {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := s.CancelStanding(ctx, "buyer-crisps", so2.ID); !errors.Is(err, ErrState) {
		t.Fatal("cancel twice")
	}

	// Shipment: the operator records carrier milestones, the buyer alone the inspection, which
	// releases the simulated escrow on a pass.
	id := d.Shipment.ID
	if sh, _ := s.Shipments(ctx, "farmer-a"); len(sh) != 1 || sh[0].ID != id {
		t.Fatalf("farmer shipments %+v", sh)
	}
	if sh, _ := s.Shipments(ctx, "buyer-my"); len(sh) != 0 {
		t.Fatal("not a party")
	}
	esc := d.Shipment.Escrow
	if esc.State != EscrowHeld || esc.AmountCents != amountCents(d.Kg, d.PriceCentsPerT) || esc.Spec.MaxDefectBps != DefaultMaxDefectBps || esc.Spec.Grade == "" || !esc.Simulated {
		t.Fatalf("escrow at sale %+v", esc)
	}
	pass := InspectionInput{Grade: esc.Spec.Grade, DefectBps: 200, Note: "quality ok"}
	if _, err := s.Inspect(ctx, "buyer-crisps", id, pass); !errors.Is(err, ErrState) {
		t.Fatal("inspected before arrival")
	}
	if _, err := s.Inspect(ctx, "farmer-a", id, pass); !errors.Is(err, ErrNotFound) {
		t.Fatal("farmer inspected")
	}
	if _, err := s.AdvanceShipment(ctx, "ops", id, logistics.Inspected, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("operator inspected")
	}
	if _, err := s.AdvanceShipment(ctx, "ops", id, logistics.Arrived, ""); !errors.Is(err, ErrState) {
		t.Fatal("skipped a state")
	}
	for _, to := range []string{logistics.GoodsInTransit, logistics.Arrived} {
		if _, err := s.AdvanceShipment(ctx, "ops", id, to, "carrier event"); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []InspectionInput{{Grade: ""}, {Grade: "A", DefectBps: -1}, {Grade: "A", DefectBps: 10_001}, {Grade: "A", ReportSHA256: "abc"}, {Grade: "<A>"}} {
		if _, err := s.Inspect(ctx, "buyer-crisps", id, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %+v", bad)
		}
	}
	sh, err := s.Inspect(ctx, "buyer-crisps", id, pass)
	if err != nil || sh.State != logistics.Inspected || len(sh.Events) != 4 || sh.Escrow.State != EscrowReleased || !sh.Escrow.Inspection.Passed {
		t.Fatalf("%+v %v", sh, err)
	}
	if got, _ := s.Shipments(ctx, "buyer-crisps"); got[0].State != logistics.Inspected || got[0].Escrow.State != EscrowReleased {
		t.Fatal("state not stored")
	}
	if _, err := s.Inspect(ctx, "buyer-crisps", id, pass); !errors.Is(err, ErrState) {
		t.Fatal("inspected twice")
	}
	if _, err := s.Resolve(ctx, "ops", id, Resolution{Outcome: "release", Note: "no dispute"}); !errors.Is(err, ErrState) {
		t.Fatal("resolved an undisputed escrow")
	}
	if _, err := s.AdvanceShipment(ctx, "", "shp-404", logistics.Arrived, ""); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown shipment")
	}
}

// standingSale sells kg of a fresh crisps-fit lot of farmer to buyer-crisps' standing order.
func standingSale(t *testing.T, s *Service, farmer, grade string, kg int64) Deal {
	t.Helper()
	ctx := context.Background()
	so, err := s.PlaceStanding(ctx, "buyer-crisps", StandingInput{DestinationID: "sim-bd-crisps", Kg: kg})
	if err != nil {
		t.Fatal(err)
	}
	lot, err := s.Submit(ctx, farmer, bdInput(grade, kg, 8))
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.SellToStanding(ctx, farmer, lot.ID, SellInput{DestID: "standing:" + so.ID})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func arrive(t *testing.T, s *Service, id string) {
	t.Helper()
	for _, to := range []string{logistics.GoodsInTransit, logistics.Arrived} {
		if _, err := s.AdvanceShipment(context.Background(), "ops", id, to, ""); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEscrowDisputeAndRefund(t *testing.T) {
	s, _ := openMarket(t)
	ctx := context.Background()

	// A failed inspection opens a dispute; the operator settles it with a note.
	d := standingSale(t, s, "farmer-a", "A", 10000)
	arrive(t, s, d.Shipment.ID)
	sh, err := s.Inspect(ctx, "buyer-crisps", d.Shipment.ID, InspectionInput{Grade: "B", DefectBps: 100})
	if err != nil || sh.Escrow.State != EscrowDisputed || sh.Escrow.Inspection.Passed || sh.Escrow.Inspection.Reason != "grade B is below the agreed grade A" {
		t.Fatalf("%+v %v", sh.Escrow, err)
	}
	if ds, _ := s.Disputes(ctx); len(ds) != 1 || ds[0].ID != d.Shipment.ID {
		t.Fatalf("disputes %+v", ds)
	}
	if _, err := s.Resolve(ctx, "ops", d.Shipment.ID, Resolution{Outcome: "refund", Note: ""}); !errors.Is(err, ErrInvalid) {
		t.Fatal("resolved without a note")
	}
	sh, err = s.Resolve(ctx, "ops", d.Shipment.ID, Resolution{Outcome: "refund", Note: "surveyor confirmed grade B"})
	if err != nil || sh.Escrow.State != EscrowRefunded || sh.Escrow.Resolution != "surveyor confirmed grade B" {
		t.Fatalf("%+v %v", sh.Escrow, err)
	}
	if ds, _ := s.Disputes(ctx); len(ds) != 0 {
		t.Fatal("settled dispute still listed")
	}
	if _, err := s.Resolve(ctx, "ops", d.Shipment.ID, Resolution{Outcome: "release", Note: "again"}); !errors.Is(err, ErrState) {
		t.Fatal("resolved twice")
	}
	if _, err := s.Resolve(ctx, "ops", "shp-404", Resolution{Outcome: "release", Note: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown shipment")
	}

	// Too many defects also fails; the operator can still release.
	d2 := standingSale(t, s, "farmer-b", "A", 8000)
	arrive(t, s, d2.Shipment.ID)
	sh, _ = s.Inspect(ctx, "buyer-crisps", d2.Shipment.ID, InspectionInput{Grade: "A", DefectBps: 900})
	if sh.Escrow.State != EscrowDisputed {
		t.Fatalf("%+v", sh.Escrow)
	}
	if sh, _ = s.Resolve(ctx, "ops", d2.Shipment.ID, Resolution{Outcome: "release", Note: "defects within the buyer's own sorting loss"}); sh.Escrow.State != EscrowReleased {
		t.Fatalf("%+v", sh.Escrow)
	}

	// A cancelled shipment refunds its escrow.
	d3 := standingSale(t, s, "farmer-c", "A", 5000)
	if sh, err = s.AdvanceShipment(ctx, "ops", d3.Shipment.ID, logistics.Cancelled, "truck unavailable"); err != nil || sh.Escrow.State != EscrowRefunded {
		t.Fatalf("%+v %v", sh.Escrow, err)
	}
}

// TestRescueFeesWaiverSettleAndCancel: rescue sales are priced by the unified fee engine. The
// farmer's platform fee is waived in the first year; after it the fee is part of every option's
// net and of the escrow split. A dispute can be settled in part; a cancellation refunds with no fee.
func TestRescueFeesWaiverSettleAndCancel(t *testing.T) {
	s, c := openMarket(t)
	ctx := context.Background()

	// Default policy, no end date: the farmer's 0.5% is waived.
	d := standingSale(t, s, "farmer-a", "A", 10000)
	esc := d.Shipment.Escrow
	if esc.Split.GrossMinor != esc.AmountCents || esc.Split.SellerFeeMinor != 0 || esc.Split.Waiver != escrow.WaiverFarmerFirstYear ||
		esc.Split.WaivedMinor != (esc.AmountCents*50+5000)/10000 || esc.Split.SellerNetMinor != esc.AmountCents || esc.Totals.HeldMinor != esc.AmountCents {
		t.Fatalf("waived split %+v totals %+v", esc.Split, esc.Totals)
	}
	lot, err := s.Submit(ctx, "farmer-w", bdInput("A", 10000, 8))
	if err != nil {
		t.Fatal(err)
	}
	val, err := s.Options(ctx, "farmer-w", lot.ID)
	if err != nil || len(val.Options) == 0 {
		t.Fatal(err)
	}
	for _, o := range val.Options {
		if !o.Fallback && o.PriceCentsPerT > 0 && (o.FeeCentsPerT != 0 || o.FeeWaiver != escrow.WaiverFarmerFirstYear) {
			t.Fatalf("waived option %+v", o)
		}
	}

	// The waiver ended and the buyer pays half: both sides carry 0.5% each.
	s.Fees = &escrow.FeePolicy{Bps: 100, BuyerSharePct: 50, FarmerFreeUntil: c.now().Add(-time.Hour)}
	val, _ = s.Options(ctx, "farmer-w", lot.ID)
	for _, o := range val.Options {
		if o.Fallback || o.PriceCentsPerT <= 0 {
			continue
		}
		want := (o.PriceCentsPerT*100 + 5000) / 10000
		if o.FeeCentsPerT != want-want/2 || o.BuyerFeeCentsPerT != want/2 || o.FeeWaiver != "" {
			t.Fatalf("charged option %+v", o)
		}
	}
	d2 := standingSale(t, s, "farmer-b", "A", 8000)
	sp := d2.Shipment.Escrow.Split
	if sp.SellerFeeMinor == 0 || sp.BuyerFeeMinor == 0 || sp.BuyerPaysMinor != sp.GrossMinor+sp.BuyerFeeMinor || sp.SellerNetMinor != sp.GrossMinor-sp.SellerFeeMinor {
		t.Fatalf("charged split %+v", sp)
	}
	arrive(t, s, d2.Shipment.ID)
	if _, err := s.Inspect(ctx, "buyer-crisps", d2.Shipment.ID, InspectionInput{Grade: "A", DefectBps: 2000}); err != nil {
		t.Fatal(err)
	}
	gross := sp.GrossMinor
	for _, bad := range []Resolution{{Outcome: "settle", SellerCents: 0, Note: "x"}, {Outcome: "settle", SellerCents: gross, Note: "x"}, {Outcome: "split", Note: "x"}} {
		if _, err := s.Resolve(ctx, "ops", d2.Shipment.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	part := gross * 6 / 10
	sh, err := s.Resolve(ctx, "ops", d2.Shipment.ID, Resolution{Outcome: "settle", SellerCents: part, Note: "60% usable after sorting"})
	if err != nil {
		t.Fatal(err)
	}
	tot := sh.Escrow.Totals
	if sh.Escrow.State != EscrowSettled || len(sh.Escrow.Payouts) != 2 || tot.HeldMinor != 0 || tot.ReleasedGoodsMinor != part ||
		tot.RefundedGoodsMinor != gross-part || tot.ToSellerMinor+tot.ToBuyerMinor+tot.PlatformMinor != sp.BuyerPaysMinor ||
		sh.Escrow.Payouts[0].Lines[0].Party != "farmer-b" || sh.Escrow.Payouts[1].Lines[0].Party != "buyer-crisps" {
		t.Fatalf("settled %s %+v %+v", sh.Escrow.State, tot, sh.Escrow.Payouts)
	}
	if ds, _ := s.Disputes(ctx); len(ds) != 0 {
		t.Fatal("settled dispute still listed")
	}

	// Cancellation: everything back to the buyer, no platform fee.
	d3 := standingSale(t, s, "farmer-c", "A", 5000)
	sh, err = s.AdvanceShipment(ctx, "ops", d3.Shipment.ID, logistics.Cancelled, "truck unavailable")
	if err != nil || sh.Escrow.State != EscrowRefunded || sh.Escrow.Totals.ToBuyerMinor != sh.Escrow.Split.BuyerPaysMinor ||
		sh.Escrow.Totals.PlatformMinor != 0 || sh.Escrow.Totals.HeldMinor != 0 {
		t.Fatalf("cancelled %+v %v", sh.Escrow, err)
	}
}
