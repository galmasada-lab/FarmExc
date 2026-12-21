package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

// TestEndToEndThroughput is the Phase 2 stress test: 64 clients send orders over HTTP to a full
// farmexcd (gateway, pre-trade risk, journal with fsync, matching, market data, ledger posting);
// about half the orders rest and the other half trade against them. The server runs as its own
// process (the real binary), so besides the observed rate the test measures the CPU time the
// server and PostgreSQL spend per order, which gives the capacity of a dedicated 2-vCPU server
// whose clients are elsewhere (ARCHITECTURE.md §3). The test fails below FARMEXC_LOAD_MIN
// (default 3,000 orders/s observed, a regression floor that holds on a 2-vCPU machine shared
// with PostgreSQL and the load generator) and, if FARMEXC_LOAD_CAPACITY_MIN is set, below that
// dedicated capacity (set to 10000 on the 2-vCPU build machine). Afterwards the ledger must hold every trade and
// reconcile.
func TestEndToEndThroughput(t *testing.T) {
	if testing.Short() {
		t.Skip("load test")
	}
	const target = 10_000.0
	minRate := 3_000.0
	if v := os.Getenv("FARMEXC_LOAD_MIN"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			t.Fatal(err)
		}
		minRate = f
	}
	dsn := pgtest.DSN(t)
	addr := freePort(t)
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "farmexcd")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), "FARMEXC_JWT_SECRET="+secret, "FARMEXC_LISTEN="+addr,
		"FARMEXC_DATA="+filepath.Join(tmp, "journal"), "FARMEXC_DATABASE_URL="+dsn, "FARMEXC_SESSION_CLOSE=21:00", "FARMEXC_RATE_LIMITS=off", "FARMEXC_MARKET_MAKER=off", "FARMEXC_TRADING_HOURS=off")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		cmd.Process.Signal(syscall.SIGTERM)
		if err := cmd.Wait(); err != nil {
			t.Errorf("farmexcd did not exit cleanly: %v", err)
		}
	}
	defer stop()
	url := "http://" + addr
	waitHealthy(t, url)

	tr := &http.Transport{MaxIdleConns: 512, MaxIdleConnsPerHost: 512, MaxConnsPerHost: 512}
	client := &http.Client{Transport: tr, Timeout: 10 * time.Second}
	do := func(method, path, tok string, body any) (int, []byte) {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, url+path, rd)
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	const clients = 64
	syms := []string{"FX-WHT-H27", "FX-CRN-H27", "FX-SOY-H27", "FX-RCE-H27"}
	mids := map[string]int64{"FX-WHT-H27": 23000, "FX-CRN-H27": 19000, "FX-SOY-H27": 40000, "FX-RCE-H27": 32000}
	ticks := map[string]int64{"FX-WHT-H27": 25, "FX-CRN-H27": 25, "FX-SOY-H27": 25, "FX-RCE-H27": 50}
	toks := make([]string, clients)
	for i := range toks {
		st, b := do("POST", "/api/v1/session", "", map[string]any{"account": fmt.Sprintf("load-%02d", i), "password": "load-test-password", "create": true})
		if st != 200 {
			t.Fatalf("session: %d %s", st, b)
		}
		var out struct {
			Data struct{ Token string } `json:"data"`
		}
		json.Unmarshal(b, &out)
		toks[i] = out.Data.Token
	}

	dur := 6 * time.Second
	srvCPU0, srvOK := procCPU(cmd.Process.Pid)
	pgCPU0, pgN := postgresCPU()
	var sent, ok, rejected, failed atomic.Int64
	lat := make([][]time.Duration, clients)
	var wg sync.WaitGroup
	start := time.Now()
	deadline := start.Add(dur)
	for c := 0; c < clients; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			for i := 0; time.Now().Before(deadline); i++ {
				sym := syms[(c+i)%len(syms)]
				side := "buy"
				if (c+i/len(syms))%2 == 1 {
					side = "sell"
				}
				// Even clients rest passive GTC orders one or two ticks from the middle; odd clients
				// send IOC orders two ticks through the middle, which trade with them.
				off, tif := int64(1+(c+i)%2), "gtc"
				if c%2 == 1 {
					off, tif = -2, "ioc"
				}
				px := mids[sym] - off*ticks[sym]
				if side == "sell" {
					px = mids[sym] + off*ticks[sym]
				}
				t0 := time.Now()
				st, _ := do("POST", "/api/v1/orders", toks[c], map[string]any{"symbol": sym, "side": side, "type": "limit", "tif": tif, "priceCents": px, "qty": 1 + (c+i)%3})
				lat[c] = append(lat[c], time.Since(t0))
				sent.Add(1)
				switch st {
				case 200:
					ok.Add(1)
				case 422:
					rejected.Add(1)
				default:
					failed.Add(1)
				}
			}
		}(c)
	}
	wg.Wait()
	elapsed := time.Since(start)
	rate := float64(sent.Load()) / elapsed.Seconds()
	srvCPU1, _ := procCPU(cmd.Process.Pid)
	pgCPU1, _ := postgresCPU()
	var all []time.Duration
	for _, l := range lat {
		all = append(all, l...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	p := func(q float64) time.Duration { return all[int(q*float64(len(all)-1))] }
	t.Logf("%d orders in %v: %.0f orders/s (target %.0f); accepted %d, rejected %d, failed %d; latency p50 %v p99 %v max %v",
		sent.Load(), elapsed.Round(time.Millisecond), rate, target, ok.Load(), rejected.Load(), failed.Load(), p(0.5), p(0.99), all[len(all)-1])
	if failed.Load() != 0 {
		t.Fatalf("%d requests failed", failed.Load())
	}
	if rate < minRate {
		t.Errorf("throughput %.0f orders/s below the %.0f regression floor", rate, minRate)
	}

	// CPU cost per order of the server and the database; on a dedicated 2-vCPU machine (clients
	// elsewhere) capacity is 2 CPU-seconds per second divided by that cost.
	if srvOK {
		srvPer := (srvCPU1 - srvCPU0).Seconds() / float64(sent.Load())
		pgPer := (pgCPU1 - pgCPU0).Seconds() / float64(sent.Load())
		if pgN == 0 {
			t.Logf("PostgreSQL processes not visible; capacity below excludes the database")
		}
		capacity := 2 / (srvPer + pgPer)
		t.Logf("CPU per 1,000 orders: farmexcd %.0f ms, PostgreSQL %.0f ms (%d processes); dedicated 2-vCPU capacity %.0f orders/s (target %.0f)",
			srvPer*1e6, pgPer*1e6, pgN, capacity, target)
		if v := os.Getenv("FARMEXC_LOAD_CAPACITY_MIN"); v != "" {
			want, err := strconv.ParseFloat(v, 64)
			if err != nil {
				t.Fatal(err)
			}
			if capacity < want {
				t.Errorf("dedicated 2-vCPU capacity %.0f orders/s below FARMEXC_LOAD_CAPACITY_MIN %.0f", capacity, want)
			}
		}
	}

	// Every trade reaches the ledger, which reconciles.
	stop()
	l, err := ledger.Open(context.Background(), dsn, ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	r, err := l.Reconcile(context.Background())
	if err != nil || !r.OK() {
		t.Fatal(r, err)
	}
	if r.Trades == 0 {
		t.Fatal("no trades: the load did not cross")
	}
	t.Logf("ledger after load: %s", r)
}

// clockTick is USER_HZ, the unit of CPU times in /proc (100 on every Linux build we target).
const clockTick = 100

// procCPU returns the user+system CPU time of a process from /proc/<pid>/stat.
func procCPU(pid int) (time.Duration, bool) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, false
	}
	// Fields after the command name (which may contain spaces) start after the last ')'.
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return 0, false
	}
	f := strings.Fields(string(b[i+1:]))
	if len(f) < 13 {
		return 0, false
	}
	ut, err1 := strconv.ParseInt(f[11], 10, 64)
	st, err2 := strconv.ParseInt(f[12], 10, 64)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return time.Duration(ut+st) * time.Second / clockTick, true
}

// postgresCPU sums the CPU time of every visible process named postgres.
func postgresCPU() (time.Duration, int) {
	ents, _ := os.ReadDir("/proc")
	var sum time.Duration
	n := 0
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		comm, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
		if err != nil || strings.TrimSpace(string(comm)) != "postgres" {
			continue
		}
		if c, ok := procCPU(pid); ok {
			sum += c
			n++
		}
	}
	return sum, n
}

func TestProcCPU(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("no /proc")
	}
	c0, ok := procCPU(os.Getpid())
	if !ok {
		t.Fatal("cannot read own CPU time")
	}
	deadline := time.Now().Add(150 * time.Millisecond)
	x := 0
	for time.Now().Before(deadline) {
		x++
	}
	c1, _ := procCPU(os.Getpid())
	if d := c1 - c0; d < 50*time.Millisecond || d > 2*time.Second {
		t.Fatalf("busy loop of 150 ms measured as %v (%d)", d, x)
	}
	if _, ok := procCPU(-1); ok {
		t.Fatal("pid -1 should not resolve")
	}
}
