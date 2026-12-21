package api

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/board"
	"github.com/galmasada-lab/farmexc/server/internal/inputs"
	"github.com/galmasada-lab/farmexc/server/internal/land"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func TestLandAndInputsAPI(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ld := &land.Service{DB: db}
	bs := &board.Service{DB: db}
	in := &inputs.Service{DB: db, Board: bs}
	for _, f := range []func() error{func() error { return ld.Init(t.Context()) }, func() error { return bs.Init(t.Context()) },
		func() error { return in.Init(t.Context()) }} {
		if err := f(); err != nil {
			t.Fatal(err)
		}
	}
	e, signer := wizardEnv(t, t.TempDir())
	e.ts.Close()
	off := &Server{Router: e.r, Signer: signer, Hub: e.hub}
	e.ts = httptest.NewServer(off.Handler())
	if r := e.call("GET", "/api/v1/land/listings", "", nil); r.Status != 503 {
		t.Fatalf("unconfigured land: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/inputs/offers", "", nil); r.Status != 503 {
		t.Fatalf("unconfigured inputs: %d", r.Status)
	}
	e.ts.Close()
	srv := &Server{Router: e.r, Signer: signer, Hub: e.hub, Land: ld, Inputs: in}
	e.ts = httptest.NewServer(srv.Handler())
	owner, _, _ := signer.Issue("owner-a", auth.RoleTrader)
	fund, _, _ := signer.Issue("fund-1", auth.RoleTrader)
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)

	if r := e.call("GET", "/api/v1/land/reference", "", nil); r.Status != 200 {
		t.Fatalf("reference %d", r.Status)
	}
	body := map[string]any{"kind": "lease", "title": "12 ha rainfed teff land", "country": "ET", "areaHaE1": 120, "currency": "ETB",
		"priceMinor": 500_000, "priceBasis": "per_ha_year", "leaseYears": 5, "water": "rainfed", "titleStatus": "registered_leasehold", "suitable": []int{15}}
	if r := e.call("POST", "/api/v1/land/listings", "", body); r.Status != 401 {
		t.Fatalf("anonymous %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/land/listings", ops, body); r.Status != 403 {
		t.Fatalf("operator %d", r.Status)
	}
	r := e.call("POST", "/api/v1/land/listings", owner, body)
	if r.Status != 201 {
		t.Fatalf("create %d %s", r.Status, r.Error)
	}
	var l land.Listing
	json.Unmarshal(r.Data, &l)
	body["kind"] = "swap"
	if r := e.call("POST", "/api/v1/land/listings", owner, body); r.Status != 422 {
		t.Fatalf("invalid %d", r.Status)
	}
	var ls []land.Listing
	r = e.call("GET", "/api/v1/land/listings?kind=lease&fao=15&minHaE1=100", "", nil)
	json.Unmarshal(r.Data, &ls)
	if r.Status != 200 || len(ls) != 1 || ls[0].Owner != "" {
		t.Fatalf("list %d %+v", r.Status, ls)
	}
	if r := e.call("GET", "/api/v1/land/listings?fao=x", "", nil); r.Status != 400 {
		t.Fatalf("bad fao %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/land/listings/"+l.ID, ops, nil); r.Status != 200 || !json.Valid(r.Data) {
		t.Fatalf("operator get %d", r.Status)
	}
	r = e.call("POST", "/api/v1/land/listings/"+l.ID+"/inquiries", fund, map[string]any{"message": "Can we visit in January?", "visit": true})
	if r.Status != 201 {
		t.Fatalf("inquiry %d %s", r.Status, r.Error)
	}
	var q land.Inquiry
	json.Unmarshal(r.Data, &q)
	if r := e.call("POST", "/api/v1/land/listings/"+l.ID+"/inquiries", fund, map[string]any{"message": "again"}); r.Status != 409 {
		t.Fatalf("second inquiry %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/land/inquiries/"+q.ID+"/reply", owner, map[string]any{"reply": "Yes, 12 January"}); r.Status != 200 {
		t.Fatalf("reply %d %s", r.Status, r.Error)
	}
	if r := e.call("POST", "/api/v1/land/listings/"+l.ID+"/sell", owner, nil); r.Status != 404 {
		t.Fatalf("unknown action %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/land/mine", owner, nil); r.Status != 200 {
		t.Fatalf("mine %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/land/summary", "", nil); r.Status != 200 {
		t.Fatalf("summary %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/land/listings/"+l.ID+"/close", owner, nil); r.Status != 200 {
		t.Fatalf("close %d %s", r.Status, r.Error)
	}

	// Inputs, vouchers and input credit.
	r = e.call("POST", "/api/v1/inputs/offers", owner, map[string]any{"category": "seed", "name": "Teff seed Quncho", "countries": []string{"ET"},
		"unit": "kg", "currency": "ETB", "priceMinor": 15_000})
	if r.Status != 201 {
		t.Fatalf("offer %d %s", r.Status, r.Error)
	}
	var of inputs.Offer
	json.Unmarshal(r.Data, &of)
	if r := e.call("GET", "/api/v1/inputs/offers?category=seed&country=ET", "", nil); r.Status != 200 {
		t.Fatalf("offers %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/inputs/vouchers", fund, map[string]any{"farmer": "farmer-abebe", "currency": "ETB", "amountMinor": 100_000}); r.Status != 201 {
		t.Fatalf("voucher %d %s", r.Status, r.Error)
	}
	r = e.call("POST", "/api/v1/inputs/offers/"+of.ID+"/orders", fund, map[string]any{"qty": 10, "country": "ET", "place": "Debre Zeit"})
	if r.Status != 201 {
		t.Fatalf("order %d %s", r.Status, r.Error)
	}
	var o inputs.Order
	json.Unmarshal(r.Data, &o)
	if r := e.call("POST", "/api/v1/inputs/orders/"+o.ID+"/confirm", fund, nil); r.Status != 403 {
		t.Fatalf("buyer confirms %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/inputs/orders/"+o.ID+"/confirm", owner, nil); r.Status != 200 {
		t.Fatalf("confirm %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/inputs/mine", owner, nil); r.Status != 200 {
		t.Fatalf("desk %d", r.Status)
	}
	r = e.call("POST", "/api/v1/finance/requests", owner, map[string]any{"currency": "ETB", "amountMinor": 2_000_000, "purpose": "Fertiliser", "tenorDays": 120, "country": "ET"})
	if r.Status != 201 {
		t.Fatalf("finance %d %s", r.Status, r.Error)
	}
	var f inputs.FinanceRequest
	json.Unmarshal(r.Data, &f)
	r = e.call("POST", "/api/v1/finance/requests/"+f.ID+"/offers", fund, map[string]any{"rateBpsYear": 1500})
	if r.Status != 201 {
		t.Fatalf("finance offer %d %s", r.Status, r.Error)
	}
	var fo inputs.FinanceOffer
	json.Unmarshal(r.Data, &fo)
	if r := e.call("GET", "/api/v1/finance/requests", "", nil); r.Status != 200 {
		t.Fatalf("finance list %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/finance/offers/"+fo.ID+"/accept", owner, nil); r.Status != 200 {
		t.Fatalf("accept %d %s", r.Status, r.Error)
	}
	if r := e.call("GET", "/api/v1/finance/mine", owner, nil); r.Status != 200 {
		t.Fatalf("finance desk %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/finance/requests/"+f.ID+"/withdraw", owner, nil); r.Status != 409 {
		t.Fatalf("withdraw agreed %d", r.Status)
	}
}
