package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

// TestEndToEndThroughput is the Phase 2 stress test: 64 clients send orders over HTTP to a full
// farmexcd (gateway, pre-trade risk, journal with fsync, matching, market data, ledger posting);
// about half the orders rest and the other half trade against them. The measured rate is logged
// against the 10,000 orders/s target. The test fails below FARMEXC_LOAD_MIN (default 3,000, a
// regression floor that holds on a 2-vCPU machine shared with PostgreSQL and the load
// generator). Afterwards the ledger must hold every trade and reconcile.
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
	data := filepath.Join(t.TempDir(), "journal")
	cfg := Config{Listen: addr, Data: data, Shards: 2, Horizon: 12, Secret: []byte(secret), DB: dsn, Close: 21 * time.Hour}
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	srv, closeAll, err := Build(cfg, nil, log)
	if err != nil {
		t.Fatal(err)
	}
	go srv.ListenAndServe()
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
	syms := []string{"FX-WHT-H27", "FX-CRN-H27", "FX-SOY-H27", "FX-KCA-H27"}
	mids := map[string]int64{"FX-WHT-H27": 23000, "FX-CRN-H27": 19000, "FX-SOY-H27": 40000, "FX-KCA-H27": 850000}
	ticks := map[string]int64{"FX-WHT-H27": 25, "FX-CRN-H27": 25, "FX-SOY-H27": 25, "FX-KCA-H27": 100}
	toks := make([]string, clients)
	for i := range toks {
		st, b := do("POST", "/api/v1/session", "", map[string]string{"account": fmt.Sprintf("load-%02d", i)})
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

	// Every trade reaches the ledger, which reconciles.
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv.Shutdown(shutdown)
	if err := closeAll(); err != nil {
		t.Fatal(err)
	}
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
