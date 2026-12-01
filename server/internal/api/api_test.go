package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/refdata"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

var day = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

type env struct {
	t   *testing.T
	ts  *httptest.Server
	r   *shard.Router
	dir string
}

func newEnv(t *testing.T, dir string) *env {
	t.Helper()
	r, err := shard.Open(dir, 2, contracts.All(day, 12), refdata.Opening, shard.Options{})
	if err != nil {
		t.Fatal(err)
	}
	signer, err := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, r: r, dir: dir, ts: httptest.NewServer((&Server{Router: r, Signer: signer}).Handler())}
	t.Cleanup(e.close)
	return e
}

func (e *env) close() {
	e.ts.Close()
	e.r.Close()
}

type reply struct {
	Status int
	Mode   string          `json:"mode"`
	Data   json.RawMessage `json:"data"`
	Error  string          `json:"error"`
	Header http.Header
}

func (e *env) call(method, path, token string, body any) reply {
	e.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out reply
	raw, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(raw, &out); err != nil {
		e.t.Fatalf("%s %s: non-JSON response %q", method, path, raw)
	}
	out.Status, out.Header = resp.StatusCode, resp.Header
	// D1: every single response is marked simulated.
	if out.Mode != "simulation" || resp.Header.Get("X-FarmExc-Mode") != "simulation" {
		e.t.Fatalf("%s %s: response not marked simulation: %s", method, path, raw)
	}
	return out
}

func (e *env) login(account string) string {
	e.t.Helper()
	r := e.call("POST", "/api/v1/session", "", map[string]string{"account": account})
	if r.Status != 200 {
		e.t.Fatalf("login %s: %d %s", account, r.Status, r.Error)
	}
	var s sessionResp
	json.Unmarshal(r.Data, &s)
	return s.Token
}

func (e *env) order(tok string, req OrderReq) (int, []OrderEvent) {
	e.t.Helper()
	r := e.call("POST", "/api/v1/orders", tok, req)
	var o OrderResp
	json.Unmarshal(r.Data, &o)
	if r.Status != 200 && r.Status != 422 {
		e.t.Fatalf("order: %d %s", r.Status, r.Error)
	}
	return r.Status, o.Events
}

func (e *env) depth(sym string) Depth {
	e.t.Helper()
	r := e.call("GET", "/api/v1/instruments/"+sym+"/book?depth=20", "", nil)
	if r.Status != 200 {
		e.t.Fatalf("depth %s: %d %s", sym, r.Status, r.Error)
	}
	var d Depth
	json.Unmarshal(r.Data, &d)
	return d
}

func TestHealthAndInstruments(t *testing.T) {
	e := newEnv(t, t.TempDir())
	if r := e.call("GET", "/healthz", "", nil); r.Status != 200 {
		t.Fatalf("healthz %d", r.Status)
	}
	r := e.call("GET", "/api/v1/instruments", "", nil)
	var list []Instrument
	if err := json.Unmarshal(r.Data, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != len(contracts.All(day, 12)) {
		t.Fatalf("%d instruments", len(list))
	}
	var wheat, coffee *Instrument
	for i := range list {
		switch list[i].Symbol {
		case "FX-WHT-H27":
			wheat = &list[i]
		case "FX-KCA-SPOT":
			coffee = &list[i]
		}
	}
	if wheat == nil || wheat.SettleCents != 23_000 || wheat.TickCents != 25 || wheat.Month != "2027-03" || wheat.LastTradingDay != "2027-03-12" || wheat.Status != "open" {
		t.Fatalf("wheat %+v", wheat)
	}
	if coffee == nil || coffee.Match != "pro-rata" || coffee.Month != "" {
		t.Fatalf("coffee %+v", coffee)
	}
}

func TestOrderLifecycle(t *testing.T) {
	e := newEnv(t, t.TempDir())
	alice, bob := e.login("alice"), e.login("bob")
	const sym = "FX-WHT-H27"

	st, ev := e.order(alice, OrderReq{Symbol: sym, Side: "sell", Type: "limit", PriceCents: 23_050, Qty: 10})
	if st != 200 || len(ev) != 1 || ev[0].Type != "accepted" || ev[0].PriceCents != 23_050 {
		t.Fatalf("sell: %d %+v", st, ev)
	}
	askID := ev[0].OrderID

	// Amend: lower quantity keeps priority, then a price change.
	r := e.call("PATCH", fmt.Sprintf("/api/v1/orders/%s/%d", sym, askID), alice, AmendReq{PriceCents: 23_050, Qty: 8})
	if r.Status != 200 || !strings.Contains(string(r.Data), "priority kept") {
		t.Fatalf("amend: %d %s", r.Status, r.Data)
	}
	r = e.call("PATCH", fmt.Sprintf("/api/v1/orders/%s/%d", sym, askID), alice, AmendReq{PriceCents: 23_025, Qty: 8})
	if r.Status != 200 || !strings.Contains(string(r.Data), "priority reset") {
		t.Fatalf("amend price: %d %s", r.Status, r.Data)
	}
	// Bob cannot touch Alice's order.
	if r := e.call("DELETE", fmt.Sprintf("/api/v1/orders/%s/%d", sym, askID), bob, nil); r.Status != 422 {
		t.Fatalf("foreign cancel: %d %s", r.Status, r.Data)
	}

	d := e.depth(sym)
	if len(d.Asks) != 1 || d.Asks[0].PriceCents != 23_025 || d.Asks[0].Qty != 8 || len(d.Bids) != 0 {
		t.Fatalf("depth %+v", d)
	}

	// Bob lifts 5: he sees his taker fill, not Alice's account.
	st, ev = e.order(bob, OrderReq{Symbol: sym, Side: "buy", Type: "limit", TIF: "ioc", PriceCents: 23_100, Qty: 5})
	if st != 200 || len(ev) != 2 || ev[1].Type != "trade" || ev[1].Role != "taker" || ev[1].Side != "buy" || ev[1].Qty != 5 || ev[1].PriceCents != 23_025 {
		t.Fatalf("buy: %+v", ev)
	}
	r = e.call("POST", "/api/v1/orders", bob, OrderReq{Symbol: sym, Side: "buy", Type: "market", Qty: 1})
	if strings.Contains(string(r.Data), "alice") {
		t.Fatalf("counterparty disclosed: %s", r.Data)
	}

	d = e.depth(sym)
	if d.LastCents != 23_025 || d.Asks[0].Qty != 2 {
		t.Fatalf("after trade %+v", d)
	}

	// Alice cancels the rest.
	r = e.call("DELETE", fmt.Sprintf("/api/v1/orders/%s/%d", sym, askID), alice, nil)
	var o OrderResp
	json.Unmarshal(r.Data, &o)
	if r.Status != 200 || len(o.Events) != 1 || o.Events[0].Type != "cancelled" || o.Events[0].Qty != 2 {
		t.Fatalf("cancel: %d %s", r.Status, r.Data)
	}
	if d := e.depth(sym); len(d.Asks) != 0 {
		t.Fatalf("book not empty: %+v", d)
	}
}

func TestVisibleShowsOnlyTheCallersSide(t *testing.T) {
	p, _ := contracts.Lookup("CRN")
	ev := []book.Event{
		{Type: book.EvAccepted, Seq: 7, Symbol: "FX-CRN-SPOT", OrderID: 9, Account: "alice", Qty: 2, Price: 760},
		{Type: book.EvTrade, Seq: 7, Symbol: "FX-CRN-SPOT", OrderID: 9, Account: "alice", TakerSide: book.Sell, MakerID: 4, MakerAccount: "bob", Price: 759, Qty: 2, TradeID: 3},
		{Type: book.EvTriggered, Seq: 7, Symbol: "FX-CRN-SPOT", OrderID: 5, Account: "carol"},
	}
	taker := Visible(ev, "alice", p)
	if len(taker) != 2 || taker[1].Role != "taker" || taker[1].Side != "sell" || taker[1].OrderID != 9 || taker[1].PriceCents != 18_975 {
		t.Fatalf("taker %+v", taker)
	}
	maker := Visible(ev, "bob", p)
	if len(maker) != 1 || maker[0].Role != "maker" || maker[0].Side != "buy" || maker[0].OrderID != 4 || maker[0].TradeID != 3 {
		t.Fatalf("maker %+v", maker)
	}
	if got := Visible(ev, "carol", p); len(got) != 1 || got[0].Type != "triggered" {
		t.Fatalf("carol %+v", got)
	}
	if got := Visible(ev, "dave", p); len(got) != 0 || got == nil {
		t.Fatalf("dave %+v", got)
	}
}

func TestValidation(t *testing.T) {
	e := newEnv(t, t.TempDir())
	tok := e.login("carol")
	cases := []struct {
		name   string
		method string
		path   string
		token  string
		body   any
		status int
	}{
		{"no token", "POST", "/api/v1/orders", "", OrderReq{Symbol: "FX-WHT-SPOT"}, 401},
		{"bad token", "POST", "/api/v1/orders", tok + "x", OrderReq{Symbol: "FX-WHT-SPOT"}, 401},
		{"unknown symbol", "POST", "/api/v1/orders", tok, OrderReq{Symbol: "FX-XXX-SPOT", Side: "buy", Type: "limit", PriceCents: 100, Qty: 1}, 404},
		{"unlisted month", "POST", "/api/v1/orders", tok, OrderReq{Symbol: "FX-WHT-H35", Side: "buy", Type: "limit", PriceCents: 100, Qty: 1}, 404},
		{"bad side", "POST", "/api/v1/orders", tok, OrderReq{Symbol: "FX-WHT-SPOT", Side: "hold", Type: "limit", PriceCents: 23_000, Qty: 1}, 400},
		{"bad type", "POST", "/api/v1/orders", tok, OrderReq{Symbol: "FX-WHT-SPOT", Side: "buy", Type: "twap", PriceCents: 23_000, Qty: 1}, 400},
		{"bad tif", "POST", "/api/v1/orders", tok, OrderReq{Symbol: "FX-WHT-SPOT", Side: "buy", Type: "limit", TIF: "gtd", PriceCents: 23_000, Qty: 1}, 400},
		{"off tick", "POST", "/api/v1/orders", tok, OrderReq{Symbol: "FX-WHT-SPOT", Side: "buy", Type: "limit", PriceCents: 23_010, Qty: 1}, 400},
		{"float price", "POST", "/api/v1/orders", tok, `{"symbol":"FX-WHT-SPOT","side":"buy","type":"limit","priceCents":230.5,"qty":1}`, 400},
		{"unknown field", "POST", "/api/v1/orders", tok, `{"symbol":"FX-WHT-SPOT","account":"alice"}`, 400},
		{"trailing data", "POST", "/api/v1/orders", tok, `{"symbol":"FX-WHT-SPOT"}{}`, 400},
		{"huge body", "POST", "/api/v1/orders", tok, `{"symbol":"` + strings.Repeat("A", 10_000) + `"}`, 413},
		{"zero qty", "POST", "/api/v1/orders", tok, OrderReq{Symbol: "FX-WHT-SPOT", Side: "buy", Type: "limit", PriceCents: 23_000}, 422},
		{"outside daily limit", "POST", "/api/v1/orders", tok, OrderReq{Symbol: "FX-WHT-SPOT", Side: "buy", Type: "limit", PriceCents: 30_000, Qty: 1}, 422},
		{"bad order id", "DELETE", "/api/v1/orders/FX-WHT-SPOT/abc", tok, nil, 400},
		{"unknown order", "DELETE", "/api/v1/orders/FX-WHT-SPOT/999999", tok, nil, 422},
		{"amend without price", "PATCH", "/api/v1/orders/FX-WHT-SPOT/1", tok, AmendReq{Qty: 1}, 400},
		{"bad depth", "GET", "/api/v1/instruments/FX-WHT-SPOT/book?depth=0", "", nil, 400},
		{"unknown book", "GET", "/api/v1/instruments/FX-XXX-SPOT/book", "", nil, 404},
		{"reserved account", "POST", "/api/v1/session", "", map[string]string{"account": "mm-sim-1"}, 400},
		{"bad account", "POST", "/api/v1/session", "", map[string]string{"account": "A B"}, 400},
		{"empty body", "POST", "/api/v1/session", "", nil, 400},
		{"not found", "GET", "/nope", "", nil, 404},
		{"wrong method", "PUT", "/api/v1/orders", tok, nil, 405},
	}
	for _, c := range cases {
		r := e.call(c.method, c.path, c.token, c.body)
		if r.Status != c.status {
			t.Errorf("%s: status %d, want %d (%s %s)", c.name, r.Status, c.status, r.Error, r.Data)
		}
	}
	// A non-JSON content type is refused.
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/v1/session", strings.NewReader("account=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 415 {
		t.Fatalf("form post: %d", resp.StatusCode)
	}
}

func TestStateSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	e := newEnv(t, dir)
	tok := e.login("dave")
	for i := int64(0); i < 20; i++ {
		e.order(tok, OrderReq{Symbol: "FX-SOY-K27", Side: "buy", Type: "limit", PriceCents: 39_000 + 25*i, Qty: 1 + i})
	}
	before := e.depth("FX-SOY-K27")
	e.close()
	e2 := newEnv(t, dir)
	after := e2.depth("FX-SOY-K27")
	if fmt.Sprint(before) != fmt.Sprint(after) {
		t.Fatalf("before %+v\nafter %+v", before, after)
	}
	// The old token still works after restart (same secret).
	if st, _ := e2.order(tok, OrderReq{Symbol: "FX-SOY-K27", Side: "sell", Type: "market", Qty: 1}); st != 200 {
		t.Fatalf("order after restart: %d", st)
	}
}

// TestConcurrentClients runs many HTTP clients against the full stack and checks that no book
// is ever crossed and that what clients were told matches the engine's final state.
func TestConcurrentClients(t *testing.T) {
	e := newEnv(t, t.TempDir())
	syms := []string{"FX-WHT-SPOT", "FX-CRN-H27", "FX-KCA-SPOT", "FX-LCT-G27", "FX-URE-SPOT"}
	clients, per := 12, 150
	if testing.Short() {
		per = 40
	}
	var mu sync.Mutex
	accepted, traded, cancelled := map[string]int64{}, map[string]int64{}, map[string]int64{}
	var wg sync.WaitGroup
	for c := 0; c < clients; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			tok := e.login(fmt.Sprintf("client-%d", c))
			rng := rand.New(rand.NewSource(int64(c)))
			for i := 0; i < per; i++ {
				sym := syms[rng.Intn(len(syms))]
				cn, _ := contracts.ParseSymbol(sym)
				side := []string{"buy", "sell"}[rng.Intn(2)]
				px := refdata.Opening(cn) + cn.Product.TickCents*int64(rng.Intn(11)-5)
				_, ev := e.order(tok, OrderReq{Symbol: sym, Side: side, Type: "limit", PriceCents: px, Qty: 1 + int64(rng.Intn(10))})
				mu.Lock()
				for _, x := range ev {
					switch x.Type {
					case "accepted":
						accepted[sym] += x.Qty
					case "trade":
						traded[sym] += x.Qty // taker view: each trade reported once to its taker here
					case "cancelled":
						cancelled[sym] += x.Qty
					}
				}
				mu.Unlock()
			}
		}(c)
	}
	wg.Wait()
	for _, sym := range syms {
		d := e.depth(sym)
		if len(d.Bids) > 0 && len(d.Asks) > 0 && d.Bids[0].PriceCents >= d.Asks[0].PriceCents {
			t.Fatalf("%s crossed: %+v", sym, d)
		}
		var resting int64
		for _, l := range append(d.Bids, d.Asks...) {
			resting += l.Qty
		}
		if accepted[sym] != 2*traded[sym]+cancelled[sym]+resting {
			t.Fatalf("%s: accepted %d != 2*traded %d + cancelled %d + resting %d", sym, accepted[sym], traded[sym], cancelled[sym], resting)
		}
	}
}
