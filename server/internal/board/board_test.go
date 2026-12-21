package board

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

var day0 = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

func newSvc(t *testing.T) (*Service, *escrow.MemoryStore) {
	t.Helper()
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	mem := escrow.NewMemoryStore()
	rec := &escrow.Records{Store: mem, Fees: escrow.DefaultFeePolicy, Now: func() time.Time { return day0 }}
	s := &Service{DB: db, Escrow: escrow.NewSandbox(rec), Now: func() time.Time { return day0 }}
	if err := s.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(context.Background()); err != nil { // idempotent
		t.Fatal(err)
	}
	return s, mem
}

func terms() Terms {
	return Terms{Incoterm: "FCA", Place: "Nakuru farm gate", Packaging: "bag90", DeliverFrom: "2026-12-28", DeliverTo: "2027-01-10",
		PaymentMethod: PayOnInspection, PayDays: 3, InspectionHours: 72, TolerancePct: 5, Remedy: RemedyDiscount,
		Grade: "Grade 2", Quality: map[string]int64{"moisture_pct": 1350, "aflatoxin_ppb": 1000}}
}

func maize() ListingRequest {
	return ListingRequest{Side: Sell, FAO: 56, Country: "ke", QtyKg: 45_000, MinKg: 9_000, Currency: "KES", Unit: "bag90",
		PriceType: Fixed, PriceMinorPerT: 4_200_000, Terms: terms(), Note: "dry, cleaned"}
}

func TestBuildValidation(t *testing.T) {
	l, err := Build(maize(), day0)
	if err != nil {
		t.Fatal(err)
	}
	if l.Product != "Maize (corn)" || l.Group != "cereals" || l.Country != "KE" || l.LeftKg != 45_000 || l.Forward {
		t.Fatalf("listing %+v", l)
	}
	bad := []func(*ListingRequest){
		func(r *ListingRequest) { r.Side = "swap" },
		func(r *ListingRequest) { r.FAO = 999999 },
		func(r *ListingRequest) { r.QtyKg = 0 },
		func(r *ListingRequest) { r.MinKg = 50_000 },
		func(r *ListingRequest) { r.Currency = "shillings" },
		func(r *ListingRequest) { r.PriceType = Open },   // open with a price
		func(r *ListingRequest) { r.PriceMinorPerT = 0 }, // fixed without
		func(r *ListingRequest) { r.Terms.Incoterm = "XYZ" },
		func(r *ListingRequest) { r.Terms.Place = "" },
		func(r *ListingRequest) { r.Terms.Packaging = "box" },
		func(r *ListingRequest) { r.Terms.DeliverFrom = "2026-12-01" }, // past
		func(r *ListingRequest) { r.Terms.DeliverTo = "2026-12-27" },   // before from
		func(r *ListingRequest) { r.Terms.PaymentMethod = "cash" },
		func(r *ListingRequest) { r.Terms.PaymentMethod = PayAdvance; r.Terms.AdvancePct = 20 }, // not forward
		func(r *ListingRequest) { r.Terms.InspectionHours = 5 },
		func(r *ListingRequest) { r.Terms.Remedy = "shout" },
		func(r *ListingRequest) { r.Terms.Grade = "UNECE Class I" },                  // a fruit grade on maize
		func(r *ListingRequest) { r.Terms.Quality = map[string]int64{"brix": 1200} }, // a fruit parameter
		func(r *ListingRequest) { r.Terms.Quality = map[string]int64{"moisture_pct": 99_999} },
		func(r *ListingRequest) { r.Terms.Certifications = []string{"organic_eu", "organic_eu"} },
		func(r *ListingRequest) { r.HarvestDate = "2027-02-01" }, // after delivery starts
		func(r *ListingRequest) { r.Days = 120 },
	}
	for i, f := range bad {
		r := maize()
		f(&r)
		if _, err := Build(r, day0); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d accepted: %v", i, err)
		}
	}
	// A pre-harvest sale with an advance.
	r := maize()
	r.HarvestDate = "2027-03-01"
	r.Terms.DeliverFrom, r.Terms.DeliverTo = "2027-03-10", "2027-04-10"
	r.Terms.PaymentMethod, r.Terms.AdvancePct = PayAdvance, 20
	l, err = Build(r, day0)
	if err != nil || !l.Forward {
		t.Fatalf("forward: %+v %v", l, err)
	}
	if got := l.Terms.QualitySpec("cereals"); got != "Grade 2; Moisture ≤ 13.50 %; Aflatoxin ≤ 10.00 ppb; quantity ±5%" {
		t.Fatalf("quality spec %q", got)
	}
}

func TestNegotiationToDeal(t *testing.T) {
	s, mem := newSvc(t)
	ctx := context.Background()
	l, err := s.Create(ctx, "farmer-wanjiru", maize())
	if err != nil {
		t.Fatal(err)
	}
	// Public view hides the owner.
	ls, err := s.List(ctx, Filter{FAO: 56, Country: "KE"}, "buyer-unga")
	if err != nil || len(ls) != 1 || ls[0].Owner != "" || ls[0].Mine {
		t.Fatalf("list %+v %v", ls, err)
	}
	if mine, _ := s.List(ctx, Filter{}, "farmer-wanjiru"); !mine[0].Mine || mine[0].Owner != "farmer-wanjiru" {
		t.Fatalf("owner view %+v", mine)
	}
	// The owner cannot open a thread; a buyer bids below the ask.
	if _, err := s.Bid(ctx, "farmer-wanjiru", l.ID, BidRequest{QtyKg: 9000, PriceMinorPerT: 4_000_000}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("owner opened a thread: %v", err)
	}
	if _, err := s.Bid(ctx, "buyer-unga", l.ID, BidRequest{QtyKg: 5000, PriceMinorPerT: 4_000_000}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("below minKg accepted: %v", err)
	}
	b1, err := s.Bid(ctx, "buyer-unga", l.ID, BidRequest{QtyKg: 18_000, PriceMinorPerT: 3_900_000, Note: "can collect"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Bid(ctx, "buyer-unga", l.ID, BidRequest{QtyKg: 18_000, PriceMinorPerT: 3_950_000}); !errors.Is(err, ErrState) {
		t.Fatalf("second open bid in a row: %v", err)
	}
	// The bidder cannot accept their own bid; the owner counters with a later payment term.
	if _, _, err := s.Answer(ctx, "buyer-unga", b1.ID, Accept); !errors.Is(err, ErrForbidden) {
		t.Fatalf("self-accept: %v", err)
	}
	ct := terms()
	ct.PayDays = 0
	b2, err := s.Bid(ctx, "farmer-wanjiru", l.ID, BidRequest{Party: "buyer-unga", QtyKg: 18_000, PriceMinorPerT: 4_100_000, Terms: &ct})
	if err != nil {
		t.Fatal(err)
	}
	th, err := s.Thread(ctx, l.ID, "buyer-unga")
	if err != nil || len(th) != 2 || th[0].Status != BidCountered || th[1].Status != BidOpen || th[1].ReplyTo != b1.ID || th[1].By != "owner" {
		t.Fatalf("thread %+v %v", th, err)
	}
	// Another buyer cannot see that thread.
	if other, _ := s.Thread(ctx, l.ID, "buyer-other"); len(other) != 0 {
		t.Fatalf("leaked thread %+v", other)
	}
	_, d, err := s.Answer(ctx, "buyer-unga", b2.ID, Accept)
	if err != nil {
		t.Fatal(err)
	}
	if d.Seller != "farmer-wanjiru" || d.Buyer != "buyer-unga" || d.AmountMinor != 73_800_000 || d.Terms.PayDays != 0 || d.Currency != "KES" {
		t.Fatalf("deal %+v", d)
	}
	if d.EscrowID == "" {
		t.Fatalf("no escrow: %s", d.EscrowNote)
	}
	e, err := mem.Get(ctx, d.EscrowID)
	if err != nil || e.AmountMinor != 73_800_000 || !e.Terms.RequireInspection || e.Terms.Incoterm != "FCA" || e.Reference.Kind != "direct" {
		t.Fatalf("escrow %+v %v", e, err)
	}
	if c := e.Terms.Corridor; c == nil || c.Origin != "KE" || c.Destination != "KE" || c.Product != "Maize (corn)" {
		t.Fatalf("corridor %+v", e.Terms.Corridor)
	}
	for _, doc := range d.Documents {
		if !slices.Contains(e.Terms.RequiredMilestones, doc) {
			t.Fatalf("document %s not a release condition: %v", doc, e.Terms.RequiredMilestones)
		}
	}
	got, _ := s.Get(ctx, l.ID, "", false)
	if got.LeftKg != 27_000 || got.Status != ListingOpen {
		t.Fatalf("listing after deal %+v", got)
	}
	m, err := s.MineFor(ctx, "buyer-unga")
	if err != nil || len(m.Deals) != 1 || len(m.Bids) != 2 || len(m.Listings) != 0 {
		t.Fatalf("mine %+v %v", m, err)
	}
	// Accepting twice fails.
	if _, _, err := s.Answer(ctx, "buyer-unga", b2.ID, Accept); !errors.Is(err, ErrState) {
		t.Fatalf("double accept: %v", err)
	}
}

func TestBuyRequestAndClose(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	r := ListingRequest{Side: Buy, FAO: 388, Country: "IL", QtyKg: 2_000, Currency: "ILS", Unit: "kg", PriceType: Open,
		Terms: Terms{Incoterm: "DAP", Place: "Tel Aviv wholesale market", Packaging: "crate", DeliverFrom: "2026-12-22", DeliverTo: "2026-12-24",
			PaymentMethod: PayOnDelivery, PayDays: 7, Remedy: RemedyReturn, Grade: "UNECE Class I", Quality: map[string]int64{"size_mm": 5700}}}
	l, err := s.Create(ctx, "buyer-shuk", r)
	if err != nil {
		t.Fatal(err)
	}
	if l.MinKg != 2_000 || l.Terms.InspectionHours != 72 {
		t.Fatalf("defaults %+v", l)
	}
	b1, err := s.Bid(ctx, "grower-a", l.ID, BidRequest{QtyKg: 2_000, PriceMinorPerT: 450_000})
	if err != nil {
		t.Fatal(err)
	}
	b2, err := s.Bid(ctx, "grower-b", l.ID, BidRequest{QtyKg: 2_000, PriceMinorPerT: 430_000})
	if err != nil {
		t.Fatal(err)
	}
	// Only the owner may accept a seller's bid on a buy request.
	if _, _, err := s.Answer(ctx, "grower-a", b2.ID, Accept); !errors.Is(err, ErrForbidden) {
		t.Fatalf("stranger accepted: %v", err)
	}
	_, d, err := s.Answer(ctx, "buyer-shuk", b2.ID, Accept)
	if err != nil {
		t.Fatal(err)
	}
	if d.Seller != "grower-b" || d.Buyer != "buyer-shuk" || d.AmountMinor != 860_000 {
		t.Fatalf("deal %+v", d)
	}
	got, _ := s.Get(ctx, l.ID, "buyer-shuk", false)
	if got.Status != ListingClosed || got.LeftKg != 0 {
		t.Fatalf("listing %+v", got)
	}
	th, _ := s.Thread(ctx, l.ID, "grower-a")
	if th[0].ID != b1.ID || th[0].Status != BidRejected {
		t.Fatalf("losing bid not closed: %+v", th)
	}
	if ls, _ := s.List(ctx, Filter{Side: Buy}, ""); len(ls) != 0 {
		t.Fatalf("closed listing still listed %+v", ls)
	}
	if _, err := s.Bid(ctx, "grower-c", l.ID, BidRequest{QtyKg: 2_000, PriceMinorPerT: 1}); !errors.Is(err, ErrState) {
		t.Fatalf("bid on closed listing: %v", err)
	}
}

func TestWithdrawAndExpiry(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	l, err := s.Create(ctx, "farmer-a", maize())
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Bid(ctx, "buyer-b", l.ID, BidRequest{QtyKg: 45_000, PriceMinorPerT: 4_000_000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Withdraw(ctx, l.ID, "buyer-b"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("stranger withdrew: %v", err)
	}
	if _, _, err := s.Answer(ctx, "farmer-a", b.ID, Withdraw); !errors.Is(err, ErrForbidden) {
		t.Fatalf("owner withdrew the buyer's bid: %v", err)
	}
	if _, err := s.Withdraw(ctx, l.ID, "farmer-a"); err != nil {
		t.Fatal(err)
	}
	th, _ := s.Thread(ctx, l.ID, "farmer-a")
	if th[0].Status != BidRejected {
		t.Fatalf("bid after withdraw %+v", th)
	}
	// Expiry: a listing past its days is no longer listed and takes no bids.
	r := maize()
	r.Days = 1
	l2, _ := s.Create(ctx, "farmer-a", r)
	s.Now = func() time.Time { return day0.Add(25 * time.Hour) }
	if ls, _ := s.List(ctx, Filter{}, ""); len(ls) != 0 {
		t.Fatalf("expired listing listed %+v", ls)
	}
	if _, err := s.Bid(ctx, "buyer-b", l2.ID, BidRequest{QtyKg: 45_000, PriceMinorPerT: 1}); !errors.Is(err, ErrState) {
		t.Fatalf("bid on expired: %v", err)
	}
	// The event log is append-only.
	if _, err := s.DB.Exec(`DELETE FROM board_events`); err == nil {
		t.Fatal("events deleted")
	}
}

func TestConcurrentAccepts(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	r := maize()
	r.MinKg = 45_000
	l, _ := s.Create(ctx, "farmer-a", r)
	var bids []Bid
	for _, p := range []string{"buyer-1", "buyer-2", "buyer-3", "buyer-4"} {
		b, err := s.Bid(ctx, p, l.ID, BidRequest{QtyKg: 45_000, PriceMinorPerT: 4_000_000})
		if err != nil {
			t.Fatal(err)
		}
		bids = append(bids, b)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	deals := 0
	for _, b := range bids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			if _, d, err := s.Answer(ctx, "farmer-a", id, Accept); err == nil && d != nil {
				mu.Lock()
				deals++
				mu.Unlock()
			}
		}(b.ID)
	}
	wg.Wait()
	if deals != 1 {
		t.Fatalf("%d deals from 45 t", deals)
	}
}

func TestQualitySpecs(t *testing.T) {
	for _, fao := range []int{15, 56, 388, 116, 656, 882, 1062, 867} {
		sp, ok := SpecFor(fao)
		if !ok || len(sp.Params) == 0 || len(sp.Grades) == 0 {
			t.Errorf("fao %d: %+v", fao, sp)
		}
	}
	if _, ok := SpecFor(1); ok {
		t.Fatal("unknown product has a spec")
	}
	for g, sp := range specs {
		seen := map[string]bool{}
		for _, p := range sp.Params {
			if seen[p.Code] || p.Hi <= 0 || (p.Limit != "max" && p.Limit != "min" && p.Limit != "about") || p.Typical > p.Hi {
				t.Errorf("%s: bad param %+v", g, p)
			}
			seen[p.Code] = true
		}
	}
}

// The generated catalogue matches the site's (web/scripts/board-groups.mjs).
func TestCatalogueInSync(t *testing.T) {
	b, err := os.ReadFile("../../../web/data/products/catalogue.json")
	if err != nil {
		t.Skip("web catalogue not present")
	}
	var c struct {
		Items []struct {
			Code  int    `json:"code"`
			Group string `json:"group"`
			Names struct {
				En string `json:"en"`
			} `json:"names"`
		} `json:"items"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Items) != len(catalogue) {
		t.Fatalf("catalogue %d items, board %d: run web/scripts/board-groups.mjs", len(c.Items), len(catalogue))
	}
	for _, it := range c.Items {
		if p := catalogue[it.Code]; p.group != it.Group || p.name != it.Names.En {
			t.Errorf("%d: %+v vs %s %s", it.Code, p, it.Group, it.Names.En)
		}
		if _, ok := specs[it.Group]; !ok {
			t.Errorf("group %s has no quality spec", it.Group)
		}
	}
}

// An export deal: the buyer names another destination, and the lane's documents (phytosanitary
// certificate, certificate of origin...) become release conditions of the escrow.
func TestExportDealWaitsForDocuments(t *testing.T) {
	s, mem := newSvc(t)
	ctx := context.Background()
	l, err := s.Create(ctx, "farmer-wanjiru", maize())
	if err != nil {
		t.Fatal(err)
	}
	bt := terms()
	bt.Destination = "ae"
	b, err := s.Bid(ctx, "buyer-dubai", l.ID, BidRequest{QtyKg: 18_000, PriceMinorPerT: 4_100_000, Terms: &bt})
	if err != nil {
		t.Fatal(err)
	}
	_, d, err := s.Answer(ctx, "farmer-wanjiru", b.ID, Accept)
	if err != nil {
		t.Fatal(err)
	}
	if d.EscrowID == "" || len(d.Documents) == 0 {
		t.Fatalf("export deal without documents: %+v", d)
	}
	e, err := mem.Get(ctx, d.EscrowID)
	if err != nil {
		t.Fatal(err)
	}
	if c := e.Terms.Corridor; c == nil || c.Origin != "KE" || c.Destination != "AE" {
		t.Fatalf("corridor %+v", e.Terms.Corridor)
	}
	for _, doc := range d.Documents {
		if !slices.Contains(e.Terms.RequiredMilestones, doc) {
			t.Fatalf("document %s not a release condition: %v", doc, e.Terms.RequiredMilestones)
		}
	}
	t.Logf("KE→AE maize documents: %v", d.Documents)
	bad := terms()
	bad.Origin = "Kenya"
	if _, err := s.Bid(ctx, "buyer-other", l.ID, BidRequest{QtyKg: 9_000, PriceMinorPerT: 4_100_000, Terms: &bad}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad origin accepted: %v", err)
	}
}
