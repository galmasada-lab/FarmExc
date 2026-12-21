package api

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/board"
	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func TestBoardAPI(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rec := &escrow.Records{Store: escrow.NewMemoryStore(), Fees: escrow.DefaultFeePolicy}
	bs := &board.Service{DB: db, Escrow: escrow.NewSandbox(rec)}
	if err := bs.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	e, signer := wizardEnv(t, t.TempDir())
	e.ts.Close()
	srv := &Server{Router: e.r, Signer: signer, Hub: e.hub, Board: bs}
	e.ts = httptest.NewServer(srv.Handler())
	farmer, _, _ := signer.Issue("farmer-amina", auth.RoleTrader)
	buyer, _, _ := signer.Issue("mill-co", auth.RoleTrader)
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)

	if r := e.call("GET", "/api/v1/board/quality?fao=15", "", nil); r.Status != 200 {
		t.Fatalf("quality: %d %s", r.Status, r.Error)
	}
	if r := e.call("GET", "/api/v1/board/quality?fao=1", "", nil); r.Status != 404 {
		t.Fatalf("unknown quality: %d", r.Status)
	}
	listing := map[string]any{"side": "sell", "fao": 15, "country": "ET", "qtyKg": 20000, "currency": "ETB", "unit": "q",
		"priceType": "fixed", "priceMinorPerT": 6_500_000, "harvestDate": "2099-01-01",
		"terms": map[string]any{"incoterm": "FCA", "place": "Adama co-op store", "packaging": "bag50", "deliverFrom": "2099-01-05", "deliverTo": "2099-02-05",
			"paymentMethod": "advance_balance", "advancePct": 20, "payDays": 2, "remedy": "arbitration", "grade": "Grade 1",
			"quality": map[string]any{"moisture_pct": 1300, "protein_pct": 1250}}}
	if r := e.call("POST", "/api/v1/board/listings", "", listing); r.Status != 401 {
		t.Fatalf("anonymous create: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/board/listings", ops, listing); r.Status != 403 {
		t.Fatalf("operator create: %d", r.Status)
	}
	r := e.call("POST", "/api/v1/board/listings", farmer, listing)
	if r.Status != 422 { // delivery more than two years ahead
		t.Fatalf("far future: %d %s", r.Status, r.Error)
	}
	terms := listing["terms"].(map[string]any)
	terms["deliverFrom"], terms["deliverTo"] = "2027-06-05", "2027-07-05"
	listing["harvestDate"] = "2027-06-01"
	r = e.call("POST", "/api/v1/board/listings", farmer, listing)
	if r.Status != 201 {
		t.Fatalf("create: %d %s", r.Status, r.Error)
	}
	var l board.Listing
	json.Unmarshal(r.Data, &l)
	if !l.Forward || l.Owner != "farmer-amina" || !l.Mine {
		t.Fatalf("listing %+v", l)
	}
	r = e.call("GET", "/api/v1/board/listings?fao=15&forward=yes", "", nil)
	var ls []board.Listing
	json.Unmarshal(r.Data, &ls)
	if r.Status != 200 || len(ls) != 1 || ls[0].Owner != "" {
		t.Fatalf("public list: %d %+v", r.Status, ls)
	}
	if r := e.call("GET", "/api/v1/board/listings?side=swap", "", nil); r.Status != 422 {
		t.Fatalf("bad filter: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/board/listings/"+l.ID, ops, nil); r.Status != 200 || !json.Valid(r.Data) {
		t.Fatalf("operator get: %d", r.Status)
	}
	r = e.call("POST", "/api/v1/board/listings/"+l.ID+"/bids", buyer, map[string]any{"qtyKg": 20000, "priceMinorPerT": 6_300_000, "note": "advance ok"})
	if r.Status != 201 {
		t.Fatalf("bid: %d %s", r.Status, r.Error)
	}
	var b board.Bid
	json.Unmarshal(r.Data, &b)
	if r := e.call("POST", "/api/v1/board/bids/"+b.ID+"/accept", buyer, nil); r.Status != 403 {
		t.Fatalf("self accept: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/board/bids/"+b.ID+"/dance", farmer, nil); r.Status != 422 {
		t.Fatalf("bad action: %d", r.Status)
	}
	r = e.call("POST", "/api/v1/board/bids/"+b.ID+"/accept", farmer, nil)
	if r.Status != 200 {
		t.Fatalf("accept: %d %s", r.Status, r.Error)
	}
	var ans struct {
		Deal board.Deal `json:"deal"`
	}
	json.Unmarshal(r.Data, &ans)
	if ans.Deal.AmountMinor != 126_000_000 || ans.Deal.Buyer != "mill-co" || !ans.Deal.Forward || ans.Deal.EscrowNote == "" {
		// ETB is not an escrow currency yet: the deal stands with a note.
		t.Fatalf("deal %+v", ans.Deal)
	}
	r = e.call("GET", "/api/v1/board/mine", buyer, nil)
	var m board.Mine
	json.Unmarshal(r.Data, &m)
	if r.Status != 200 || len(m.Deals) != 1 {
		t.Fatalf("mine %d %+v", r.Status, m)
	}
	if r := e.call("GET", "/api/v1/board/listings/"+l.ID+"/bids", farmer, nil); r.Status != 200 {
		t.Fatalf("thread: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/board/listings/"+l.ID+"/withdraw", buyer, nil); r.Status != 403 {
		t.Fatalf("stranger withdraw: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/board/listings/"+l.ID+"/withdraw", farmer, nil); r.Status != 409 { // closed by the deal
		t.Fatalf("withdraw closed: %d %s", r.Status, r.Error)
	}
}
