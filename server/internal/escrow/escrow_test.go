package escrow

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }
func quiet() *slog.Logger            { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
func newClock() *clock               { return &clock{t: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)} }
func deal(id string, amt int64) CreateRequest {
	return CreateRequest{Reference: Reference{Kind: "direct", DealID: id, OrderID: "po-1"}, Buyer: "buyer-co", Seller: "farmer-ann",
		AmountMinor: amt, Currency: "usd", Terms: Terms{RequireInspection: true, QualitySpec: "Grade A or better", Incoterm: "fob"},
		Actor: "operator:ops"}
}

func newSandbox(t *testing.T, st Store, c *clock) *Sandbox {
	t.Helper()
	cfg, err := FromEnv(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	return Build(cfg, &Records{Store: st, Now: c.now, Log: quiet()}).Provider.(*Sandbox)
}

func must(t *testing.T) func(Deal, error) Deal {
	return func(d Deal, err error) Deal {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
}

func TestComputeSplit(t *testing.T) {
	cases := []struct {
		name                   string
		amount                 int64
		policy                 FeePolicy
		extra                  []FeeLine
		buyer, seller, platfrm int64
	}{
		{"default 0.5% from seller", 1_000_000, DefaultFeePolicy, nil, 1_000_000, 995_000, 5_000},
		{"rounds half up", 101, FeePolicy{Bps: 50}, nil, 101, 100, 1}, // 0.505 → 1
		{"rounds down below half", 99, FeePolicy{Bps: 50}, nil, 99, 99, 0},
		{"buyer pays all", 1_000_000, FeePolicy{Bps: 50, BuyerSharePct: 100}, nil, 1_005_000, 1_000_000, 5_000},
		{"split 50/50", 1_000_000, FeePolicy{Bps: 50, BuyerSharePct: 50}, nil, 1_002_500, 997_500, 5_000},
		{"odd split goes to seller", 1_000_100, FeePolicy{Bps: 50, BuyerSharePct: 50}, nil, 1_002_600, 997_599, 5_001},
		{"zero fee", 500, FeePolicy{}, nil, 500, 500, 0},
		{"extra inspection fee from seller", 1_000_000, DefaultFeePolicy,
			[]FeeLine{{Party: "sgs-lab", Kind: "inspection", FixedMinor: 15_000, PaidBy: "seller"}}, 1_000_000, 980_000, 5_000},
		{"extra logistics fee from buyer", 1_000_000, DefaultFeePolicy,
			[]FeeLine{{Party: "truck-co", Kind: "logistics", Bps: 200, PaidBy: "buyer"}}, 1_020_000, 995_000, 5_000},
		{"max amount does not overflow", MaxAmountMinor, FeePolicy{Bps: 1000}, nil, MaxAmountMinor, MaxAmountMinor / 10 * 9, MaxAmountMinor / 10},
	}
	for _, c := range cases {
		s, err := ComputeSplit(c.amount, c.policy, QuoteOptions{Extra: c.extra})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if s.BuyerPaysMinor != c.buyer || s.SellerNetMinor != c.seller || s.PlatformMinor != c.platfrm {
			t.Fatalf("%s: got buyer %d seller %d platform %d", c.name, s.BuyerPaysMinor, s.SellerNetMinor, s.PlatformMinor)
		}
		var fees int64
		for _, f := range s.Fees {
			if f.PaidBy != PaidByPlatform {
				fees += f.Minor
			}
		}
		if s.BuyerPaysMinor != s.SellerNetMinor+fees {
			t.Fatalf("%s: money not conserved: %+v", c.name, s)
		}
	}
	for _, bad := range []struct {
		amount int64
		policy FeePolicy
		extra  []FeeLine
	}{
		{0, DefaultFeePolicy, nil},
		{MaxAmountMinor + 1, DefaultFeePolicy, nil},
		{100, FeePolicy{Bps: 1001}, nil},
		{100, FeePolicy{Bps: 50, BuyerSharePct: 101}, nil},
		{100, DefaultFeePolicy, []FeeLine{{Party: "farmexc", Kind: "x", PaidBy: "seller"}}},
		{100, DefaultFeePolicy, []FeeLine{{Party: "lab-co", Kind: "x", PaidBy: "nobody"}}},
		{100, DefaultFeePolicy, []FeeLine{{Party: "lab-co", Kind: "x", FixedMinor: 101, PaidBy: "seller"}}},
		{100, DefaultFeePolicy, []FeeLine{{Party: "lab-co", Kind: "x", FixedMinor: 60, PaidBy: "seller"}, {Party: "lab-co", Kind: "y", FixedMinor: 60, PaidBy: "seller"}}},
	} {
		if _, err := ComputeSplit(bad.amount, bad.policy, QuoteOptions{Extra: bad.extra}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: want ErrInvalid, got %v", bad, err)
		}
	}
}

// runLifecycle is shared by the memory and PostgreSQL store tests.
func runLifecycle(t *testing.T, st Store) {
	ctx := context.Background()
	c := newClock()
	p := newSandbox(t, st, c)
	d := must(t)(p.CreateEscrow(ctx, deal("deal-1", 2_500_000)))
	if d.Status != StatusPendingFunding || d.Currency != "USD" || d.Terms.Incoterm != "FOB" || d.Terms.InspectionHours != 72 ||
		d.Split.SellerNetMinor != 2_487_500 || d.Split.PlatformMinor != 12_500 || d.Provider != "sandbox" || !strings.HasPrefix(d.ProviderRef, "sbx_") {
		t.Fatalf("created: %+v", d)
	}
	// Same reference and terms: the same escrow (idempotent); different terms: conflict.
	if again := must(t)(p.CreateEscrow(ctx, deal("deal-1", 2_500_000))); again.ID != d.ID {
		t.Fatal("re-create made a second escrow")
	}
	if _, err := p.CreateEscrow(ctx, deal("deal-1", 2_600_000)); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting re-create: %v", err)
	}
	// Out-of-order moves are refused and change nothing.
	if _, err := p.Release(ctx, d.ID, "ops", ""); !errors.Is(err, ErrState) {
		t.Fatalf("release before funding: %v", err)
	}
	if _, err := p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "farmer-ann", Kind: MilestoneShipped}); !errors.Is(err, ErrState) {
		t.Fatalf("ship before funding: %v", err)
	}
	if _, err := p.MarkFunded(ctx, d.ID, Funding{Actor: "ops", AmountMinor: 100}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("partial funding: %v", err)
	}
	d = must(t)(p.MarkFunded(ctx, d.ID, Funding{Actor: "ops", Ref: "wire-778", AmountMinor: 2_500_000, Currency: "USD"}))
	if d.Status != StatusFunded || d.FundedAt == nil {
		t.Fatalf("funded: %+v", d)
	}
	d = must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "farmer-ann", Kind: MilestoneShipped, Ref: "BL-2026-001"}))
	d = must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "buyer-co", Kind: MilestoneDelivered}))
	if d.Status != StatusInInspection || d.InspectBy == nil || !d.InspectBy.Equal(c.now().Add(72*time.Hour)) {
		t.Fatalf("delivered: %+v", d)
	}
	if _, err := p.Release(ctx, d.ID, "ops", ""); !errors.Is(err, ErrState) {
		t.Fatalf("release during inspection: %v", err)
	}
	d = must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "inspector", Kind: MilestoneInspection, Passed: true, Ref: "sha256-abc"}))
	if d.Status != StatusApproved {
		t.Fatalf("inspected: %s", d.Status)
	}
	d = must(t)(p.Release(ctx, d.ID, "ops", "goods accepted"))
	if d.Status != StatusReleased || d.ClosedAt == nil {
		t.Fatalf("released: %+v", d)
	}
	for _, f := range []func() (Deal, error){
		func() (Deal, error) { return p.OpenDispute(ctx, d.ID, "buyer-co", "too late") },
		func() (Deal, error) { return p.Release(ctx, d.ID, "ops", "") },
	} {
		if _, err := f(); !errors.Is(err, ErrState) {
			t.Fatalf("change after release: %v", err)
		}
	}
	got := must(t)(p.Status(ctx, d.ID))
	if got.Status != StatusReleased || got.Version != 6 || len(got.Milestones) != 3 {
		t.Fatalf("status: %+v", got)
	}
	evs, ok, err := st.Events(ctx, d.ID)
	if err != nil || !ok {
		t.Fatalf("events: ok=%v err=%v", ok, err)
	}
	var types []string
	for _, e := range evs {
		types = append(types, e.Type+":"+string(e.To))
	}
	want := "create:pending_funding fund:funded milestone:in_transit milestone:in_inspection milestone:approved release:released"
	if strings.Join(types, " ") != want {
		t.Fatalf("audit: %s", strings.Join(types, " "))
	}
	last := evs[len(evs)-1]
	raw, _ := json.Marshal(last.Data["payouts"])
	var payouts []Payout
	if err := json.Unmarshal(raw, &payouts); err != nil || len(payouts) != 1 || last.Actor != "ops" ||
		len(payouts[0].Lines) != 2 ||
		payouts[0].Lines[0] != (FeeAmount{Party: "farmer-ann", Kind: "seller_payout", Minor: 2_487_500}) ||
		payouts[0].Lines[1] != (FeeAmount{Party: "farmexc", Kind: "platform", PaidBy: "seller", Minor: 12_500}) {
		t.Fatalf("release event: %s", raw)
	}
	if got.Totals != (Totals{ReleasedGoodsMinor: 2_500_000, ToSellerMinor: 2_487_500, PlatformMinor: 12_500}) {
		t.Fatalf("totals: %+v", got.Totals)
	}
	if _, _, err := st.Events(ctx, "esc_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if l, err := st.List(ctx, StatusReleased, 10); err != nil || len(l) != 1 {
		t.Fatalf("list: %v %d", err, len(l))
	}
}

func TestSandboxLifecycle(t *testing.T) { runLifecycle(t, NewMemoryStore()) }

func TestInspectionWindowAndMilestones(t *testing.T) {
	ctx := context.Background()
	c := newClock()
	p := newSandbox(t, NewMemoryStore(), c)
	req := deal("deal-2", 100_000)
	req.Terms.InspectionHours = 24
	req.Terms.RequiredMilestones = []string{"phytosanitary_certificate"}
	d := must(t)(p.CreateEscrow(ctx, req))
	must(t)(p.MarkFunded(ctx, d.ID, Funding{Actor: "ops"}))
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "farmer-ann", Kind: MilestoneDelivered}))
	c.add(25 * time.Hour) // window over, buyer silent
	if _, err := p.Release(ctx, d.ID, "system", ""); !errors.Is(err, ErrState) || !strings.Contains(err.Error(), "phytosanitary_certificate") {
		t.Fatalf("release without required milestone: %v", err)
	}
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "farmer-ann", Kind: "phytosanitary_certificate", Ref: "PC-12"}))
	if _, err := p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "farmer-ann", Kind: "phytosanitary_certificate"}); !errors.Is(err, ErrState) {
		t.Fatalf("milestone twice: %v", err)
	}
	d = must(t)(p.Release(ctx, d.ID, "system", ""))
	if d.Status != StatusReleased {
		t.Fatal(d.Status)
	}
	// Without RequireInspection, delivery alone allows release.
	req = deal("deal-3", 100_000)
	req.Terms.RequireInspection = false
	d = must(t)(p.CreateEscrow(ctx, req))
	must(t)(p.MarkFunded(ctx, d.ID, Funding{Actor: "ops"}))
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "farmer-ann", Kind: MilestoneDelivered}))
	if d = must(t)(p.Release(ctx, d.ID, "ops", "")); d.Status != StatusReleased {
		t.Fatal(d.Status)
	}
}

func TestDisputesRefundsAndCancel(t *testing.T) {
	ctx := context.Background()
	c := newClock()
	p := newSandbox(t, NewMemoryStore(), c)
	// Failed inspection opens a dispute; operator refunds.
	d := must(t)(p.CreateEscrow(ctx, deal("d-fail", 50_000)))
	must(t)(p.MarkFunded(ctx, d.ID, Funding{Actor: "ops"}))
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "x", Kind: MilestoneDelivered}))
	if _, err := p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "buyer-co", Kind: MilestoneInspection}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("failed inspection without note: %v", err)
	}
	d = must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "buyer-co", Kind: MilestoneInspection, Note: "12% bruised"}))
	if d.Status != StatusDisputed || d.Dispute != "inspection failed: 12% bruised" {
		t.Fatalf("%+v", d)
	}
	if _, err := p.ResolveDispute(ctx, d.ID, "ops", Resolution{Outcome: "split", Note: "half"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad outcome: %v", err)
	}
	d = must(t)(p.ResolveDispute(ctx, d.ID, "ops", Resolution{Outcome: "refund", Note: "lab confirmed"}))
	if d.Status != StatusRefunded || d.Resolution != "refund: lab confirmed" {
		t.Fatalf("%+v", d)
	}
	// Dispute before delivery can only be refunded.
	d = must(t)(p.CreateEscrow(ctx, deal("d-transit", 50_000)))
	must(t)(p.MarkFunded(ctx, d.ID, Funding{Actor: "ops"}))
	must(t)(p.OpenDispute(ctx, d.ID, "buyer-co", "truck lost"))
	if _, err := p.ResolveDispute(ctx, d.ID, "ops", Resolution{Outcome: "release", Note: "pay anyway"}); !errors.Is(err, ErrState) {
		t.Fatalf("release undelivered: %v", err)
	}
	if _, err := p.OpenDispute(ctx, d.ID, "buyer-co", "x"); !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrState) {
		t.Fatalf("short reason: %v", err)
	}
	// Cancel only before funding.
	d = must(t)(p.CreateEscrow(ctx, deal("d-cancel", 50_000)))
	if _, err := p.Cancel(ctx, d.ID, "ops", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cancel without reason: %v", err)
	}
	if d = must(t)(p.Cancel(ctx, d.ID, "ops", "buyer withdrew")); d.Status != StatusCancelled {
		t.Fatal(d.Status)
	}
	if _, err := p.MarkFunded(ctx, d.ID, Funding{Actor: "ops"}); !errors.Is(err, ErrState) {
		t.Fatalf("fund cancelled: %v", err)
	}
	if _, err := p.Status(ctx, "esc_nope"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestCreateValidation(t *testing.T) {
	p := newSandbox(t, NewMemoryStore(), newClock())
	for name, mod := range map[string]func(*CreateRequest){
		"kind":       func(r *CreateRequest) { r.Reference.Kind = "loan" },
		"deal id":    func(r *CreateRequest) { r.Reference.DealID = "<script>" },
		"same party": func(r *CreateRequest) { r.Seller = r.Buyer },
		"buyer":      func(r *CreateRequest) { r.Buyer = "X" },
		"currency":   func(r *CreateRequest) { r.Currency = "XRP" },
		"amount":     func(r *CreateRequest) { r.AmountMinor = -5 },
		"hours":      func(r *CreateRequest) { r.Terms.InspectionHours = 1000 },
		"spec":       func(r *CreateRequest) { r.Terms.QualitySpec = "a\nb" },
		"incoterm":   func(r *CreateRequest) { r.Terms.Incoterm = "XYZ" },
		"milestone":  func(r *CreateRequest) { r.Terms.RequiredMilestones = []string{"shipped"} },
		"no actor":   func(r *CreateRequest) { r.Actor = "" },
	} {
		req := deal("v-1", 1000)
		mod(&req)
		if _, err := p.CreateEscrow(context.Background(), req); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: want ErrInvalid, got %v", name, err)
		}
	}
}

func TestAuditChainDetectsTampering(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	p := newSandbox(t, st, newClock())
	d := must(t)(p.CreateEscrow(ctx, deal("chain", 1000)))
	must(t)(p.MarkFunded(ctx, d.ID, Funding{Actor: "ops"}))
	must(t)(p.OpenDispute(ctx, d.ID, "buyer-co", "never arrived"))
	x := st.deals[d.ID]
	if err := VerifyChain(x.bodies, x.hashes); err != nil {
		t.Fatal(err)
	}
	x.bodies[1] = strings.Replace(x.bodies[1], `"actor":"ops"`, `"actor":"eve"`, 1)
	if err := VerifyChain(x.bodies, x.hashes); err == nil {
		t.Fatal("edited entry not detected")
	}
	if _, ok, _ := st.Events(ctx, d.ID); ok {
		t.Fatal("Events reported a broken chain as verified")
	}
	x.bodies, x.hashes = []string{x.bodies[0], x.bodies[2]}, []string{x.hashes[0], x.hashes[2]}
	if err := VerifyChain(x.bodies, x.hashes); err == nil {
		t.Fatal("deleted entry not detected")
	}
}

func TestFromEnv(t *testing.T) {
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	c, err := FromEnv(env(nil))
	if err != nil || c.Provider != "sandbox" || c.Fees != DefaultFeePolicy || c.WebhookSecret != nil {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	c, err = FromEnv(env(map[string]string{"FARMEXC_ESCROW_PROVIDER": "sandbox", "FARMEXC_ESCROW_PLATFORM_FEE_BPS": "75",
		"FARMEXC_ESCROW_PLATFORM_FEE_BUYER_SHARE_PCT": "50", "FARMEXC_ESCROW_WEBHOOK_SECRET": strings.Repeat("s", 32),
		"FARMEXC_ESCROW_PROVIDER_FEE_BPS": "30", "FARMEXC_ESCROW_PROVIDER_FEE_FIXED_MINOR": "25", "FARMEXC_ESCROW_PROVIDER_FEE_PAID_BY": "buyer",
		"FARMEXC_FARMER_FREE_UNTIL": "2027-12-31"}))
	want := FeePolicy{Bps: 75, BuyerSharePct: 50, Provider: ProviderFee{Bps: 30, FixedMinor: 25, PaidBy: PaidByBuyer},
		FarmerFreeUntil: time.Date(2027, 12, 31, 0, 0, 0, 0, time.UTC)}
	if err != nil || c.Fees != want || len(c.WebhookSecret) != 32 {
		t.Fatalf("set: %+v %v", c, err)
	}
	for _, bad := range []map[string]string{
		{"FARMEXC_ESCROW_PROVIDER": "tazapay"},
		{"FARMEXC_ESCROW_PROVIDER": "stripe"},
		{"FARMEXC_ESCROW_PLATFORM_FEE_BPS": "abc"},
		{"FARMEXC_ESCROW_PLATFORM_FEE_BPS": "5000"},
		{"FARMEXC_ESCROW_PLATFORM_FEE_BUYER_SHARE_PCT": "-1"},
		{"FARMEXC_ESCROW_PROVIDER_FEE_BPS": "1001"},
		{"FARMEXC_ESCROW_PROVIDER_FEE_PAID_BY": "nobody"},
		{"FARMEXC_FARMER_FREE_UNTIL": "next year"},
		{"FARMEXC_ESCROW_WEBHOOK_SECRET": "short"},
	} {
		if _, err := FromEnv(env(bad)); err == nil {
			t.Fatalf("%v accepted", bad)
		}
	}
	// Error text never echoes the secret.
	_, err = FromEnv(env(map[string]string{"FARMEXC_ESCROW_WEBHOOK_SECRET": "hunter2"}))
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatal("secret in error")
	}
}

func webhook(t *testing.T, h *Webhooks, secret []byte, at time.Time, ev WebhookEvent) (WebhookResult, error) {
	t.Helper()
	body, _ := json.Marshal(ev)
	hdr := http.Header{}
	hdr.Set(SignatureHeader, Sign(secret, at, body))
	return h.Handle(context.Background(), "sandbox", hdr, body)
}

func TestWebhooks(t *testing.T) {
	ctx := context.Background()
	c := newClock()
	st := NewMemoryStore()
	secret := []byte(strings.Repeat("w", 40))
	layer := Build(Config{Provider: "sandbox", Fees: DefaultFeePolicy, WebhookSecret: secret}, &Records{Store: st, Now: c.now, Log: quiet()})
	p, h := layer.Provider, layer.Webhooks
	d := must(t)(p.CreateEscrow(ctx, deal("wh-1", 300_000)))

	// Provider reports funding (by its own reference) → applied once.
	res, err := webhook(t, h, secret, c.now(), WebhookEvent{ID: "evt_1", Type: WebhookFunded, ProviderRef: d.ProviderRef,
		AmountMinor: 300_000, Currency: "USD", FundingRef: "pay_9"})
	if err != nil || res.Outcome != "applied" || res.EscrowID != d.ID || res.Duplicate {
		t.Fatalf("funded: %+v %v", res, err)
	}
	if got := must(t)(p.Status(ctx, d.ID)); got.Status != StatusFunded || got.FundingRef != "pay_9" {
		t.Fatalf("%+v", got)
	}
	// Replayed event → duplicate, nothing changes.
	res, err = webhook(t, h, secret, c.now(), WebhookEvent{ID: "evt_1", Type: WebhookFunded, ProviderRef: d.ProviderRef})
	if err != nil || !res.Duplicate {
		t.Fatalf("replay: %+v %v", res, err)
	}
	// Bad signature, wrong secret, stale or future timestamp, missing header → rejected.
	body, _ := json.Marshal(WebhookEvent{ID: "evt_2", Type: WebhookShipped, EscrowID: d.ID})
	for name, hdr := range map[string]string{
		"wrong secret": Sign([]byte(strings.Repeat("x", 40)), c.now(), body),
		"stale":        Sign(secret, c.now().Add(-6*time.Minute), body),
		"future":       Sign(secret, c.now().Add(6*time.Minute), body),
		"garbage":      "t=abc,v1=00",
		"missing":      "",
		"other body":   Sign(secret, c.now(), []byte(`{"id":"evt_2","type":"released"}`)),
	} {
		hh := http.Header{}
		if hdr != "" {
			hh.Set(SignatureHeader, hdr)
		}
		if _, err := h.Handle(ctx, "sandbox", hh, body); !errors.Is(err, ErrSignature) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if got := must(t)(p.Status(ctx, d.ID)); got.Status != StatusFunded {
		t.Fatal("rejected webhook changed the escrow")
	}
	// Unknown provider, unparseable body, unknown event type.
	if _, err := h.Handle(ctx, "tazapay", http.Header{}, body); !errors.Is(err, ErrUnknownProvider) {
		t.Fatal(err)
	}
	bad := []byte(`{"id":"evt_3","nope":1}`)
	hh := http.Header{}
	hh.Set(SignatureHeader, Sign(secret, c.now(), bad))
	if _, err := h.Handle(ctx, "sandbox", hh, bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad body: %v", err)
	}
	if res, err := webhook(t, h, secret, c.now(), WebhookEvent{ID: "evt_4", Type: "teleported", EscrowID: d.ID}); err != nil ||
		!strings.HasPrefix(res.Outcome, "ignored") {
		t.Fatalf("unknown type: %+v %v", res, err)
	}
	// Event the status machine refuses (release while funded) → recorded as ignored, no change.
	res, err = webhook(t, h, secret, c.now(), WebhookEvent{ID: "evt_5", Type: WebhookReleased, EscrowID: d.ID})
	if err != nil || !strings.HasPrefix(res.Outcome, "ignored: ") {
		t.Fatalf("refused: %+v %v", res, err)
	}
	// Unknown escrow → ignored.
	if res, err := webhook(t, h, secret, c.now(), WebhookEvent{ID: "evt_6", Type: WebhookShipped, EscrowID: "esc_none"}); err != nil ||
		res.Outcome != "ignored: unknown escrow" {
		t.Fatalf("unknown escrow: %+v %v", res, err)
	}
	// Full provider-driven path to release.
	for i, typ := range []string{WebhookShipped, WebhookDelivered, WebhookInspectionPassed, WebhookReleased} {
		res, err := webhook(t, h, secret, c.now(), WebhookEvent{ID: "evt_p" + string(rune('a'+i)), Type: typ, EscrowID: d.ID})
		if err != nil || res.Outcome != "applied" {
			t.Fatalf("%s: %+v %v", typ, res, err)
		}
	}
	got := must(t)(p.Status(ctx, d.ID))
	if got.Status != StatusReleased {
		t.Fatal(got.Status)
	}
	evs, ok, _ := st.Events(ctx, d.ID)
	if !ok || evs[len(evs)-1].Source != SourceWebhook || evs[len(evs)-1].Actor != "provider:sandbox" {
		t.Fatalf("audit: %+v", evs[len(evs)-1])
	}
	if n := len(st.Webhooks()); n != 8 {
		t.Fatalf("recorded webhooks: %d", n)
	}
	for _, w := range st.Webhooks() {
		if len(w.BodySHA256) != 64 {
			t.Fatalf("receipt: %+v", w)
		}
	}
	// Webhooks off when no secret is configured.
	off := Build(Config{Provider: "sandbox", Fees: DefaultFeePolicy}, &Records{Store: st, Now: c.now, Log: quiet()}).Webhooks
	if _, err := webhook(t, off, nil, c.now(), WebhookEvent{ID: "evt_9", Type: WebhookShipped}); !errors.Is(err, ErrWebhookOff) {
		t.Fatalf("off: %v", err)
	}
}

func TestConcurrentActionsApplyOnce(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	p := newSandbox(t, st, newClock())
	d := must(t)(p.CreateEscrow(ctx, deal("race", 1000)))
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := p.MarkFunded(ctx, d.ID, Funding{Actor: "ops"}); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	evs, _, _ := st.Events(ctx, d.ID)
	if ok != 1 || len(evs) != 2 {
		t.Fatalf("funded %d times, %d events", ok, len(evs))
	}
}
