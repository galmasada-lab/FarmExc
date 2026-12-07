package logistics

import (
	"context"
	"errors"
	"testing"
	"time"
)

var (
	bogura   = Location{Name: "Bogura cold store", Point: Point{24850000, 89370000}, Country: "BD"}
	klang    = Location{Name: "Klang importer", Point: Point{3000000, 101390000}, Country: "MY", Port: "MYPKG"}
	dhaka    = Location{Name: "Dhaka", Point: Point{23810000, 90410000}, Country: "BD"}
	kathmand = Location{Name: "Kathmandu", Point: Point{27717000, 85324000}, Country: "NP"}
)

func TestDistance(t *testing.T) {
	// Bogura → Dhaka is about 160 km great-circle.
	if d := DistanceKm(bogura.Point, dhaka.Point); d < 140 || d > 180 {
		t.Fatalf("distance %d", d)
	}
	if DistanceKm(bogura.Point, bogura.Point) != 0 {
		t.Fatal("zero distance")
	}
}

func TestQuotesBoguraToKlang(t *testing.T) {
	qs, err := DefaultTables().Quotes(context.Background(), Request{From: bogura, To: klang, Kg: 26000, Product: "potato"})
	if err != nil {
		t.Fatal(err)
	}
	// Ventilated ocean is cheapest per tonne; reefer ocean and air are offered too (reefer
	// equipment can carry anything) and lose on cost.
	if len(qs) != 3 || qs[0].Mode != Ocean || !qs[0].Estimate || qs[0].Reefer {
		t.Fatalf("want ventilated ocean first, got %+v", qs)
	}
	q := qs[0]
	// Truck to Chattogram must land in the worked example's US$450–600 band.
	if c := q.Legs[0].CentsPerLoad; c < 45000 || c > 60000 {
		t.Fatalf("truck to port %d cents", c)
	}
	if q.CentsLow >= q.CentsPerLoad || q.CentsPerLoad >= q.CentsHigh {
		t.Fatalf("range %d < %d < %d", q.CentsLow, q.CentsPerLoad, q.CentsHigh)
	}
	if q.Days < 14 || q.Days > 18 {
		t.Fatalf("days %d", q.Days)
	}
	// Reefer request only gets reefer equipment (ocean reefer and air).
	qs, _ = DefaultTables().Quotes(context.Background(), Request{From: bogura, To: klang, Kg: 1000, Reefer: true})
	for _, q := range qs {
		if !q.Reefer {
			t.Fatalf("non-reefer route for reefer cargo: %+v", q)
		}
	}
	if len(qs) != 2 {
		t.Fatalf("want ocean reefer and air, got %d", len(qs))
	}
}

func TestTruckNeedsLandBorder(t *testing.T) {
	tb := DefaultTables()
	qs, _ := tb.Quotes(context.Background(), Request{From: bogura, To: dhaka, Kg: 5000})
	if len(qs) != 1 || qs[0].Mode != Truck {
		t.Fatalf("domestic truck: %+v", qs)
	}
	qs, _ = tb.Quotes(context.Background(), Request{From: bogura, To: kathmand, Kg: 5000})
	if len(qs) != 1 || qs[0].Mode != Truck {
		t.Fatalf("BD→NP overland via corridor rule: %+v", qs)
	}
	tb.Corridors = NewCorridors()
	qs, _ = tb.Quotes(context.Background(), Request{From: bogura, To: kathmand, Kg: 5000})
	if len(qs) != 0 {
		t.Fatalf("no land border on file must give no truck route: %+v", qs)
	}
}

func TestQuoteLoads(t *testing.T) {
	q := Quote{LoadKg: 26000, CentsPerLoad: 100000}
	for _, c := range []struct{ kg, loads int64 }{{0, 0}, {1, 1}, {26000, 1}, {26001, 2}, {52000, 2}} {
		if q.Loads(c.kg) != c.loads || q.Cost(c.kg) != c.loads*100000 {
			t.Fatalf("%d kg → %d loads", c.kg, q.Loads(c.kg))
		}
	}
}

type failing struct{}

func (failing) Quotes(context.Context, Request) ([]Quote, error) { return nil, errors.New("down") }

func TestMultiSkipsFailingSource(t *testing.T) {
	qs, err := Multi{failing{}, DefaultTables()}.Quotes(context.Background(), Request{From: bogura, To: dhaka, Kg: 1})
	if err != nil || len(qs) != 1 {
		t.Fatalf("%v %v", qs, err)
	}
	if _, err := (Multi{failing{}}).Quotes(context.Background(), Request{Kg: 1}); err == nil {
		t.Fatal("all sources down must fail")
	}
}

func TestFeasiblePrefersFastOnTies(t *testing.T) {
	slow := Quote{Route: "slow", LoadKg: 1000, CentsPerLoad: 100, Days: 10, Legs: []Leg{{Mode: Ocean}, {Mode: Ocean}}, Mode: Ocean}
	fast := Quote{Route: "fast", LoadKg: 1000, CentsPerLoad: 100, Days: 5, Legs: []Leg{{Mode: Ocean}}, Mode: Ocean}
	late := Quote{Route: "late", LoadKg: 1000, CentsPerLoad: 50, Days: 20}
	got := Feasible([]Quote{slow, late, fast}, 18, 3)
	if len(got) != 2 || got[0].Route != "fast" {
		t.Fatalf("%+v", got)
	}
	if !fast.Direct() || slow.Direct() {
		t.Fatal("direct")
	}
}

func TestCorridorDefaults(t *testing.T) {
	c := DefaultCorridors()
	if r := c.Rule("BD", "BD", "potato"); r.Status != Allowed || !r.LandBorder {
		t.Fatalf("domestic %+v", r)
	}
	if r := c.Rule("BD", "XX", "potato"); r.Status != Flagged || r.Note == "" {
		t.Fatalf("unknown pair must be flagged: %+v", r)
	}
	c = NewCorridors(CorridorRule{From: "A", To: "B", Status: Allowed},
		CorridorRule{From: "A", To: "B", Product: "potato", Status: Blocked})
	if c.Rule("A", "B", "potato").Status != Blocked || c.Rule("A", "B", "onion").Status != Allowed {
		t.Fatal("product rule must win")
	}
}

func TestConsolidate(t *testing.T) {
	near := func(id string, dLat int64, kg int64) Pickup {
		return Pickup{ID: id, Point: Point{bogura.Point.LatE6 + dLat, bogura.Point.LonE6}, Kg: kg}
	}
	ps := []Pickup{near("a", 0, 8000), near("b", 100000, 12000), near("c", 200000, 6000), near("d", 50000, 30000),
		{ID: "far", Point: dhaka.Point, Kg: 5000}}
	loads := Consolidate(ps, Point{22312000, 91800000}, 26000, 80)
	var total, partial int64
	seen := map[string]int64{}
	for _, l := range loads {
		var s int64
		for _, p := range l.Pieces {
			s += p.Kg
			seen[p.ID] += p.Kg
		}
		if s != l.Kg || l.Kg > 26000 {
			t.Fatalf("load %+v", l)
		}
		if l.Kg < 26000 {
			partial++
		}
		total += l.Kg
	}
	for _, p := range ps {
		if seen[p.ID] != p.Kg {
			t.Fatalf("pickup %s: %d of %d kg loaded", p.ID, seen[p.ID], p.Kg)
		}
	}
	// 56 t in the Bogura cluster → 3 loads (2 full) and 5 t from Dhaka on its own load.
	if total != 61000 || len(loads) != 4 || partial != 2 {
		t.Fatalf("loads %+v", loads)
	}
}

func TestDecideHold(t *testing.T) {
	base := HoldInput{Kg: 26000, NetNowCentsPerT: 10000, ExpectedLaterCentsPerT: 14000, HoldDays: 20,
		StorageCentsPerTDay: 50, LossPermillePerDay: 1, RemainingDays: 40, ExtensionPermille: 800, MinDaysLeftAfter: 20}
	d := DecideHold(base)
	if !d.Hold || d.RemainingAfter != 36 {
		t.Fatalf("%+v", d)
	}
	base.ExpectedLaterCentsPerT = 11000
	if d := DecideHold(base); d.Hold {
		t.Fatalf("storage cost must make hold lose: %+v", d)
	}
	base.ExpectedLaterCentsPerT, base.ExtensionPermille, base.MinDaysLeftAfter = 14000, 0, 21
	if d := DecideHold(base); d.Hold {
		t.Fatalf("no clock left after the hold: %+v", d)
	}
}

func TestShipmentStates(t *testing.T) {
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	s := Book("s1", "e1", "sim-carrier-a", Quote{}, Load{}, now)
	if !s.Simulated || s.State != Booked {
		t.Fatal("new shipment")
	}
	if s.Advance(Inspected, "", now) != ErrTransition {
		t.Fatal("skip states")
	}
	for _, st := range []string{GoodsInTransit, Arrived, Inspected} {
		if err := s.Advance(st, "", now); err != nil {
			t.Fatal(st, err)
		}
	}
	if s.Advance(Cancelled, "", now) != ErrTransition || len(s.Events) != 4 {
		t.Fatal("terminal")
	}
	s.RecordTemperature(40, 20, 80)
	if s.InspectionFlag() {
		t.Fatal("in range")
	}
	s.RecordTemperature(95, 20, 80)
	if !s.InspectionFlag() {
		t.Fatal("breach")
	}
}

func TestReverseAuction(t *testing.T) {
	rec := map[string]PartnerRecord{
		"good": {Shipments: 100, OnTime: 98},
		"bad":  {Shipments: 100, OnTime: 70, TempBreaches: 10, Claims: 5},
	}
	if rec["good"].Score() <= rec["bad"].Score() || (PartnerRecord{}).Score() != 700 {
		t.Fatal("scores")
	}
	bids := []Bid{{Carrier: "bad", CentsPerLoad: 200000}, {Carrier: "good", CentsPerLoad: 210000}, {Carrier: "late", CentsPerLoad: 100000, PickupDay: 9}}
	r, err := ReverseAuction(bids, rec, 250000, 3)
	if err != nil || r.Winner.Carrier != "good" {
		t.Fatalf("reliable carrier should win: %+v %v", r, err)
	}
	if _, err := ReverseAuction(bids, rec, 150000, 3); err != ErrNoBid {
		t.Fatal("ceiling")
	}
	sb := SimulatedBids(200000, 5, 42)
	if len(sb) != 5 {
		t.Fatal("bids")
	}
	for _, b := range sb {
		if b.CentsPerLoad < 170000 || b.CentsPerLoad > 230000 {
			t.Fatalf("bid out of ±15%%: %+v", b)
		}
	}
	if SimulatedBids(200000, 5, 42)[3] != sb[3] {
		t.Fatal("deterministic")
	}
}
