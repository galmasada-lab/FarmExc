package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/liquidity"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func TestLiquidityEndpoints(t *testing.T) {
	ctx := context.Background()
	l, err := ledger.Open(ctx, pgtest.DSN(t), ledger.FeeSchedule{})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	svc := liquidity.NewService(l.DB, liquidity.NewTracker(func() time.Time { return now }), func() time.Time { return now })
	if err := svc.Init(ctx); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, t.TempDir())
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Liquidity: svc}).Handler())
	user, _, _ := signer.Issue("alice", auth.RoleTrader)
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)

	if r := e.call("GET", "/api/v1/markets/status", "", nil); r.Status != 200 || !strings.Contains(string(r.Data), `"state":"building"`) {
		t.Fatalf("public status: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/admin/liquidity", user, nil); r.Status != 403 {
		t.Fatalf("participant on the dashboard: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/admin/liquidity", ops, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"fillRatePermille":-1`) {
		t.Fatalf("dashboard: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/admin/liquidity/evaluate", ops, nil); r.Status != 200 {
		t.Fatalf("evaluate: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/admin/liquidity/WHT/mode", ops, map[string]any{"mode": "open"}); r.Status != 422 {
		t.Fatalf("no reason: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/admin/liquidity/XXX/mode", ops, map[string]any{"mode": "open", "reason": "x"}); r.Status != 404 {
		t.Fatalf("unknown product: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/admin/liquidity/WHT/mode", ops, map[string]any{"mode": "open", "reason": "launch partner"}); r.Status != 200 || !strings.Contains(string(r.Data), `"live"`) {
		t.Fatalf("force open: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/markets/status", "", nil); !strings.Contains(string(r.Data), `{"product":"WHT","name":"Milling wheat","state":"live"`) {
		t.Fatalf("status after override: %s", r.Data)
	}
	// Not configured: 503.
	e.ts.Close()
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub}).Handler())
	if r := e.call("GET", "/api/v1/markets/status", "", nil); r.Status != 503 {
		t.Fatalf("unconfigured: %d", r.Status)
	}
}
