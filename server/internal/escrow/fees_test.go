package escrow

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// conserved checks the split's invariant: the buyer funds the seller's net plus every fee the
// buyer or the seller pays (a provider fee FarmExc absorbs is outside the escrow).
func conserved(t *testing.T, name string, s Split) {
	t.Helper()
	var fees int64
	for _, f := range s.Fees {
		if f.PaidBy != PaidByPlatform {
			fees += f.Minor
		}
	}
	if s.BuyerPaysMinor != s.SellerNetMinor+fees {
		t.Fatalf("%s: money not conserved: %+v", name, s)
	}
	if s.PlatformMinor != s.BuyerFeeMinor+s.SellerFeeMinor {
		t.Fatalf("%s: platform fee parts: %+v", name, s)
	}
}

func TestSplitSidesProviderAndWaiver(t *testing.T) {
	at := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		policy FeePolicy
		kind   string
		want   Split // only the summary fields are compared
	}{
		{"seller pays by default", DefaultFeePolicy, "direct",
			Split{SellerFeeMinor: 5_000, PlatformMinor: 5_000, BuyerPaysMinor: 1_000_000, SellerNetMinor: 995_000, PlatformNetMinor: 5_000}},
		{"split 50/50 between sides", FeePolicy{Bps: 100, BuyerSharePct: 50}, "direct",
			Split{BuyerFeeMinor: 5_000, SellerFeeMinor: 5_000, PlatformMinor: 10_000, BuyerPaysMinor: 1_005_000, SellerNetMinor: 995_000, PlatformNetMinor: 10_000}},
		{"provider fee absorbed by FarmExc", FeePolicy{Bps: 50, Provider: ProviderFee{Bps: 30, FixedMinor: 100, PaidBy: PaidByPlatform}}, "direct",
			Split{SellerFeeMinor: 5_000, PlatformMinor: 5_000, ProviderFeeMinor: 3_100, ProviderFeePaidBy: "platform", BuyerPaysMinor: 1_000_000, SellerNetMinor: 995_000, PlatformNetMinor: 1_900}},
		{"provider fee passed to the buyer", FeePolicy{Bps: 50, Provider: ProviderFee{Bps: 30, PaidBy: PaidByBuyer}}, "direct",
			Split{SellerFeeMinor: 5_000, PlatformMinor: 5_000, ProviderFeeMinor: 3_000, ProviderFeePaidBy: "buyer", BuyerPaysMinor: 1_003_000, SellerNetMinor: 995_000, PlatformNetMinor: 5_000}},
		{"provider fee from the seller", FeePolicy{Bps: 50, Provider: ProviderFee{Bps: 30, PaidBy: PaidBySeller}}, "direct",
			Split{SellerFeeMinor: 5_000, PlatformMinor: 5_000, ProviderFeeMinor: 3_000, ProviderFeePaidBy: "seller", BuyerPaysMinor: 1_000_000, SellerNetMinor: 992_000, PlatformNetMinor: 5_000}},
		{"farmer waiver on rescue sale (no end date)", DefaultFeePolicy, "rescue_sale",
			Split{WaivedMinor: 5_000, Waiver: WaiverFarmerFirstYear, BuyerPaysMinor: 1_000_000, SellerNetMinor: 1_000_000}},
		{"waiver keeps the buyer's share", FeePolicy{Bps: 100, BuyerSharePct: 50}, "rescue_sale",
			Split{BuyerFeeMinor: 5_000, PlatformMinor: 5_000, WaivedMinor: 5_000, Waiver: WaiverFarmerFirstYear, BuyerPaysMinor: 1_005_000, SellerNetMinor: 1_000_000, PlatformNetMinor: 5_000}},
		{"waiver still on before its end", FeePolicy{Bps: 50, FarmerFreeUntil: at.Add(time.Hour)}, "rescue_sale",
			Split{WaivedMinor: 5_000, Waiver: WaiverFarmerFirstYear, BuyerPaysMinor: 1_000_000, SellerNetMinor: 1_000_000}},
		{"waiver over after its end", FeePolicy{Bps: 50, FarmerFreeUntil: at}, "rescue_sale",
			Split{SellerFeeMinor: 5_000, PlatformMinor: 5_000, BuyerPaysMinor: 1_000_000, SellerNetMinor: 995_000, PlatformNetMinor: 5_000}},
		{"no waiver outside rescue sales", DefaultFeePolicy, "tender_award",
			Split{SellerFeeMinor: 5_000, PlatformMinor: 5_000, BuyerPaysMinor: 1_000_000, SellerNetMinor: 995_000, PlatformNetMinor: 5_000}},
	}
	for _, c := range cases {
		s, err := ComputeSplit(1_000_000, c.policy, QuoteOptions{Kind: c.kind, At: at})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		conserved(t, c.name, s)
		got := s
		got.GrossMinor, got.Fees, got.ProviderFeePaidBy = 0, nil, c.want.ProviderFeePaidBy
		if s.ProviderFeeMinor > 0 && s.ProviderFeePaidBy != c.want.ProviderFeePaidBy {
			t.Fatalf("%s: provider paid by %q", c.name, s.ProviderFeePaidBy)
		}
		if got.BuyerFeeMinor != c.want.BuyerFeeMinor || got.SellerFeeMinor != c.want.SellerFeeMinor || got.PlatformMinor != c.want.PlatformMinor ||
			got.WaivedMinor != c.want.WaivedMinor || got.Waiver != c.want.Waiver || got.ProviderFeeMinor != c.want.ProviderFeeMinor ||
			got.BuyerPaysMinor != c.want.BuyerPaysMinor || got.SellerNetMinor != c.want.SellerNetMinor || got.PlatformNetMinor != c.want.PlatformNetMinor {
			t.Fatalf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
	// The provider and FarmExc lines are kept apart.
	s, _ := ComputeSplit(1_000_000, FeePolicy{Bps: 50, Provider: ProviderFee{Bps: 30, PaidBy: PaidByBuyer}}, QuoteOptions{})
	if len(s.Fees) != 2 || s.Fees[0].Party != PlatformParty || s.Fees[1] != (FeeAmount{Party: ProviderParty, Kind: KindProvider, PaidBy: PaidByBuyer, Minor: 3_000}) {
		t.Fatalf("lines: %+v", s.Fees)
	}
	// Extra lines may not pose as the platform or the provider.
	for _, l := range []FeeLine{{Party: "provider", Kind: "x", PaidBy: "buyer"}, {Party: "lab-co", Kind: "platform", PaidBy: "buyer"}} {
		if _, err := ComputeSplit(1_000, DefaultFeePolicy, QuoteOptions{Extra: []FeeLine{l}}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v accepted", l)
		}
	}
}

func TestScale(t *testing.T) {
	if scale(MaxAmountMinor, MaxAmountMinor-1, MaxAmountMinor) != MaxAmountMinor-1 || scale(5, 1, 2) != 3 || scale(5, 1, 3) != 2 ||
		scale(7, 0, 9) != 0 || scale(7, 9, 9) != 7 {
		t.Fatal("scale")
	}
}

// TestPayoutsAddUp: however a deal is cut into partial releases and a final release or refund,
// the payouts move exactly what the buyer funded, and the fees on refunded goods fall away
// except the provider's.
func TestPayoutsAddUp(t *testing.T) {
	policies := []FeePolicy{
		DefaultFeePolicy,
		{Bps: 75, BuyerSharePct: 33, Provider: ProviderFee{Bps: 29, FixedMinor: 30, PaidBy: PaidByBuyer}},
		{Bps: 120, BuyerSharePct: 50, Provider: ProviderFee{Bps: 40, PaidBy: PaidBySeller}},
		{Bps: 90, BuyerSharePct: 100, Provider: ProviderFee{Bps: 25, FixedMinor: 7, PaidBy: PaidByPlatform}},
	}
	extra := []FeeLine{{Party: "sgs-lab", Kind: "inspection", Bps: 15, FixedMinor: 99, PaidBy: PaidBySeller},
		{Party: "truck-co", Kind: "logistics", Bps: 210, PaidBy: PaidByBuyer}}
	for pi, pol := range policies {
		for _, gross := range []int64{1_001, 77_777, 1_000_000, 9_999_999_999} {
			s, err := ComputeSplit(gross, pol, QuoteOptions{Extra: extra})
			if err != nil {
				t.Fatal(err)
			}
			for _, cuts := range [][]int64{{gross}, {gross / 3, gross / 3}, {1, gross / 7, gross / 2}} {
				for _, endRefund := range []bool{false, true} {
					var tot Totals
					tot.HeldMinor = s.BuyerPaysMinor
					var all []Payout
					for _, g := range cuts {
						if tot.Done()+g >= gross && len(cuts) > 1 {
							break
						}
						p, err := PayoutFor(s, PayoutRelease, tot.Done(), g)
						if err != nil {
							t.Fatal(err)
						}
						tot.Add(p)
						all = append(all, p)
					}
					if left := gross - tot.Done(); left > 0 {
						kind := PayoutRelease
						if endRefund {
							kind = PayoutRefund
						}
						p, err := PayoutFor(s, kind, tot.Done(), left)
						if err != nil {
							t.Fatal(err)
						}
						tot.Add(p)
						all = append(all, p)
					}
					if tot.HeldMinor != 0 || tot.Done() != gross {
						t.Fatalf("policy %d gross %d cuts %v refund %v: held %d done %d", pi, gross, cuts, endRefund, tot.HeldMinor, tot.Done())
					}
					// Each payout's lines add up to what left escrow (plus absorbed provider fees).
					for _, p := range all {
						var out int64
						for _, l := range p.Lines {
							if !(l.Kind == KindProvider && l.PaidBy == PaidByPlatform) {
								out += l.Minor
							}
						}
						if out != p.FromEscrow {
							t.Fatalf("policy %d gross %d: lines %d ≠ from escrow %d: %+v", pi, gross, out, p.FromEscrow, p)
						}
						if p.Kind == PayoutRefund && p.PlatformMinor != 0 {
							t.Fatalf("platform fee on a refund: %+v", p)
						}
					}
					if !endRefund && (tot.ToSellerMinor != s.SellerNetMinor || tot.PlatformMinor != s.PlatformMinor || tot.ProviderMinor != s.ProviderFeeMinor) {
						t.Fatalf("policy %d gross %d cuts %v: released in parts %+v ≠ split %+v", pi, gross, cuts, tot, s)
					}
				}
			}
		}
	}
	if _, err := PayoutFor(Split{GrossMinor: 10}, PayoutRelease, 5, 6); !errors.Is(err, ErrInvalid) {
		t.Fatal("over-release accepted")
	}
	if _, err := PayoutFor(Split{GrossMinor: 10}, "split", 0, 1); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad kind accepted")
	}
}

func TestRefundKeepsOnlyProviderFee(t *testing.T) {
	s, _ := ComputeSplit(1_000_000, FeePolicy{Bps: 100, BuyerSharePct: 50, Provider: ProviderFee{Bps: 30, PaidBy: PaidByBuyer}}, QuoteOptions{})
	p, err := PayoutFor(s, PayoutRefund, 0, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	// Buyer funded 1,000,000 + 5,000 platform + 3,000 provider; gets all back but the provider's 3,000.
	if p.ToBuyerMinor != 1_005_000 || p.ProviderMinor != 3_000 || p.PlatformMinor != 0 || p.ToSellerMinor != 0 || p.FromEscrow != 1_008_000 {
		t.Fatalf("%+v", p)
	}
	// Provider fee paid by the seller: on a refund the seller pays nothing; FarmExc absorbs it.
	s, _ = ComputeSplit(1_000_000, FeePolicy{Bps: 100, Provider: ProviderFee{Bps: 30, PaidBy: PaidBySeller}}, QuoteOptions{})
	p, _ = PayoutFor(s, PayoutRefund, 0, 1_000_000)
	if p.ToBuyerMinor != 1_000_000 || len(p.Lines) != 2 || p.Lines[1] != (FeeAmount{Party: ProviderParty, Kind: KindProvider, PaidBy: PaidByPlatform, Minor: 3_000}) {
		t.Fatalf("%+v", p)
	}
}

func fundedDeal(t *testing.T, p *Sandbox, id string, amt int64) Deal {
	t.Helper()
	ctx := context.Background()
	d := must(t)(p.CreateEscrow(ctx, deal(id, amt)))
	return must(t)(p.MarkFunded(ctx, d.ID, Funding{Actor: "ops"}))
}

func TestPartialReleaseSettleAndRefund(t *testing.T) {
	ctx := context.Background()
	c := newClock()
	p := newSandbox(t, NewMemoryStore(), c)

	// Tranches: 30% at shipment, the rest after inspection.
	d := fundedDeal(t, p, "pr-1", 1_000_000)
	if d.Totals.HeldMinor != 1_000_000 {
		t.Fatalf("held after funding: %+v", d.Totals)
	}
	for _, bad := range []int64{0, -5, 1_000_000, 1_000_001} {
		if _, err := p.PartialRelease(ctx, d.ID, "ops", bad, ""); !errors.Is(err, ErrInvalid) {
			t.Fatalf("partial %d: %v", bad, err)
		}
	}
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "farmer-ann", Kind: MilestoneShipped}))
	d = must(t)(p.PartialRelease(ctx, d.ID, "ops", 300_000, "advance against bill of lading"))
	if d.Status != StatusInTransit || d.Totals.ReleasedGoodsMinor != 300_000 || d.Totals.ToSellerMinor != 298_500 ||
		d.Totals.PlatformMinor != 1_500 || d.Totals.HeldMinor != 700_000 || len(d.Payouts) != 1 || d.Payouts[0].Lines[0].Party != "farmer-ann" {
		t.Fatalf("after partial: %+v %+v", d.Status, d.Totals)
	}
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "x", Kind: MilestoneDelivered}))
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "buyer-co", Kind: MilestoneInspection, Passed: true}))
	if _, err := p.R.Apply(ctx, d.ID, Action{Type: ActRelease, Actor: "provider:x", AmountMinor: 1_000_000}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("release of the wrong amount: %v", err)
	}
	d = must(t)(p.Release(ctx, d.ID, "ops", ""))
	if d.Status != StatusReleased || d.Totals != (Totals{ReleasedGoodsMinor: 1_000_000, ToSellerMinor: 995_000, PlatformMinor: 5_000}) {
		t.Fatalf("after release: %+v %+v", d.Status, d.Totals)
	}

	// Agreed refund: no platform fee.
	d = fundedDeal(t, p, "rf-1", 400_000)
	if _, err := p.Refund(ctx, d.ID, "ops", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("refund without reason: %v", err)
	}
	d = must(t)(p.Refund(ctx, d.ID, "ops", "buyer and seller agreed to cancel"))
	if d.Status != StatusRefunded || d.Totals != (Totals{RefundedGoodsMinor: 400_000, ToBuyerMinor: 400_000}) || d.Resolution != "refund: buyer and seller agreed to cancel" {
		t.Fatalf("agreed refund: %+v %+v", d.Status, d.Totals)
	}
	// Partial release, then the rest refunded: settled.
	d = fundedDeal(t, p, "rf-2", 400_000)
	must(t)(p.PartialRelease(ctx, d.ID, "ops", 100_000, ""))
	d = must(t)(p.Refund(ctx, d.ID, "ops", "second lot never shipped"))
	if d.Status != StatusSettled || d.Totals.ToSellerMinor != 99_500 || d.Totals.ToBuyerMinor != 300_000 || d.Totals.PlatformMinor != 500 || d.Totals.HeldMinor != 0 {
		t.Fatalf("partial then refund: %+v %+v", d.Status, d.Totals)
	}

	// Dispute settled 60/40.
	d = fundedDeal(t, p, "st-1", 500_000)
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "x", Kind: MilestoneDelivered}))
	if _, err := p.ResolveDispute(ctx, d.ID, "ops", Resolution{Outcome: OutcomeSettle, SellerMinor: 300_000, Note: "not disputed"}); !errors.Is(err, ErrState) {
		t.Fatalf("settle without dispute: %v", err)
	}
	must(t)(p.OpenDispute(ctx, d.ID, "buyer-co", "20% rotten"))
	for _, bad := range []int64{0, 500_000, 600_000} {
		if _, err := p.ResolveDispute(ctx, d.ID, "ops", Resolution{Outcome: OutcomeSettle, SellerMinor: bad, Note: "x x"}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("settle %d: %v", bad, err)
		}
	}
	d = must(t)(p.ResolveDispute(ctx, d.ID, "ops", Resolution{Outcome: OutcomeSettle, SellerMinor: 300_000, Note: "60% of the load usable"}))
	if d.Status != StatusSettled || len(d.Payouts) != 2 || d.Totals.ToSellerMinor != 298_500 || d.Totals.ToBuyerMinor != 200_000 ||
		d.Totals.PlatformMinor != 1_500 || d.Totals.HeldMinor != 0 || d.Resolution != "settle: 60% of the load usable" {
		t.Fatalf("settled: %+v %+v", d.Status, d.Totals)
	}
	evs, ok, _ := p.R.Store.Events(ctx, d.ID)
	if !ok || evs[len(evs)-1].Type != ActResolve || evs[len(evs)-1].To != StatusSettled {
		t.Fatalf("audit: %+v", evs[len(evs)-1])
	}
	// Final statuses take nothing more; cancel stays for unfunded escrows only.
	if _, err := p.PartialRelease(ctx, d.ID, "ops", 1, ""); !errors.Is(err, ErrState) {
		t.Fatalf("after settle: %v", err)
	}
	u := must(t)(p.CreateEscrow(ctx, deal("cx-1", 1_000)))
	if _, err := p.Refund(ctx, u.ID, "ops", "never funded"); !errors.Is(err, ErrState) {
		t.Fatalf("refund unfunded: %v", err)
	}
	if u = must(t)(p.Cancel(ctx, u.ID, "ops", "buyer withdrew")); u.Status != StatusCancelled || len(u.Payouts) != 0 || u.Totals != (Totals{}) {
		t.Fatalf("cancel: %+v", u)
	}
}

func TestWebhooksPartialSettleRefundAndFees(t *testing.T) {
	ctx := context.Background()
	c := newClock()
	secret := []byte(strings.Repeat("w", 40))
	pol := FeePolicy{Bps: 50, Provider: ProviderFee{Bps: 30, PaidBy: PaidByBuyer}}
	layer := Build(Config{Provider: "sandbox", Fees: pol, WebhookSecret: secret}, &Records{Store: NewMemoryStore(), Now: c.now, Log: quiet()})
	p, h := layer.Provider, layer.Webhooks
	send := func(ev WebhookEvent) WebhookResult {
		t.Helper()
		res, err := webhook(t, h, secret, c.now(), ev)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	d := must(t)(p.CreateEscrow(ctx, deal("wh-fee", 1_000_000)))
	if d.Split.BuyerPaysMinor != 1_003_000 || d.Split.ProviderFeeMinor != 3_000 {
		t.Fatalf("split: %+v", d.Split)
	}
	// The provider's own fee must match the quote, or funding is not applied.
	if r := send(WebhookEvent{ID: "f1", Type: WebhookFunded, EscrowID: d.ID, AmountMinor: 1_003_000, ProviderFeeMinor: 2_900}); !strings.HasPrefix(r.Outcome, "ignored") {
		t.Fatalf("fee mismatch: %+v", r)
	}
	if r := send(WebhookEvent{ID: "f2", Type: WebhookFunded, EscrowID: d.ID, AmountMinor: 1_003_000, ProviderFeeMinor: 3_000}); r.Outcome != "applied" {
		t.Fatalf("funded: %+v", r)
	}
	if r := send(WebhookEvent{ID: "p1", Type: WebhookPartialRelease, EscrowID: d.ID, AmountMinor: 250_000}); r.Outcome != "applied" {
		t.Fatalf("partial: %+v", r)
	}
	if r := send(WebhookEvent{ID: "r0", Type: WebhookReleased, EscrowID: d.ID, AmountMinor: 1_000_000}); !strings.HasPrefix(r.Outcome, "ignored") {
		t.Fatalf("release of more than held: %+v", r)
	}
	send(WebhookEvent{ID: "d1", Type: WebhookDisputed, EscrowID: d.ID, Note: "short weight"})
	if r := send(WebhookEvent{ID: "s1", Type: WebhookSettled, EscrowID: d.ID, AmountMinor: 500_000}); r.Outcome != "applied" {
		t.Fatalf("settled: %+v", r)
	}
	got := must(t)(p.Status(ctx, d.ID))
	// Released 750,000 goods: seller 746,250, platform 3,750, provider 2,250 (buyer paid);
	// refunded 250,000 goods: buyer gets 250,000 back, provider keeps its 750 on that part.
	if got.Status != StatusSettled || got.Totals != (Totals{ReleasedGoodsMinor: 750_000, RefundedGoodsMinor: 250_000, ToSellerMinor: 746_250,
		ToBuyerMinor: 250_000, PlatformMinor: 3_750, ProviderMinor: 3_000}) {
		t.Fatalf("after settle: %s %+v", got.Status, got.Totals)
	}

	// Refunded by the provider without a dispute (agreed cancellation of a funded deal).
	d = must(t)(p.CreateEscrow(ctx, deal("wh-refund", 200_000)))
	send(WebhookEvent{ID: "f3", Type: WebhookFunded, EscrowID: d.ID})
	if r := send(WebhookEvent{ID: "rf", Type: WebhookRefunded, EscrowID: d.ID}); r.Outcome != "applied" {
		t.Fatalf("refunded: %+v", r)
	}
	got = must(t)(p.Status(ctx, d.ID))
	if got.Status != StatusRefunded || got.Totals.ToBuyerMinor != 200_000 || got.Totals.PlatformMinor != 0 || got.Totals.ProviderMinor != 600 {
		t.Fatalf("refund: %s %+v", got.Status, got.Totals)
	}
}

// TestSettlementPreviewNumbers pins the numbers web/lib/fees.test.ts expects from previewSettlement.
func TestSettlementPreviewNumbers(t *testing.T) {
	s, _ := ComputeSplit(1_000_000, FeePolicy{Bps: 100, BuyerSharePct: 50, Provider: ProviderFee{Bps: 30, PaidBy: PaidByBuyer}}, QuoteOptions{})
	rel, _ := PayoutFor(s, PayoutRelease, 0, 600_000)
	ref, _ := PayoutFor(s, PayoutRefund, 600_000, 400_000)
	if rel.ToSellerMinor != 597_000 || ref.ToBuyerMinor != 402_000 {
		t.Fatalf("release %+v refund %+v", rel, ref)
	}
}
