package api

import (
	"bytes"
	"context"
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
	"github.com/galmasada-lab/farmexc/server/internal/delivery"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/marketdata"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/refdata"
	"github.com/galmasada-lab/farmexc/server/internal/risk"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
	"github.com/galmasada-lab/farmexc/server/internal/ws"
)

var day = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// clock is a settable test clock shared by the engine shards.
var clock = &testClock{t: day}

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

type env struct {
	hub *marketdata.Hub
	t   *testing.T
	ts  *httptest.Server
	r   *shard.Router
	dir string
}

func newEnv(t *testing.T, dir string) *env {
	t.Helper()
	hub := marketdata.NewHub(2)
	r, err := shard.Open(dir, 2, contracts.All(day, 12), refdata.Opening, shard.Options{OnCommit: hub.OnCommit, Now: clock.now})
	if err != nil {
		t.Fatal(err)
	}
	hub.SetRouter(r)
	signer, err := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, r: r, dir: dir, hub: hub, ts: httptest.NewServer((&Server{Router: r, Signer: signer, Hub: hub}).Handler())}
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

func (e *env) order(tok string, req OrderReq) (int, []marketdata.OrderEvent) {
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
	taker := marketdata.Visible(ev, "alice", p)
	if len(taker) != 2 || taker[1].Role != "taker" || taker[1].Side != "sell" || taker[1].OrderID != 9 || taker[1].PriceCents != 18_975 {
		t.Fatalf("taker %+v", taker)
	}
	maker := marketdata.Visible(ev, "bob", p)
	if len(maker) != 1 || maker[0].Role != "maker" || maker[0].Side != "buy" || maker[0].OrderID != 4 || maker[0].TradeID != 3 {
		t.Fatalf("maker %+v", maker)
	}
	if got := marketdata.Visible(ev, "carol", p); len(got) != 1 || got[0].Type != "triggered" {
		t.Fatalf("carol %+v", got)
	}
	if got := marketdata.Visible(ev, "dave", p); len(got) != 0 || got == nil {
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

type streamClient struct {
	t *testing.T
	c *ws.Conn
}

func (e *env) dialStream() *streamClient {
	e.t.Helper()
	c, err := ws.Dial("ws"+strings.TrimPrefix(e.ts.URL, "http")+"/api/v1/stream", nil)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { c.Close() })
	return &streamClient{t: e.t, c: c}
}

func (s *streamClient) send(v any) {
	b, _ := json.Marshal(v)
	if err := s.c.WriteMessage(ws.OpText, b); err != nil {
		s.t.Fatal(err)
	}
}

func (s *streamClient) next() map[string]any {
	s.t.Helper()
	s.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, b, err := s.c.ReadMessage()
	if err != nil {
		s.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		s.t.Fatal(err)
	}
	if m["mode"] != "simulation" {
		s.t.Fatalf("stream message not marked simulation: %s", b)
	}
	return m
}

func TestStreamEndToEnd(t *testing.T) {
	e := newEnv(t, t.TempDir())
	alice, bob := e.login("alice"), e.login("bob")
	const sym = "FX-CTN-SPOT"

	anon := e.dialStream()
	anon.send(map[string]any{"op": "subscribe", "channels": []string{"l2:" + sym, "trades:" + sym, "l3:" + sym, "l2:FX-NOPE-SPOT"}})
	snapL2 := anon.next()
	if snapL2["type"] != "snapshot" || snapL2["channel"] != "l2:"+sym {
		t.Fatalf("l2 snapshot %v", snapL2)
	}
	if m := anon.next(); m["type"] != "snapshot" || m["channel"] != "trades:"+sym {
		t.Fatalf("trades snapshot %v", m)
	}
	if m := anon.next(); m["type"] != "error" || !strings.Contains(m["error"].(string), "authentication required") {
		t.Fatalf("anonymous l3: %v", m)
	}
	if m := anon.next(); m["type"] != "error" {
		t.Fatalf("unknown symbol: %v", m)
	}

	priv := e.dialStream()
	priv.send(map[string]any{"op": "auth", "token": "nope"})
	if m := priv.next(); m["type"] != "error" {
		t.Fatalf("bad token: %v", m)
	}
	priv.send(map[string]any{"op": "auth", "token": alice})
	if m := priv.next(); m["type"] != "authenticated" {
		t.Fatalf("auth: %v", m)
	}
	priv.send(map[string]any{"op": "auth", "token": bob})
	if m := priv.next(); m["type"] != "error" {
		t.Fatalf("account switch allowed: %v", m)
	}
	priv.send(map[string]any{"op": "subscribe", "channels": []string{"orders", "l3:" + sym}})
	if m := priv.next(); m["type"] != "subscribed" || m["channel"] != "orders" {
		t.Fatalf("orders: %v", m)
	}
	if m := priv.next(); m["type"] != "snapshot" || m["channel"] != "l3:"+sym {
		t.Fatalf("l3: %v", m)
	}

	// Alice rests an offer; Bob lifts it. Alice learns of her fill as maker over the stream.
	e.order(alice, OrderReq{Symbol: sym, Side: "sell", Type: "limit", PriceCents: 150_050, Qty: 3})
	e.order(bob, OrderReq{Symbol: sym, Side: "buy", Type: "limit", PriceCents: 150_050, Qty: 2})

	if m := anon.next(); m["type"] != "delta" || m["channel"] != "l2:"+sym || m["seq"].(float64) != snapL2["seq"].(float64)+1 {
		t.Fatalf("l2 delta 1: %v", m)
	}
	if m := anon.next(); m["channel"] != "l2:"+sym {
		t.Fatalf("l2 delta 2: %v", m)
	}
	tr := anon.next()
	if tr["channel"] != "trades:"+sym || !strings.Contains(fmt.Sprint(tr["data"]), "150050") {
		t.Fatalf("trade: %v", tr)
	}
	if strings.Contains(fmt.Sprint(tr), "alice") || strings.Contains(fmt.Sprint(tr), "bob") {
		t.Fatalf("public tape discloses accounts: %v", tr)
	}
	var sawFill bool
	for i := 0; i < 6 && !sawFill; i++ {
		m := priv.next()
		if m["channel"] == "orders" && strings.Contains(fmt.Sprint(m["data"]), "role:maker") {
			sawFill = true
		}
	}
	if !sawFill {
		t.Fatal("maker fill not delivered on the private stream")
	}

	// Unsubscribe, ping, garbage, unknown op.
	anon.send(map[string]any{"op": "unsubscribe", "channels": []string{"trades:" + sym}})
	if m := anon.next(); m["type"] != "unsubscribed" {
		t.Fatalf("unsubscribe: %v", m)
	}
	anon.send(map[string]any{"op": "ping"})
	if m := anon.next(); m["type"] != "pong" {
		t.Fatalf("ping: %v", m)
	}
	anon.c.WriteMessage(ws.OpText, []byte("{"))
	if m := anon.next(); m["type"] != "error" {
		t.Fatalf("garbage: %v", m)
	}
	anon.send(map[string]any{"op": "dance"})
	if m := anon.next(); m["type"] != "error" {
		t.Fatalf("unknown op: %v", m)
	}

	// REST history matches.
	r := e.call("GET", "/api/v1/instruments/"+sym+"/trades?limit=5", "", nil)
	var trades []marketdata.Trade
	json.Unmarshal(r.Data, &trades)
	if r.Status != 200 || len(trades) != 1 || trades[0].PriceCents != 150_050 || trades[0].Qty != 2 || trades[0].Aggressor != "buy" {
		t.Fatalf("trades: %d %s", r.Status, r.Data)
	}
	r = e.call("GET", "/api/v1/instruments/"+sym+"/candles?interval=5m", "", nil)
	var candles []marketdata.Candle
	json.Unmarshal(r.Data, &candles)
	if r.Status != 200 || len(candles) != 1 || candles[0].Volume != 2 || candles[0].Time%300 != 0 {
		t.Fatalf("candles: %d %s", r.Status, r.Data)
	}
	for path, want := range map[string]int{
		"/api/v1/instruments/" + sym + "/candles?interval=2m": 400,
		"/api/v1/instruments/" + sym + "/trades?limit=0":      400,
		"/api/v1/instruments/FX-NOPE-SPOT/trades":             404,
	} {
		if r := e.call("GET", path, "", nil); r.Status != want {
			t.Errorf("%s: %d want %d", path, r.Status, want)
		}
	}
	// A cross-origin browser page cannot open the stream.
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/v1/stream", nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	req.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("cross-origin upgrade: %d", resp.StatusCode)
	}
}

type fakeAccounts struct {
	mu     sync.Mutex
	opened map[string]int
	fail   bool
}

func (f *fakeAccounts) Open(_ context.Context, a string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return fmt.Errorf("database down")
	}
	f.opened[a]++
	return nil
}

func (f *fakeAccounts) Summary(_ context.Context, a string) (AccountSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return AccountSummary{}, fmt.Errorf("database down")
	}
	return AccountSummary{Account: a, Currency: "USD", CashCents: 42}, nil
}

func TestAccountEndpoint(t *testing.T) {
	e := newEnv(t, t.TempDir())
	tok := e.login("nobody") // the default env has no account service
	if r := e.call("GET", "/api/v1/account", tok, nil); r.Status != 503 {
		t.Fatalf("no account service: %d", r.Status)
	}
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	fa := &fakeAccounts{opened: map[string]int{}}
	e.ts.Close()
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Accounts: fa}).Handler())
	tok = e.login("alice")
	e.login("alice")
	if fa.opened["alice"] != 2 {
		t.Fatalf("session did not open the account: %v", fa.opened)
	}
	r := e.call("GET", "/api/v1/account", tok, nil)
	var s AccountSummary
	json.Unmarshal(r.Data, &s)
	if r.Status != 200 || s.Account != "alice" || s.CashCents != 42 || s.Positions == nil {
		t.Fatalf("account: %d %+v %s", r.Status, s, r.Data)
	}
	if r := e.call("GET", "/api/v1/account", "", nil); r.Status != 401 {
		t.Fatalf("unauthenticated: %d", r.Status)
	}
	fa.fail = true
	if r := e.call("POST", "/api/v1/session", "", map[string]string{"account": "bob"}); r.Status != 503 {
		t.Fatalf("session while ledger down: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/account", tok, nil); r.Status != 503 || strings.Contains(r.Error, "database") {
		t.Fatalf("account while ledger down: %d %q", r.Status, r.Error)
	}
}

func TestPreTradeRiskCheck(t *testing.T) {
	e := newEnv(t, t.TempDir())
	rk := risk.New(ledger.DefaultFees)
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Risk: rk}).Handler())
	// This env's shards feed only the market-data hub, so this test covers the gateway wiring; the
	// risk engine's event handling is tested in package risk and end to end in cmd/farmexcd.
	tok := e.login("pauper")
	st, ev := e.order(tok, OrderReq{Symbol: "FX-WHT-H27", Side: "buy", Type: "limit", PriceCents: 23000, Qty: 1})
	if st != 422 || len(ev) != 1 || ev[0].Type != "rejected" || !strings.Contains(ev[0].Reason, "insufficient collateral") {
		t.Fatalf("unfunded order: %d %+v", st, ev)
	}
	rk.Deposit("pauper", 2_000_00)
	st, ev = e.order(tok, OrderReq{Symbol: "FX-WHT-H27", Side: "buy", Type: "limit", PriceCents: 23000, Qty: 1})
	if st != 200 || ev[0].Type != "accepted" {
		t.Fatalf("funded order: %d %+v", st, ev)
	}
	// The risk engine did not see the acceptance (not wired to this env's shards), so an amend of
	// an order it does not know is left to the engine.
	r := e.call("PATCH", fmt.Sprintf("/api/v1/orders/FX-WHT-H27/%d", ev[0].OrderID), tok, AmendReq{PriceCents: 23000, Qty: 1})
	if r.Status != 200 {
		t.Fatalf("amend: %d %s", r.Status, r.Data)
	}
}

func TestDeliveryEndpoints(t *testing.T) {
	ctx := context.Background()
	l, err := ledger.Open(ctx, pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	e := newEnv(t, t.TempDir())
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	dv := &delivery.Service{L: l, Now: time.Now}
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Delivery: dv}).Handler())
	alice, _, _ := signer.Issue("alice", auth.RoleTrader)
	bob, _, _ := signer.Issue("bob", auth.RoleTrader)
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)
	f := ledger.Fill{Shard: 0, TradeID: 7, Seq: 7, TSNanos: time.Now().UnixNano(), Symbol: "FX-WHT-SPOT", PriceCents: 23000, Qty: 1,
		Taker: "alice", Maker: "bob", TakerSide: "buy", NotionalCents: 23000 * 50, Spot: true}
	if err := l.PostTrades(ctx, 0, 7, []ledger.Fill{f}); err != nil {
		t.Fatal(err)
	}
	r := e.call("GET", "/api/v1/escrows", alice, nil)
	var es []delivery.Escrow
	json.Unmarshal(r.Data, &es)
	if r.Status != 200 || len(es) != 1 || es[0].ID != "s0:t7" || es[0].State != "funded" {
		t.Fatalf("escrows: %d %s", r.Status, r.Data)
	}
	receipt := map[string]any{"product": "WHT", "grade": "No. 2", "units": 50, "location": "Ashdod", "warehouse": "Sim Terminal", "owner": "bob"}
	if r := e.call("POST", "/api/v1/admin/receipts", bob, receipt); r.Status != 403 {
		t.Fatalf("trader issued a receipt: %d", r.Status)
	}
	r = e.call("POST", "/api/v1/admin/receipts", ops, receipt)
	var rc delivery.Receipt
	json.Unmarshal(r.Data, &rc)
	if r.Status != 200 || rc.ID == 0 || rc.Owner != "bob" {
		t.Fatalf("issue receipt: %d %s", r.Status, r.Data)
	}
	for _, c := range []struct {
		method, path, tok string
		body              any
		want              int
	}{
		{"POST", "/api/v1/escrows/s0:t7/ship", alice, map[string]any{"receiptId": rc.ID}, 403},
		{"POST", "/api/v1/escrows/s0:t99/ship", bob, map[string]any{"receiptId": rc.ID}, 404},
		{"POST", "/api/v1/escrows/s0:t7/accept", alice, nil, 409},
		{"POST", "/api/v1/escrows/s0:t7/ship", bob, map[string]any{"receiptId": rc.ID, "extra": 1}, 400},
		{"POST", "/api/v1/escrows/s0:t7/ship", bob, map[string]any{"receiptId": rc.ID}, 200},
		{"POST", "/api/v1/admin/escrows/s0:t7/inspect", alice, map[string]any{"passed": true, "grade": "No. 2", "reportSha256": strings.Repeat("0", 64)}, 403},
		{"POST", "/api/v1/admin/escrows/s0:t7/inspect", ops, map[string]any{"passed": true, "grade": "No. 2", "reportSha256": "x"}, 422},
		{"POST", "/api/v1/admin/escrows/s0:t7/inspect", ops, map[string]any{"passed": true, "grade": "No. 2", "reportSha256": strings.Repeat("0", 64)}, 200},
		{"GET", "/api/v1/escrows/s0:t7", signerTok(t, signer, "carol"), nil, 404},
		{"POST", "/api/v1/escrows/s0:t7/accept", alice, nil, 200},
		{"POST", "/api/v1/admin/escrows/s0:t7/resolve", ops, map[string]any{"outcome": "keep", "note": "x"}, 400},
	} {
		if r := e.call(c.method, c.path, c.tok, c.body); r.Status != c.want {
			t.Fatalf("%s %s: %d (%s %s), want %d", c.method, c.path, r.Status, r.Error, r.Data, c.want)
		}
	}
	r = e.call("GET", "/api/v1/escrows/s0:t7", ops, nil)
	var got delivery.Escrow
	json.Unmarshal(r.Data, &got)
	if got.State != "released" || len(got.Events) != 3 || len(got.Inspections) != 1 {
		t.Fatalf("final escrow: %s", r.Data)
	}
	for path, want := range map[string]int{"/api/v1/admin/escrows": 200, "/api/v1/admin/escrows?state=released": 200, "/api/v1/admin/escrows?state=bogus": 422} {
		if r := e.call("GET", path, ops, nil); r.Status != want {
			t.Fatalf("%s: %d", path, r.Status)
		}
	}
	if r := e.call("GET", "/api/v1/admin/escrows", alice, nil); r.Status != 403 {
		t.Fatalf("trader read the escrow queue: %d", r.Status)
	}
	r = e.call("GET", "/api/v1/admin/escrows?state=released", ops, nil)
	var all []delivery.Escrow
	json.Unmarshal(r.Data, &all)
	if len(all) != 1 || all[0].ID != "s0:t7" {
		t.Fatalf("queue: %s", r.Data)
	}
	r = e.call("GET", "/api/v1/admin/escrows?state=disputed", ops, nil)
	if strings.TrimSpace(string(r.Data)) != "[]" {
		t.Fatalf("empty queue: %s", r.Data)
	}
	r = e.call("GET", "/api/v1/receipts", alice, nil)
	var rs []delivery.Receipt
	json.Unmarshal(r.Data, &rs)
	if len(rs) != 1 || rs[0].ID != rc.ID || rs[0].Status != "free" {
		t.Fatalf("alice's receipts: %s", r.Data)
	}
}

func signerTok(t *testing.T, s *auth.Signer, acct string) string {
	tok, _, err := s.Issue(acct, auth.RoleTrader)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// An env whose shards feed a real risk engine, so previews and open orders reflect the book.
func newRiskEnv(t *testing.T) (*env, *risk.Engine) {
	t.Helper()
	hub := marketdata.NewHub(2)
	rk := risk.New(ledger.DefaultFees)
	r, err := shard.Open(t.TempDir(), 2, contracts.All(day, 12), refdata.Opening, shard.Options{Now: clock.now,
		OnCommit: func(id int, e *book.Engine, a []shard.Applied) {
			hub.OnCommit(id, e, a)
			rk.OnCommit(id, e, a)
		}})
	if err != nil {
		t.Fatal(err)
	}
	hub.SetRouter(r)
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	e := &env{t: t, r: r, hub: hub, ts: httptest.NewServer((&Server{Router: r, Signer: signer, Hub: hub, Risk: rk}).Handler())}
	t.Cleanup(e.close)
	return e, rk
}

func TestPreviewAndOpenOrders(t *testing.T) {
	e, rk := newRiskEnv(t)
	tok := e.login("alice")
	rk.Deposit("alice", 10_000_00)
	const fut = "FX-WHT-H27"

	pv := func(req OrderReq) (int, PreviewResp, string) {
		r := e.call("POST", "/api/v1/orders/preview", tok, req)
		var p PreviewResp
		json.Unmarshal(r.Data, &p)
		return r.Status, p, r.Error
	}
	st, p, _ := pv(OrderReq{Symbol: fut, Side: "buy", Type: "limit", PriceCents: 23000, Qty: 7})
	if st != 200 || !p.Accepted || p.Reason != "" || p.NotionalCents != 7*50*23000 || p.MaxFeeCents != 7*150 ||
		p.Before.InitialCents != 0 || p.After.InitialCents != 7*137_500 || p.After.AvailableCents != 10_000_00-7*137_500 || p.Before.EquityCents != 10_000_00 {
		t.Fatalf("preview: %d %+v", st, p)
	}
	st, p, _ = pv(OrderReq{Symbol: fut, Side: "buy", Type: "limit", PriceCents: 23000, Qty: 8})
	if st != 200 || p.Accepted || !strings.Contains(p.Reason, "insufficient collateral") {
		t.Fatalf("unaffordable preview: %d %+v", st, p)
	}
	// Validation is the order endpoint's.
	for _, c := range []struct {
		req  OrderReq
		want int
	}{
		{OrderReq{Symbol: fut, Side: "buy", Type: "limit", PriceCents: 23001, Qty: 1}, 400},
		{OrderReq{Symbol: fut, Side: "hold", Type: "limit", PriceCents: 23000, Qty: 1}, 400},
		{OrderReq{Symbol: fut, Side: "buy", Type: "limit", PriceCents: 23000, Qty: 0}, 400},
		{OrderReq{Symbol: fut, Side: "buy", Type: "limit", PriceCents: 23000, Qty: 1 << 62}, 400},
		{OrderReq{Symbol: "FX-NOPE-H27", Side: "buy", Type: "limit", PriceCents: 23000, Qty: 1}, 404},
	} {
		if st, _, msg := pv(c.req); st != c.want {
			t.Fatalf("%+v: %d %q, want %d", c.req, st, msg, c.want)
		}
	}
	if r := e.call("POST", "/api/v1/orders/preview", "", OrderReq{Symbol: fut, Side: "buy", Type: "limit", PriceCents: 23000, Qty: 1}); r.Status != 401 {
		t.Fatalf("unauthenticated preview: %d", r.Status)
	}

	// Nothing was submitted by the previews.
	list := func(tok string) []OpenOrder {
		r := e.call("GET", "/api/v1/orders", tok, nil)
		if r.Status != 200 {
			t.Fatalf("open orders: %d %s", r.Status, r.Error)
		}
		var oo []OpenOrder
		json.Unmarshal(r.Data, &oo)
		if oo == nil {
			t.Fatalf("open orders not a list: %s", r.Data)
		}
		return oo
	}
	if oo := list(tok); len(oo) != 0 {
		t.Fatalf("previews left orders: %+v", oo)
	}
	st, ev := e.order(tok, OrderReq{Symbol: fut, Side: "buy", Type: "limit", PriceCents: 23000, Qty: 5})
	if st != 200 {
		t.Fatalf("order: %d %+v", st, ev)
	}
	id := ev[0].OrderID
	mm := e.login("bob")
	rk.Deposit("bob", 10_000_00)
	if st, ev := e.order(mm, OrderReq{Symbol: fut, Side: "sell", Type: "limit", PriceCents: 23000, Qty: 2}); st != 200 {
		t.Fatalf("bob: %d %+v", st, ev)
	}
	oo := list(tok)
	if len(oo) != 1 || oo[0] != (OpenOrder{Symbol: fut, OrderID: id, Side: "buy", Type: "limit", PriceCents: 23000, Qty: 5, FilledQty: 2}) {
		t.Fatalf("open orders after partial fill: %+v", oo)
	}
	if oo := list(mm); len(oo) != 0 {
		t.Fatalf("bob's filled order listed: %+v", oo)
	}
	// Amend down keeps the order; cancel removes it.
	if r := e.call("PATCH", fmt.Sprintf("/api/v1/orders/%s/%d", fut, id), tok, AmendReq{PriceCents: 22975, Qty: 4}); r.Status != 200 {
		t.Fatalf("amend: %d %s", r.Status, r.Error)
	}
	if oo := list(tok); len(oo) != 1 || oo[0].PriceCents != 22975 || oo[0].Qty-oo[0].FilledQty != 2 {
		t.Fatalf("after amend: %+v", oo)
	}
	if r := e.call("DELETE", fmt.Sprintf("/api/v1/orders/%s/%d", fut, oo[0].OrderID), tok, nil); r.Status != 200 {
		t.Fatalf("cancel: %d %s", r.Status, r.Error)
	}
	if oo := list(tok); len(oo) != 0 {
		t.Fatalf("after cancel: %+v", oo)
	}
}

func TestPreviewWithoutRiskView(t *testing.T) {
	e := newEnv(t, t.TempDir())
	tok := e.login("alice")
	if r := e.call("GET", "/api/v1/orders", tok, nil); r.Status != 503 {
		t.Fatalf("open orders without risk: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/orders/preview", tok, OrderReq{Symbol: "FX-WHT-H27", Side: "buy", Type: "limit", PriceCents: 23000, Qty: 1}); r.Status != 503 {
		t.Fatalf("preview without risk: %d", r.Status)
	}
}

func TestFillsEndpoint(t *testing.T) {
	ctx := context.Background()
	l, err := ledger.Open(ctx, pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	e := newEnv(t, t.TempDir())
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Fills: l}).Handler())
	alice := signerTok(t, signer, "alice")
	base := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC).UnixNano()
	var fs []ledger.Fill
	for i := uint64(1); i <= 5; i++ {
		sym := "FX-WHT-Z26"
		if i == 5 {
			sym = "FX-WHT-SPOT"
		}
		fs = append(fs, ledger.Fill{Shard: 0, TradeID: i, Seq: i, TSNanos: base + int64(i)*1e9, Symbol: sym, PriceCents: 23000, Qty: int64(i),
			Taker: "alice", Maker: "bob", TakerSide: "buy", NotionalCents: 23000 * 50 * int64(i), Spot: i == 5})
	}
	if err := l.PostTrades(ctx, 0, 5, fs); err != nil {
		t.Fatal(err)
	}
	r := e.call("GET", "/api/v1/fills?limit=2", alice, nil)
	var p FillsPage
	if err := json.Unmarshal(r.Data, &p); err != nil || r.Status != 200 {
		t.Fatalf("fills: %d %s %v", r.Status, r.Data, err)
	}
	if len(p.Fills) != 2 || p.Fills[0].ID != "s0:t5" || p.Fills[0].Side != "buy" || p.Fills[0].Liquidity != "taker" ||
		p.Fills[0].FeeCents != 5*150 || p.Fills[0].NotionalCents != 23000*50*5 || p.Fills[0].TimeMs != (base+5e9)/1e6 || p.Next == "" {
		t.Fatalf("first page: %s", r.Data)
	}
	if strings.Contains(string(r.Data), "bob") {
		t.Fatalf("counterparty disclosed: %s", r.Data)
	}
	r = e.call("GET", "/api/v1/fills?limit=2&before="+p.Next, alice, nil)
	json.Unmarshal(r.Data, &p)
	if len(p.Fills) != 2 || p.Fills[0].ID != "s0:t3" || p.Next == "" {
		t.Fatalf("second page: %s", r.Data)
	}
	r = e.call("GET", "/api/v1/fills?symbol=FX-WHT-SPOT", signerTok(t, signer, "bob"), nil)
	p = FillsPage{}
	json.Unmarshal(r.Data, &p)
	if len(p.Fills) != 1 || p.Fills[0].Side != "sell" || p.Fills[0].Liquidity != "maker" || p.Fills[0].FeeCents != 5*50 || p.Next != "" {
		t.Fatalf("bob's spot fills: %s", r.Data)
	}
	r = e.call("GET", "/api/v1/fills", signerTok(t, signer, "carol"), nil)
	if r.Status != 200 || strings.TrimSpace(string(r.Data)) != `{"fills":[]}` {
		t.Fatalf("empty history: %d %s", r.Status, r.Data)
	}
	for path, want := range map[string]int{
		"/api/v1/fills?limit=0":           400,
		"/api/v1/fills?limit=501":         400,
		"/api/v1/fills?limit=x":           400,
		"/api/v1/fills?symbol=FX-XXX-Z26": 400,
		"/api/v1/fills?before=1.2":        400,
		"/api/v1/fills?before=1.0.1":      200,
	} {
		if r := e.call("GET", path, alice, nil); r.Status != want {
			t.Fatalf("%s: %d %s, want %d", path, r.Status, r.Error, want)
		}
	}
	if r := e.call("GET", "/api/v1/fills", "", nil); r.Status != 401 {
		t.Fatalf("no token: %d", r.Status)
	}
	e.ts.Close()
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub}).Handler())
	if r := e.call("GET", "/api/v1/fills", alice, nil); r.Status != 503 {
		t.Fatalf("not configured: %d", r.Status)
	}
}

func TestAdminBreakerOverride(t *testing.T) {
	e := newEnv(t, t.TempDir())
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	ops := signerTok(t, signer, "ops")
	adminTok, _, _ := signer.Issue("ops", auth.RoleAdmin)
	trader := e.login("alice")
	sym := "FX-WHT-H27"
	status := func() string {
		r := e.call("GET", "/api/v1/instruments", "", nil)
		var list []Instrument
		json.Unmarshal(r.Data, &list)
		for _, i := range list {
			if i.Symbol == sym {
				return i.Status
			}
		}
		return ""
	}
	for _, c := range []struct {
		path, tok string
		body      any
		want      int
	}{
		{"/api/v1/admin/instruments/" + sym + "/halt", "", map[string]string{"reason": "test halt"}, 401},
		{"/api/v1/admin/instruments/" + sym + "/halt", trader, map[string]string{"reason": "test halt"}, 403},
		{"/api/v1/admin/instruments/" + sym + "/halt", ops, map[string]string{"reason": "test halt"}, 403},
		{"/api/v1/admin/instruments/FX-XXX-H27/halt", adminTok, map[string]string{"reason": "test halt"}, 404},
		{"/api/v1/admin/instruments/" + sym + "/halt", adminTok, map[string]string{"reason": "x"}, 422},
		{"/api/v1/admin/instruments/" + sym + "/halt", adminTok, map[string]string{"reason": "<b>bad</b>"}, 422},
		{"/api/v1/admin/instruments/" + sym + "/halt", adminTok, map[string]any{"reason": "ok", "extra": 1}, 400},
	} {
		if r := e.call("POST", c.path, c.tok, c.body); r.Status != c.want {
			t.Fatalf("%s: %d %s, want %d", c.path, r.Status, r.Error, c.want)
		}
	}
	if status() != "open" {
		t.Fatal("refused calls changed the status")
	}
	r := e.call("POST", "/api/v1/admin/instruments/"+sym+"/halt", adminTok, map[string]string{"reason": "Weather emergency review"})
	if r.Status != 200 || !strings.Contains(string(r.Data), `"status":"halted"`) || status() != "halted" {
		t.Fatalf("halt: %d %s / %s", r.Status, r.Data, status())
	}
	st, ev := e.order(trader, OrderReq{Symbol: sym, Side: "buy", Type: "limit", TIF: "gtc", PriceCents: 23000, Qty: 1})
	if st != 422 || len(ev) == 0 || ev[0].Type != "rejected" {
		t.Fatalf("order on a halted market: %d %+v", st, ev)
	}
	// The halt is an engine command: it survives a restart (journal replay).
	e.ts.Close()
	e.r.Close()
	e2 := newEnv(t, e.dir)
	e = e2
	if status() != "halted" {
		t.Fatal("halt lost on restart")
	}
	r = e.call("POST", "/api/v1/admin/instruments/"+sym+"/resume", adminTok, nil)
	if r.Status != 200 || status() != "open" {
		t.Fatalf("resume: %d %s", r.Status, r.Data)
	}
	if st, _ := e.order(trader, OrderReq{Symbol: sym, Side: "buy", Type: "limit", TIF: "gtc", PriceCents: 23000, Qty: 1}); st != 200 {
		t.Fatalf("order after resume: %d", st)
	}
	// Without a delivery service the escrow queue says so.
	if r := e.call("GET", "/api/v1/admin/escrows", adminTok, nil); r.Status != 503 {
		t.Fatalf("escrow queue without delivery: %d", r.Status)
	}
}
