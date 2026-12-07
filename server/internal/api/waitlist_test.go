package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/waitlist"
)

func TestWaitlistAPI(t *testing.T) {
	l, err := ledger.Open(t.Context(), pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	e, signer := wizardEnv(t, t.TempDir())
	e.ts.Close()
	srv := &Server{Router: e.r, Signer: signer, Hub: e.hub, Waitlist: &waitlist.Store{DB: l.DB}, Limits: DefaultLimits()}
	e.ts = httptest.NewServer(srv.Handler())
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)
	trader, _, _ := signer.Issue("bob", auth.RoleTrader)

	join := map[string]any{"email": "ana@example.com", "name": "Ana Pérez", "country": "ES", "role": "farmer", "produce": "olives", "consent": true}
	for i, want := range []int{202, 202} { // a repeat gets the same answer
		if r := e.call("POST", "/api/v1/waitlist", "", join); r.Status != want {
			t.Fatalf("join %d: %d %s", i, r.Status, r.Error)
		}
	}
	bot := map[string]any{"email": "bot@spam.com", "name": "Bot", "country": "ES", "role": "farmer", "consent": true, "website": "http://spam"}
	if r := e.call("POST", "/api/v1/waitlist", "", bot); r.Status != 202 {
		t.Fatalf("bot: %d", r.Status)
	}
	noConsent := map[string]any{"email": "b@example.com", "name": "Bea", "country": "ES", "role": "farmer"}
	if r := e.call("POST", "/api/v1/waitlist", "", noConsent); r.Status != 422 || !strings.Contains(r.Error, "tick the box") {
		t.Fatalf("no consent: %d %s", r.Status, r.Error)
	}
	if r := e.call("POST", "/api/v1/waitlist", "", map[string]any{"email": "a@b.co", "extra": 1}); r.Status != 400 {
		t.Fatalf("unknown field: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/admin/waitlist", trader, nil); r.Status != 403 {
		t.Fatalf("trader list: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/admin/waitlist", "", nil); r.Status != 401 {
		t.Fatalf("anonymous list: %d", r.Status)
	}
	r := e.call("GET", "/api/v1/admin/waitlist", ops, nil)
	var v waitlistView
	json.Unmarshal(r.Data, &v)
	if r.Status != 200 || v.Total != 1 || v.ByCountry["ES"] != 1 || v.ByRole["farmer"] != 1 || v.Signups[0].Email != "ana@example.com" {
		t.Fatalf("list: %d %+v", r.Status, v)
	}
	if r := e.call("DELETE", "/api/v1/admin/waitlist/x", ops, nil); r.Status != 400 {
		t.Fatalf("bad id: %d", r.Status)
	}
	if r := e.call("DELETE", "/api/v1/admin/waitlist/"+itoa(v.Signups[0].ID), trader, nil); r.Status != 403 {
		t.Fatalf("trader delete: %d", r.Status)
	}
	if r := e.call("DELETE", "/api/v1/admin/waitlist/"+itoa(v.Signups[0].ID), ops, nil); r.Status != 200 {
		t.Fatalf("delete: %d", r.Status)
	}
	if r := e.call("DELETE", "/api/v1/admin/waitlist/"+itoa(v.Signups[0].ID), ops, nil); r.Status != 404 {
		t.Fatalf("delete twice: %d", r.Status)
	}

	// The form shares the sign-in limit's rate (10 a minute per address) but not its bucket.
	got429 := false
	for i := 0; i < 15 && !got429; i++ {
		got429 = e.call("POST", "/api/v1/waitlist", "", join).Status == http.StatusTooManyRequests
	}
	if !got429 {
		t.Fatal("waitlist form is not rate limited")
	}
	if r := e.call("POST", "/api/v1/session", "", map[string]any{"account": "carol", "password": "x"}); r.Status == http.StatusTooManyRequests {
		t.Fatal("waitlist sign-ups used up the sign-in bucket")
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }
