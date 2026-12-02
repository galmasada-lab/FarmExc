package posting

import (
	"context"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/marketdata"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/refdata"
	"github.com/galmasada-lab/farmexc/server/internal/session"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

var day = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func listed() []contracts.Contract {
	var out []contracts.Contract
	for _, c := range contracts.All(day, 6) {
		if c.Product.Code == "WHT" || c.Product.Code == "KCA" {
			out = append(out, c)
		}
	}
	return out
}

func TestFills(t *testing.T) {
	applied := []shard.Applied{{
		Cmd: book.Command{Seq: 7, TS: 123},
		Events: []book.Event{
			{Type: book.EvAccepted, Symbol: "FX-WHT-SPOT"},
			{Type: book.EvTrade, Symbol: "FX-WHT-SPOT", TradeID: 3, Price: 920, Qty: 2, Account: "alice", MakerAccount: "bob", TakerSide: book.Sell},
			{Type: book.EvTrade, Symbol: "FX-KCA-H27", TradeID: 4, Price: 8500, Qty: 1, Account: "alice", MakerAccount: "carol", TakerSide: book.Buy},
		},
	}}
	fs, err := Fills(1, applied)
	if err != nil || len(fs) != 2 {
		t.Fatal(fs, err)
	}
	w := fs[0] // wheat: tick $0.25, 50 t
	if w.Shard != 1 || w.Seq != 7 || w.TSNanos != 123 || w.PriceCents != 23000 || w.NotionalCents != 23000*50*2 || !w.Spot ||
		w.Buyer() != "bob" || w.Seller() != "alice" || w.TakerSide != "sell" {
		t.Fatalf("wheat fill %+v", w)
	}
	k := fs[1] // coffee: tick $1, 10 t
	if k.PriceCents != 850000 || k.NotionalCents != 850000*10 || k.Spot || k.Buyer() != "alice" {
		t.Fatalf("coffee fill %+v", k)
	}
	if _, err := Fills(0, []shard.Applied{{Events: []book.Event{{Type: book.EvTrade, Symbol: "NOPE"}}}}); err == nil {
		t.Fatal("unknown symbol accepted")
	}
}

// recorder keeps every fill the engine produced, as the ground truth.
type recorder struct {
	mu    sync.Mutex
	fills map[[2]uint64]ledger.Fill
}

func (r *recorder) OnCommit(id int, _ *book.Engine, applied []shard.Applied) {
	fs, _ := Fills(id, applied)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, f := range fs {
		r.fills[[2]uint64{uint64(f.Shard), f.TradeID}] = f
	}
}

func (r *recorder) snapshot() map[[2]uint64]ledger.Fill {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[[2]uint64]ledger.Fill, len(r.fills))
	for k, v := range r.fills {
		out[k] = v
	}
	return out
}

type rig struct {
	r      *shard.Router
	poster *Poster
	rec    *recorder
	hub    *marketdata.Hub
}

// ticks advances 7 seconds per command so trades span many candle buckets.
var ticks atomic.Int64

func clock() time.Time { return day.Add(time.Duration(ticks.Add(1)) * 7 * time.Second) }

func openRig(t *testing.T, dir string, l *ledger.Ledger, rec *recorder, every uint64) *rig {
	t.Helper()
	g := &rig{poster: New(l, 2), rec: rec, hub: marketdata.NewHub(2)}
	r, err := shard.Open(dir, 2, listed(), refdata.Opening, shard.Options{
		CheckpointEvery: every,
		Now:             clock,
		OnCommit: func(id int, e *book.Engine, a []shard.Applied) {
			g.poster.OnCommit(id, e, a)
			rec.OnCommit(id, e, a)
			g.hub.OnCommit(id, e, a)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	g.r = r
	g.hub.SetRouter(r)
	return g
}

// trade submits n random crossing limit orders from several accounts, concurrently per symbol.
func trade(t *testing.T, r *shard.Router, n int, seed int64) {
	t.Helper()
	syms := []string{"FX-WHT-SPOT", "FX-WHT-H27", "FX-KCA-SPOT", "FX-KCA-H27"}
	accts := []string{"alice", "bob", "carol", "dave", "mm-sim-1"}
	var wg sync.WaitGroup
	for i, sym := range syms {
		wg.Add(1)
		go func(sym string, seed int64) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(seed))
			sh, err := r.For(sym)
			if err != nil {
				t.Error(err)
				return
			}
			c, _ := contracts.ParseSymbol(sym)
			mid, _ := c.Product.ToTicks(refdata.Opening(c))
			for j := 0; j < n; j++ {
				side := book.Buy
				if rng.Intn(2) == 0 {
					side = book.Sell
				}
				cmd := book.Command{Kind: book.CmdNewOrder, Symbol: sym, Account: accts[rng.Intn(len(accts))], Side: side,
					Type: book.Limit, TIF: book.GTC, Price: mid - 5 + int64(rng.Intn(11)), Qty: 1 + int64(rng.Intn(9))}
				if _, err := sh.Submit(cmd); err != nil {
					t.Error(err)
					return
				}
			}
		}(sym, seed*10+int64(i))
	}
	wg.Wait()
}

func ledgerTrades(t *testing.T, l *ledger.Ledger) map[[2]uint64]bool {
	t.Helper()
	rows, err := l.DB.Query(`SELECT shard, trade_id FROM trades`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[[2]uint64]bool{}
	for rows.Next() {
		var s, id int64
		if err := rows.Scan(&s, &id); err != nil {
			t.Fatal(err)
		}
		out[[2]uint64{uint64(s), uint64(id)}] = true
	}
	return out
}

// checkLedger verifies the ledger holds exactly the expected trades, reconciles, and that each
// account's positions equal those computed from the engine's own fills.
func checkLedger(t *testing.T, l *ledger.Ledger, want map[[2]uint64]ledger.Fill) {
	t.Helper()
	got := ledgerTrades(t, l)
	if len(got) != len(want) {
		t.Fatalf("ledger has %d trades, engine produced %d", len(got), len(want))
	}
	pos := map[string]int64{}
	for k, f := range want {
		if !got[k] {
			t.Fatalf("trade %v missing from ledger", k)
		}
		pos[f.Buyer()+" "+f.Symbol] += f.Qty
		pos[f.Seller()+" "+f.Symbol] -= f.Qty
	}
	ps, err := l.Positions(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if pos[p.Account+" "+p.Symbol] != p.NetQty {
			t.Fatalf("position %+v, engine says %d", p, pos[p.Account+" "+p.Symbol])
		}
		delete(pos, p.Account+" "+p.Symbol)
	}
	for k, v := range pos {
		if v != 0 {
			t.Fatalf("position %s %d missing from ledger", k, v)
		}
	}
	r, err := l.Reconcile(context.Background())
	if err != nil || !r.OK() {
		t.Fatal(r, err)
	}
}

func openLedger(t *testing.T) *ledger.Ledger {
	l, err := ledger.Open(context.Background(), pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func TestLivePosting(t *testing.T) {
	l := openLedger(t)
	rec := &recorder{fills: map[[2]uint64]ledger.Fill{}}
	g := openRig(t, t.TempDir(), l, rec, 0)
	if n, err := CatchUp(context.Background(), l, g.r); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	g.poster.Start()
	n := 400
	if testing.Short() {
		n = 100
	}
	trade(t, g.r, n, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := g.poster.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if lag := g.poster.Lag(); lag[0] != 0 || lag[1] != 0 {
		t.Fatalf("lag after flush: %v", lag)
	}
	if len(rec.fills) < n/2 {
		t.Fatalf("only %d trades; the random flow should cross often", len(rec.fills))
	}
	checkLedger(t, l, rec.snapshot())

	// Candles aggregated from the persisted tape equal the ones built live, and a fresh hub
	// preloaded from them serves the same tape and candles.
	fresh := marketdata.NewHub(2)
	fresh.SetRouter(g.r)
	tapes := map[string][]marketdata.Trade{}
	rows, err := l.RecentTrades(ctx, 0, marketdata.TapeLen)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		tapes[r.Symbol] = append(tapes[r.Symbol], marketdata.Trade{ID: r.TradeID, TimeMs: r.TSNanos / 1e6, PriceCents: r.PriceCents, Qty: r.Qty, Aggressor: r.Aggressor})
	}
	bars := map[string]map[string][]marketdata.Candle{}
	for iv, w := range marketdata.Intervals {
		bs, err := l.Candles(ctx, w, marketdata.CandleLen+1)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range bs {
			if bars[b.Symbol] == nil {
				bars[b.Symbol] = map[string][]marketdata.Candle{}
			}
			bars[b.Symbol][iv] = append(bars[b.Symbol][iv], marketdata.Candle{Time: b.Time, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume, Trades: b.Trades})
		}
	}
	if len(tapes) != 4 {
		t.Fatalf("tapes for %d symbols", len(tapes))
	}
	multi := false
	for sym, tape := range tapes {
		if err := fresh.Preload(sym, tape, bars[sym]); err != nil {
			t.Fatal(err)
		}
		lt, _ := g.hub.Trades(sym, marketdata.TapeLen)
		ft, _ := fresh.Trades(sym, marketdata.TapeLen)
		if fmt.Sprint(lt) != fmt.Sprint(ft) {
			t.Fatalf("%s tape differs after preload:\nlive %v\nload %v", sym, lt, ft)
		}
		for iv := range marketdata.Intervals {
			lc, _ := g.hub.Candles(sym, iv)
			fc, _ := fresh.Candles(sym, iv)
			if fmt.Sprint(lc) != fmt.Sprint(fc) {
				t.Fatalf("%s %s candles differ:\nlive %v\nload %v", sym, iv, lc, fc)
			}
			if iv == "1m" && len(lc) > 3 {
				multi = true
			}
		}
	}
	if !multi {
		t.Fatal("trades did not span several 1m candles; the comparison is too weak")
	}
	if err := g.r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := g.poster.Close(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestCatchUpAfterCrash takes a crash image of the data directory while trades are journalled
// but not yet posted (posting stopped, or the database unreachable), restarts on that image, and
// checks catch-up posts exactly the journalled trades: from a snapshot older than the cursor,
// and by full replay when the snapshot is newer.
func TestCatchUpAfterCrash(t *testing.T) {
	for _, tc := range []struct {
		name  string
		every uint64 // checkpoint interval
	}{
		{"snapshot older than cursor", 100_000},
		{"snapshot newer than cursor", 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := openLedger(t)
			rec := &recorder{fills: map[[2]uint64]ledger.Fill{}}
			dir := t.TempDir()
			g := openRig(t, dir, l, rec, tc.every)
			g.poster.Start()
			trade(t, g.r, 60, 2)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := g.poster.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			posted := len(ledgerTrades(t, l))
			if tc.every == 100_000 {
				// Force a snapshot now, at or before the cursor.
				if err := g.r.Close(); err != nil {
					t.Fatal(err)
				}
				g.poster.Close(time.Second)
				g = openRig(t, dir, l, rec, tc.every)
				if n, err := CatchUp(ctx, l, g.r); err != nil || n != 0 {
					t.Fatalf("nothing to catch up expected: %d %v", n, err)
				}
				// The poster is never started: trades below are journalled but not posted.
			} else {
				g.poster.Close(time.Second) // stop posting; commits keep queueing in memory only
			}
			trade(t, g.r, 30, 3)
			if _, err := (&session.Scheduler{Router: g.r}).EndAll(); err != nil { // a daily close while unposted
				t.Fatal(err)
			}
			trade(t, g.r, 30, 6)
			crash := t.TempDir()
			copyDir(t, dir, crash) // every answered command is fsynced, so this is a valid crash image
			want := rec.snapshot()
			if err := g.r.Close(); err != nil {
				t.Fatal(err)
			}
			if len(ledgerTrades(t, l)) != posted {
				t.Fatal("trades were posted while posting was stopped")
			}

			rec2 := &recorder{fills: map[[2]uint64]ledger.Fill{}}
			g2 := openRig(t, crash, l, rec2, tc.every)
			n, err := CatchUp(ctx, l, g2.r)
			if err != nil {
				t.Fatal(err)
			}
			if n != len(want)-posted {
				t.Fatalf("catch-up found %d trades, want %d", n, len(want)-posted)
			}
			checkLedger(t, l, want)
			var settled, futures int
			for _, c := range listed() {
				if !c.IsSpot() {
					futures++
				}
			}
			if err := l.DB.QueryRow(`SELECT count(*) FROM settlements`).Scan(&settled); err != nil || settled != futures {
				t.Fatalf("futures settled at the close: %d, want every listed future (%d) %v", settled, futures, err)
			}
			again, err := CatchUp(ctx, l, g2.r)
			if err != nil || again != 0 {
				t.Fatalf("second catch-up: %d %v", again, err)
			}
			// Live posting continues on top.
			g2.poster.Start()
			trade(t, g2.r, 20, 4)
			if err := g2.poster.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			all := rec2.snapshot()
			for k, v := range want {
				all[k] = v
			}
			checkLedger(t, l, all)
			g2.r.Close()
			g2.poster.Close(time.Second)
		})
	}
}

// TestDatabaseOutage stops posting from reaching the database, keeps trading, then restores it:
// the queued trades are posted in order and nothing is lost.
func TestDatabaseOutage(t *testing.T) {
	l := openLedger(t)
	rec := &recorder{fills: map[[2]uint64]ledger.Fill{}}
	g := openRig(t, t.TempDir(), l, rec, 0)
	g.poster.Retry = 20 * time.Millisecond
	g.poster.Timeout = 200 * time.Millisecond
	g.poster.Start()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Lock the trades table so every posting transaction times out, as if the database were
	// unavailable.
	conn, err := l.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`LOCK TABLE trades IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	trade(t, g.r, 50, 5)
	deadline := time.Now().Add(10 * time.Second)
	for g.poster.Err() == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if g.poster.Err() == nil {
		t.Fatal("posting error not reported during the outage")
	}
	lag := g.poster.Lag()
	if lag[0]+lag[1] == 0 {
		t.Fatal("no lag reported during the outage")
	}
	tx.Rollback()
	conn.Close()
	if err := g.poster.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if g.poster.Err() != nil {
		t.Fatalf("error not cleared after recovery: %v", g.poster.Err())
	}
	checkLedger(t, l, rec.snapshot())
	g.r.Close()
	g.poster.Close(time.Second)
}
