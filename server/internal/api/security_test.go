package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/credentials"
	"github.com/galmasada-lab/farmexc/server/internal/marketdata"
	"github.com/galmasada-lab/farmexc/server/internal/ratelimit"
	"github.com/galmasada-lab/farmexc/server/internal/refdata"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// fakeCreds behaves like credentials.Store without PostgreSQL or Argon2 cost.
type fakeCreds struct {
	mu   sync.Mutex
	pw   map[string]string
	fail map[string]int
}

func (f *fakeCreds) Register(_ context.Context, account, password string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.pw[account]; ok {
		return credentials.ErrTaken
	}
	f.pw[account] = password
	return nil
}

func (f *fakeCreds) Verify(_ context.Context, account, password string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail[account] >= 4 {
		return credentials.ErrLocked
	}
	if p, ok := f.pw[account]; !ok || p != password {
		f.fail[account]++
		return credentials.ErrWrong
	}
	return nil
}

func newSecureEnv(t *testing.T, limits *Limits) *env {
	t.Helper()
	hub := marketdata.NewHub(2)
	dir := t.TempDir()
	r, err := shard.Open(dir, 2, contracts.All(day, 12), refdata.Opening, shard.Options{OnCommit: hub.OnCommit, Now: clock.now})
	if err != nil {
		t.Fatal(err)
	}
	hub.SetRouter(r)
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	srv := &Server{Router: r, Signer: signer, Hub: hub, Limits: limits,
		Credentials: &fakeCreds{pw: map[string]string{}, fail: map[string]int{}}}
	e := &env{t: t, r: r, dir: dir, hub: hub, ts: httptest.NewServer(srv.Handler())}
	t.Cleanup(e.close)
	return e
}

func TestSessionNeedsPassword(t *testing.T) {
	e := newSecureEnv(t, nil)
	cases := []struct {
		name string
		body map[string]any
		want int
	}{
		{"no password", map[string]any{"account": "alice"}, 400},
		{"weak password on create", map[string]any{"account": "alice", "password": "short", "create": true}, 400},
		{"password contains the name", map[string]any{"account": "alice", "password": "alice-1234567", "create": true}, 400},
		{"unknown account", map[string]any{"account": "alice", "password": "correct-horse-1"}, 401},
		{"create", map[string]any{"account": "alice", "password": "correct-horse-1", "create": true}, 200},
		{"create again", map[string]any{"account": "alice", "password": "another-pass-12", "create": true}, 409},
		{"right password", map[string]any{"account": "alice", "password": "correct-horse-1"}, 200},
		{"wrong password", map[string]any{"account": "alice", "password": "wrong-horse-11"}, 401},
		{"wrong password", map[string]any{"account": "alice", "password": "wrong-horse-12"}, 401},
		{"wrong password", map[string]any{"account": "alice", "password": "wrong-horse-13"}, 401},
		{"locked even with the right password", map[string]any{"account": "alice", "password": "correct-horse-1"}, 429},
		{"reserved name", map[string]any{"account": "mm-sim-1", "password": "correct-horse-1", "create": true}, 400},
	}
	for _, c := range cases {
		r := e.call("POST", "/api/v1/session", "", c.body)
		if r.Status != c.want {
			t.Fatalf("%s: %d %q, want %d", c.name, r.Status, r.Error, c.want)
		}
		if c.want == 429 && r.Header.Get("Retry-After") == "" {
			t.Fatalf("%s: no Retry-After", c.name)
		}
	}
}

func TestLoginRateLimitPerAddress(t *testing.T) {
	lim := &Limits{Login: ratelimit.New(0.001, 3), Requests: ratelimit.New(1000, 1000)}
	e := newSecureEnv(t, lim)
	attempt := func(realIP string) int {
		req, _ := http.NewRequest("POST", e.ts.URL+"/api/v1/session", strings.NewReader(`{"account":"bob","password":"whatever-123456"}`))
		req.Header.Set("Content-Type", "application/json")
		if realIP != "" {
			req.Header.Set("X-Real-IP", realIP)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == 429 && resp.Header.Get("Retry-After") == "" {
			t.Fatal("429 without Retry-After")
		}
		return resp.StatusCode
	}
	for i := 0; i < 3; i++ {
		if st := attempt("203.0.113.7"); st != 401 {
			t.Fatalf("attempt %d inside the burst: %d", i, st)
		}
	}
	if st := attempt("203.0.113.7"); st != 429 {
		t.Fatalf("4th login from one address: %d, want 429", st)
	}
	// The test client is on loopback, like Caddy, so X-Real-IP is believed: another address has
	// its own allowance.
	if st := attempt("198.51.100.9"); st != 401 {
		t.Fatalf("another address: %d, want 401", st)
	}
	if r := e.call("GET", "/healthz", "", nil); r.Status != 200 {
		t.Fatalf("/healthz limited: %d", r.Status)
	}
}

func TestRequestAndOrderLimits(t *testing.T) {
	lim := &Limits{Requests: ratelimit.New(0.001, 40), Login: ratelimit.New(1000, 1000), Orders: ratelimit.New(0.001, 2)}
	e := newSecureEnv(t, lim)
	tok := e.call("POST", "/api/v1/session", "", map[string]any{"account": "carol", "password": "order-entry-pw-1", "create": true})
	if tok.Status != 200 {
		t.Fatal(tok.Error)
	}
	token := strings.Split(strings.Split(string(tok.Data), `"token":"`)[1], `"`)[0]
	o := OrderReq{Symbol: "FX-WHT-SPOT", Side: "buy", Type: "limit", PriceCents: 22000, Qty: 1}
	for i := 0; i < 2; i++ {
		if st, _ := e.order(token, o); st != 200 {
			t.Fatalf("order %d: %d", i, st)
		}
	}
	if r := e.call("POST", "/api/v1/orders", token, o); r.Status != 429 {
		t.Fatalf("3rd order inside a second: %d, want 429", r.Status)
	}
	// Reads are not order actions.
	if r := e.call("GET", "/api/v1/orders", token, nil); r.Status == 429 {
		t.Fatalf("GET orders: %d", r.Status)
	}
	got429 := false
	for i := 0; i < 50 && !got429; i++ {
		got429 = e.call("GET", "/api/v1/instruments", "", nil).Status == 429
	}
	if !got429 {
		t.Fatal("per-address request limit never applied")
	}
}

func TestClientIP(t *testing.T) {
	cases := []struct{ remote, realIP, xff, want string }{
		{"203.0.113.5:4000", "", "", "203.0.113.5"},
		{"203.0.113.5:4000", "1.2.3.4", "", "203.0.113.5"},      // public peer: header ignored
		{"172.18.0.3:4000", "198.51.100.1", "", "198.51.100.1"}, // Caddy in Docker
		{"127.0.0.1:4000", "", "10.0.0.1, 198.51.100.2", "198.51.100.2"},
		{"[::1]:4000", "2001:db8::1", "", "2001:db8::1"},
		{"10.0.0.2:1", "not-an-ip", "", "10.0.0.2"},
		{"[::ffff:192.0.2.1]:5", "", "", "192.0.2.1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.realIP != "" {
			r.Header.Set("X-Real-IP", c.realIP)
		}
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := ClientIP(r); got != c.want {
			t.Errorf("ClientIP(%s, %q, %q) = %s, want %s", c.remote, c.realIP, c.xff, got, c.want)
		}
	}
}

// CSRF: the API authenticates only with a bearer token the page reads from storage, never with
// cookies, and sends no CORS headers, so another site cannot make a signed-in browser act.
func TestNoAmbientCredentialsNoCORS(t *testing.T) {
	e := newSecureEnv(t, nil)
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/v1/orders", strings.NewReader(`{"symbol":"FX-WHT-SPOT","side":"buy","type":"limit","priceCents":22000,"qty":1}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(&http.Cookie{Name: "session", Value: "anything"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("cookie-only order: %d, want 401", resp.StatusCode)
	}
	if v := resp.Header.Get("Access-Control-Allow-Origin"); v != "" {
		t.Fatalf("CORS header sent: %q", v)
	}
	pre, _ := http.NewRequest("OPTIONS", e.ts.URL+"/api/v1/orders", nil)
	pre.Header.Set("Origin", "https://evil.example")
	pre.Header.Set("Access-Control-Request-Method", "POST")
	resp, err = http.DefaultClient.Do(pre)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode < 400 || resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("preflight allowed: %d %q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}
	// A form post (the only cross-site request a browser sends without a preflight) is refused.
	form, _ := http.NewRequest("POST", e.ts.URL+"/api/v1/session", strings.NewReader("account=x&password=y"))
	form.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err = http.DefaultClient.Do(form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("form post: %d, want 415", resp.StatusCode)
	}
}
