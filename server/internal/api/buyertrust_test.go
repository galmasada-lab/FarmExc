package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/kyc"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/rescue"
	"github.com/galmasada-lab/farmexc/server/internal/sanctions"
	"github.com/galmasada-lab/farmexc/server/internal/suppliers"
	"github.com/galmasada-lab/farmexc/server/internal/tradedocs"
)

func TestTradeDocRequirementsPublic(t *testing.T) {
	e := newEnv(t, t.TempDir())
	r := e.call("GET", "/api/v1/trade-docs/requirements?origin=bd&destination=MY&product=Potatoes", "", nil)
	var out struct {
		Category  string                  `json:"category"`
		Documents []tradedocs.Requirement `json:"documents"`
	}
	json.Unmarshal(r.Data, &out)
	if r.Status != 200 || out.Category != "fresh_produce" || len(out.Documents) != 2 || out.Documents[1].Code != tradedocs.Phyto {
		t.Fatalf("requirements: %d %s", r.Status, r.Data)
	}
	r = e.call("GET", "/api/v1/trade-docs/requirements?origin=BD&destination=BD&product=Potatoes", "", nil)
	if r.Status != 200 || !strings.Contains(string(r.Data), `"documents":[]`) {
		t.Fatalf("domestic: %d %s", r.Status, r.Data)
	}
	for path, want := range map[string]int{
		"/api/v1/trade-docs/requirements?origin=B&destination=MY":                                     422,
		"/api/v1/trade-docs/requirements?origin=BD&destination=MY&category=gold":                      422,
		"/api/v1/trade-docs/requirements?origin=BD&destination=MY&product=" + strings.Repeat("x", 81): 422,
		"/api/v1/trade-docs/catalog": 200,
		"/api/v1/deals":              401,
		"/api/v1/suppliers/coop1":    503,
	} {
		if r := e.call("GET", path, "", nil); r.Status != want {
			t.Errorf("%s: %d, want %d", path, r.Status, want)
		}
	}
}

func TestBuyerTrustEndToEnd(t *testing.T) {
	ctx := context.Background()
	l, err := ledger.Open(ctx, pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	store := &escrow.PGStore{DB: l.DB}
	if err := store.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rescue.NewService(l.DB, nil).Init(ctx, false); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	layer := escrow.Build(escrow.Config{Provider: "sandbox", Fees: escrow.DefaultFeePolicy}, &escrow.Records{Store: store, Log: log})
	scr := &sanctions.Service{DB: l.DB, Log: log}
	profiles := &kyc.Service{DB: l.DB, Screener: scr}
	e := newEnv(t, t.TempDir())
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	e.ts.Close()
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Escrow: layer, Log: log, Profiles: profiles,
		TradeDocs: &tradedocs.Service{DB: l.DB, Deals: layer.Provider}, Sanctions: scr,
		Suppliers: &suppliers.Service{DB: l.DB, Screenings: scr}}).Handler())
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)
	seller, buyer, other := e.login("coop1"), e.login("buyer1"), e.login("mallory")

	// The operator opens an escrow with a corridor: the documents become release conditions.
	create := map[string]any{"reference": map[string]any{"kind": "direct", "dealId": "d-1"}, "buyer": "buyer1", "seller": "coop1",
		"amountMinor": 2_500_000, "currency": "USD", "terms": map[string]any{"corridor": map[string]any{"origin": "BD", "destination": "MY", "product": "Potatoes"}}}
	r := e.call("POST", "/api/v1/admin/deal-escrows", ops, create)
	var d escrow.Deal
	json.Unmarshal(r.Data, &d)
	if r.Status != 201 || strings.Join(d.Terms.RequiredMilestones, ",") != "certificate_of_origin,phytosanitary_certificate" {
		t.Fatalf("create: %d %s", r.Status, r.Data)
	}
	bad := map[string]any{"reference": map[string]any{"kind": "direct", "dealId": "d-2"}, "buyer": "buyer1", "seller": "coop1",
		"amountMinor": 1, "currency": "USD", "terms": map[string]any{"corridor": map[string]any{"origin": "BD", "destination": "MY", "category": "gold"}}}
	if r := e.call("POST", "/api/v1/admin/deal-escrows", ops, bad); r.Status != 422 {
		t.Fatalf("bad corridor: %d", r.Status)
	}
	// Parties see their deals; others do not.
	var mine []escrow.Deal
	r = e.call("GET", "/api/v1/deals", buyer, nil)
	json.Unmarshal(r.Data, &mine)
	if r.Status != 200 || len(mine) != 1 {
		t.Fatalf("my deals: %d %s", r.Status, r.Data)
	}
	r = e.call("GET", "/api/v1/deals", other, nil)
	json.Unmarshal(r.Data, &mine)
	if len(mine) != 0 {
		t.Fatal("stranger sees deals")
	}
	docs := "/api/v1/deals/" + d.ID + "/documents"
	if r := e.call("GET", docs, other, nil); r.Status != 404 {
		t.Fatalf("stranger checklist: %d", r.Status)
	}
	in := map[string]any{"type": "phytosanitary_certificate", "issuer": "Plant Quarantine Wing", "number": "PQ-9", "issuedOn": time.Now().UTC().Format("2006-01-02"),
		"sha256": strings.Repeat("c", 64)}
	if r := e.call("POST", docs, buyer, in); r.Status != 403 {
		t.Fatalf("buyer submits: %d", r.Status)
	}
	r = e.call("POST", docs, seller, in)
	var doc tradedocs.Document
	json.Unmarshal(r.Data, &doc)
	if r.Status != 201 || doc.SubmittedBy != "coop1" {
		t.Fatalf("seller submits: %d %s", r.Status, r.Data)
	}
	decide := fmt.Sprintf("%s/%d/decide", docs, doc.ID)
	if r := e.call("POST", decide, seller, map[string]any{"accept": true}); r.Status != 403 {
		t.Fatalf("seller accepts own doc: %d", r.Status)
	}
	if r := e.call("POST", decide, buyer, map[string]any{"accept": false}); r.Status != 422 {
		t.Fatalf("reject without note: %d", r.Status)
	}
	if r := e.call("POST", decide, buyer, map[string]any{"accept": true}); r.Status != 200 {
		t.Fatalf("buyer accepts: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", decide, buyer, map[string]any{"accept": true}); r.Status != 409 {
		t.Fatalf("accept twice: %d", r.Status)
	}
	// Funding confirms the accepted document in the escrow.
	r = e.call("POST", "/api/v1/admin/deal-escrows/"+d.ID+"/fund", ops, nil)
	json.Unmarshal(r.Data, &d)
	if r.Status != 200 || len(d.Milestones) != 1 || d.Milestones[0].Kind != tradedocs.Phyto || d.Milestones[0].Ref != "sha256:"+strings.Repeat("c", 64) {
		t.Fatalf("fund: %d %s", r.Status, r.Data)
	}
	var cl tradedocs.Checklist
	r = e.call("GET", docs, seller, nil)
	json.Unmarshal(r.Data, &cl)
	if r.Status != 200 || strings.Join(cl.Waiting, ",") != tradedocs.Origin || !cl.Items[1].Released {
		t.Fatalf("checklist: %d %s", r.Status, r.Data)
	}

	// Sanctions: operator endpoints only.
	if r := e.call("GET", "/api/v1/admin/sanctions", seller, nil); r.Status != 403 {
		t.Fatalf("participant reads sanctions: %d", r.Status)
	}
	r = e.call("GET", "/api/v1/admin/sanctions", ops, nil)
	if r.Status != 200 || !strings.Contains(string(r.Data), `"live":false`) {
		t.Fatalf("status: %d %s", r.Status, r.Data)
	}
	r = e.call("POST", "/api/v1/admin/sanctions/check", ops, map[string]any{"names": []string{"Tehran Fruit Co"}, "country": "IR"})
	if r.Status != 200 || !strings.Contains(string(r.Data), `"jurisdiction"`) {
		t.Fatalf("check: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/admin/sanctions/check", ops, map[string]any{"names": []string{}}); r.Status != 422 {
		t.Fatalf("empty check: %d", r.Status)
	}
	// An embargoed-country profile is held; review clears it.
	if r := e.call("PUT", "/api/v1/profile", other, map[string]any{"accountType": "trader", "legalName": "Mallory Imports", "country": "IR"}); r.Status != 200 {
		t.Fatalf("profile: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/admin/kyc/mallory/decide", ops, map[string]any{"decision": "approve"}); r.Status != 409 || !strings.Contains(r.Error, "sanctions") {
		t.Fatalf("held approval: %d %s", r.Status, r.Error)
	}
	var q []sanctions.Screening
	r = e.call("GET", "/api/v1/admin/sanctions/screenings?review=pending", ops, nil)
	json.Unmarshal(r.Data, &q)
	if r.Status != 200 || len(q) != 1 || q[0].Account != "mallory" {
		t.Fatalf("queue: %d %s", r.Status, r.Data)
	}
	rv := fmt.Sprintf("/api/v1/admin/sanctions/screenings/%d/review", q[0].ID)
	if r := e.call("POST", rv, ops, map[string]any{"outcome": "false_positive", "note": "Food import licence OFAC GL checked"}); r.Status != 200 {
		t.Fatalf("review: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", rv, ops, map[string]any{"outcome": "confirmed", "note": "again"}); r.Status != 409 {
		t.Fatalf("second review: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/admin/sanctions/accounts/mallory", ops, nil); r.Status != 200 {
		t.Fatalf("account screening: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/admin/kyc/mallory/decide", ops, map[string]any{"decision": "approve"}); r.Status != 200 {
		t.Fatalf("approval after review: %d %s", r.Status, r.Error)
	}

	// Supplier profile: public, no prices or buyers.
	if r := e.call("PUT", "/api/v1/profile", seller, map[string]any{"accountType": "cooperative", "legalName": "Abdul Karim", "organisation": "Bogura Growers", "country": "BD"}); r.Status != 200 {
		t.Fatalf("seller profile: %d", r.Status)
	}
	r = e.call("GET", "/api/v1/suppliers/coop1", "", nil)
	var sp suppliers.Profile
	json.Unmarshal(r.Data, &sp)
	if r.Status != 200 || sp.Name != "Bogura Growers" || sp.Verified || sp.Deals.Open != 1 || sp.Documents.Accepted != 1 || strings.Contains(string(r.Data), "buyer1") {
		t.Fatalf("supplier: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/suppliers/ghost", "", nil); r.Status != 404 {
		t.Fatalf("ghost supplier: %d", r.Status)
	}
}
