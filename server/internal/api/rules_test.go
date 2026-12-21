package api

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/efp"
	"github.com/galmasada-lab/farmexc/server/internal/marketdata"
	"github.com/galmasada-lab/farmexc/server/internal/options"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/refdata"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

func TestRulebookAndPuts(t *testing.T) {
	e := newEnv(t, t.TempDir())
	r := e.call("GET", "/api/v1/rules", "", nil)
	var rb Rulebook
	if r.Status != 200 || json.Unmarshal(r.Data, &rb) != nil || len(rb.Products) != len(contracts.Products) || len(rb.Holidays) < 6 {
		t.Fatalf("rules %d %s", r.Status, r.Data)
	}
	for _, p := range rb.Products {
		if p.Product == "WHT" && (len(p.Delivery.Grades) < 3 || len(p.SpreadFamily) != 2 || p.LimitBps != 1100) {
			t.Fatalf("wheat rules %+v", p)
		}
	}
	r = e.call("GET", "/api/v1/options/puts?symbol=FX-WHT-N27", "", nil)
	var pq struct{ Quotes []options.Quote }
	if r.Status != 200 || json.Unmarshal(r.Data, &pq) != nil || len(pq.Quotes) != 11 || pq.Quotes[10].FuturesCents != 23000 {
		t.Fatalf("chain %d %s", r.Status, r.Data)
	}
	if r = e.call("GET", "/api/v1/options/puts?symbol=FX-WHT-N27&strikeCents=21000", "", nil); r.Status != 200 {
		t.Fatalf("one strike %d %s", r.Status, r.Error)
	}
	for _, q := range []string{"symbol=FX-WHT-SPOT", "symbol=FX-WHT-N27&strikeCents=21010", "symbol=nope"} {
		if r = e.call("GET", "/api/v1/options/puts?"+q, "", nil); r.Status < 400 {
			t.Fatalf("%s accepted", q)
		}
	}
}

func TestSpreadOrders(t *testing.T) {
	e := newEnv(t, t.TempDir())
	mm, x := e.login("mm-test"), e.login("spreader")
	for _, o := range []OrderReq{
		{Symbol: "FX-WHT-H27", Side: "sell", Type: "limit", PriceCents: 23100, Qty: 2},
		{Symbol: "FX-WHT-K27", Side: "buy", Type: "limit", PriceCents: 23000, Qty: 2},
		{Symbol: "FX-CRN-H27", Side: "buy", Type: "limit", PriceCents: 19000, Qty: 1},
	} {
		if st, ev := e.order(mm, o); st != 200 || ev[0].Type != "accepted" {
			t.Fatalf("%+v: %d %+v", o, st, ev)
		}
	}
	// $1.00 under the limit of $0.75: refused, nothing trades.
	r := e.call("POST", "/api/v1/spreads", x, SpreadReq{Leg1: "FX-WHT-H27", Leg2: "FX-WHT-K27", Side: "buy", Qty: 2, PriceCents: 75})
	if r.Status != 422 {
		t.Fatalf("limit not respected: %d %s", r.Status, r.Data)
	}
	r = e.call("POST", "/api/v1/spreads", x, SpreadReq{Leg1: "FX-WHT-H27", Leg2: "FX-WHT-K27", Side: "buy", Qty: 2, PriceCents: 100})
	var out struct {
		Kind   string
		Events []marketdata.OrderEvent
	}
	json.Unmarshal(r.Data, &out)
	trades := 0
	for _, ev := range out.Events {
		if ev.Type == "trade" {
			trades++
		}
	}
	if r.Status != 200 || out.Kind != "calendar" || trades != 2 {
		t.Fatalf("calendar spread %d %s", r.Status, r.Data)
	}
	// Inter-commodity wheat/corn is allowed (same family, size and tick) but here not fillable.
	if r = e.call("POST", "/api/v1/spreads", x, SpreadReq{Leg1: "FX-WHT-H27", Leg2: "FX-CRN-H27", Side: "buy", Qty: 1, PriceCents: 5000}); r.Status != 422 || !strings.Contains(string(r.Data), "not fillable") {
		t.Fatalf("inter-commodity %d %s", r.Status, r.Data)
	}
	for _, bad := range []SpreadReq{
		{Leg1: "FX-WHT-SPOT", Leg2: "FX-WHT-H27", Side: "buy", Qty: 1},
		{Leg1: "FX-WHT-H27", Leg2: "FX-SOY-H27", Side: "buy", Qty: 1},
		{Leg1: "FX-WHT-H27", Leg2: "FX-WHT-K27", Side: "buy", Qty: 1, PriceCents: 10},
	} {
		if r = e.call("POST", "/api/v1/spreads", x, bad); r.Status < 400 {
			t.Fatalf("%+v accepted", bad)
		}
	}
}

func TestExchangeForPhysical(t *testing.T) {
	dsn := pgtest.DSN(t)
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := &efp.Store{DB: db, Now: time.Now}
	if err := store.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	hub := marketdata.NewHub(2)
	r, err := shard.Open(t.TempDir(), 2, contracts.All(day, 12), refdata.Opening, shard.Options{OnCommit: hub.OnCommit, Now: clock.now})
	if err != nil {
		t.Fatal(err)
	}
	hub.SetRouter(r)
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	e := &env{t: t, r: r, hub: hub, ts: httptest.NewServer((&Server{Router: r, Signer: signer, Hub: hub, EFP: store}).Handler())}
	t.Cleanup(e.close)
	farmer, miller := e.login("farmer-a"), e.login("miller-b")
	// The farmer sold 100 t of wheat to the miller and both swap their hedges: the farmer buys
	// back 2 futures from the miller at $231.
	r1 := e.call("POST", "/api/v1/efp", farmer, EFPReq{Symbol: "FX-WHT-H27", Side: "buy", Qty: 2, PriceCents: 23100, Counterparty: "miller-b",
		Physical: "100 t No. 2 milling wheat, FOB Ashdod, contract MB-2026-114"})
	var req efp.Request
	if r1.Status != 201 || json.Unmarshal(r1.Data, &req) != nil || req.Buyer != "farmer-a" || req.Seller != "miller-b" || req.Status != efp.Pending {
		t.Fatalf("propose %d %s", r1.Status, r1.Data)
	}
	if got := e.call("POST", "/api/v1/efp/1/accept", farmer, nil); got.Status != 403 {
		t.Fatalf("proposer accepted own EFP: %d", got.Status)
	}
	got := e.call("POST", "/api/v1/efp/1/accept", miller, nil)
	if got.Status != 200 || json.Unmarshal(got.Data, &req) != nil || req.Status != efp.Done || req.TradeID == 0 {
		t.Fatalf("accept %d %s %s", got.Status, got.Data, got.Error)
	}
	if again := e.call("POST", "/api/v1/efp/1/accept", miller, nil); again.Status != 409 {
		t.Fatalf("accepted twice: %d", again.Status)
	}
	// Off-book: not on the public tape.
	if tr := e.call("GET", "/api/v1/instruments/FX-WHT-H27/trades", "", nil); strings.Contains(string(tr.Data), "23100") {
		t.Fatalf("EFP on the tape: %s", tr.Data)
	}
	// Outside the daily limit: the accept fails and the request is closed as failed.
	e.call("POST", "/api/v1/efp", miller, EFPReq{Symbol: "FX-WHT-H27", Side: "sell", Qty: 1, PriceCents: 30000, Counterparty: "farmer-a", Physical: "50 t feed wheat"})
	if got := e.call("POST", "/api/v1/efp/2/accept", farmer, nil); got.Status != 422 {
		t.Fatalf("outside limit: %d %s", got.Status, got.Data)
	}
	list := e.call("GET", "/api/v1/efp", farmer, nil)
	var all []efp.Request
	if json.Unmarshal(list.Data, &all) != nil || len(all) != 2 || all[0].Status != efp.Failed {
		t.Fatalf("list %s", list.Data)
	}
	if bad := e.call("POST", "/api/v1/efp", farmer, EFPReq{Symbol: "FX-WHT-SPOT", Side: "buy", Qty: 1, PriceCents: 23000, Counterparty: "miller-b", Physical: "x y z"}); bad.Status != 400 {
		t.Fatalf("spot EFP %d", bad.Status)
	}
}
