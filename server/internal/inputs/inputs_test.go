package inputs

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/board"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

var day0 = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

func TestPrice(t *testing.T) {
	// 1,000,000.00 at 12% for 180 days: 1e8 * 0.12 * 180/365 = 5,917,808.2 → 5,917,808
	i, r, c := Price(100_000_000, 180, 1200, 0)
	if i != 5_917_808 || r != 105_917_808 || c != 1199 {
		t.Fatalf("price %d %d %d", i, r, c)
	}
	// A fee raises the all-in cost: 1% fee over 180 days ≈ 2.03% a year more.
	_, r, c = Price(100_000_000, 180, 1200, 1_000_000)
	if r != 106_917_808 || c != 1402 {
		t.Fatalf("with fee %d %d", r, c)
	}
	// Large amounts do not overflow.
	if i, _, _ := Price(maxMinor, 540, 10_000, 0); i != 1_479_452_054_794_521 { // 1e15 × 540/365, half up
		t.Fatalf("large %d", i)
	}
	if i, r, c := Price(0, 0, 1200, 5); i != 0 || r != 5 || c != 0 {
		t.Fatalf("zero %d %d %d", i, r, c)
	}
}

func TestBuildOffer(t *testing.T) {
	ok := OfferRequest{Category: "seed", Name: "Hybrid maize H614", Countries: []string{"ke", "KE", "ug"}, Unit: "kg",
		Currency: "kes", PriceMinor: 45_000, LeadDays: 3}
	o, err := BuildOffer(ok, day0)
	if err != nil || len(o.Countries) != 2 || o.MinQty != 1 || o.Currency != "KES" {
		t.Fatalf("%v %+v", err, o)
	}
	for name, f := range map[string]func(*OfferRequest){
		"category":  func(r *OfferRequest) { r.Category = "magic" },
		"unit":      func(r *OfferRequest) { r.Unit = "barrel" },
		"name":      func(r *OfferRequest) { r.Name = "" },
		"countries": func(r *OfferRequest) { r.Countries = nil },
		"country":   func(r *OfferRequest) { r.Countries = []string{"Kenya"} },
		"price":     func(r *OfferRequest) { r.PriceMinor = 0 },
		"lead":      func(r *OfferRequest) { r.LeadDays = 181 },
		"currency":  func(r *OfferRequest) { r.Currency = "shilling" },
	} {
		r := ok
		f(&r)
		if _, err := BuildOffer(r, day0); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type fakeBoard map[string]board.Listing

func (b fakeBoard) Get(_ context.Context, id, viewer string, _ bool) (board.Listing, error) {
	l, ok := b[id]
	if !ok {
		return l, board.ErrNotFound
	}
	l.Mine = viewer == l.Owner
	return l, nil
}

func newSvc(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := day0
	fb := fakeBoard{
		"bl_fwd": {ID: "bl_fwd", Owner: "farmer-amina", Side: board.Sell, Forward: true, Status: board.ListingOpen, PriceType: board.Fixed,
			Currency: "KES", LeftKg: 20_000, PriceMinorPerT: 5_000_000, Product: "Maize (corn)", HarvestDate: "2027-06-01"},
		"bl_now": {ID: "bl_now", Owner: "farmer-amina", Side: board.Sell, Status: board.ListingOpen, PriceType: board.Fixed, Currency: "KES", LeftKg: 1, PriceMinorPerT: 1},
	}
	s := &Service{DB: db, Board: fb, Now: func() time.Time { return now }}
	for range 2 {
		if err := s.Init(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return s, &now
}

func TestOrdersAndVouchers(t *testing.T) {
	s, now := newSvc(t)
	ctx := context.Background()
	of, err := s.CreateOffer(ctx, "agro-dealer", OfferRequest{Category: "seed", Name: "Hybrid maize H614", Countries: []string{"KE"},
		Unit: "kg", Currency: "KES", PriceMinor: 45_000, MinQty: 10, LeadDays: 5})
	if err != nil {
		t.Fatal(err)
	}
	fert, _ := s.CreateOffer(ctx, "agro-dealer", OfferRequest{Category: "fertiliser", Name: "DAP 50 kg", Countries: []string{"KE"},
		Unit: "bag50", Currency: "KES", PriceMinor: 350_000})
	if ls, err := s.ListOffers(ctx, OfferFilter{Category: "seed", Country: "ke"}, ""); err != nil || len(ls) != 1 || ls[0].Mine {
		t.Fatalf("list %v %+v", err, ls)
	}
	if ls, _ := s.ListOffers(ctx, OfferFilter{Country: "UG"}, ""); len(ls) != 0 {
		t.Fatalf("UG %d", len(ls))
	}
	if _, err := s.ListOffers(ctx, OfferFilter{Category: "x"}, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}

	if _, err := s.CreateVoucher(ctx, "fund-1", VoucherRequest{Farmer: "fund-1", Currency: "KES", AmountMinor: 1}); !errors.Is(err, ErrInvalid) {
		t.Errorf("self voucher: %v", err)
	}
	v, err := s.CreateVoucher(ctx, "fund-1", VoucherRequest{Farmer: "farmer-amina", Currency: "KES", AmountMinor: 600_000,
		Categories: []string{"seed"}, Note: "Seed recovery programme"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Order(ctx, "agro-dealer", of.ID, OrderRequest{Qty: 10, Country: "KE", Place: "x"}); !errors.Is(err, ErrForbidden) {
		t.Errorf("own offer: %v", err)
	}
	if _, err := s.Order(ctx, "farmer-amina", of.ID, OrderRequest{Qty: 5, Country: "KE", Place: "Nakuru"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("below minimum: %v", err)
	}
	if _, err := s.Order(ctx, "farmer-amina", of.ID, OrderRequest{Qty: 10, Country: "TZ", Place: "Arusha"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("not delivered there: %v", err)
	}
	if _, err := s.Order(ctx, "farmer-amina", fert.ID, OrderRequest{Qty: 1, Country: "KE", Place: "Nakuru", VoucherID: v.ID}); !errors.Is(err, ErrInvalid) {
		t.Errorf("seed voucher on fertiliser: %v", err)
	}
	if _, err := s.Order(ctx, "someone-else", of.ID, OrderRequest{Qty: 10, Country: "KE", Place: "Nakuru", VoucherID: v.ID}); !errors.Is(err, ErrInvalid) {
		t.Errorf("someone else's voucher: %v", err)
	}
	// 10 kg × 450.00 = 4,500.00; the voucher pays it all and keeps 1,500.00.
	o1, err := s.Order(ctx, "farmer-amina", of.ID, OrderRequest{Qty: 10, Country: "ke", Place: "Nakuru co-op store", VoucherID: v.ID})
	if err != nil || o1.TotalMinor != 450_000 || o1.VoucherMinor != 450_000 || o1.DueMinor != 0 {
		t.Fatalf("order %v %+v", err, o1)
	}
	o2, err := s.Order(ctx, "farmer-amina", of.ID, OrderRequest{Qty: 20, Country: "KE", Place: "Nakuru", VoucherID: v.ID})
	if err != nil || o2.VoucherMinor != 150_000 || o2.DueMinor != 750_000 {
		t.Fatalf("order 2 %v %+v", err, o2)
	}
	if _, err := s.Order(ctx, "farmer-amina", of.ID, OrderRequest{Qty: 10, Country: "KE", Place: "x", VoucherID: v.ID}); !errors.Is(err, ErrState) {
		t.Errorf("used up: %v", err)
	}
	// Cancelling gives the voucher money back.
	if c, err := s.OrderAction(ctx, "agro-dealer", o2.ID, "cancel"); err != nil || c.Status != Cancelled {
		t.Fatalf("cancel %v", err)
	}
	if _, err := s.OrderAction(ctx, "farmer-amina", o1.ID, "confirm"); !errors.Is(err, ErrForbidden) {
		t.Errorf("farmer confirms: %v", err)
	}
	if _, err := s.OrderAction(ctx, "farmer-amina", o1.ID, "received"); !errors.Is(err, ErrState) {
		t.Errorf("received before confirm: %v", err)
	}
	c, err := s.OrderAction(ctx, "agro-dealer", o1.ID, "confirm")
	if err != nil || c.DeliverBy != "2026-12-26" {
		t.Fatalf("confirm %v %+v", err, c)
	}
	if _, err := s.OrderAction(ctx, "stranger", o1.ID, "cancel"); !errors.Is(err, ErrNotFound) {
		t.Errorf("stranger: %v", err)
	}
	if d, err := s.OrderAction(ctx, "farmer-amina", o1.ID, "received"); err != nil || d.Status != Delivered {
		t.Fatalf("received %v", err)
	}
	if _, err := s.OrderAction(ctx, "farmer-amina", o1.ID, "cancel"); !errors.Is(err, ErrState) {
		t.Errorf("cancel delivered: %v", err)
	}
	desk, err := s.DeskFor(ctx, "farmer-amina")
	if err != nil || len(desk.Orders) != 2 || len(desk.Vouchers) != 1 || desk.Vouchers[0].RemainingMinor != 150_000 {
		t.Fatalf("farmer desk %v %+v", err, desk)
	}
	desk, _ = s.DeskFor(ctx, "agro-dealer")
	if len(desk.Offers) != 2 || len(desk.Incoming) != 2 {
		t.Fatalf("supplier desk %+v", desk)
	}
	desk, _ = s.DeskFor(ctx, "fund-1")
	if len(desk.VouchersGiven) != 1 {
		t.Fatalf("sponsor desk %+v", desk)
	}
	*now = day0.AddDate(0, 0, 121)
	if _, err := s.Order(ctx, "farmer-amina", of.ID, OrderRequest{Qty: 10, Country: "KE", Place: "x", VoucherID: v.ID}); !errors.Is(err, ErrState) {
		t.Errorf("expired voucher: %v", err)
	}
	if _, err := s.WithdrawOffer(ctx, of.ID, "farmer-amina"); !errors.Is(err, ErrForbidden) {
		t.Errorf("withdraw by stranger: %v", err)
	}
	if w, err := s.WithdrawOffer(ctx, of.ID, "agro-dealer"); err != nil || w.Status != "withdrawn" {
		t.Fatalf("withdraw %v", err)
	}
	if _, err := s.Order(ctx, "farmer-amina", of.ID, OrderRequest{Qty: 10, Country: "KE", Place: "x"}); !errors.Is(err, ErrState) {
		t.Errorf("order withdrawn offer: %v", err)
	}
}

func TestFinance(t *testing.T) {
	s, _ := newSvc(t)
	ctx := context.Background()
	body := FinanceRequestBody{Currency: "KES", AmountMinor: 40_000_000, Purpose: "Seed and fertiliser for 8 ha", TenorDays: 180, Country: "KE", SaleListing: "bl_fwd"}
	// The forward sale is worth 20 t × 50,000.00 = 1,000,000.00; 60% is 600,000.00.
	f, err := s.RequestFinance(ctx, "farmer-amina", body)
	if err != nil || f.Collateral == nil || f.Collateral.ValueMinor != 100_000_000 || f.Collateral.AdvancePct != 40 {
		t.Fatalf("request %v %+v", err, f)
	}
	for name, mut := range map[string]func(*FinanceRequestBody){
		"too much": func(b *FinanceRequestBody) { b.AmountMinor = 60_000_001 },
		"not mine": func(b *FinanceRequestBody) { b.SaleListing = "bl_none" },
		"not fwd":  func(b *FinanceRequestBody) { b.SaleListing = "bl_now" },
		"currency": func(b *FinanceRequestBody) { b.Currency = "USD" },
		"tenor":    func(b *FinanceRequestBody) { b.TenorDays = 10 },
		"purpose":  func(b *FinanceRequestBody) { b.Purpose = "" },
	} {
		b := body
		mut(&b)
		if _, err := s.RequestFinance(ctx, "farmer-amina", b); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.RequestFinance(ctx, "other-farmer", body); !errors.Is(err, ErrInvalid) {
		t.Errorf("someone else's sale: %v", err)
	}
	ls, err := s.ListFinance(ctx, "", 0)
	if err != nil || len(ls) != 1 || ls[0].Farmer != "" || ls[0].Disclaimer == "" {
		t.Fatalf("list %v %+v", err, ls)
	}
	if _, err := s.OfferFinance(ctx, "farmer-amina", f.ID, FinanceOfferBody{RateBpsYear: 1000}); !errors.Is(err, ErrForbidden) {
		t.Errorf("own request: %v", err)
	}
	if _, err := s.OfferFinance(ctx, "fund-1", f.ID, FinanceOfferBody{RateBpsYear: 20_000}); !errors.Is(err, ErrInvalid) {
		t.Errorf("rate: %v", err)
	}
	if _, err := s.OfferFinance(ctx, "fund-1", f.ID, FinanceOfferBody{RateBpsYear: 1000, FeeMinor: 5_000_000}); !errors.Is(err, ErrInvalid) {
		t.Errorf("fee: %v", err)
	}
	a, err := s.OfferFinance(ctx, "fund-1", f.ID, FinanceOfferBody{RateBpsYear: 1200, FeeMinor: 400_000})
	if err != nil || a.InterestMinor != 2_367_123 || a.RepayMinor != 42_767_123 {
		t.Fatalf("offer %v %+v", err, a)
	}
	if _, err := s.OfferFinance(ctx, "fund-1", f.ID, FinanceOfferBody{RateBpsYear: 1100}); !errors.Is(err, ErrState) {
		t.Errorf("second offer: %v", err)
	}
	b, err := s.OfferFinance(ctx, "bank-2", f.ID, FinanceOfferBody{RateBpsYear: 900})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnswerFinance(ctx, "fund-1", a.ID, "accept"); !errors.Is(err, ErrForbidden) {
		t.Errorf("funder accepts: %v", err)
	}
	if _, err := s.AnswerFinance(ctx, "stranger", a.ID, "accept"); !errors.Is(err, ErrNotFound) {
		t.Errorf("stranger: %v", err)
	}
	if acc, err := s.AnswerFinance(ctx, "farmer-amina", b.ID, "accept"); err != nil || acc.Status != "accepted" {
		t.Fatalf("accept %v", err)
	}
	if _, err := s.AnswerFinance(ctx, "fund-1", a.ID, "withdraw"); !errors.Is(err, ErrState) {
		t.Errorf("declined on accept: %v", err)
	}
	d, err := s.FinanceDeskFor(ctx, "farmer-amina")
	if err != nil || len(d.Requests) != 1 || d.Requests[0].Status != FinAgreed || d.Requests[0].AgreedOffer != b.ID || len(d.Received) != 2 {
		t.Fatalf("desk %v %+v", err, d)
	}
	if d, _ := s.FinanceDeskFor(ctx, "fund-1"); len(d.Made) != 1 || d.Made[0].Status != "declined" {
		t.Fatalf("funder desk %+v", d)
	}
	if ls, _ := s.ListFinance(ctx, "", 0); len(ls) != 0 {
		t.Fatalf("agreed still listed")
	}
	if _, err := s.WithdrawFinance(ctx, "farmer-amina", f.ID); !errors.Is(err, ErrState) {
		t.Errorf("withdraw agreed: %v", err)
	}
	g, _ := s.RequestFinance(ctx, "farmer-amina", FinanceRequestBody{Currency: "USD", AmountMinor: 100_000, Purpose: "Drip kit", TenorDays: 90, Country: "KE"})
	if _, err := s.WithdrawFinance(ctx, "fund-1", g.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("stranger withdraws: %v", err)
	}
	if w, err := s.WithdrawFinance(ctx, "farmer-amina", g.ID); err != nil || w.Status != FinWithdrawn {
		t.Fatalf("withdraw %v", err)
	}
	if _, err := s.DB.Exec(`DELETE FROM input_events`); err == nil {
		t.Error("events not append-only")
	}
}
