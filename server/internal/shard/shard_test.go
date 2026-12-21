package shard

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/engine/journal"
)

var day = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func opening(c contracts.Contract) int64 { return c.Product.TickCents * 1000 }

func open(t *testing.T, dir string, n int, listed []contracts.Contract) *Router {
	t.Helper()
	r, err := Open(dir, n, listed, opening, Options{CheckpointEvery: 500})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func spot(codes ...string) []contracts.Contract {
	var out []contracts.Contract
	for _, code := range codes {
		p, _ := contracts.Lookup(code)
		c, _ := contracts.ParseSymbol(p.SpotSymbol())
		out = append(out, c)
	}
	return out
}

func order(sym, acct string, side book.Side, price, qty int64) book.Command {
	return book.Command{Kind: book.CmdNewOrder, Symbol: sym, Account: acct, Side: side, Type: book.Limit, TIF: book.GTC, Price: price, Qty: qty}
}

func submit(t *testing.T, r *Router, c book.Command) []book.Event {
	t.Helper()
	s, err := r.For(c.Symbol)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := s.Submit(c)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

type depth struct{ Bids, Asks []book.Level }

func snapshotAll(t *testing.T, r *Router) map[string]depth {
	t.Helper()
	out := map[string]depth{}
	for _, s := range r.Shards {
		if err := s.Read(func(e *book.Engine) {
			for _, sym := range e.Symbols() {
				b, a := e.Book(sym).Depth(1000)
				out[sym] = depth{b, a}
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestListingAndMatching(t *testing.T) {
	all := contracts.All(day, 12)
	r := open(t, t.TempDir(), 3, all)
	defer r.Close()
	if got := len(r.Symbols()); got != len(all) || got < 140 {
		t.Fatalf("listed %d instruments, want %d", got, len(all))
	}
	for _, sym := range r.Symbols() {
		c, _ := contracts.ParseSymbol(sym)
		s, _ := r.For(sym)
		if s.ID != r.Layout.Products[c.Product.Code] {
			t.Fatalf("%s on shard %d", sym, s.ID)
		}
	}
	submit(t, r, order("FX-WHT-H27", "alice", book.Sell, 1000, 5))
	ev := submit(t, r, order("FX-WHT-H27", "bob", book.Buy, 1001, 3))
	if ev[1].Type != book.EvTrade || ev[1].Qty != 3 || ev[1].Price != 1000 {
		t.Fatalf("events %+v", ev)
	}
	if _, err := r.For("FX-NOPE-SPOT"); err != ErrUnknownSymbol {
		t.Fatalf("want ErrUnknownSymbol, got %v", err)
	}
}

func TestRestartRecoversStateAndDoesNotRelist(t *testing.T) {
	dir := t.TempDir()
	listed := spot("WHT", "CRN", "KCA")
	r := open(t, dir, 2, listed)
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 1200; i++ { // crosses the 500-command checkpoint twice
		c := listed[rng.Intn(len(listed))]
		side := book.Buy
		if rng.Intn(2) == 0 {
			side = book.Sell
		}
		submit(t, r, order(c.Symbol, fmt.Sprintf("acct-%d", rng.Intn(5)), side, 990+int64(rng.Intn(21)), 1+int64(rng.Intn(9))))
	}
	before := snapshotAll(t, r)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Shards[0].Submit(order("FX-WHT-SPOT", "alice", book.Buy, 1000, 1)); err != ErrClosed {
		t.Fatalf("want ErrClosed, got %v", err)
	}
	r2 := open(t, dir, 2, listed)
	defer r2.Close()
	if !reflect.DeepEqual(before, snapshotAll(t, r2)) {
		t.Fatal("state differs after restart")
	}
	for _, s := range r2.Shards {
		if s.Recovered.FromSnapshot == 0 {
			t.Errorf("shard %d did not use a snapshot", s.ID)
		}
		if s.Recovered.Replayed != 0 {
			t.Errorf("shard %d replayed %d commands after a clean shutdown", s.ID, s.Recovered.Replayed)
		}
	}
}

func TestCrashWithoutCheckpointReplaysJournal(t *testing.T) {
	dir := t.TempDir()
	listed := spot("SOY")
	r, err := Open(dir, 1, listed, opening, Options{CheckpointEvery: 1 << 40})
	if err != nil {
		t.Fatal(err)
	}
	for i := int64(0); i < 50; i++ {
		submit(t, r, order("FX-SOY-SPOT", "alice", book.Buy, 900+i, 1))
	}
	before := snapshotAll(t, r)
	// Simulate a crash: stop the goroutine without the shutdown checkpoint.
	s := r.Shards[0]
	if err := s.Read(func(*book.Engine) { s.failed = fmt.Errorf("simulated crash") }); err != nil {
		t.Fatal(err)
	}
	close(s.quit)
	<-s.stopped
	r.lock.Close() // the OS drops the lock when a crashed process exits
	r2 := open(t, dir, 1, listed)
	defer r2.Close()
	if !reflect.DeepEqual(before, snapshotAll(t, r2)) {
		t.Fatal("state differs after crash recovery")
	}
	if got := r2.Shards[0].Recovered.Replayed; got != 51 { // listing + 50 orders
		t.Fatalf("replayed %d", got)
	}
}

func TestLayoutIsBalancedAndStable(t *testing.T) {
	dir := t.TempDir()
	all := contracts.All(day, 12)
	r := open(t, dir, 4, all)
	load := make([]int, 4)
	for _, i := range r.Layout.Products {
		load[i]++
	}
	for _, n := range load {
		if n < 4 || n > 7 { // 21 products on 4 shards; spread families (up to 3) stay together
			t.Fatalf("unbalanced layout %v", load)
		}
	}
	for _, pair := range [][2]string{{"WHT", "CRN"}, {"WHT", "BRL"}, {"LCT", "LHG"}, {"URE", "POT"}} {
		if !r.SameShard(pair[0], pair[1]) {
			t.Fatalf("%s and %s on different shards: spreads would not be atomic", pair[0], pair[1])
		}
	}
	first := r.Layout.Products
	r.Close()
	// A new product added later goes to the least-loaded shard; existing ones never move.
	extra := contracts.Product{Code: "ZZZ", Size: 1, TickCents: 1, LimitCents: 100}
	l, err := loadLayout(dir, 4)
	if err != nil {
		t.Fatal(err)
	}
	l.assign(append(all, contracts.Contract{Product: extra, Symbol: "FX-ZZZ-SPOT"}))
	for code, i := range first {
		if l.Products[code] != i {
			t.Fatalf("%s moved from %d to %d", code, i, l.Products[code])
		}
	}
	least := load[0]
	for _, n := range load {
		least = min(least, n)
	}
	if load[l.Products["ZZZ"]] != least {
		t.Fatalf("new product went to a shard with %d products", load[l.Products["ZZZ"]])
	}
	r2 := open(t, dir, 4, all)
	defer r2.Close()
	if !reflect.DeepEqual(first, r2.Layout.Products) {
		t.Fatal("layout changed across restart")
	}
}

func TestDataDirectoryIsLocked(t *testing.T) {
	dir := t.TempDir()
	r := open(t, dir, 1, spot("WHT"))
	if _, err := Open(dir, 1, spot("WHT"), opening, Options{}); err == nil {
		t.Fatal("second router opened the same data directory")
	}
	r.Close()
	open(t, dir, 1, spot("WHT")).Close() // lock released on Close
}

func TestShardCountIsFixed(t *testing.T) {
	dir := t.TempDir()
	open(t, dir, 2, spot("WHT")).Close()
	if _, err := Open(dir, 3, spot("WHT"), opening, Options{}); err == nil {
		t.Fatal("opened with a different shard count")
	}
	if err := os.WriteFile(filepath.Join(dir, "layout.json"), []byte(`{"shards":2,"products":{"WHT":5}}`), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, 2, spot("WHT"), opening, Options{}); err == nil {
		t.Fatal("opened with an out-of-range layout")
	}
	if _, err := Open(t.TempDir(), 0, nil, opening, Options{}); err == nil {
		t.Fatal("zero shards accepted")
	}
}

func TestJournalFailureStopsWritesButNotReads(t *testing.T) {
	r := open(t, t.TempDir(), 1, spot("CRN"))
	defer r.Close()
	s := r.Shards[0]
	if err := s.Read(func(*book.Engine) { s.w.Close() }); err != nil { // pull the file away
		t.Fatal(err)
	}
	if _, err := s.Submit(order("FX-CRN-SPOT", "alice", book.Buy, 1000, 1)); err == nil {
		t.Fatal("write succeeded without a journal")
	}
	if _, err := s.Submit(order("FX-CRN-SPOT", "alice", book.Buy, 1000, 1)); err == nil {
		t.Fatal("shard accepted writes after a journal failure")
	}
	if err := s.Read(func(*book.Engine) {}); err != nil {
		t.Fatal(err)
	}
}

// TestConcurrentInvariants drives many goroutines against several shards and checks that
// every book stays uncrossed, every acknowledged order is in the journal, and quantities are conserved.
func TestConcurrentInvariants(t *testing.T) {
	dir := t.TempDir()
	listed := spot("WHT", "CRN", "SOY", "KCA", "CCO", "LCT")
	r := open(t, dir, 3, listed)
	workers, per := 16, 2000
	if testing.Short() {
		per = 300
	}
	type tally struct{ accepted, filled, cancelled, resting int64 }
	var mu sync.Mutex
	tot := tally{}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(w)))
			var local tally
			var mine []book.Command
			for i := 0; i < per; i++ {
				c := listed[rng.Intn(len(listed))]
				s, _ := r.For(c.Symbol)
				if len(mine) > 0 && rng.Intn(5) == 0 {
					k := rng.Intn(len(mine))
					ev, err := s.Submit(book.Command{Kind: book.CmdCancel, Symbol: mine[k].Symbol, Account: mine[k].Account, OrderID: mine[k].OrderID})
					if err != nil {
						t.Error(err)
						return
					}
					_ = ev
					mine = append(mine[:k], mine[k+1:]...)
					continue
				}
				side := book.Buy
				if rng.Intn(2) == 0 {
					side = book.Sell
				}
				cmd := order(c.Symbol, fmt.Sprintf("w%d-a%d", w, rng.Intn(3)), side, 990+int64(rng.Intn(21)), 1+int64(rng.Intn(20)))
				ev, err := s.Submit(cmd)
				if err != nil {
					t.Error(err)
					return
				}
				if ev[0].Type == book.EvAccepted {
					local.accepted += cmd.Qty
					cmd.OrderID = ev[0].OrderID
					mine = append(mine, cmd)
				}
			}
			mu.Lock()
			tot.accepted += local.accepted
			mu.Unlock()
		}(w)
	}
	wg.Wait()
	// Re-derive fills and cancels from the journal by replaying it into a fresh engine,
	// which also proves every acknowledged command is durable.
	r.Close()
	r2 := open(t, dir, 3, listed)
	defer r2.Close()
	state := snapshotAll(t, r2)
	for sym, d := range state {
		if len(d.Bids) > 0 && len(d.Asks) > 0 && d.Bids[0].Price >= d.Asks[0].Price {
			t.Fatalf("%s crossed: bid %d ask %d", sym, d.Bids[0].Price, d.Asks[0].Price)
		}
		for _, l := range append(d.Bids, d.Asks...) {
			tot.resting += l.Qty
		}
	}
	for i := range r2.Shards {
		e, err := replay(filepath.Join(dir, fmt.Sprintf("shard-%02d", i), "journal.log"))
		if err != nil {
			t.Fatal(err)
		}
		tot.filled += e.filled
		tot.cancelled += e.cancelled
	}
	// Each trade consumes qty from two orders.
	if tot.accepted != 2*tot.filled+tot.cancelled+tot.resting {
		t.Fatalf("conservation: accepted %d != 2*filled %d + cancelled %d + resting %d", tot.accepted, tot.filled, tot.cancelled, tot.resting)
	}
}

type replayed struct{ filled, cancelled int64 }

func replay(path string) (replayed, error) {
	var out replayed
	if _, err := os.Stat(path); err != nil {
		return out, err
	}
	e := book.New(nil)
	_, err := readJournal(path, func(c book.Command) error {
		ev, err := e.ApplyJournalled(c)
		for _, x := range ev {
			switch x.Type {
			case book.EvTrade:
				out.filled += x.Qty
			case book.EvCancelled:
				out.cancelled += x.Qty
			}
		}
		return err
	})
	return out, err
}

func readJournal(path string, fn func(book.Command) error) (journal.State, error) {
	return journal.Read(path, 0, fn, nil)
}
