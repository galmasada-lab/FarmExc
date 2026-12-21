package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

const secret = "0123456789abcdef0123456789abcdef"

const dbURL = "postgres://u@db/x"

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadConfig(t *testing.T) {
	c, err := LoadConfig(envOf(map[string]string{"FARMEXC_JWT_SECRET": secret, "FARMEXC_DATABASE_URL": dbURL}))
	if err != nil || c.Listen != ":8080" || c.Shards != 2 || c.Horizon != 12 || c.Data != "/var/lib/farmexc/journal" || c.DB != dbURL || c.Close != 21*time.Hour ||
		c.Escrow.Provider != "sandbox" || c.Escrow.Fees.Bps != 50 || c.Escrow.WebhookSecret != nil {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	c, err = LoadConfig(envOf(map[string]string{"FARMEXC_JWT_SECRET": secret, "POSTGRES_PASSWORD": "p@ss/w:rd", "POSTGRES_USER": "fx"}))
	if err != nil || c.DB != "postgres://fx:p%40ss%2Fw%3Ard@postgres:5432/farmexc?sslmode=disable" {
		t.Fatalf("DSN from POSTGRES_*: %q %v", c.DB, err)
	}
	c, err = LoadConfig(envOf(map[string]string{"FARMEXC_DATABASE_URL": dbURL, "FARMEXC_JWT_SECRET": secret, "FARMEXC_MODE": "simulation", "FARMEXC_SHARDS": "4", "FARMEXC_LISTEN": ":9000", "FARMEXC_DATA": "/tmp/x"}))
	if err != nil || c.Shards != 4 || c.Listen != ":9000" || c.Data != "/tmp/x" {
		t.Fatalf("overrides: %+v %v", c, err)
	}
	for name, env := range map[string]map[string]string{
		"live mode refused":   {"FARMEXC_JWT_SECRET": secret, "FARMEXC_MODE": "live", "FARMEXC_DATABASE_URL": dbURL},
		"missing secret":      {"FARMEXC_DATABASE_URL": dbURL},
		"short secret":        {"FARMEXC_JWT_SECRET": "short", "FARMEXC_DATABASE_URL": dbURL},
		"bad shards":          {"FARMEXC_JWT_SECRET": secret, "FARMEXC_SHARDS": "0", "FARMEXC_DATABASE_URL": dbURL},
		"bad horizon":         {"FARMEXC_JWT_SECRET": secret, "FARMEXC_HORIZON": "x", "FARMEXC_DATABASE_URL": dbURL},
		"no database":         {"FARMEXC_JWT_SECRET": secret},
		"bad session close":   {"FARMEXC_JWT_SECRET": secret, "FARMEXC_DATABASE_URL": dbURL, "FARMEXC_SESSION_CLOSE": "25:00"},
		"real escrow refused": {"FARMEXC_JWT_SECRET": secret, "FARMEXC_DATABASE_URL": dbURL, "FARMEXC_ESCROW_PROVIDER": "tazapay"},
		"bad escrow fee":      {"FARMEXC_JWT_SECRET": secret, "FARMEXC_DATABASE_URL": dbURL, "FARMEXC_ESCROW_PLATFORM_FEE_BPS": "99999"},
	} {
		if _, err := LoadConfig(envOf(env)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func waitHealthy(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if resp, err := http.Get(url + "/healthz"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("server never became healthy")
}

// TestBinaryStartStopRestart builds farmexcd, runs it, places an order over HTTP, stops it with
// SIGTERM, and checks that a second start serves the same book from its snapshot.
func TestBinaryStartStopRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	dsn := pgtest.DSN(t)
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "farmexcd")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	addr := freePort(t)
	url := "http://" + addr
	start := func() *exec.Cmd {
		cmd := exec.Command(bin)
		cmd.Env = append(os.Environ(), "FARMEXC_JWT_SECRET="+secret, "FARMEXC_LISTEN="+addr, "FARMEXC_DATA="+filepath.Join(tmp, "data"), "FARMEXC_DATABASE_URL="+dsn, "FARMEXC_MARKET_MAKER=off", "FARMEXC_TRADING_HOURS=off")
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		waitHealthy(t, url)
		return cmd
	}
	stop := func(cmd *exec.Cmd) {
		cmd.Process.Signal(syscall.SIGTERM)
		if err := cmd.Wait(); err != nil {
			t.Fatalf("unclean exit: %v", err)
		}
	}
	status := func(method, path, body string) int {
		req, _ := http.NewRequest(method, url+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	post := func(path, tok, body string) map[string]any {
		req, _ := http.NewRequest("POST", url+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		if out["mode"] != "simulation" {
			t.Fatalf("not marked simulation: %v", out)
		}
		return out
	}
	book := func() string {
		resp, err := http.Get(url + "/api/v1/instruments/FX-WHT-SPOT/book")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Data struct {
				Bids []map[string]any `json:"bids"`
			} `json:"data"`
		}
		json.NewDecoder(resp.Body).Decode(&out)
		return fmt.Sprint(out.Data.Bids)
	}

	get := func(path, tok string) map[string]any {
		req, _ := http.NewRequest("GET", url+path, nil)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		if out["mode"] != "simulation" || resp.StatusCode != 200 {
			t.Fatalf("GET %s: %d %v", path, resp.StatusCode, out)
		}
		return out
	}
	cmd := start()
	// Production requires a password (Argon2id, server/internal/credentials).
	for body, want := range map[string]int{
		`{"account":"smoke"}`: 400, // no password
		`{"account":"smoke","password":"short","create":true}`:   400, // policy
		`{"account":"smoke","password":"not-registered-yet-pw"}`: 401, // unknown account
	} {
		if st := status("POST", "/api/v1/session", body); st != want {
			t.Fatalf("session %s: %d, want %d", body, st, want)
		}
	}
	sess := post("/api/v1/session", "", `{"account":"smoke","password":"first-test-password","create":true}`)
	if st := status("POST", "/api/v1/session", `{"account":"smoke","password":"another-password-1","create":true}`); st != 409 {
		t.Fatalf("second registration of the same name: %d, want 409", st)
	}
	if st := status("POST", "/api/v1/session", `{"account":"smoke","password":"wrong-password-123"}`); st != 401 {
		t.Fatalf("wrong password: %d, want 401", st)
	}
	if st := status("POST", "/api/v1/session", `{"account":"smoke","password":"first-test-password"}`); st != 200 {
		t.Fatalf("sign in with the right password: %d, want 200", st)
	}
	tok := sess["data"].(map[string]any)["token"].(string)
	other := post("/api/v1/session", "", `{"account":"smoke2","password":"second-test-password","create":true}`)["data"].(map[string]any)["token"].(string)
	post("/api/v1/orders", tok, `{"symbol":"FX-WHT-SPOT","side":"buy","type":"limit","priceCents":22975,"qty":4}`)
	post("/api/v1/orders", other, `{"symbol":"FX-WHT-SPOT","side":"sell","type":"limit","priceCents":22975,"qty":1}`)
	before := book()
	if !strings.Contains(before, "22975") {
		t.Fatalf("order not on book: %s", before)
	}
	tape := func() string { return fmt.Sprint(get("/api/v1/instruments/FX-WHT-SPOT/trades", "")["data"]) }
	tapeBefore := tape()
	if !strings.Contains(tapeBefore, "22975") {
		t.Fatalf("trade not on tape: %s", tapeBefore)
	}
	// Data choices: off by default, saved, kept across the restart below.
	if c := get("/api/v1/profile/consent", tok)["data"].(map[string]any); c["shareWithBuyers"] != false || c["contactByPartners"] != false {
		t.Fatalf("data choices not off by default: %v", c)
	}
	creq, _ := http.NewRequest("PUT", url+"/api/v1/profile/consent", strings.NewReader(`{"shareWithBuyers":false,"contactByPartners":true}`))
	creq.Header.Set("Authorization", "Bearer "+tok)
	creq.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(creq); err != nil || resp.StatusCode != 200 {
		t.Fatalf("save data choices: %v %v", resp, err)
	}
	stop(cmd)
	cmd = start()
	if c := get("/api/v1/profile/consent", tok)["data"].(map[string]any); c["shareWithBuyers"] != false || c["contactByPartners"] != true {
		t.Fatalf("data choices after restart: %v", c)
	}
	// The public fee page shows exactly what the ledger charged on this trade (BACKLOG G2).
	fees := get("/api/v1/fees", "")["data"].(map[string]any)
	charged := func(t2 string) any {
		fs := get("/api/v1/fills", t2)["data"].(map[string]any)["fills"].([]any)
		return fs[0].(map[string]any)["feeCents"]
	}
	if fees["makerCents"] != charged(tok) || fees["takerCents"] != charged(other) || fees["membershipCents"] != float64(0) {
		t.Fatalf("fee page %v; charged maker %v, taker %v", fees, charged(tok), charged(other))
	}
	if after := book(); after != before {
		t.Fatalf("book changed across restart: %s vs %s", before, after)
	}
	if after := tape(); after != tapeBefore {
		t.Fatalf("tape changed across restart: %s vs %s", tapeBefore, after)
	}
	// Spot buy of 1 × 50 t at $229.75: notional $11,487.50 into settlement escrow, maker fee $0.50.
	acct := get("/api/v1/account", tok)["data"].(map[string]any)
	if acct["cashCents"] != float64(1_000_000_00-1148750-50) || acct["settlementCents"] != float64(1148750) {
		t.Fatalf("account after restart: %v", acct)
	}
	if fmt.Sprint(acct["positions"]) != "[map[markCents:22975 netQty:1 symbol:FX-WHT-SPOT unrealizedCents:0]]" {
		t.Fatalf("positions: %v", acct["positions"])
	}
	// Risk figures rebuilt on restart: long 1 plus 3 open buys = 4 × $1,250 maintenance, 110%
	// initial; the open spot buys hold back 3 × $11,487.50 of cash plus $1.50 fee each.
	if acct["initialMarginCents"] != float64(550_000) || acct["spotReserveCents"] != float64(3*1148750+3*150) ||
		acct["equityCents"] != float64(1_000_000_00-50) {
		t.Fatalf("risk figures after restart: %v", acct)
	}
	// An order the account cannot afford is refused before it reaches the engine.
	big := post("/api/v1/orders", tok, `{"symbol":"FX-KCA-H27","side":"buy","type":"limit","priceCents":850000,"qty":900}`)
	if !strings.Contains(fmt.Sprint(big["data"]), "insufficient collateral") {
		t.Fatalf("unaffordable order: %v", big)
	}
	second := func(extra ...string) string {
		c := exec.Command(bin)
		c.Env = append(append(os.Environ(), "FARMEXC_JWT_SECRET="+secret, "FARMEXC_LISTEN="+freePort(t), "FARMEXC_DATA="+filepath.Join(tmp, "data"), "FARMEXC_DATABASE_URL="+dsn, "FARMEXC_TRADING_HOURS=off"), extra...)
		out, err := c.CombinedOutput()
		if err == nil {
			t.Fatalf("second instance started: %v", extra)
		}
		return string(out)
	}
	if out := second(); !strings.Contains(out, "in use by another farmexcd") {
		t.Fatalf("running instance not detected: %s", out)
	}
	stop(cmd)
	if out := second("FARMEXC_SHARDS=3"); !strings.Contains(out, "refusing to start with 3") {
		t.Fatalf("shard count change not refused: %s", out)
	}
	if out := second("FARMEXC_MODE=live"); !strings.Contains(out, "simulation mode") {
		t.Fatalf("live mode not refused: %s", out)
	}
}

func TestTuneGC(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(100))
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(-1))
	g, m := tuneGC(envOf(nil))
	if g != defaultGCPercent || m != defaultMemoryLimit {
		t.Fatalf("defaults: %d %d", g, m)
	}
	if got := debug.SetGCPercent(100); got != defaultGCPercent {
		t.Fatalf("GC percent in effect %d", got)
	}
	if got := debug.SetMemoryLimit(-1); got != defaultMemoryLimit {
		t.Fatalf("memory limit in effect %d", got)
	}
	// Explicit environment settings win (the runtime has already applied them).
	g, m = tuneGC(envOf(map[string]string{"GOGC": "50", "GOMEMLIMIT": "1GiB"}))
	if g != -2 || m != -1 {
		t.Fatalf("overrode explicit settings: %d %d", g, m)
	}
	if got := debug.SetGCPercent(100); got != 100 {
		t.Fatalf("GC percent changed to %d", got)
	}
}
