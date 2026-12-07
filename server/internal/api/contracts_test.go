package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/marketdata"
	"github.com/galmasada-lab/farmexc/server/internal/refdata"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

func wizardEnv(t *testing.T, dir string) (*env, *auth.Signer) {
	t.Helper()
	hub := marketdata.NewHub(2)
	r, err := shard.Open(dir, 2, contracts.All(day, 12), refdata.Opening, shard.Options{OnCommit: hub.OnCommit, Now: clock.now})
	if err != nil {
		t.Fatal(err)
	}
	hub.SetRouter(r)
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	srv := &Server{Router: r, Signer: signer, Hub: hub, Now: func() time.Time { return day }}
	e := &env{t: t, r: r, dir: dir, hub: hub, ts: httptest.NewServer(srv.Handler())}
	t.Cleanup(e.close)
	return e, signer
}

func TestContractWizard(t *testing.T) {
	dir := t.TempDir()
	e, signer := wizardEnv(t, dir)
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)
	trader, _, _ := signer.Issue("bob", auth.RoleTrader)

	var sp ContractSpec
	r := e.call("GET", "/api/v1/admin/contracts/WHT", ops, nil)
	if r.Status != 200 {
		t.Fatalf("spec: %d %s", r.Status, r.Error)
	}
	json.Unmarshal(r.Data, &sp)
	if sp.Name != "Milling wheat" || sp.TickValueCents != sp.TickCents*sp.Size || len(sp.Listed) < 3 || len(sp.Listable) == 0 {
		t.Fatalf("spec %+v", sp)
	}
	horizonEnd := day.AddDate(0, 12, 0).Format("2006-01")
	limit := day.AddDate(0, MaxListMonths, 0).Format("2006-01")
	p, _ := contracts.Lookup("WHT")
	for _, m := range sp.Listable {
		mon, _ := time.Parse("2006-01", m.Month)
		if m.Month <= horizonEnd || m.Month > limit || !strings.HasPrefix(m.Symbol, "FX-WHT-") {
			t.Fatalf("listable month outside 12-36 months: %+v", m)
		}
		ok := false
		for _, cm := range p.Months {
			ok = ok || cm == mon.Month()
		}
		if !ok || m.SuggestedCents <= 0 || m.SuggestedCents%p.TickCents != 0 {
			t.Fatalf("bad listable %+v", m)
		}
	}
	first := sp.Listable[0]

	cases := []struct {
		name string
		tok  string
		body map[string]any
		want int
	}{
		{"trader", trader, map[string]any{"symbol": first.Symbol, "openingCents": first.SuggestedCents}, 403},
		{"spot", ops, map[string]any{"symbol": "FX-WHT-SPOT", "openingCents": first.SuggestedCents}, 422},
		{"off-cycle month", ops, map[string]any{"symbol": "FX-WHT-F29", "openingCents": first.SuggestedCents}, 422},
		{"too far ahead", ops, map[string]any{"symbol": "FX-WHT-Z35", "openingCents": first.SuggestedCents}, 422},
		{"already listed", ops, map[string]any{"symbol": sp.Listed[len(sp.Listed)-2], "openingCents": first.SuggestedCents}, 409},
		{"off tick", ops, map[string]any{"symbol": first.Symbol, "openingCents": first.SuggestedCents + 1}, 422},
		{"price far off", ops, map[string]any{"symbol": first.Symbol, "openingCents": first.SuggestedCents * 3}, 422},
		{"list", ops, map[string]any{"symbol": first.Symbol, "openingCents": first.SuggestedCents}, 200},
		{"twice", ops, map[string]any{"symbol": first.Symbol, "openingCents": first.SuggestedCents}, 409},
	}
	for _, c := range cases {
		if got := e.call("POST", "/api/v1/admin/contracts", c.tok, c.body); got.Status != c.want {
			t.Fatalf("%s: %d %q, want %d", c.name, got.Status, got.Error, c.want)
		}
	}
	var list []Instrument
	json.Unmarshal(e.call("GET", "/api/v1/instruments", "", nil).Data, &list)
	found := false
	for _, in := range list {
		if in.Symbol == first.Symbol {
			found = in.SettleCents == first.SuggestedCents && in.LastTradingDay == first.LastTradingDay && in.Status == "open"
		}
	}
	if !found {
		t.Fatalf("%s not in the instrument list with its opening price", first.Symbol)
	}
	tok := e.login("carol")
	if st, ev := e.order(tok, OrderReq{Symbol: first.Symbol, Side: "buy", Type: "limit", PriceCents: first.SuggestedCents, Qty: 1}); st != 200 || ev[0].Type != "accepted" {
		t.Fatalf("order in the new contract: %d %+v", st, ev)
	}
	// No longer offered by the wizard.
	json.Unmarshal(e.call("GET", "/api/v1/admin/contracts/WHT", ops, nil).Data, &sp)
	for _, m := range sp.Listable {
		if m.Symbol == first.Symbol {
			t.Fatal("listed contract still offered")
		}
	}

	// The listing is journalled: it is there after a restart even though the standing listing
	// (12 months) does not include it.
	e.close()
	e2, _ := wizardEnv(t, dir)
	if _, err := e2.r.For(first.Symbol); err != nil {
		t.Fatalf("%s lost on restart: %v", first.Symbol, err)
	}
	if r := e2.call("GET", "/api/v1/instruments/"+first.Symbol+"/book", "", nil); r.Status != 200 || !strings.Contains(string(r.Data), "bids") {
		t.Fatalf("book after restart: %d %s", r.Status, r.Data)
	}
}

// Listing while orders flow in other contracts (run with -race).
func TestListWhileTrading(t *testing.T) {
	e, signer := wizardEnv(t, t.TempDir())
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)
	var sp ContractSpec
	json.Unmarshal(e.call("GET", "/api/v1/admin/contracts/CRN", ops, nil).Data, &sp)
	tok := e.login("dave")
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			e.order(tok, OrderReq{Symbol: "FX-WHT-SPOT", Side: "buy", Type: "limit", PriceCents: 22000, Qty: 1})
		}
	}()
	for _, m := range sp.Listable {
		if r := e.call("POST", "/api/v1/admin/contracts", ops, map[string]any{"symbol": m.Symbol, "openingCents": m.SuggestedCents}); r.Status != 200 {
			t.Fatalf("list %s: %d %s", m.Symbol, r.Status, r.Error)
		}
	}
	wg.Wait()
}
