package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/escrow"
)

func TestEscrowProviderEndpoints(t *testing.T) {
	e := newEnv(t, t.TempDir())
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	secret := []byte(strings.Repeat("w", 40))
	cfg, err := escrow.FromEnv(func(k string) string {
		return map[string]string{"FARMEXC_ESCROW_WEBHOOK_SECRET": string(secret)}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	layer := escrow.Build(cfg, &escrow.Records{Store: escrow.NewMemoryStore(), Log: log})
	e.ts.Close()
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Escrow: layer, Log: log}).Handler())
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)
	trader := e.login("alice")

	// Public: configuration and fee quote.
	r := e.call("GET", "/api/v1/escrow/config", "", nil)
	var conf EscrowConfig
	json.Unmarshal(r.Data, &conf)
	if r.Status != 200 || conf.Provider != "sandbox" || conf.Live || conf.FeeBps != 50 || !conf.Webhooks || len(conf.Currencies) < 10 {
		t.Fatalf("config: %d %s", r.Status, r.Data)
	}
	r = e.call("GET", "/api/v1/escrow/quote?amountMinor=1000000&currency=eur", "", nil)
	var q struct {
		Currency string       `json:"currency"`
		Split    escrow.Split `json:"split"`
	}
	json.Unmarshal(r.Data, &q)
	if r.Status != 200 || q.Currency != "EUR" || q.Split.SellerNetMinor != 995_000 || q.Split.PlatformMinor != 5_000 {
		t.Fatalf("quote: %d %s", r.Status, r.Data)
	}
	r = e.call("GET", "/api/v1/escrow/quote?amountMinor=1000000&kind=rescue_sale", "", nil)
	json.Unmarshal(r.Data, &q)
	if r.Status != 200 || q.Split.SellerNetMinor != 1_000_000 || q.Split.Waiver != escrow.WaiverFarmerFirstYear {
		t.Fatalf("rescue quote: %d %s", r.Status, r.Data)
	}
	if !conf.FarmerWaiver || conf.FarmerFreeUntil != "" || conf.ProviderFee.PaidBy != "platform" {
		t.Fatalf("config fees: %s", r.Data)
	}
	for path, want := range map[string]int{
		"/api/v1/escrow/quote?amountMinor=1&kind=barter": 422,
		"/api/v1/escrow/quote?amountMinor=abc":           400, "/api/v1/escrow/quote?amountMinor=0": 422,
		"/api/v1/escrow/quote?amountMinor=5&currency=XRP": 422,
	} {
		if r := e.call("GET", path, "", nil); r.Status != want {
			t.Fatalf("%s: %d", path, r.Status)
		}
	}

	// Operator only.
	create := map[string]any{"reference": map[string]any{"kind": "rescue_sale", "dealId": "shp-42"}, "buyer": "food-bank",
		"seller": "farmer-ann", "amountMinor": 420_000, "currency": "USD", "terms": map[string]any{"requireInspection": true}}
	if r := e.call("POST", "/api/v1/admin/deal-escrows", trader, create); r.Status != 403 {
		t.Fatalf("trader create: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/admin/deal-escrows", "", nil); r.Status != 401 {
		t.Fatalf("anonymous list: %d", r.Status)
	}
	r = e.call("POST", "/api/v1/admin/deal-escrows", ops, create)
	var d escrow.Deal
	json.Unmarshal(r.Data, &d)
	// A No Harvest Wasted sale: the farmer's platform fee is waived in the first year.
	if r.Status != 201 || d.Status != escrow.StatusPendingFunding || d.Split.SellerNetMinor != 420_000 || d.Split.WaivedMinor != 2_100 ||
		d.Split.Waiver != escrow.WaiverFarmerFirstYear {
		t.Fatalf("create: %d %s %s", r.Status, r.Error, r.Data)
	}
	base := "/api/v1/admin/deal-escrows/" + d.ID
	steps := []struct {
		action string
		body   any
		want   int
		status escrow.Status
	}{
		{"release", nil, 409, ""},
		{"fund", map[string]any{"amountMinor": 1}, 422, ""},
		{"fund", map[string]any{"ref": "wire-1"}, 200, escrow.StatusFunded},
		{"milestone", map[string]any{"kind": "delivered"}, 200, escrow.StatusInInspection},
		{"milestone", map[string]any{"kind": "inspection", "passed": true, "ref": "report-1"}, 200, escrow.StatusApproved},
		{"teleport", nil, 404, ""},
		{"release", map[string]any{"note": "accepted"}, 200, escrow.StatusReleased},
		{"dispute", map[string]any{"reason": "late"}, 409, ""},
	}
	for _, s := range steps {
		r := e.call("POST", base+"/"+s.action, ops, s.body)
		if r.Status != s.want {
			t.Fatalf("%s: %d %s", s.action, r.Status, r.Error)
		}
		if s.status != "" {
			json.Unmarshal(r.Data, &d)
			if d.Status != s.status {
				t.Fatalf("%s: status %s", s.action, d.Status)
			}
		}
	}
	r = e.call("GET", base+"/events", ops, nil)
	var evs struct {
		Verified bool           `json:"verified"`
		Events   []escrow.Event `json:"events"`
	}
	json.Unmarshal(r.Data, &evs)
	if r.Status != 200 || !evs.Verified || len(evs.Events) != 5 || evs.Events[4].Actor != "operator:ops" {
		t.Fatalf("events: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/admin/deal-escrows/esc_none", ops, nil); r.Status != 404 {
		t.Fatalf("missing: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/admin/deal-escrows?status=released", ops, nil); r.Status != 200 || !strings.Contains(string(r.Data), d.ID) {
		t.Fatalf("list: %d", r.Status)
	}

	// Partial release, agreed refund and a settled dispute through the operator API.
	open := func(id string, amt int64) string {
		t.Helper()
		r := e.call("POST", "/api/v1/admin/deal-escrows", ops, map[string]any{"reference": map[string]any{"kind": "direct", "dealId": id},
			"buyer": "buyer-co", "seller": "farmer-ann", "amountMinor": amt, "currency": "USD"})
		var x escrow.Deal
		json.Unmarshal(r.Data, &x)
		if r := e.call("POST", "/api/v1/admin/deal-escrows/"+x.ID+"/fund", ops, map[string]any{}); r.Status != 200 {
			t.Fatalf("fund %s: %d %s", id, r.Status, r.Error)
		}
		return "/api/v1/admin/deal-escrows/" + x.ID
	}
	act := func(path string, body any, want int) escrow.Deal {
		t.Helper()
		r := e.call("POST", path, ops, body)
		if r.Status != want {
			t.Fatalf("%s: %d %s", path, r.Status, r.Error)
		}
		var x escrow.Deal
		json.Unmarshal(r.Data, &x)
		return x
	}
	p1 := open("pr-1", 1_000_000)
	act(p1+"/partial-release", map[string]any{"amountMinor": 1_000_000}, 422)
	x := act(p1+"/partial-release", map[string]any{"amountMinor": 400_000, "note": "first container"}, 200)
	if x.Totals.ToSellerMinor != 398_000 || x.Totals.HeldMinor != 600_000 {
		t.Fatalf("partial: %+v", x.Totals)
	}
	act(p1+"/dispute", map[string]any{"reason": "second container short"}, 200)
	act(p1+"/resolve", map[string]any{"outcome": "settle", "amountMinor": 600_000, "note": "x x"}, 422)
	x = act(p1+"/resolve", map[string]any{"outcome": "settle", "amountMinor": 300_000, "note": "half of the rest delivered"}, 200)
	if x.Status != escrow.StatusSettled || x.Totals.ToSellerMinor != 696_500 || x.Totals.ToBuyerMinor != 300_000 || x.Totals.PlatformMinor != 3_500 || x.Totals.HeldMinor != 0 {
		t.Fatalf("settled: %s %+v", x.Status, x.Totals)
	}
	p2 := open("rf-1", 50_000)
	if x = act(p2+"/refund", map[string]any{"reason": "both parties agreed"}, 200); x.Status != escrow.StatusRefunded || x.Totals.PlatformMinor != 0 || x.Totals.ToBuyerMinor != 50_000 {
		t.Fatalf("refund: %s %+v", x.Status, x.Totals)
	}

	// The public fee page lists the escrow fee next to the exchange's.
	r = e.call("GET", "/api/v1/fees", "", nil)
	var fv FeeView
	json.Unmarshal(r.Data, &fv)
	if r.Status != 200 || fv.Escrow == nil || fv.Escrow.FeeBps != 50 || !fv.Escrow.FarmerWaiver {
		t.Fatalf("fees: %d %s", r.Status, r.Data)
	}

	// Webhook endpoint: needs a valid signature; no auth token; errors carry no detail.
	r = e.call("POST", "/api/v1/admin/deal-escrows", ops, map[string]any{"reference": map[string]any{"kind": "direct", "dealId": "d-2"},
		"buyer": "food-bank", "seller": "farmer-ann", "amountMinor": 1000, "currency": "USD"})
	json.Unmarshal(r.Data, &d)
	hook := func(provider, sig string, body []byte) reply {
		req, _ := http.NewRequest("POST", e.ts.URL+"/api/v1/webhooks/escrow/"+provider, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if sig != "" {
			req.Header.Set(escrow.SignatureHeader, sig)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out reply
		json.NewDecoder(resp.Body).Decode(&out)
		out.Status = resp.StatusCode
		return out
	}
	body, _ := json.Marshal(escrow.WebhookEvent{ID: "evt_1", Type: escrow.WebhookFunded, EscrowID: d.ID})
	if r := hook("sandbox", "t=1,v1=00", body); r.Status != 401 || r.Error != "invalid signature" {
		t.Fatalf("bad signature: %d %q", r.Status, r.Error)
	}
	if r := hook("tazapay", escrow.Sign(secret, time.Now(), body), body); r.Status != 404 {
		t.Fatalf("unknown provider: %d", r.Status)
	}
	r = hook("sandbox", escrow.Sign(secret, time.Now(), body), body)
	var res escrow.WebhookResult
	json.Unmarshal(r.Data, &res)
	if r.Status != 200 || res.Outcome != "applied" || res.EscrowID != d.ID {
		t.Fatalf("webhook: %d %s", r.Status, r.Data)
	}
	r = hook("sandbox", escrow.Sign(secret, time.Now(), body), body)
	json.Unmarshal(r.Data, &res)
	if r.Status != 200 || !res.Duplicate {
		t.Fatalf("replay: %d %s", r.Status, r.Data)
	}
	big := bytes.Repeat([]byte("x"), maxWebhookBody+1)
	if r := hook("sandbox", "", big); r.Status != 413 {
		t.Fatalf("big body: %d", r.Status)
	}

	// Webhooks off without a secret; layer missing → 503.
	off := escrow.Build(escrow.Config{Provider: "sandbox", Fees: escrow.DefaultFeePolicy}, &escrow.Records{Store: escrow.NewMemoryStore(), Log: log})
	e.ts.Close()
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Escrow: off, Log: log}).Handler())
	if r := hook("sandbox", escrow.Sign(secret, time.Now(), body), body); r.Status != 503 {
		t.Fatalf("webhooks off: %d", r.Status)
	}
	e.ts.Close()
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub}).Handler())
	if r := e.call("GET", "/api/v1/escrow/config", "", nil); r.Status != 503 {
		t.Fatalf("not configured: %d", r.Status)
	}
}
