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
