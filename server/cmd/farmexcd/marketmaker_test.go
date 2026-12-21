package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

// TestMarketMakerBinary runs farmexcd with the simulated market maker on: the public books fill
// with two-sided quotes from mm-sim-* accounts, simulated customer trades print, the operator can
// pause it from the API, and both its settings and its resting quotes survive a restart without
// piling up.
func TestMarketMakerBinary(t *testing.T) {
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
	env := append(os.Environ(), "FARMEXC_JWT_SECRET="+secret, "FARMEXC_LISTEN="+addr, "FARMEXC_DATA="+filepath.Join(tmp, "data"),
		"FARMEXC_DATABASE_URL="+dsn, "FARMEXC_MARKET_MAKER=on", "FARMEXC_MM_INTERVAL=50ms", "FARMEXC_TRADING_HOURS=off")
	start := func() *exec.Cmd {
		cmd := exec.Command(bin)
		cmd.Env = env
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
	var tok bytes.Buffer
	if err := adminToken([]string{"ops"}, func(k string) string {
		if k == "FARMEXC_JWT_SECRET" {
			return secret
		}
		return ""
	}, time.Now, &tok); err != nil {
		t.Fatal(err)
	}
	admin := strings.TrimSpace(strings.SplitN(tok.String(), "\n", 2)[0])
	call := func(method, path string, body any, out any) int {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, url+path, rd)
		req.Header.Set("Content-Type", "application/json")
		if strings.HasPrefix(path, "/api/v1/admin/") {
			req.Header.Set("Authorization", "Bearer "+admin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var env struct {
			Mode string          `json:"mode"`
			Data json.RawMessage `json:"data"`
		}
		json.NewDecoder(resp.Body).Decode(&env)
		if env.Mode != "simulation" {
			t.Fatalf("%s %s not marked simulation", method, path)
		}
		if out != nil {
			json.Unmarshal(env.Data, out)
		}
		return resp.StatusCode
	}
	type level struct{ PriceCents, Qty int64 }
	depth := func(sym string) (bids, asks []level) {
		var d struct{ Bids, Asks []level }
		call("GET", "/api/v1/instruments/"+sym+"/book", nil, &d)
		return d.Bids, d.Asks
	}
	type status struct {
		Settings struct {
			Enabled bool     `json:"enabled"`
			Flow    bool     `json:"flow"`
			Spread  int64    `json:"spreadBps"`
			Levels  int      `json:"levels"`
			Size    int64    `json:"sizeLots"`
			Vol     int64    `json:"volPct"`
			MaxPos  int64    `json:"maxPosLots"`
			Paused  []string `json:"paused"`
		} `json:"settings"`
		FlowTrades int64 `json:"flowTrades"`
		Books      []struct {
			Symbol string `json:"symbol"`
			Orders int    `json:"orders"`
		} `json:"books"`
	}
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}

	cmd := start()
	waitFor("two-sided wheat quotes", func() bool {
		b, a := depth("FX-WHT-SPOT")
		return len(b) > 0 && len(a) > 0 && b[0].PriceCents < a[0].PriceCents
	})
	var st status
	waitFor("simulated customer trades", func() bool { call("GET", "/api/v1/admin/market-maker", nil, &st); return st.FlowTrades > 5 })
	var trades []map[string]any
	call("GET", "/api/v1/instruments/FX-WHT-SPOT/trades", nil, &trades)
	if code := call("GET", "/api/v1/admin/market-maker", nil, nil); code != 200 {
		t.Fatalf("status: %d", code)
	}
	// Only an operator may change it.
	req, _ := http.NewRequest("PUT", url+"/api/v1/admin/market-maker", strings.NewReader(`{}`))
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 401 {
		t.Fatalf("unauthenticated change: %v %v", err, resp)
	}
	set := st.Settings
	set.Spread = 1
	if code := call("PUT", "/api/v1/admin/market-maker", set, nil); code != 422 {
		t.Fatalf("invalid spread accepted: %d", code)
	}
	set.Spread, set.Enabled = 80, false
	if code := call("PUT", "/api/v1/admin/market-maker", set, &st); code != 200 || st.Settings.Enabled {
		t.Fatalf("disable: %d %+v", code, st.Settings)
	}
	waitFor("quotes withdrawn", func() bool { b, a := depth("FX-WHT-SPOT"); return len(b) == 0 && len(a) == 0 })
	stop(cmd)

	cmd = start()
	call("GET", "/api/v1/admin/market-maker", nil, &st)
	if st.Settings.Enabled || st.Settings.Spread != 80 {
		t.Fatalf("settings not kept across restart: %+v", st.Settings)
	}
	set.Enabled = true
	call("PUT", "/api/v1/admin/market-maker", set, nil)
	waitFor("quotes back", func() bool { b, a := depth("FX-WHT-SPOT"); return len(b) > 0 && len(a) > 0 })
	time.Sleep(500 * time.Millisecond)
	stop(cmd)

	// After a restart the bot amends the quotes it left resting instead of adding new ones.
	cmd = start()
	time.Sleep(3 * time.Second)
	call("GET", "/api/v1/admin/market-maker", nil, &st)
	for _, b := range st.Books {
		if b.Orders > 2*st.Settings.Levels {
			t.Fatalf("%s has %d maker orders after restart (max %d)", b.Symbol, b.Orders, 2*st.Settings.Levels)
		}
	}
	stop(cmd)
}
