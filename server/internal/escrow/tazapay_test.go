package escrow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTazapay is Tazapay's v3 API as far as the adapter uses it, in memory.
type fakeTazapay struct {
	mu        sync.Mutex
	t         *testing.T
	n         int
	checkouts map[string]map[string]any // id -> request body + state
	paid      map[string]int64
	expired   map[string]bool
	payouts   []map[string]any
	refunds   []map[string]any
	fail      map[string]int // path prefix -> HTTP status to return once
}

func newFakeTazapay(t *testing.T) (*fakeTazapay, *httptest.Server) {
	f := &fakeTazapay{t: t, checkouts: map[string]map[string]any{}, paid: map[string]int64{}, expired: map[string]bool{}, fail: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeTazapay) reply(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if code >= 300 {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "error", "message": "rejected by fake", "errors": []map[string]string{{"message": "detail"}}})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "message": "ok", "data": data})
}

func (f *fakeTazapay) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, p, ok := r.BasicAuth(); !ok || u != "test-key" || p != "test-secret" {
		f.reply(w, http.StatusUnauthorized, nil)
		return
	}
	for prefix, code := range f.fail {
		if strings.HasPrefix(r.URL.Path, prefix) {
			delete(f.fail, prefix)
			f.reply(w, code, nil)
			return
		}
	}
	var body map[string]any
	if r.Body != nil {
		b, _ := io.ReadAll(r.Body)
		if len(b) > 0 {
			if err := json.Unmarshal(b, &body); err != nil {
				f.t.Errorf("bad JSON to %s: %v", r.URL.Path, err)
			}
		}
	}
	f.n++
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v3/checkout":
		id := fmt.Sprintf("chk_fake%04d", f.n)
		f.checkouts[id] = body
		f.reply(w, 200, map[string]any{"id": id, "url": "https://checkout.example/" + id, "status": "active", "payment_status": "unpaid"})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v3/checkout/"):
		id := strings.TrimPrefix(r.URL.Path, "/v3/checkout/")
		c, ok := f.checkouts[id]
		if !ok {
			f.reply(w, 404, nil)
			return
		}
		st := "unpaid"
		if f.paid[id] > 0 {
			st = "paid"
		}
		f.reply(w, 200, map[string]any{"id": id, "payment_status": st, "amount_paid": f.paid[id], "invoice_currency": c["invoice_currency"], "payin": id})
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/expire"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v3/checkout/"), "/expire")
		f.expired[id] = true
		f.reply(w, 200, map[string]any{"id": id, "status": "expired"})
	case r.Method == http.MethodPost && r.URL.Path == "/v3/payout":
		f.payouts = append(f.payouts, body)
		f.reply(w, 200, map[string]any{"id": fmt.Sprintf("pot_fake%04d", f.n), "status": "processing", "reference_id": body["reference_id"]})
	case r.Method == http.MethodPost && r.URL.Path == "/v3/refund":
		f.refunds = append(f.refunds, body)
		f.reply(w, 202, map[string]any{"id": fmt.Sprintf("rfd_fake%04d", f.n), "object": "refund", "status": "pending", "payin": body["payin"]})
	default:
		f.reply(w, 404, nil)
	}
}

var testParties = &PartyDirectory{
	Buyers:  map[string]TazapayCustomer{"buyer-co": {Name: "Buyer Co", Email: "ap@buyer.example", Country: "DE"}},
	Sellers: map[string]string{"farmer-ann": "bnf_ann0001"},
}

func newTazapay(t *testing.T, st Store, c *clock, base string) *Tazapay {
	t.Helper()
	cfg, err := FromEnv(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	r := &Records{Store: st, Now: c.now, Log: quiet(), Fees: cfg.Fees}
	return NewTazapay(r, TazapayConfig{Env: "sandbox", BaseURL: base, APIKey: "test-key", APISecret: "test-secret",
		WebhookSecret: []byte("whsec-test-0123456789abcdef"), PayoutPurpose: "PYR003", ReturnURL: "https://farmexc.com/deals", Parties: testParties}, nil)
}

func TestTazapayLifecycle(t *testing.T) {
	ctx := context.Background()
	c := newClock()
	f, srv := newFakeTazapay(t)
	p := newTazapay(t, NewMemoryStore(), c, srv.URL)
	if p.Live() {
		t.Fatal("sandbox environment must not be live")
	}
	d := must(t)(p.CreateEscrow(ctx, deal("deal-1", 2_500_000)))
	if d.Provider != "tazapay" || !strings.HasPrefix(d.ProviderRef, "chk_") || d.FundingURL != "https://checkout.example/"+d.ProviderRef {
		t.Fatalf("created: %+v", d)
	}
	co := f.checkouts[d.ProviderRef]
	if co["amount"].(float64) != float64(d.Split.BuyerPaysMinor) || co["invoice_currency"] != "USD" ||
		co["reference_id"] != "farmexc:direct:deal-1" || co["customer_fee_percentage"].(float64) != 0 {
		t.Fatalf("checkout body: %v", co)
	}
	if cd := co["customer_details"].(map[string]any); cd["email"] != "ap@buyer.example" || cd["country"] != "DE" {
		t.Fatalf("customer: %v", cd)
	}
	// Idempotent: no second checkout.
	if again := must(t)(p.CreateEscrow(ctx, deal("deal-1", 2_500_000))); again.ID != d.ID || len(f.checkouts) != 1 {
		t.Fatal("re-create opened a second checkout")
	}
	if _, err := p.CreateEscrow(ctx, deal("deal-1", 2_600_000)); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	// Manual funding is refused until Tazapay reports the checkout paid.
	if _, err := p.MarkFunded(ctx, d.ID, Funding{Actor: "ops"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unpaid funding: %v", err)
	}
	f.paid[d.ProviderRef] = d.Split.BuyerPaysMinor
	d = must(t)(p.MarkFunded(ctx, d.ID, Funding{Actor: "ops"}))
	if d.Status != StatusFunded || d.FundingRef != d.ProviderRef {
		t.Fatalf("funded: %+v", d)
	}
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "farmer-ann", Kind: MilestoneShipped, Ref: "BL-1"}))
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "buyer-co", Kind: MilestoneDelivered}))
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "inspector", Kind: MilestoneInspection, Passed: true}))
	if len(f.payouts) != 0 {
		t.Fatal("milestones must not move money")
	}
	// Partial release then the rest: one payout each, to the seller's beneficiary, amounts adding
	// up to the seller's net.
	d = must(t)(p.PartialRelease(ctx, d.ID, "ops", 1_000_000, "first lot accepted"))
	d = must(t)(p.Release(ctx, d.ID, "ops", "rest accepted"))
	if d.Status != StatusReleased || len(f.payouts) != 2 || len(d.Payouts) != 2 {
		t.Fatalf("released: %s, %d payouts at Tazapay", d.Status, len(f.payouts))
	}
	var paid int64
	for i, po := range f.payouts {
		if po["beneficiary"] != "bnf_ann0001" || po["purpose"] != "PYR003" || po["currency"] != "USD" ||
			po["reference_id"] != fmt.Sprintf("%s:%d", d.ID, i) {
			t.Fatalf("payout %d: %v", i, po)
		}
		paid += int64(po["amount"].(float64))
		if !strings.HasPrefix(d.Payouts[i].ProviderRef, "pot_") {
			t.Fatalf("payout %d ref: %+v", i, d.Payouts[i])
		}
	}
	if paid != d.Split.SellerNetMinor {
		t.Fatalf("paid %d, seller net %d", paid, d.Split.SellerNetMinor)
	}
	// The audit chain records the Tazapay ids and still verifies.
	evs, ok, err := p.R.Store.Events(ctx, d.ID)
	if err != nil || !ok {
		t.Fatalf("chain: ok=%v err=%v", ok, err)
	}
	if last := evs[len(evs)-1]; !strings.Contains(fmt.Sprint(last.Data["providerRefs"]), "pot_") {
		t.Fatalf("last event: %+v", last.Data)
	}
}

func TestTazapayRefundSettleCancelAndFailures(t *testing.T) {
	ctx := context.Background()
	c := newClock()
	f, srv := newFakeTazapay(t)
	p := newTazapay(t, NewMemoryStore(), c, srv.URL)
	fund := func(id string) Deal {
		d := must(t)(p.CreateEscrow(ctx, deal(id, 100_000)))
		f.paid[d.ProviderRef] = d.Split.BuyerPaysMinor
		return must(t)(p.MarkFunded(ctx, d.ID, Funding{Actor: "ops"}))
	}
	// Agreed refund: one refund of the buyer's payment at Tazapay, no platform fee kept.
	d := fund("r-1")
	d = must(t)(p.Refund(ctx, d.ID, "ops", "buyer withdrew"))
	if d.Status != StatusRefunded || len(f.refunds) != 1 || f.refunds[0]["payin"] != d.ProviderRef ||
		int64(f.refunds[0]["amount"].(float64)) != d.Payouts[0].ToBuyerMinor || !strings.HasPrefix(d.Payouts[0].ProviderRef, "rfd_") {
		t.Fatalf("refund: %+v / %v", d, f.refunds)
	}
	// Dispute settled: part paid to the seller, the rest refunded.
	d = fund("s-1")
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "farmer-ann", Kind: MilestoneDelivered}))
	must(t)(p.OpenDispute(ctx, d.ID, "buyer-co", "10% spoiled"))
	d = must(t)(p.ResolveDispute(ctx, d.ID, "ops", Resolution{Outcome: OutcomeSettle, SellerMinor: 90_000, Note: "90/10"}))
	if d.Status != StatusSettled || len(f.payouts) != 1 || len(f.refunds) != 2 {
		t.Fatalf("settle: %s payouts %d refunds %d", d.Status, len(f.payouts), len(f.refunds))
	}
	// Tazapay refuses a payout: nothing is recorded, the escrow stays approved-to-release.
	d = fund("x-1")
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "farmer-ann", Kind: MilestoneDelivered}))
	must(t)(p.ConfirmMilestone(ctx, d.ID, Milestone{Actor: "inspector", Kind: MilestoneInspection, Passed: true}))
	f.fail["/v3/payout"] = http.StatusBadRequest
	if _, err := p.Release(ctx, d.ID, "ops", ""); !errors.Is(err, ErrProvider) || !strings.Contains(err.Error(), "rejected by fake") {
		t.Fatalf("failed payout: %v", err)
	}
	if got := must(t)(p.Status(ctx, d.ID)); got.Status != StatusApproved || len(got.Payouts) != 0 {
		t.Fatalf("after failed payout: %s %d", got.Status, len(got.Payouts))
	}
	if d = must(t)(p.Release(ctx, d.ID, "ops", "retry")); d.Status != StatusReleased {
		t.Fatal(d.Status)
	}
	// Cancel an unpaid escrow: the checkout is expired at Tazapay first.
	d = must(t)(p.CreateEscrow(ctx, deal("c-1", 50_000)))
	f.fail["/v3/checkout/"+d.ProviderRef+"/expire"] = http.StatusInternalServerError
	if _, err := p.Cancel(ctx, d.ID, "ops", "no payment"); !errors.Is(err, ErrProvider) {
		t.Fatalf("cancel with Tazapay down: %v", err)
	}
	d = must(t)(p.Cancel(ctx, d.ID, "ops", "no payment"))
	if d.Status != StatusCancelled || !f.expired[d.ProviderRef] {
		t.Fatalf("cancel: %s expired=%v", d.Status, f.expired[d.ProviderRef])
	}
	// Checkout creation fails: no escrow is recorded.
	f.fail["/v3/checkout"] = http.StatusServiceUnavailable
	if _, err := p.CreateEscrow(ctx, deal("f-1", 50_000)); !errors.Is(err, ErrProvider) {
		t.Fatalf("checkout down: %v", err)
	}
	if _, err := p.R.Store.ByReference(ctx, "tazapay", "direct", "f-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("escrow recorded despite failed checkout: %v", err)
	}
	// Parties not onboarded: refused before any money is collected.
	req := deal("p-1", 50_000)
	req.Seller = "farmer-bob"
	n := len(f.checkouts)
	if _, err := p.CreateEscrow(ctx, req); !errors.Is(err, ErrInvalid) || len(f.checkouts) != n {
		t.Fatalf("seller without beneficiary: %v", err)
	}
	// Above Tazapay's per-checkout limit.
	if _, err := p.CreateEscrow(ctx, deal("big-1", 3_000_000_000)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("too large: %v", err)
	}
	// Wrong credentials surface as a provider error, without the secret.
	bad := NewTazapay(p.R, TazapayConfig{BaseURL: srv.URL, APIKey: "test-key", APISecret: "wrong-secret", PayoutPurpose: "PYR003", Parties: testParties}, nil)
	if _, err := bad.CreateEscrow(ctx, deal("a-1", 50_000)); !errors.Is(err, ErrProvider) || strings.Contains(err.Error(), "wrong-secret") {
		t.Fatalf("bad credentials: %v", err)
	}
}

func TestTazapaySandboxEscrowsStayWithSandbox(t *testing.T) {
	ctx := context.Background()
	c := newClock()
	st := NewMemoryStore()
	f, srv := newFakeTazapay(t)
	old := must(t)(newSandbox(t, st, c).CreateEscrow(ctx, deal("old-1", 10_000)))
	p := newTazapay(t, st, c, srv.URL)
	must(t)(p.MarkFunded(ctx, old.ID, Funding{Actor: "ops"}))
	must(t)(p.ConfirmMilestone(ctx, old.ID, Milestone{Actor: "farmer-ann", Kind: MilestoneDelivered}))
	must(t)(p.ConfirmMilestone(ctx, old.ID, Milestone{Actor: "inspector", Kind: MilestoneInspection, Passed: true}))
	if d := must(t)(p.Release(ctx, old.ID, "ops", "")); d.Status != StatusReleased || d.Provider != "sandbox" {
		t.Fatalf("%+v", d)
	}
	if f.n != 0 {
		t.Fatalf("sandbox escrow reached Tazapay %d times", f.n)
	}
}

func signedTazapay(t *testing.T, secret []byte, id, typ string, at time.Time, data map[string]any) (http.Header, []byte) {
	t.Helper()
	ts := at.UTC().Format(time.RFC3339Nano)
	body, err := json.Marshal(map[string]any{"id": id, "object": "event", "type": typ, "created_at": ts, "data": data})
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	h.Set(TazapaySignatureHeader, TazapaySign(secret, id, body, ts))
	h.Set("Content-Type", "application/json")
	return h, body
}

func TestTazapayWebhooks(t *testing.T) {
	ctx := context.Background()
	c := newClock()
	f, srv := newFakeTazapay(t)
	p := newTazapay(t, NewMemoryStore(), c, srv.URL)
	secret := p.C.WebhookSecret
	hooks := &Webhooks{Records: p.R, Adapters: map[string]WebhookAdapter{"tazapay": &TazapayWebhooks{Secret: secret}}}
	d := must(t)(p.CreateEscrow(ctx, deal("w-1", 200_000)))
	_ = f

	// Bad signatures, stale events and missing secrets are refused before parsing.
	h, body := signedTazapay(t, secret, "evt_1", "checkout.paid", c.now(), map[string]any{"id": d.ProviderRef, "amount_paid": d.Split.BuyerPaysMinor, "invoice_currency": "USD", "payin": d.ProviderRef})
	tampered := []byte(strings.Replace(string(body), fmt.Sprint(d.Split.BuyerPaysMinor), "1", 1))
	if _, err := hooks.Handle(ctx, "tazapay", h, tampered); !errors.Is(err, ErrSignature) {
		t.Fatalf("tampered: %v", err)
	}
	if _, err := hooks.Handle(ctx, "tazapay", http.Header{}, body); !errors.Is(err, ErrSignature) {
		t.Fatalf("unsigned: %v", err)
	}
	oh, ob := signedTazapay(t, secret, "evt_old", "checkout.paid", c.now().Add(-73*time.Hour), map[string]any{"id": d.ProviderRef})
	if _, err := hooks.Handle(ctx, "tazapay", oh, ob); !errors.Is(err, ErrSignature) {
		t.Fatalf("stale: %v", err)
	}
	off := &Webhooks{Records: p.R, Adapters: map[string]WebhookAdapter{"tazapay": &TazapayWebhooks{}}}
	if _, err := off.Handle(ctx, "tazapay", h, body); !errors.Is(err, ErrWebhookOff) {
		t.Fatalf("no secret: %v", err)
	}

	// checkout.paid funds the escrow; the same event again is a duplicate.
	res, err := hooks.Handle(ctx, "tazapay", h, body)
	if err != nil || res.Outcome != "applied" || res.EscrowID != d.ID {
		t.Fatalf("paid: %+v %v", res, err)
	}
	if got := must(t)(p.Status(ctx, d.ID)); got.Status != StatusFunded {
		t.Fatal(got.Status)
	}
	if res, _ := hooks.Handle(ctx, "tazapay", h, body); !res.Duplicate {
		t.Fatalf("replay: %+v", res)
	}

	// A payout failure is kept as an operator notice on the escrow and changes nothing.
	ph, pb := signedTazapay(t, secret, "evt_2", "payout.failed", c.now(), map[string]any{"id": "pot_x1", "status": "failed",
		"status_description": "beneficiary bank rejected", "reference_id": d.ID + ":0"})
	res, err = hooks.Handle(ctx, "tazapay", ph, pb)
	if err != nil || res.EscrowID != d.ID || !strings.HasPrefix(res.Outcome, "notice: attention: payout.failed pot_x1") {
		t.Fatalf("payout notice: %+v %v", res, err)
	}
	// Metadata as a JSON string also finds the escrow.
	mh, mb := signedTazapay(t, secret, "evt_3", "payout.succeeded", c.now(), map[string]any{"id": "pot_x2", "metadata": `{"farmexc_escrow":"` + d.ID + `"}`})
	if res, err = hooks.Handle(ctx, "tazapay", mh, mb); err != nil || res.EscrowID != d.ID || !strings.HasPrefix(res.Outcome, "notice: payout.succeeded") {
		t.Fatalf("metadata notice: %+v %v", res, err)
	}
	// A refund event finds the escrow by the buyer's payment.
	rh, rb := signedTazapay(t, secret, "evt_4", "refund.succeeded", c.now(), map[string]any{"id": "rfd_x", "payin": d.ProviderRef})
	if res, err = hooks.Handle(ctx, "tazapay", rh, rb); err != nil || res.EscrowID != d.ID {
		t.Fatalf("refund notice: %+v %v", res, err)
	}
	if got := must(t)(p.Status(ctx, d.ID)); got.Status != StatusFunded {
		t.Fatalf("notices changed the escrow: %s", got.Status)
	}

	// checkout.expired cancels an unpaid escrow.
	d2 := must(t)(p.CreateEscrow(ctx, deal("w-2", 10_000)))
	eh, eb := signedTazapay(t, secret, "evt_5", "checkout.expired", c.now(), map[string]any{"id": d2.ProviderRef})
	if res, err = hooks.Handle(ctx, "tazapay", eh, eb); err != nil || res.Outcome != "applied" {
		t.Fatalf("expired: %+v %v", res, err)
	}
	if got := must(t)(p.Status(ctx, d2.ID)); got.Status != StatusCancelled {
		t.Fatal(got.Status)
	}
	// A paid amount that does not match what is due is kept as a receipt but not applied.
	d3 := must(t)(p.CreateEscrow(ctx, deal("w-3", 10_000)))
	xh, xb := signedTazapay(t, secret, "evt_6", "checkout.paid", c.now(), map[string]any{"id": d3.ProviderRef, "amount_paid": 5, "invoice_currency": "USD"})
	if res, err = hooks.Handle(ctx, "tazapay", xh, xb); err != nil || !strings.HasPrefix(res.Outcome, "ignored") {
		t.Fatalf("short payment: %+v %v", res, err)
	}
}

func TestTazapaySignatureFormat(t *testing.T) {
	// Base64 HMAC-SHA256 over id + body + created_at, as Tazapay documents it (value computed
	// independently with Python hmac).
	got := TazapaySign([]byte("key"), "evt_a", []byte(`{"x":1}`), "2025-03-11T12:25:08.284979602Z")
	if got != "kJA66uD2Kzqxik8yezlaFcuhEDtLyJ7cNI3XwBFmLjs=" {
		t.Fatalf("signature changed: %s", got)
	}
}

func TestTazapayConfig(t *testing.T) {
	dir := t.TempDir()
	parties := filepath.Join(dir, "parties.json")
	if err := os.WriteFile(parties, []byte(`{"buyers":{"buyer-co":{"name":"Buyer Co","email":"ap@buyer.example","country":"DE"}},"sellers":{"farmer-ann":"bnf_ann0001"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	base := map[string]string{
		"FARMEXC_ESCROW_PROVIDER":               "tazapay",
		"FARMEXC_ESCROW_TAZAPAY_API_KEY":        "k",
		"FARMEXC_ESCROW_TAZAPAY_API_SECRET":     "s",
		"FARMEXC_ESCROW_TAZAPAY_WEBHOOK_SECRET": "0123456789abcdef0123",
		"FARMEXC_ESCROW_TAZAPAY_PAYOUT_PURPOSE": "PYR003",
		"FARMEXC_ESCROW_TAZAPAY_PARTIES_FILE":   parties,
	}
	env := func(over map[string]string) func(string) string {
		return func(k string) string {
			if v, ok := over[k]; ok {
				return v
			}
			return base[k]
		}
	}
	cfg, err := FromEnv(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tazapay.BaseURL != TazapaySandboxURL || cfg.Tazapay.Env != "sandbox" {
		t.Fatalf("default must be Tazapay's sandbox: %+v", cfg.Tazapay)
	}
	l := Build(cfg, &Records{Store: NewMemoryStore(), Log: quiet()})
	if l.Provider.Name() != "tazapay" || l.Provider.Live() || l.Webhooks.Adapters["tazapay"] == nil || l.Webhooks.Adapters["sandbox"] == nil {
		t.Fatalf("layer: %s live=%v", l.Provider.Name(), l.Provider.Live())
	}
	if b, err := cfg.Tazapay.Parties.SellerBeneficiary(context.Background(), "farmer-ann"); err != nil || b != "bnf_ann0001" {
		t.Fatalf("parties: %s %v", b, err)
	}
	for name, over := range map[string]map[string]string{
		"no keys":                   {"FARMEXC_ESCROW_TAZAPAY_API_KEY": ""},
		"no webhook secret":         {"FARMEXC_ESCROW_TAZAPAY_WEBHOOK_SECRET": ""},
		"bad purpose":               {"FARMEXC_ESCROW_TAZAPAY_PAYOUT_PURPOSE": "goods"},
		"http return url":           {"FARMEXC_ESCROW_TAZAPAY_RETURN_URL": "http://farmexc.com"},
		"unknown env":               {"FARMEXC_ESCROW_TAZAPAY_ENV": "live"},
		"production unapproved":     {"FARMEXC_ESCROW_TAZAPAY_ENV": "production"},
		"production wrong approval": {"FARMEXC_ESCROW_TAZAPAY_ENV": "production", "FARMEXC_ESCROW_REAL_MONEY_APPROVED": "true"},
		"missing parties file":      {"FARMEXC_ESCROW_TAZAPAY_PARTIES_FILE": filepath.Join(dir, "none.json")},
		"other provider":            {"FARMEXC_ESCROW_PROVIDER": "stripe"},
	} {
		if _, err := FromEnv(env(over)); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	cfg, err = FromEnv(env(map[string]string{"FARMEXC_ESCROW_TAZAPAY_ENV": "production", "FARMEXC_ESCROW_REAL_MONEY_APPROVED": "yes"}))
	if err != nil || cfg.Tazapay.BaseURL != TazapayProductionURL || !Build(cfg, &Records{Store: NewMemoryStore(), Log: quiet()}).Provider.Live() {
		t.Fatalf("approved production: %v", err)
	}
	// Without any setting the layer is still the sandbox.
	if cfg, err := FromEnv(func(string) string { return "" }); err != nil || cfg.Provider != "sandbox" || cfg.Tazapay != nil {
		t.Fatalf("default: %+v %v", cfg, err)
	}
	if _, err := LoadPartyDirectory(writeTemp(t, dir, `{"sellers":{"farmer-ann":"acct_1"}}`)); err == nil {
		t.Fatal("seller without bnf_ id accepted")
	}
	if _, err := LoadPartyDirectory(writeTemp(t, dir, `{"buyers":{"buyer-co":{"name":"B","email":"nope","country":"DE"}}}`)); err == nil {
		t.Fatal("buyer without email accepted")
	}
}

func writeTemp(t *testing.T, dir, body string) string {
	t.Helper()
	f, err := os.CreateTemp(dir, "p*.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(body); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return f.Name()
}
