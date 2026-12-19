package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/rescue"
)

func TestRescueEndpoints(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	svc := rescue.NewService(db, func() time.Time { return now })
	if err := svc.Init(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, t.TempDir())
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Rescue: svc}).Handler())
	farmer, _, _ := signer.Issue("farmer-a", auth.RoleTrader)
	other, _, _ := signer.Issue("farmer-b", auth.RoleTrader)
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)

	lot := map[string]any{"product": "potato", "variety": "Diamant", "grade": "A", "kg": 52000,
		"location": map[string]any{"name": "Bogura cold store", "country": "BD", "point": map[string]any{"latE6": 24850000, "lonE6": 89370000}},
		"storage":  "cold", "storageTempC": 3, "harvestedOn": "2026-03-15", "sellBy": "2026-12-31"}

	if r := e.call("POST", "/api/v1/rescue/lots", "", lot); r.Status != 401 {
		t.Fatalf("anonymous intake: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/lots", ops, lot); r.Status != 403 {
		t.Fatalf("operator intake: %d", r.Status)
	}
	bad := map[string]any{}
	for k, v := range lot {
		bad[k] = v
	}
	bad["kg"] = 5
	if r := e.call("POST", "/api/v1/rescue/lots", farmer, bad); r.Status != 422 {
		t.Fatalf("bad lot: %d %s", r.Status, r.Error)
	}
	bad["kg"], bad["colour"] = 52000, "red"
	if r := e.call("POST", "/api/v1/rescue/lots", farmer, bad); r.Status != 400 {
		t.Fatalf("unknown field: %d", r.Status)
	}
	r := e.call("POST", "/api/v1/rescue/lots", farmer, lot)
	var lv rescue.LotView
	json.Unmarshal(r.Data, &lv)
	if r.Status != 201 || lv.ID != "lot-1" || lv.DaysLeft <= 0 {
		t.Fatalf("intake: %d %s", r.Status, r.Data)
	}
	r = e.call("GET", "/api/v1/rescue/lots/lot-1/options", farmer, nil)
	var val rescue.Valuation
	json.Unmarshal(r.Data, &val)
	if r.Status != 200 || len(val.Options) < 2 || val.Options[0].Kind != rescue.Commercial || !val.Simulated {
		t.Fatalf("options: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/rescue/lots/lot-1/options", other, nil); r.Status != 404 {
		t.Fatalf("other farmer options: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/admin/rescue/lots/lot-1/options", ops, nil); r.Status != 200 {
		t.Fatalf("operator options: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/admin/rescue/lots/lot-1/options", farmer, nil); r.Status != 403 {
		t.Fatalf("farmer on admin route: %d", r.Status)
	}
	// Public feed: no owner, no exact location.
	r = e.call("GET", "/api/v1/rescue/feed", "", nil)
	if r.Status != 200 || strings.Contains(string(r.Data), "farmer-a") || strings.Contains(string(r.Data), "Bogura") || strings.Contains(string(r.Data), "latE6") {
		t.Fatalf("feed leaks: %s", r.Data)
	}
	if r := e.call("GET", "/api/v1/rescue/catalog", "", nil); r.Status != 200 || !strings.Contains(string(r.Data), "fries_crisps") {
		t.Fatalf("catalog: %s", r.Data)
	}
	// Operator: destinations and plan.
	if r := e.call("GET", "/api/v1/admin/rescue/destinations", farmer, nil); r.Status != 403 {
		t.Fatal("farmer listed destinations")
	}
	d := rescue.DemoDestinations()[1]
	d.PriceCentsPerT = 15000
	if r := e.call("PUT", "/api/v1/admin/rescue/destinations/other-id", ops, d); r.Status != 400 {
		t.Fatalf("id mismatch: %d", r.Status)
	}
	if r := e.call("PUT", "/api/v1/admin/rescue/destinations/"+d.ID, ops, d); r.Status != 200 {
		t.Fatalf("put destination: %d %s", r.Status, r.Error)
	}
	d.Pathway = "juice"
	if r := e.call("PUT", "/api/v1/admin/rescue/destinations/"+d.ID, ops, d); r.Status != 422 {
		t.Fatalf("bad destination: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/admin/rescue/plan", farmer, nil); r.Status != 403 {
		t.Fatal("farmer ran plan")
	}
	r = e.call("POST", "/api/v1/admin/rescue/plan", ops, nil)
	var pr struct {
		Impact rescue.Impact `json:"impact"`
	}
	json.Unmarshal(r.Data, &pr)
	if r.Status != 200 || pr.Impact.RescuedKg != 52000 {
		t.Fatalf("plan: %d %s", r.Status, r.Data)
	}
	r = e.call("GET", "/api/v1/rescue/impact", "", nil)
	var im rescue.PublicImpact
	json.Unmarshal(r.Data, &im)
	if r.Status != 200 || im.RescuedKg != 52000 || im.OpenLots != 1 {
		t.Fatalf("impact: %s", r.Data)
	}
	// Withdraw.
	if r := e.call("POST", "/api/v1/rescue/lots/lot-1/withdraw", other, nil); r.Status != 404 {
		t.Fatalf("other withdrew: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/lots/lot-1/withdraw", farmer, nil); r.Status != 200 {
		t.Fatalf("withdraw: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/lots/lot-1/withdraw", farmer, nil); r.Status != 409 {
		t.Fatalf("double withdraw: %d", r.Status)
	}
	r = e.call("GET", "/api/v1/rescue/lots", farmer, nil)
	if r.Status != 200 || !strings.Contains(string(r.Data), `"withdrawn"`) {
		t.Fatalf("mine: %s", r.Data)
	}
}

func TestRescueNotConfigured(t *testing.T) {
	e := newEnv(t, t.TempDir())
	if r := e.call("GET", "/api/v1/rescue/feed", "", nil); r.Status != 503 {
		t.Fatalf("%d", r.Status)
	}
}

func TestRescueMarketEndpoints(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	svc := rescue.NewService(db, func() time.Time { return now })
	ctx := context.Background()
	if err := svc.Init(ctx, true); err != nil {
		t.Fatal(err)
	}
	imp := rescue.DemoDestinations()[0]
	imp.Account = "buyer-my"
	if err := svc.PutDestination(ctx, "ops", imp); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, t.TempDir())
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Rescue: svc}).Handler())
	farmer, _, _ := signer.Issue("farmer-a", auth.RoleTrader)
	buyer, _, _ := signer.Issue("buyer-my", auth.RoleTrader)
	other, _, _ := signer.Issue("farmer-b", auth.RoleTrader)
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)
	lot := map[string]any{"product": "potato", "grade": "A", "kg": 26000,
		"location": map[string]any{"name": "Bogura cold store", "country": "BD", "point": map[string]any{"latE6": 24850000, "lonE6": 89370000}},
		"storage":  "cold", "storageTempC": 3, "harvestedOn": "2026-03-15", "sellBy": "2026-12-31"}
	if r := e.call("POST", "/api/v1/rescue/lots", farmer, lot); r.Status != 201 {
		t.Fatalf("intake %d", r.Status)
	}
	offer := map[string]any{"kind": "instant", "ttlMinutes": 30}
	if r := e.call("POST", "/api/v1/rescue/lots/lot-1/offers", ops, offer); r.Status != 403 {
		t.Fatalf("operator offer: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/lots/lot-1/offers", other, offer); r.Status != 404 {
		t.Fatalf("other farmer offer: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/lots/lot-1/offers", farmer, map[string]any{"kind": "auction"}); r.Status != 422 {
		t.Fatalf("bad kind: %d", r.Status)
	}
	r := e.call("POST", "/api/v1/rescue/lots/lot-1/offers", farmer, offer)
	var ov rescue.OfferView
	json.Unmarshal(r.Data, &ov)
	if r.Status != 201 || ov.ID != "offer-1" || len(ov.Buyers) != 1 {
		t.Fatalf("offer: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/rescue/offers", "", nil); r.Status != 401 {
		t.Fatalf("anonymous offers: %d", r.Status)
	}
	r = e.call("GET", "/api/v1/rescue/offers", buyer, nil)
	var open []rescue.OfferView
	json.Unmarshal(r.Data, &open)
	if r.Status != 200 || len(open) != 1 || open[0].Buyers != nil || strings.Contains(string(r.Data), "farmer-a") {
		t.Fatalf("buyer offers: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/rescue/offers/offer-1/accept", other, nil); r.Status != 404 {
		t.Fatalf("not offered: %d", r.Status)
	}
	r = e.call("POST", "/api/v1/rescue/offers/offer-1/accept", buyer, nil)
	var deal rescue.Deal
	json.Unmarshal(r.Data, &deal)
	if r.Status != 201 || deal.Kg != 26000 || deal.Shipment.ID != "shp-1" || !deal.Simulated {
		t.Fatalf("accept: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/rescue/offers/offer-1/accept", buyer, nil); r.Status != 409 {
		t.Fatalf("accept twice: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/rescue/lots/lot-1/offers", farmer, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"accepted"`) {
		t.Fatalf("lot offers: %d %s", r.Status, r.Data)
	}
	// Shipment milestones: operator, then the buyer's inspection.
	if r := e.call("POST", "/api/v1/admin/rescue/shipments/shp-1/advance", farmer, map[string]any{"state": "goods_in_transit", "note": ""}); r.Status != 403 {
		t.Fatalf("farmer on admin route: %d", r.Status)
	}
	for _, st := range []string{"goods_in_transit", "arrived"} {
		if r := e.call("POST", "/api/v1/admin/rescue/shipments/shp-1/advance", ops, map[string]any{"state": st, "note": "carrier"}); r.Status != 200 {
			t.Fatalf("advance %s: %d %s", st, r.Status, r.Error)
		}
	}
	if r := e.call("POST", "/api/v1/rescue/shipments/shp-1/inspect", farmer, map[string]any{"grade": "A"}); r.Status != 404 {
		t.Fatalf("farmer inspects: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/shipments/shp-1/inspect", buyer, map[string]any{"grade": ""}); r.Status != 422 {
		t.Fatalf("inspect without grade: %d", r.Status)
	}
	// Grade C against an agreed A: the simulated escrow goes to dispute for the operator.
	if r := e.call("POST", "/api/v1/rescue/shipments/shp-1/inspect", buyer, map[string]any{"grade": "C", "defectBps": 100, "note": "bruising"}); r.Status != 200 || !strings.Contains(string(r.Data), `"disputed"`) {
		t.Fatalf("inspect: %d %s %s", r.Status, r.Error, r.Data)
	}
	if r := e.call("GET", "/api/v1/admin/rescue/disputes", farmer, nil); r.Status != 403 {
		t.Fatalf("farmer lists disputes: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/admin/rescue/disputes", ops, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"shp-1"`) {
		t.Fatalf("disputes: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/admin/rescue/shipments/shp-1/resolve", ops, map[string]any{"release": true, "note": "surveyor: grade A after sorting"}); r.Status != 200 || !strings.Contains(string(r.Data), `"released"`) {
		t.Fatalf("resolve: %d %s", r.Status, r.Error)
	}
	if r := e.call("GET", "/api/v1/rescue/my-score", buyer, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"grade":"new"`) || !strings.Contains(string(r.Data), `"upheldDisputeBps":0`) {
		t.Fatalf("my score: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/rescue/shipments", farmer, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"inspected"`) {
		t.Fatalf("shipments: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/rescue/my-destinations", buyer, nil); r.Status != 200 || !strings.Contains(string(r.Data), imp.ID) {
		t.Fatalf("my destinations: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/rescue/my-destinations", farmer, nil); r.Status != 200 || string(r.Data) != "[]" {
		t.Fatalf("farmer destinations: %d %s", r.Status, r.Data)
	}
	// Tenders, bids and alerts through the API (R3, R4).
	if r := e.call("GET", "/api/v1/rescue/alerts", buyer, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"kind":"lot"`) {
		t.Fatalf("buyer alerts: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/rescue/alerts/read", buyer, map[string]any{"upTo": 0}); r.Status != 200 || !strings.Contains(string(r.Data), `"read":`) {
		t.Fatalf("read alerts: %d %s", r.Status, r.Data)
	}
	tender := map[string]any{"destinationId": imp.ID, "kg": 5000, "deliverBy": "2026-12-31", "maxCentsPerT": 40000, "openHours": 24}
	if r := e.call("POST", "/api/v1/rescue/tenders", farmer, tender); r.Status != 422 {
		t.Fatalf("tender for someone else's destination: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/tenders", ops, tender); r.Status != 403 {
		t.Fatalf("operator tender: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/tenders", buyer, tender); r.Status != 201 || !strings.Contains(string(r.Data), `"tender-1"`) {
		t.Fatalf("tender: %d %s", r.Status, r.Error)
	}
	if r := e.call("GET", "/api/v1/rescue/tenders", other, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"tender-1"`) || strings.Contains(string(r.Data), "buyer-my") {
		t.Fatalf("open tenders: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/rescue/tenders/tender-1/bids", other, map[string]any{"lotId": "lot-1", "centsPerT": 30000}); r.Status != 404 {
		t.Fatalf("bid with another's lot: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/rescue/my-tenders", buyer, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"tender-1"`) {
		t.Fatalf("my tenders: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/rescue/tenders/tender-1/bids/bid-9/award", buyer, nil); r.Status != 404 {
		t.Fatalf("award unknown bid: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/tenders/tender-1/close", buyer, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"closed"`) {
		t.Fatalf("close: %d %s", r.Status, r.Data)
	}
	// Standing orders through the API.
	if r := e.call("POST", "/api/v1/rescue/standing-orders", buyer, map[string]any{"destinationId": imp.ID, "kg": 5000, "discountBps": 300}); r.Status != 201 {
		t.Fatalf("standing: %d %s", r.Status, r.Error)
	}
	if r := e.call("GET", "/api/v1/rescue/standing-orders", buyer, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"so-1"`) {
		t.Fatalf("my standing: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/rescue/lots/lot-1/sell", farmer, map[string]any{"destId": "standing:so-1"}); r.Status != 422 {
		t.Fatalf("sell a sold-out lot: %d %s", r.Status, r.Error)
	}
	if r := e.call("POST", "/api/v1/rescue/standing-orders/so-1/cancel", buyer, nil); r.Status != 200 {
		t.Fatalf("cancel: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/standing-orders/so-1/cancel", buyer, nil); r.Status != 409 {
		t.Fatalf("cancel twice: %d", r.Status)
	}
}

func TestRescueLiveAndExchangeEndpoints(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	svc := rescue.NewService(db, func() time.Time { return now })
	if err := svc.Init(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, t.TempDir())
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Rescue: svc}).Handler())
	farmer, _, _ := signer.Issue("farmer-a", auth.RoleTrader)
	buyer, _, _ := signer.Issue("buyer-b", auth.RoleTrader)
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)

	lot := map[string]any{"product": "wheat", "grade": "A", "kg": 100000,
		"location": map[string]any{"name": "Bogura store", "country": "BD", "point": map[string]any{"latE6": 24850000, "lonE6": 89370000}},
		"storage":  "ambient", "storageTempC": 25, "harvestedOn": "2026-11-01",
		"details": map[string]any{"category": "surplus", "chainStage": "warehouse", "region": "Rajshahi", "reason": "price_collapse", "recurrence": "once"}}
	r := e.call("POST", "/api/v1/rescue/lots", farmer, lot)
	var lv rescue.LotView
	json.Unmarshal(r.Data, &lv)
	if r.Status != 201 || lv.Freshness.Status == "" || lv.Details.Region != "Rajshahi" || lv.Kind != "live" {
		t.Fatalf("intake %d %s", r.Status, r.Data)
	}
	lot["details"] = map[string]any{"chainStage": "shop"}
	if r := e.call("POST", "/api/v1/rescue/lots", farmer, lot); r.Status != 422 {
		t.Fatalf("bad chain stage %d", r.Status)
	}
	// Feed carries the record fields and freshness.
	r = e.call("GET", "/api/v1/rescue/feed", "", nil)
	if r.Status != 200 || !strings.Contains(string(r.Data), `"region":"Rajshahi"`) || !strings.Contains(string(r.Data), `"freshness"`) {
		t.Fatalf("feed %s", r.Data)
	}
	// Confirm: owner only.
	if r := e.call("POST", "/api/v1/rescue/lots/"+lv.ID+"/confirm", buyer, nil); r.Status != 404 {
		t.Fatalf("other confirms %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/lots/"+lv.ID+"/confirm", farmer, map[string]any{"kgLeft": 90000}); r.Status != 200 || !strings.Contains(string(r.Data), `"kg":90000`) {
		t.Fatalf("confirm %d %s", r.Status, r.Data)
	}
	// Market check is public and shows no owner or exact place.
	r = e.call("GET", "/api/v1/rescue/lots/"+lv.ID+"/insight", "", nil)
	if r.Status != 200 || strings.Contains(string(r.Data), "farmer-a") || strings.Contains(string(r.Data), "Bogura") || !strings.Contains(string(r.Data), `"kind":"reference"`) {
		t.Fatalf("insight %d %s", r.Status, r.Data)
	}
	// Share, board, take.
	if r := e.call("POST", "/api/v1/rescue/lots/"+lv.ID+"/share", ops, map[string]any{"askCentsPerT": 25000}); r.Status != 403 {
		t.Fatalf("operator shares %d", r.Status)
	}
	r = e.call("POST", "/api/v1/rescue/lots/"+lv.ID+"/share", farmer, map[string]any{"askCentsPerT": 25000})
	var l rescue.Listing
	json.Unmarshal(r.Data, &l)
	if r.Status != 201 || l.Symbol != "FX-WHT-SPOT" || l.ContractLots != 1 {
		t.Fatalf("share %d %s", r.Status, r.Data)
	}
	r = e.call("GET", "/api/v1/rescue/exchange-board?symbol=FX-WHT-SPOT", "", nil)
	if r.Status != 200 || !strings.Contains(string(r.Data), l.ID) || strings.Contains(string(r.Data), "farmer-a") {
		t.Fatalf("board %s", r.Data)
	}
	if r := e.call("GET", "/api/v1/rescue/listings", farmer, nil); r.Status != 200 || !strings.Contains(string(r.Data), l.ID) {
		t.Fatalf("mine %s", r.Data)
	}
	if r := e.call("POST", "/api/v1/rescue/listings/"+l.ID+"/take", "", nil); r.Status != 401 {
		t.Fatalf("anonymous take %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/listings/"+l.ID+"/take", buyer, map[string]any{"kg": 40000}); r.Status != 201 {
		t.Fatalf("take %d %s", r.Status, r.Error)
	}
	if r := e.call("POST", "/api/v1/rescue/listings/"+l.ID+"/withdraw", buyer, nil); r.Status != 404 {
		t.Fatalf("buyer withdraws %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/listings/"+l.ID+"/withdraw", farmer, nil); r.Status != 200 {
		t.Fatalf("withdraw %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/rescue/catalog", "", nil); !strings.Contains(string(r.Data), `"symbol":"FX-WHT-SPOT"`) || !strings.Contains(string(r.Data), `"confirmEveryHours":24`) {
		t.Fatalf("catalog %s", r.Data)
	}
}
