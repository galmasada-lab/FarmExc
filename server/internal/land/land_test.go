package land

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

var day0 = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

func ip(v int) *int { return &v }

func sale() ListingRequest {
	return ListingRequest{Kind: Sale, Title: "40 ha irrigated maize land", Country: "ke", Region: "Nakuru", AreaHaE1: 400,
		Currency: "kes", PriceMinor: 120_000_000, PriceBasis: PerHa, Water: "irrigated_river", TitleStatus: "registered_freehold",
		Suitable: []int{56, 56, 116}, LatE1: ip(-3), LonE1: ip(360)}
}

func partnership() ListingRequest {
	return ListingRequest{Kind: Partnership, Title: "Avocado orchard expansion", Country: "KE", AreaHaE1: 120, Currency: "USD",
		Water: "drip", TitleStatus: "registered_leasehold",
		Partnership: &PartnershipTerms{SeekingMinor: 8_000_000, Structure: "crop_share", SharePct: 30, Years: 7,
			Plan: "Drip lines and 1,200 Hass seedlings", Crops: []int{572}}}
}

func TestBuild(t *testing.T) {
	l, err := Build(sale(), day0)
	if err != nil {
		t.Fatal(err)
	}
	if l.Country != "KE" || l.Currency != "KES" || len(l.Suitable) != 2 || l.Suitable[0].Name == "" || !l.ExpiresAt.Equal(day0.AddDate(0, 0, 180)) {
		t.Fatalf("listing %+v", l)
	}
	if _, err := Build(partnership(), day0); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(*ListingRequest){
		"kind":          func(r *ListingRequest) { r.Kind = "swap" },
		"title":         func(r *ListingRequest) { r.Title = " " },
		"country":       func(r *ListingRequest) { r.Country = "KEN" },
		"area":          func(r *ListingRequest) { r.AreaHaE1 = 0 },
		"water":         func(r *ListingRequest) { r.Water = "sea" },
		"titleStatus":   func(r *ListingRequest) { r.TitleStatus = "trust me" },
		"crop":          func(r *ListingRequest) { r.Suitable = []int{1} },
		"half position": func(r *ListingRequest) { r.LonE1 = nil },
		"latitude":      func(r *ListingRequest) { r.LatE1 = ip(901) },
		"basis":         func(r *ListingRequest) { r.PriceBasis = PerHaYear },
		"lease years":   func(r *ListingRequest) { r.LeaseYears = 5 },
		"negative":      func(r *ListingRequest) { r.PriceMinor = -1 },
		"days":          func(r *ListingRequest) { r.Days = 400 },
	}
	for name, f := range bad {
		r := sale()
		f(&r)
		if _, err := Build(r, day0); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	lease := sale()
	lease.Kind, lease.PriceBasis = Lease, PerHaYear
	if _, err := Build(lease, day0); !errors.Is(err, ErrInvalid) {
		t.Errorf("lease without years: %v", err)
	}
	lease.LeaseYears = 10
	if _, err := Build(lease, day0); err != nil {
		t.Errorf("lease: %v", err)
	}
	pbad := map[string]func(*PartnershipTerms){
		"seeking":   func(p *PartnershipTerms) { p.SeekingMinor = 0 },
		"structure": func(p *PartnershipTerms) { p.Structure = "loan" },
		"share":     func(p *PartnershipTerms) { p.SharePct = 0 },
		"years":     func(p *PartnershipTerms) { p.Years = 31 },
		"plan":      func(p *PartnershipTerms) { p.Plan = "" },
		"crop":      func(p *PartnershipTerms) { p.Crops = []int{2} },
		"leaseback": func(p *PartnershipTerms) { p.Structure = "lease_back" },
	}
	for name, f := range pbad {
		r := partnership()
		f(r.Partnership)
		if _, err := Build(r, day0); !errors.Is(err, ErrInvalid) {
			t.Errorf("partnership %s: %v", name, err)
		}
	}
	r := partnership()
	r.PriceMinor = 5
	if _, err := Build(r, day0); !errors.Is(err, ErrInvalid) {
		t.Errorf("partnership with price: %v", err)
	}
}

func newSvc(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := day0
	s := &Service{DB: db, Now: func() time.Time { return now },
		TypeOf: func(_ context.Context, a string) string {
			if a == "fund-1" {
				return "investor"
			}
			return ""
		}}
	for range 2 { // idempotent
		if err := s.Init(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return s, &now
}

func TestService(t *testing.T) {
	s, now := newSvc(t)
	ctx := context.Background()
	l, err := s.Create(ctx, "owner-a", sale())
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Create(ctx, "owner-b", partnership())
	if err != nil {
		t.Fatal(err)
	}
	all, err := s.List(ctx, Filter{}, "")
	if err != nil || len(all) != 2 || all[0].ID != p.ID || all[0].Owner != "" {
		t.Fatalf("list %v %+v", err, all)
	}
	for f, want := range map[Filter]int{{Kind: Sale}: 1, {Country: "ke"}: 2, {FAO: 56}: 1, {FAO: 572}: 1, {FAO: 15}: 0, {MinHaE1: 300}: 1} {
		got, err := s.List(ctx, f, "")
		if err != nil || len(got) != want {
			t.Errorf("filter %+v: %v %d want %d", f, err, len(got), want)
		}
	}
	if _, err := s.List(ctx, Filter{Kind: "x"}, ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad kind: %v", err)
	}
	if g, _ := s.Get(ctx, l.ID, "owner-a", false); !g.Mine || g.Owner != "owner-a" {
		t.Errorf("owner view %+v", g)
	}
	if _, err := s.Get(ctx, "ld_none", "", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}

	if _, err := s.Inquire(ctx, "owner-a", l.ID, InquiryRequest{Message: "hi"}); !errors.Is(err, ErrForbidden) {
		t.Errorf("own listing: %v", err)
	}
	if _, err := s.Inquire(ctx, "fund-1", l.ID, InquiryRequest{Message: ""}); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty message: %v", err)
	}
	q, err := s.Inquire(ctx, "fund-1", p.ID, InquiryRequest{Message: "Interested; can we visit?", OfferMinor: 4_000_000, Visit: true})
	if err != nil || q.PartyType != "investor" || q.Currency != "USD" || q.Listing != p.Title {
		t.Fatalf("inquiry %v %+v", err, q)
	}
	if _, err := s.Inquire(ctx, "fund-1", p.ID, InquiryRequest{Message: "again"}); !errors.Is(err, ErrState) {
		t.Errorf("second open inquiry: %v", err)
	}
	if g, _ := s.Get(ctx, p.ID, "", false); g.Inquiries != 1 {
		t.Errorf("count %d", g.Inquiries)
	}
	if _, err := s.Answer(ctx, "fund-1", q.ID, "reply", "x"); !errors.Is(err, ErrForbidden) {
		t.Errorf("sender replies: %v", err)
	}
	if _, err := s.Answer(ctx, "stranger", q.ID, "reply", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("stranger: %v", err)
	}
	if _, err := s.Answer(ctx, "owner-b", q.ID, "reply", ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty reply: %v", err)
	}
	a, err := s.Answer(ctx, "owner-b", q.ID, "reply", "Yes, Tuesday")
	if err != nil || a.Status != InquiryAnswered || a.RepliedAt == nil {
		t.Fatalf("reply %v %+v", err, a)
	}
	if _, err := s.Answer(ctx, "owner-b", q.ID, "decline", ""); !errors.Is(err, ErrState) {
		t.Errorf("answer twice: %v", err)
	}
	q2, err := s.Inquire(ctx, "fund-1", p.ID, InquiryRequest{Message: "Second question"})
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.MineFor(ctx, "owner-b")
	if err != nil || len(m.Listings) != 1 || len(m.Received) != 2 || len(m.Sent) != 0 {
		t.Fatalf("mine %v %+v", err, m)
	}
	m, _ = s.MineFor(ctx, "fund-1")
	if len(m.Sent) != 2 || len(m.Listings) != 0 {
		t.Fatalf("sent %+v", m)
	}
	sum, err := s.Summary(ctx)
	if err != nil || sum.Listings != 2 || len(sum.Countries) != 1 || sum.Countries[0].AreaHaE1 != 520 {
		t.Fatalf("summary %v %+v", err, sum)
	}

	if _, err := s.Close(ctx, p.ID, "fund-1", "close"); !errors.Is(err, ErrForbidden) {
		t.Errorf("stranger closes: %v", err)
	}
	c, err := s.Close(ctx, p.ID, "owner-b", "close")
	if err != nil || c.Status != Closed || c.Inquiries != 0 {
		t.Fatalf("close %v %+v", err, c)
	}
	m, _ = s.MineFor(ctx, "fund-1")
	for _, in := range m.Sent {
		if in.ID == q2.ID && (in.Status != InquiryDeclined || in.Reply == "") {
			t.Errorf("open inquiry not declined on close: %+v", in)
		}
	}
	if _, err := s.Close(ctx, p.ID, "owner-b", "withdraw"); !errors.Is(err, ErrState) {
		t.Errorf("close twice: %v", err)
	}
	if _, err := s.Inquire(ctx, "fund-1", p.ID, InquiryRequest{Message: "late"}); !errors.Is(err, ErrState) {
		t.Errorf("inquiry on closed: %v", err)
	}

	*now = day0.AddDate(0, 0, 181)
	if got, _ := s.List(ctx, Filter{}, ""); len(got) != 0 {
		t.Errorf("expired listed: %d", len(got))
	}
	if _, err := s.Inquire(ctx, "fund-1", l.ID, InquiryRequest{Message: "late"}); !errors.Is(err, ErrState) {
		t.Errorf("inquiry on expired: %v", err)
	}
	var n int
	s.DB.QueryRow(`SELECT count(*) FROM land_events`).Scan(&n)
	if n < 6 {
		t.Errorf("events %d", n)
	}
	if _, err := s.DB.Exec(`DELETE FROM land_events`); err == nil {
		t.Error("events not append-only")
	}
}
