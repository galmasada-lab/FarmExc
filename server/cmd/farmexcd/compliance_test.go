package main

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
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

type node struct {
	t     *testing.T
	ts    *httptest.Server
	close func() error
}

func startNode(t *testing.T, data, db string) *node {
	t.Helper()
	srv, closeAll, err := Build(Config{Listen: "127.0.0.1:0", Data: data, Shards: 2, Secret: []byte(secret), Horizon: 3, DB: db, Close: 21 * time.Hour, NoMarketMaker: true, NoTradingHours: true},
		nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	n := &node{t: t, ts: httptest.NewServer(srv.Handler), close: closeAll}
	t.Cleanup(n.stop)
	return n
}

func (n *node) stop() {
	if n.ts != nil {
		n.ts.Close()
		if err := n.close(); err != nil {
			n.t.Error(err)
		}
		n.ts = nil
	}
}

func (n *node) call(method, path, tok string, body any) (int, json.RawMessage) {
	n.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, n.ts.URL+path, rd)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		n.t.Fatal(err)
	}
	defer resp.Body.Close()
	var env struct {
		Mode  string          `json:"mode"`
		Data  json.RawMessage `json:"data"`
		Error string          `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil || env.Mode != "simulation" {
		n.t.Fatalf("%s %s: %v / mode %q", method, path, err, env.Mode)
	}
	if env.Error != "" {
		return resp.StatusCode, json.RawMessage(`"` + env.Error + `"`)
	}
	return resp.StatusCode, env.Data
}

func (n *node) login(acct string) string {
	n.t.Helper()
	st, d := n.call("POST", "/api/v1/session", "", map[string]any{"account": acct, "password": "compliance test password", "create": true})
	if st == http.StatusConflict { // already registered on an earlier start: sign in
		st, d = n.call("POST", "/api/v1/session", "", map[string]any{"account": acct, "password": "compliance test password"})
	}
	var s struct{ Token string }
	if st != 200 || json.Unmarshal(d, &s) != nil {
		n.t.Fatalf("login %s: %d %s", acct, st, d)
	}
	return s.Token
}

func (n *node) order(tok, side string, price, qty int64) uint64 {
	n.t.Helper()
	st, d := n.call("POST", "/api/v1/orders", tok, map[string]any{"symbol": "FX-WHT-SPOT", "side": side, "type": "limit", "tif": "gtc", "priceCents": price, "qty": qty})
	var r struct {
		Events []struct {
			Type    string
			OrderID uint64 `json:"orderId"`
		}
	}
	if st != 200 || json.Unmarshal(d, &r) != nil || len(r.Events) == 0 {
		n.t.Fatalf("order: %d %s", st, d)
	}
	return r.Events[0].OrderID
}

type alertRow struct {
	ID       int64
	Kind     string
	Accounts []string
	Status   string
	Summary  string
}

func (n *node) alerts(tok string, want int) []alertRow {
	n.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, d := n.call("GET", "/api/v1/admin/alerts?status=open", tok, nil)
		var as []alertRow
		if st != 200 || json.Unmarshal(d, &as) != nil {
			n.t.Fatalf("alerts: %d %s", st, d)
		}
		if len(as) >= want || time.Now().After(deadline) {
			return as
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestComplianceEndToEnd runs the identity review and surveillance through the whole server:
// two participants declare the same beneficial owner, the operator approves them, they trade with
// each other and the wash trade appears on the operator's alert queue; a spoofing pattern placed
// over the API is caught; the operator reviews the alerts; everything survives a restart.
func TestComplianceEndToEnd(t *testing.T) {
	db := pgtest.DSN(t)
	data := t.TempDir()
	n := startNode(t, data, db)
	signer, err := auth.NewSigner([]byte(secret), time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)
	alice, bob, carol := n.login("alice"), n.login("bob"), n.login("carol")

	// Access rules.
	for _, c := range []struct {
		method, path, tok string
		body              any
		want              int
	}{
		{"GET", "/api/v1/profile", "", nil, 401},
		{"GET", "/api/v1/admin/kyc", alice, nil, 403},
		{"GET", "/api/v1/admin/alerts", alice, nil, 403},
		{"POST", "/api/v1/admin/kyc/alice/decide", alice, map[string]string{"decision": "approve"}, 403},
		{"PUT", "/api/v1/profile", ops, map[string]string{"accountType": "farmer", "legalName": "Ops", "country": "IL"}, 403},
		{"PUT", "/api/v1/profile", alice, map[string]string{"accountType": "pirate", "legalName": "Alice", "country": "IL"}, 422},
		{"PUT", "/api/v1/profile", alice, map[string]any{"accountType": "farmer", "legalName": "Alice", "country": "IL", "passport": "123"}, 400},
		{"POST", "/api/v1/admin/kyc/alice/decide", ops, map[string]string{"decision": "approve"}, 404},
		{"POST", "/api/v1/admin/kyc/alice/decide", ops, map[string]string{"decision": "maybe"}, 400},
		{"POST", "/api/v1/admin/alerts/1/review", ops, map[string]string{"outcome": "dismissed", "note": "nothing here"}, 404},
		{"POST", "/api/v1/admin/alerts/abc/review", ops, map[string]string{"outcome": "dismissed", "note": "nothing here"}, 404},
		{"GET", "/api/v1/admin/alerts?status=weird", ops, nil, 422},
	} {
		if st, d := n.call(c.method, c.path, c.tok, c.body); st != c.want {
			t.Fatalf("%s %s: %d %s, want %d", c.method, c.path, st, d, c.want)
		}
	}

	st, d := n.call("GET", "/api/v1/profile", alice, nil)
	if st != 200 || !strings.Contains(string(d), `"status":"none"`) || !strings.Contains(string(d), `"plan":"free"`) {
		t.Fatalf("empty profile: %d %s", st, d)
	}
	for _, p := range []struct {
		tok, name, owner string
	}{{alice, "Alice Cohen", "Cohen Holdings"}, {bob, "Bob Cohen", "cohen  holdings"}, {carol, "Carol Mizrahi", ""}} {
		if st, d := n.call("PUT", "/api/v1/profile", p.tok, map[string]string{"accountType": "trader", "legalName": p.name, "country": "IL", "beneficialOwner": p.owner}); st != 200 || !strings.Contains(string(d), `"status":"submitted"`) {
			t.Fatalf("submit %s: %d %s", p.name, st, d)
		}
	}
	st, d = n.call("GET", "/api/v1/admin/kyc?status=submitted", ops, nil)
	var queue []struct{ Account string }
	if st != 200 || json.Unmarshal(d, &queue) != nil || len(queue) != 3 || queue[0].Account != "alice" {
		t.Fatalf("queue: %d %s", st, d)
	}
	if st, d := n.call("POST", "/api/v1/admin/kyc/carol/decide", ops, map[string]string{"decision": "reject"}); st != 422 {
		t.Fatalf("rejection without a note: %d %s", st, d)
	}
	for _, a := range []string{"alice", "bob", "carol"} {
		if st, d := n.call("POST", "/api/v1/admin/kyc/"+a+"/decide", ops, map[string]string{"decision": "approve"}); st != 200 || !strings.Contains(string(d), `"status":"approved"`) {
			t.Fatalf("approve %s: %d %s", a, st, d)
		}
	}
	if st, _ := n.call("POST", "/api/v1/admin/kyc/alice/decide", ops, map[string]string{"decision": "approve"}); st != 409 {
		t.Fatalf("second decision: %d", st)
	}

	// Alice and Bob (same owner) trade with each other; Carol trades with Alice (different owner).
	_, d = n.call("GET", "/api/v1/instruments", "", nil)
	var list []struct {
		Symbol      string
		SettleCents int64 `json:"settlementCents"`
	}
	_ = json.Unmarshal(d, &list)
	var px int64
	for _, i := range list {
		if i.Symbol == "FX-WHT-SPOT" {
			px = i.SettleCents
		}
	}
	if px <= 0 {
		t.Fatalf("no settlement price for FX-WHT-SPOT: %s", d)
	}
	n.order(alice, "sell", px, 2)
	n.order(bob, "buy", px, 2)
	n.order(carol, "sell", px+25, 1)
	n.order(alice, "buy", px+25, 1)
	as := n.alerts(ops, 1)
	if len(as) != 1 || as[0].Kind != "wash_trade" || strings.Join(as[0].Accounts, ",") != "bob,alice" {
		t.Fatalf("wash alerts: %+v", as)
	}

	// Carol bids 40 lots, sells 2 into Bob, and pulls the bid: spoofing.
	bid := n.order(carol, "buy", px-500, 40)
	n.order(carol, "sell", px+50, 2)
	n.order(bob, "buy", px+50, 2)
	if st, d := n.call("DELETE", "/api/v1/orders/FX-WHT-SPOT/"+itoa(bid), carol, nil); st != 200 {
		t.Fatalf("cancel: %d %s", st, d)
	}
	as = n.alerts(ops, 2)
	if len(as) != 2 || as[0].Kind != "spoofing" || as[0].Accounts[0] != "carol" {
		t.Fatalf("alerts: %+v", as)
	}
	if st, d := n.call("POST", "/api/v1/admin/alerts/"+itoa(uint64(as[1].ID))+"/review", ops, map[string]string{"outcome": "escalated", "note": "Same owner on both sides; referred"}); st != 200 || !strings.Contains(string(d), `"status":"escalated"`) {
		t.Fatalf("review: %d %s", st, d)
	}
	if st, _ := n.call("POST", "/api/v1/admin/alerts/"+itoa(uint64(as[1].ID))+"/review", ops, map[string]string{"outcome": "dismissed", "note": "changed my mind"}); st != 409 {
		t.Fatalf("second review: %d", st)
	}

	// After a restart the alerts, reviews and approved owners are still there: a new wash trade
	// between Alice and Bob is caught at once.
	n.stop()
	n = startNode(t, data, db)
	if as := n.alerts(ops, 1); len(as) != 1 || as[0].Kind != "spoofing" {
		t.Fatalf("open alerts after restart: %+v", as)
	}
	n.order(bob, "sell", px, 1)
	n.order(alice, "buy", px, 1)
	if as := n.alerts(ops, 2); len(as) != 2 || as[0].Kind != "wash_trade" || strings.Join(as[0].Accounts, ",") != "alice,bob" {
		t.Fatalf("after restart: %+v", as)
	}
	st, d = n.call("GET", "/api/v1/admin/alerts?status=closed", ops, nil)
	if st != 200 || !strings.Contains(string(d), `"note":"Same owner on both sides; referred"`) {
		t.Fatalf("closed alerts: %d %s", st, d)
	}
}

func itoa(v uint64) string { b, _ := json.Marshal(v); return string(b) }
