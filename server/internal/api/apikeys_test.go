package api

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/apikeys"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/board"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func TestAPIKeys(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ks := &apikeys.Store{DB: db}
	bs := &board.Service{DB: db, Now: func() time.Time { return day }}
	if err := ks.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := bs.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	e, signer := wizardEnv(t, t.TempDir())
	e.ts.Close()
	srv := &Server{Router: e.r, Signer: signer, Hub: e.hub, Board: bs, APIKeys: ks}
	e.ts = httptest.NewServer(srv.Handler())
	buyer, _, _ := signer.Issue("mill-co", auth.RoleTrader)
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)

	if r := e.call("POST", "/api/v1/apikeys", ops, map[string]any{"name": "x", "scope": "read"}); r.Status != 403 {
		t.Fatalf("operator key: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/apikeys", buyer, map[string]any{"name": "x", "scope": "admin"}); r.Status != 422 {
		t.Fatalf("bad scope: %d", r.Status)
	}
	var read, trade apikeys.Created
	r := e.call("POST", "/api/v1/apikeys", buyer, map[string]any{"name": "ERP read", "scope": "read"})
	if r.Status != 201 {
		t.Fatalf("create: %d %s", r.Status, r.Error)
	}
	json.Unmarshal(r.Data, &read)
	r = e.call("POST", "/api/v1/apikeys", buyer, map[string]any{"name": "ERP trade", "scope": "trade"})
	json.Unmarshal(r.Data, &trade)
	if read.Secret == "" || trade.Secret == "" {
		t.Fatal("no key returned")
	}

	// A read key reads the account's own data but cannot write.
	if r := e.call("GET", "/api/v1/board/mine", read.Secret, nil); r.Status != 200 {
		t.Fatalf("read key GET: %d %s", r.Status, r.Error)
	}
	buy := map[string]any{"side": "buy", "fao": 56, "country": "KE", "qtyKg": 30000, "currency": "KES", "unit": "t", "priceType": "open",
		"terms": map[string]any{"incoterm": "DAP", "place": "Nairobi mill", "packaging": "bag90", "deliverFrom": day.Format("2006-01-02"), "deliverTo": day.AddDate(0, 0, 20).Format("2006-01-02"),
			"paymentMethod": "escrow_on_inspection", "payDays": 2, "remedy": "price_discount"}}
	if r := e.call("POST", "/api/v1/board/listings", read.Secret, buy); r.Status != 403 {
		t.Fatalf("read key POST: %d", r.Status)
	}
	r = e.call("POST", "/api/v1/board/listings", trade.Secret, buy)
	if r.Status != 201 {
		t.Fatalf("trade key POST: %d %s", r.Status, r.Error)
	}
	var l board.Listing
	json.Unmarshal(r.Data, &l)
	// Public endpoints recognise the key's account.
	r = e.call("GET", "/api/v1/board/listings/"+l.ID, read.Secret, nil)
	json.Unmarshal(r.Data, &l)
	if !l.Mine {
		t.Fatalf("key's listing not marked mine: %+v", l)
	}
	// Keys never manage keys.
	if r := e.call("GET", "/api/v1/apikeys", trade.Secret, nil); r.Status != 403 {
		t.Fatalf("key lists keys: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/apikeys", trade.Secret, map[string]any{"name": "y", "scope": "trade"}); r.Status != 403 {
		t.Fatalf("key makes key: %d", r.Status)
	}
	var list []apikeys.Key
	r = e.call("GET", "/api/v1/apikeys", buyer, nil)
	json.Unmarshal(r.Data, &list)
	if len(list) != 2 {
		t.Fatalf("list %+v", list)
	}
	if r := e.call("POST", "/api/v1/apikeys/"+read.ID+"/revoke", buyer, nil); r.Status != 200 {
		t.Fatalf("revoke: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/board/mine", read.Secret, nil); r.Status != 401 {
		t.Fatalf("revoked key: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/board/mine", "fxk_nonsense", nil); r.Status != 401 {
		t.Fatalf("junk key: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/apikeys/"+trade.ID+"/revoke", ops, nil); r.Status != 404 {
		t.Fatalf("other account revokes: %d", r.Status)
	}
}
