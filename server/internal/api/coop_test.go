package api

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/kyc"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/rescue"
)

type typedProfiles map[string]string

func (p typedProfiles) Get(_ context.Context, a string) (kyc.Profile, error) {
	return kyc.Profile{Account: a, AccountType: p[a], Status: kyc.Approved}, nil
}
func (typedProfiles) Submit(context.Context, string, kyc.Input) (kyc.Profile, error) {
	return kyc.Profile{}, nil
}
func (typedProfiles) Queue(context.Context, string) ([]kyc.Profile, error) { return nil, nil }
func (typedProfiles) Decide(context.Context, string, string, bool, string) (kyc.Profile, error) {
	return kyc.Profile{}, nil
}

func TestCoopMembersEndpoints(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	svc := rescue.NewService(db, func() time.Time { return now })
	if err := svc.Init(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, t.TempDir())
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	srv := &Server{Router: e.r, Signer: signer, Hub: e.hub, Rescue: svc}
	e.ts = httptest.NewServer(srv.Handler())
	coop, _, _ := signer.Issue("coop-bogura", auth.RoleTrader)
	farmer, _, _ := signer.Issue("farmer-a", auth.RoleTrader)

	if r := e.call("GET", "/api/v1/rescue/members", coop, nil); r.Status != 503 {
		t.Fatalf("no profiles: %d", r.Status)
	}
	srv.Profiles = typedProfiles{"coop-bogura": "cooperative", "farmer-a": "farmer"}
	e.ts.Close()
	e.ts = httptest.NewServer(srv.Handler())
	if r := e.call("GET", "/api/v1/rescue/members", farmer, nil); r.Status != 403 || !strings.Contains(r.Error, "cooperative") {
		t.Fatalf("farmer: %d %s", r.Status, r.Error)
	}
	if r := e.call("POST", "/api/v1/rescue/members", coop, map[string]any{"id": "m-1", "name": "Rahim Uddin", "village": "Shibganj"}); r.Status != 200 {
		t.Fatalf("add: %d %s", r.Status, r.Error)
	}
	if r := e.call("POST", "/api/v1/rescue/members", coop, map[string]any{"id": "m 1", "name": "x"}); r.Status != 422 {
		t.Fatalf("bad id: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/rescue/members", coop, nil); r.Status != 200 || !strings.Contains(string(r.Data), "Rahim Uddin") {
		t.Fatalf("list: %d %s", r.Status, r.Data)
	}
	lot := map[string]any{"product": "potato", "grade": "A", "kg": 9000,
		"location": map[string]any{"name": "Bogura", "country": "BD", "point": map[string]any{"latE6": 24850000, "lonE6": 89370000}},
		"storage":  "cold", "storageTempC": 3, "harvestedOn": "2026-03-15",
		"trace": map[string]any{"farmId": "BD-BOG-0042", "memberId": "m-1", "plot": []any{map[string]any{"latE6": 24850000, "lonE6": 89370000}}}}
	if r := e.call("POST", "/api/v1/rescue/lots", coop, lot); r.Status != 201 || !strings.Contains(string(r.Data), `"memberId":"m-1"`) {
		t.Fatalf("co-op lot: %d %s", r.Status, r.Error)
	}
	if r := e.call("POST", "/api/v1/rescue/lots", farmer, lot); r.Status != 422 {
		t.Fatalf("farmer with a member: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/rescue/feed", "", nil); r.Status != 200 || !strings.Contains(string(r.Data), `"traceable":true`) || strings.Contains(string(r.Data), "BD-BOG") {
		t.Fatalf("feed: %s", r.Data)
	}
	if r := e.call("POST", "/api/v1/rescue/members/m-1/remove", coop, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"active":false`) {
		t.Fatalf("remove: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/rescue/members/m-9/remove", coop, nil); r.Status != 404 {
		t.Fatalf("remove unknown: %d", r.Status)
	}
}
