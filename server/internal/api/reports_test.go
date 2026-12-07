package api

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/reports"
)

type fakeReports struct{ asked []string }

func (f *fakeReports) Settlements(_ context.Context, date string) (reports.SettlementDay, error) {
	if date == "bad" {
		return reports.SettlementDay{}, fmt.Errorf("%w: date", reports.ErrInvalid)
	}
	return reports.SettlementDay{Date: "2026-12-04", Methodology: reports.Methodology, Simulated: true,
		Rows: []reports.Settlement{{Symbol: "WHT-MAR27", SettlementCents: 21050}}}, nil
}

func (f *fakeReports) Stocks(context.Context) (reports.StockReport, error) {
	return reports.StockReport{Week: "2026-W49", Rows: []reports.StockRow{{Product: "WHT", Grade: "A", Location: "Rotterdam", Receipts: 2, Units: 4}}}, nil
}

func (f *fakeReports) Verified(_ context.Context, accounts []string) (map[string]string, error) {
	f.asked = accounts
	return map[string]string{"alice": "farmer"}, nil
}

func TestReportsEndpoints(t *testing.T) {
	e := newEnv(t, t.TempDir())
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	f := &fakeReports{}
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Reports: f}).Handler())
	user, _, _ := signer.Issue("bob", auth.RoleTrader)

	if r := e.call("GET", "/api/v1/settlements?date=2026-12-04", "", nil); r.Status != 200 || !strings.Contains(string(r.Data), `"settlementCents":21050`) {
		t.Fatalf("settlements: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/settlements?date=bad", "", nil); r.Status != 422 {
		t.Fatalf("bad date: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/reports/stocks", "", nil); r.Status != 200 || !strings.Contains(string(r.Data), `"location":"Rotterdam"`) {
		t.Fatalf("stocks: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/participants/verified?accounts=alice,carol", "", nil); r.Status != 401 {
		t.Fatalf("anonymous lookup: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/participants/verified?accounts=alice,%20carol,,", user, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"alice":"farmer"`) {
		t.Fatalf("verified: %d %s", r.Status, r.Data)
	}
	if strings.Join(f.asked, ",") != "alice,carol" {
		t.Fatalf("asked %v", f.asked)
	}
	many := strings.TrimSuffix(strings.Repeat("x,", reports.MaxVerifiedLookup+1), ",")
	if r := e.call("GET", "/api/v1/participants/verified?accounts="+many, user, nil); r.Status != 422 {
		t.Fatalf("too many: %d", r.Status)
	}
	e.ts.Close()
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub}).Handler())
	if r := e.call("GET", "/api/v1/reports/stocks", "", nil); r.Status != 503 {
		t.Fatalf("unconfigured: %d", r.Status)
	}
}
