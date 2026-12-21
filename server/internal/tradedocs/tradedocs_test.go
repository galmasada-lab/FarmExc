package tradedocs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func TestCategoryOf(t *testing.T) {
	for in, want := range map[string]Category{
		"Potatoes":                 FreshProduce,
		"Seed potatoes":            Seeds,
		"Potato flour":             Processed,
		"Wheat":                    GrainsOilseeds,
		"Sunflower oil":            Processed,
		"Rapeseed (oilseeds)":      GrainsOilseeds,
		"Peanuts":                  GrainsOilseeds,
		"Green peas":               GrainsOilseeds,
		"Frozen shrimp":            Processed,
		"Shrimp":                   Fish,
		"Beef":                     AnimalProducts,
		"Live cattle":              LiveAnimals,
		"Urea fertiliser":          Inputs,
		"Mangoes":                  FreshProduce,
		"Something nobody grows":   FreshProduce,
		"Raw cashew nuts in shell": GrainsOilseeds,
	} {
		if got := CategoryOf(in); got != want {
			t.Errorf("CategoryOf(%q) = %s, want %s", in, got, want)
		}
	}
}

func codes(t *testing.T, l Lane) []string {
	t.Helper()
	r, err := Required(l)
	if err != nil {
		t.Fatal(err)
	}
	return Codes(r)
}

func TestRequired(t *testing.T) {
	cases := []struct {
		lane Lane
		want []string
	}{
		{Lane{Origin: "BD", Destination: "BD", Product: "Potatoes"}, nil},
		{Lane{Origin: "BD", Destination: "MY", Product: "Potatoes"}, []string{Origin, Phyto}},
		{Lane{Origin: "UA", Destination: "EG", Product: "Wheat"}, []string{Origin, Phyto, Analysis}},
		{Lane{Origin: "FR", Destination: "DE", Product: "Wheat"}, nil}, // EU single market
		{Lane{Origin: "BR", Destination: "SA", Product: "Chicken"}, []string{Origin, Health, Halal}},
		{Lane{Origin: "VN", Destination: "NL", Product: "Tuna"}, []string{Origin, Health, Catch}},
		{Lane{Origin: "MX", Destination: "US", Product: "Avocados"}, []string{Origin, Phyto, PriorNotice}},
		{Lane{Origin: "KE", Destination: "KE", Product: "Avocados", Organic: true}, []string{Organic}},
		{Lane{Origin: "IN", Destination: "AE", Product: "Rice", Category: Processed}, []string{Origin, Analysis}},
	}
	for _, c := range cases {
		if got := codes(t, c.lane); !slices.Equal(got, c.want) {
			t.Errorf("%+v: got %v, want %v", c.lane, got, c.want)
		}
	}
	if _, err := Required(Lane{Origin: "X", Destination: "US"}); err == nil {
		t.Error("bad origin accepted")
	}
	if _, err := Required(Lane{Origin: "BD", Destination: "US", Category: "rocks"}); err == nil {
		t.Error("bad category accepted")
	}
	for _, d := range Catalog {
		if len(d.Code) > 47 || d.Name == "" || d.Issuer == "" || d.Purpose == "" {
			t.Errorf("catalog entry %+v incomplete", d)
		}
	}
}

func TestApplyCorridor(t *testing.T) {
	req := escrow.CreateRequest{Terms: escrow.Terms{RequiredMilestones: []string{"weight_certificate", Phyto},
		Corridor: &escrow.Corridor{Origin: "BD", Destination: "MY", Product: "Potatoes"}}}
	added, err := ApplyCorridor(&req)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(req.Terms.RequiredMilestones, []string{"weight_certificate", Phyto, Origin}) || len(added) != 1 || req.Terms.Corridor.Category != string(FreshProduce) {
		t.Fatalf("got %v added %v cat %q", req.Terms.RequiredMilestones, added, req.Terms.Corridor.Category)
	}
	none := escrow.CreateRequest{}
	if a, err := ApplyCorridor(&none); err != nil || a != nil {
		t.Fatal("no corridor should be a no-op")
	}
	bad := escrow.CreateRequest{Terms: escrow.Terms{Corridor: &escrow.Corridor{Origin: "BD", Destination: "MY", Category: "gold"}}}
	if _, err := ApplyCorridor(&bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad category: %v", err)
	}
}

func TestValidate(t *testing.T) {
	today := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	ok := Input{Type: Phyto, Issuer: "Department of Agricultural Extension, Bangladesh", Number: "PC-2026/0042", IssuedOn: "2026-12-19",
		SHA256: strings.Repeat("Ab", 32)}
	got, err := Validate(ok, today)
	if err != nil || got.SHA256 != strings.Repeat("ab", 32) {
		t.Fatalf("valid input: %v %q", err, got.SHA256)
	}
	for name, mut := range map[string]func(*Input){
		"type":   func(i *Input) { i.Type = "passport" },
		"issuer": func(i *Input) { i.Issuer = "<script>" },
		"number": func(i *Input) { i.Number = "" },
		"sha":    func(i *Input) { i.SHA256 = "abc" },
		"date":   func(i *Input) { i.IssuedOn = "19/12/2026" },
		"future": func(i *Input) { i.IssuedOn = "2027-01-05" },
		"old":    func(i *Input) { i.IssuedOn = "2020-01-01" },
		"fake":   func(i *Input) { i.IssuedOn = "2026-02-30" },
	} {
		in := ok
		mut(&in)
		if _, err := Validate(in, today); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
}

func setup(t *testing.T) (*Service, escrow.Provider) {
	t.Helper()
	l, err := ledger.Open(context.Background(), pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	p := escrow.Build(escrow.Config{Provider: "sandbox", Fees: escrow.DefaultFeePolicy},
		&escrow.Records{Store: escrow.NewMemoryStore(), Now: clock, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}).Provider
	return &Service{DB: l.DB, Deals: p, Now: clock}, p
}

func TestDocumentsGateRelease(t *testing.T) {
	s, p := setup(t)
	ctx := context.Background()
	req := escrow.CreateRequest{Reference: escrow.Reference{Kind: "direct", DealID: "deal-1"}, Buyer: "buyer1", Seller: "farmer1",
		AmountMinor: 2_500_000, Currency: "USD", Actor: "operator:op",
		Terms: escrow.Terms{Corridor: &escrow.Corridor{Origin: "BD", Destination: "MY", Product: "Potatoes"}}}
	if _, err := ApplyCorridor(&req); err != nil {
		t.Fatal(err)
	}
	deal, err := p.CreateEscrow(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	cl, err := s.Checklist(ctx, deal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cl.Waiting, []string{Origin, Phyto}) || len(cl.Items) != 2 || cl.Items[0].Reason == "" {
		t.Fatalf("checklist %+v", cl)
	}
	sha := strings.Repeat("1f", 32)
	phyto, err := s.Submit(ctx, deal.ID, "farmer1", Input{Type: Phyto, Issuer: "DAE Plant Quarantine Wing", Number: "PQ-1", IssuedOn: "2026-12-20", SHA256: sha})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Submit(ctx, deal.ID, "farmer1", Input{Type: Phyto, Issuer: "DAE Plant Quarantine Wing", Number: "PQ-2", IssuedOn: "2026-12-20", SHA256: sha}); !errors.Is(err, ErrState) {
		t.Fatalf("second live phyto: %v", err)
	}
	// Rejected, then a corrected one is handed in.
	if _, err := s.Decide(ctx, deal.ID, phyto.ID, "buyer1", false, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("rejection without note: %v", err)
	}
	if _, err := s.Decide(ctx, deal.ID, phyto.ID, "buyer1", false, "Consignee name does not match the contract"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decide(ctx, deal.ID, phyto.ID, "buyer1", true, ""); !errors.Is(err, ErrState) {
		t.Fatalf("decide twice: %v", err)
	}
	phyto2, err := s.Submit(ctx, deal.ID, "farmer1", Input{Type: Phyto, Issuer: "DAE Plant Quarantine Wing", Number: "PQ-2", IssuedOn: "2026-12-21", SHA256: sha})
	if err != nil {
		t.Fatal(err)
	}
	// Accepted before funding: recorded, confirmed in escrow once funded.
	if _, err := s.Decide(ctx, deal.ID, phyto2.ID, "buyer1", true, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := p.MarkFunded(ctx, deal.ID, escrow.Funding{Actor: "operator:op"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Sync(ctx, deal.ID); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"shipped", "delivered"} {
		if _, err := p.ConfirmMilestone(ctx, deal.ID, escrow.Milestone{Actor: "operator:op", Kind: m, Passed: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.ConfirmMilestone(ctx, deal.ID, escrow.Milestone{Actor: "operator:op", Kind: "inspection", Passed: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Release(ctx, deal.ID, "operator:op", ""); !errors.Is(err, escrow.ErrState) || !strings.Contains(err.Error(), Origin) {
		t.Fatalf("release without certificate of origin: %v", err)
	}
	co, err := s.Submit(ctx, deal.ID, "farmer1", Input{Type: Origin, Issuer: "Dhaka Chamber of Commerce", Number: "CO 77", IssuedOn: "2026-12-18", SHA256: strings.Repeat("2e", 32)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decide(ctx, deal.ID, co.ID, "operator:op", true, "Checked against the chamber register"); err != nil {
		t.Fatal(err)
	}
	cl, err = s.Checklist(ctx, deal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cl.Waiting) != 0 || !cl.Items[0].Released || !cl.Items[1].Released || len(cl.History) != 3 {
		t.Fatalf("checklist after acceptance %+v", cl)
	}
	d, err := p.Release(ctx, deal.ID, "operator:op", "")
	if err != nil || d.Status != escrow.StatusReleased {
		t.Fatalf("release: %v %s", err, d.Status)
	}
	if _, err := s.Submit(ctx, deal.ID, "farmer1", Input{Type: Weight, Issuer: "SGS Bangladesh", Number: "W1", IssuedOn: "2026-12-18", SHA256: sha}); !errors.Is(err, ErrState) {
		t.Fatalf("submit after release: %v", err)
	}
	// Events are append-only.
	if _, err := s.DB.Exec(`DELETE FROM trade_document_events`); err == nil {
		t.Fatal("events deletable")
	}
	if _, err := s.Decide(ctx, deal.ID, 9999, "buyer1", true, ""); !errors.Is(err, ErrState) && !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown doc: %v", err)
	}
}
