package ledger

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func open(t *testing.T) (*Ledger, string) {
	t.Helper()
	dsn := pgtest.DSN(t)
	l, err := Open(context.Background(), dsn, DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, dsn
}

func mustBal(t *testing.T, l *Ledger, owner, kind string, want int64) {
	t.Helper()
	got, err := l.Balance(context.Background(), owner, kind)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("%s/%s balance = %d, want %d", owner, kind, got, want)
	}
}

func mustReconcile(t *testing.T, l *Ledger) Report {
	t.Helper()
	r, err := l.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK() {
		t.Fatal(r)
	}
	return r
}

func fill(shard int, id, seq uint64, sym string, px, qty int64, taker, maker, side string, spot bool) Fill {
	return Fill{Shard: shard, TradeID: id, Seq: seq, TSNanos: int64(seq) * 1e9, Symbol: sym, PriceCents: px, Qty: qty,
		Taker: taker, Maker: maker, TakerSide: side, NotionalCents: px * 50 * qty, Spot: spot}
}

func TestOpenIsIdempotentAndSimulationOnly(t *testing.T) {
	l, dsn := open(t)
	ctx := context.Background()
	l2, err := Open(ctx, dsn, DefaultFees) // schema applied again on an existing database
	if err != nil {
		t.Fatal(err)
	}
	l2.Close()
	if _, err := l.DB.Exec(`UPDATE ledger_meta SET mode = 'live'`); err == nil {
		t.Fatal("ledger_meta accepted a non-simulation mode")
	}
	if _, err := l.DB.Exec(`INSERT INTO ledger_meta (id, mode, version) VALUES (false, 'simulation', 1)`); err == nil {
		t.Fatal("second meta row accepted")
	}
}

func TestFundingAndTradePosting(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	for _, a := range []string{"alice", "bob"} {
		ok, err := l.Fund(ctx, a, 1_000_000_00, "initial:"+a)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	if ok, err := l.Fund(ctx, "alice", 1_000_000_00, "initial:alice"); err != nil || ok {
		t.Fatalf("second funding with the same ref: issued=%v err=%v", ok, err)
	}
	mustBal(t, l, "alice", Cash, 1_000_000_00)
	mustBal(t, l, System, SimFunding, -2_000_000_00)

	fills := []Fill{
		fill(0, 1, 5, "FX-WHT-Z26", 21000, 3, "alice", "bob", "buy", false),  // futures: fees only
		fill(0, 2, 7, "FX-WHT-SPOT", 20000, 2, "bob", "alice", "sell", true), // spot: alice buys
	}
	if err := l.PostTrades(ctx, 0, 9, fills); err != nil {
		t.Fatal(err)
	}
	// Fees: trade 1 taker alice 3×150, maker bob 3×50; trade 2 taker bob 2×150, maker alice 2×50.
	spot := int64(20000 * 50 * 2)
	mustBal(t, l, "alice", Cash, 1_000_000_00-450-100-spot)
	mustBal(t, l, "alice", Settlement, spot)
	mustBal(t, l, "bob", Cash, 1_000_000_00-150-300)
	mustBal(t, l, System, Fees, 450+150+300+100)
	if c, _ := l.Cursor(ctx, 0); c != 9 {
		t.Fatalf("cursor = %d", c)
	}
	// Posting the same range again changes nothing, and the cursor never moves backwards.
	if err := l.PostTrades(ctx, 0, 8, fills); err != nil {
		t.Fatal(err)
	}
	mustBal(t, l, System, Fees, 1000)
	if c, _ := l.Cursor(ctx, 0); c != 9 {
		t.Fatalf("cursor moved backwards to %d", c)
	}
	pos, err := l.Positions(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	want := []Position{{"alice", "FX-WHT-SPOT", 2}, {"alice", "FX-WHT-Z26", 3}}
	if fmt.Sprint(pos) != fmt.Sprint(want) {
		t.Fatalf("positions %v, want %v", pos, want)
	}
	bals, err := l.Balances(ctx, "alice")
	if err != nil || len(bals) != 2 {
		t.Fatal(bals, err)
	}
	r := mustReconcile(t, l)
	if r.Trades != 2 || r.Entries != 4 {
		t.Fatalf("report %+v", r)
	}
}

func TestPostTradesValidates(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	good := fill(1, 1, 3, "FX-CRN-H27", 18000, 1, "alice", "bob", "buy", false)
	cases := map[string]func(f *Fill){
		"wrong shard":    func(f *Fill) { f.Shard = 2 },
		"beyond cursor":  func(f *Fill) { f.Seq = 99 },
		"zero qty":       func(f *Fill) { f.Qty = 0 },
		"bad side":       func(f *Fill) { f.TakerSide = "hold" },
		"missing maker":  func(f *Fill) { f.Maker = "" },
		"no trade id":    func(f *Fill) { f.TradeID = 0 },
		"no notional":    func(f *Fill) { f.NotionalCents = 0 },
		"invalid owner":  func(f *Fill) { f.Taker = "Bad Name!" },
		"negative price": func(f *Fill) { f.PriceCents = -1 },
	}
	for name, mut := range cases {
		f := good
		mut(&f)
		if err := l.PostTrades(ctx, 1, 10, []Fill{f}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	r := mustReconcile(t, l)
	if r.Trades != 0 || r.Entries != 0 {
		t.Fatalf("rejected batches left rows: %+v", r)
	}
}

func execFails(t *testing.T, db *sql.DB, want, q string, args ...any) {
	t.Helper()
	_, err := db.Exec(q, args...)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("%s: err = %v, want containing %q", q, err, want)
	}
}

func TestAppendOnlyAndBalancedEntries(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	if _, err := l.Fund(ctx, "alice", 500_00, "f1"); err != nil {
		t.Fatal(err)
	}
	if err := l.PostTrades(ctx, 0, 1, []Fill{fill(0, 1, 1, "FX-SOY-F27", 40000, 1, "alice", "bob", "sell", false)}); err != nil {
		t.Fatal(err)
	}
	db := l.DB
	for _, q := range []string{
		`UPDATE journal_entries SET kind = 'x'`, `DELETE FROM journal_entries`, `TRUNCATE journal_entries CASCADE`,
		`UPDATE postings SET amount_minor = 1`, `DELETE FROM postings`, `TRUNCATE postings`,
		`UPDATE trades SET qty = 99`, `DELETE FROM trades`, `TRUNCATE trades`,
		`UPDATE accounts SET owner = 'mallory'`, `DELETE FROM accounts`,
	} {
		execFails(t, db, "append-only", q)
	}
	execFails(t, db, "maintained by postings", `UPDATE balances SET amount_minor = amount_minor + 100`)
	execFails(t, db, "maintained by postings", `DELETE FROM balances`)
	execFails(t, db, "append-only", `TRUNCATE balances`)
	var alice, sys int64
	if err := db.QueryRow(`SELECT id FROM accounts WHERE owner = 'alice' AND kind = 'cash'`).Scan(&alice); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM accounts WHERE owner = 'farmexc' AND kind = 'fees'`).Scan(&sys); err != nil {
		t.Fatal(err)
	}

	// An entry that does not net to zero, or has a single posting, fails at commit.
	tryEntry := func(amounts ...int64) error {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		var id int64
		if err := tx.QueryRow(`INSERT INTO journal_entries (ts, kind, ref_type, ref_id) VALUES (now(), 'manual', 'manual', $1) RETURNING id`,
			fmt.Sprint(amounts)).Scan(&id); err != nil {
			return err
		}
		accts := []int64{alice, sys}
		for i, a := range amounts {
			if _, err := tx.Exec(`INSERT INTO postings VALUES ($1, $2, $3)`, id, accts[i%2], a); err != nil {
				return err
			}
		}
		return tx.Commit()
	}
	if err := tryEntry(-100, 99); err == nil || !strings.Contains(err.Error(), "does not balance") {
		t.Fatalf("unbalanced entry: %v", err)
	}
	if err := tryEntry(); err == nil || !strings.Contains(err.Error(), "at least 2") {
		t.Fatalf("empty entry: %v", err)
	}
	if err := tryEntry(-100, 100); err != nil {
		t.Fatalf("balanced manual entry: %v", err)
	}
	// A committed entry cannot be extended later, even with a balanced pair.
	var old int64
	if err := db.QueryRow(`SELECT min(id) FROM journal_entries`).Scan(&old); err != nil {
		t.Fatal(err)
	}
	execFails(t, db, "transaction that created it", `INSERT INTO postings VALUES ($1, $2, 5), ($1, $3, -5)`, old, alice, sys)
	execFails(t, db, "maintained by postings", `INSERT INTO balances VALUES ($1, 1, 1)`, alice+1000)
	mustReconcile(t, l)
}

// TestReconcileDetectsTampering bypasses the triggers (as the database owner could) and checks
// that reconciliation, which does not rely on them, reports the damage.
func TestReconcileDetectsTampering(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	if _, err := l.Fund(ctx, "alice", 1000_00, "f"); err != nil {
		t.Fatal(err)
	}
	if err := l.PostTrades(ctx, 0, 4, []Fill{fill(0, 1, 4, "FX-SOY-F27", 40000, 2, "alice", "bob", "buy", true)}); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, l)
	for _, q := range []string{
		`ALTER TABLE postings DISABLE TRIGGER USER`,
		`ALTER TABLE balances DISABLE TRIGGER USER`,
		`ALTER TABLE trades DISABLE TRIGGER USER`,
		`UPDATE postings SET amount_minor = amount_minor - 1 WHERE amount_minor > 0 AND entry_id = (SELECT min(entry_id) FROM postings)`,
		`UPDATE balances SET amount_minor = amount_minor + 7 WHERE account_id = (SELECT max(account_id) FROM balances)`,
		`UPDATE trades SET qty = qty + 1`,
		`INSERT INTO trades VALUES (0, 99, 50, now(), 1, 'FX-SOY-F27', 40000, 1, 'carol', 'dave', 'buy', 2000000)`,
	} {
		if _, err := l.DB.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	r, err := l.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"currency does not net", "unbalanced entry", "balance differs", "trade without ledger entry", "cursor behind"} {
		if !strings.Contains(r.String(), want) {
			t.Errorf("reconciliation missed %q: %s", want, r)
		}
	}
}

func TestRecentTrades(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	var fs []Fill
	for i := uint64(1); i <= 30; i++ {
		sym := "FX-WHT-Z26"
		if i%3 == 0 {
			sym = "FX-CRN-Z26"
		}
		fs = append(fs, fill(0, i, i, sym, 20000+int64(i), 1, "alice", "bob", "buy", false))
	}
	if err := l.PostTrades(ctx, 0, 30, fs); err != nil {
		t.Fatal(err)
	}
	rows, err := l.RecentTrades(ctx, 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 10 {
		t.Fatalf("got %d rows, want 5 per symbol", len(rows))
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].TSNanos < rows[i-1].TSNanos {
			t.Fatal("not oldest first")
		}
	}
	if rows[len(rows)-1].TradeID != 30 || rows[0].TradeID != 18 {
		t.Fatalf("wrong window: first %d last %d", rows[0].TradeID, rows[len(rows)-1].TradeID)
	}
	rows, _ = l.RecentTrades(ctx, 28e9, 100)
	if len(rows) != 3 {
		t.Fatalf("since filter: %d rows", len(rows))
	}
}

// TestRandomizedInvariants posts random fills from several shards concurrently, re-posting
// overlapping ranges, and checks every balance and position against an in-memory model.
func TestRandomizedInvariants(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	shards, perShard, batch := 4, 2000, 37
	if testing.Short() {
		perShard = 400
	}
	accts := []string{"alice", "bob", "carol", "dave", "erin", "mm-sim-1"}
	syms := []string{"FX-WHT-Z26", "FX-WHT-SPOT", "FX-CRN-H27", "FX-KCA-SPOT"}

	type model struct {
		cash, settle map[string]int64
		pos          map[string]int64
		fees         int64
	}
	m := model{cash: map[string]int64{}, settle: map[string]int64{}, pos: map[string]int64{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	errs := make(chan error, shards+1)
	for s := 0; s < shards; s++ {
		wg.Add(1)
		go func(s int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(s) + 1))
			var all []Fill
			seq := uint64(0)
			for i := 1; i <= perShard; i++ {
				seq += uint64(1 + rng.Intn(3))
				a, b := accts[rng.Intn(len(accts))], accts[rng.Intn(len(accts))]
				for b == a {
					b = accts[rng.Intn(len(accts))]
				}
				side := "buy"
				if rng.Intn(2) == 0 {
					side = "sell"
				}
				sym := syms[rng.Intn(len(syms))]
				f := fill(s, uint64(i), seq, sym, 1000+int64(rng.Intn(50000)), 1+int64(rng.Intn(20)), a, b, side, strings.HasSuffix(sym, "SPOT"))
				all = append(all, f)
			}
			for i := 0; i < len(all); i += batch {
				end := min(i+batch, len(all))
				start := i
				if rng.Intn(4) == 0 { // overlap with the previous batch, as a catch-up after a crash would
					start = max(0, i-batch/2)
				}
				if err := l.PostTrades(ctx, s, all[end-1].Seq, all[start:end]); err != nil {
					errs <- err
					return
				}
			}
			mu.Lock()
			defer mu.Unlock()
			for _, f := range all {
				tf, mf := DefaultFees.TakerCents*f.Qty, DefaultFees.MakerCents*f.Qty
				m.cash[f.Taker] -= tf
				m.cash[f.Maker] -= mf
				m.fees += tf + mf
				if f.Spot {
					m.cash[f.Buyer()] -= f.NotionalCents
					m.settle[f.Buyer()] += f.NotionalCents
				}
				m.pos[f.Buyer()+" "+f.Symbol] += f.Qty
				m.pos[f.Seller()+" "+f.Symbol] -= f.Qty
			}
		}(s)
	}
	wg.Add(1)
	go func() { // funding runs concurrently with trade posting
		defer wg.Done()
		for i, a := range accts {
			if _, err := l.Fund(ctx, a, int64(i+1)*1_000_000_00, "initial:"+a); err != nil {
				errs <- err
				return
			}
			mu.Lock()
			m.cash[a] += int64(i+1) * 1_000_000_00
			mu.Unlock()
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	for _, a := range accts {
		mustBal(t, l, a, Cash, m.cash[a])
		mustBal(t, l, a, Settlement, m.settle[a])
	}
	mustBal(t, l, System, Fees, m.fees)
	pos, err := l.Positions(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, p := range pos {
		if m.pos[p.Account+" "+p.Symbol] != p.NetQty {
			t.Fatalf("position %v, model %d", p, m.pos[p.Account+" "+p.Symbol])
		}
	}
	for _, v := range m.pos {
		if v != 0 {
			n++
		}
	}
	if n != len(pos) {
		t.Fatalf("%d positions in ledger, %d in model", len(pos), n)
	}
	r := mustReconcile(t, l)
	if r.Trades != int64(shards*perShard) {
		t.Fatalf("trades %d, want %d", r.Trades, shards*perShard)
	}
	for s := 0; s < shards; s++ {
		if c, _ := l.Cursor(ctx, s); c == 0 {
			t.Fatalf("shard %d cursor not advanced", s)
		}
	}
}

func TestVariationSettlement(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	l.Fees = FeeSchedule{} // isolate variation from fees
	const sym = "FX-WHT-H27"
	// Wheat, 50 t: alice buys 2 at $200 from bob, then 1 more at $210 from carol.
	f1 := fill(0, 1, 2, sym, 20000, 2, "alice", "bob", "buy", false)
	f2 := fill(0, 2, 4, sym, 21000, 1, "carol", "alice", "sell", false)
	st := Settle{Shard: 0, Seq: 5, TSNanos: 5e9, Symbol: sym, PriceCents: 20500, Size: 50}
	// One batch: the settlement at seq 5 must not see the trade at seq 7.
	f3 := fill(0, 3, 7, sym, 20600, 1, "bob", "carol", "buy", false)
	if err := l.PostBatch(ctx, 0, 8, []Fill{f3, f1, f2}, []Settle{st}); err != nil {
		t.Fatal(err)
	}
	// alice: long 3, cost 2×200+210 = $610/t-units → at $205: 3×205 − 610 = +5 → ×50 t = +$250.
	// bob: short 2 at $200 → −2×205 + 400 = −10 → −$500. carol: short 1 at $210 → +5 → +$250.
	mustBal(t, l, "alice", Cash, 25000)
	mustBal(t, l, "bob", Cash, -50000)
	mustBal(t, l, "carol", Cash, 25000)
	hs, err := l.Holdings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Holding{}
	for _, h := range hs {
		got[h.Account] = h
	}
	// After settlement the basis is position × $205; bob then bought 1 at $206 from carol.
	if got["alice"].CostTicks != 3*20500 || got["bob"].CostTicks != -2*20500+20600 || got["carol"].CostTicks != -1*20500-20600 {
		t.Fatalf("holdings %+v", got)
	}
	// Re-posting the same batch (catch-up overlap) changes nothing.
	if err := l.PostBatch(ctx, 0, 8, []Fill{f1, f2, f3}, []Settle{st}); err != nil {
		t.Fatal(err)
	}
	mustBal(t, l, "alice", Cash, 25000)
	// Second session at $203: alice 3×(203−205) = −6 → −$300; bob (−1 net, basis −41000+20600) …
	st2 := Settle{Shard: 0, Seq: 9, TSNanos: 9e9, Symbol: sym, PriceCents: 20300, Size: 50}
	if err := l.PostBatch(ctx, 0, 9, nil, []Settle{st2}); err != nil {
		t.Fatal(err)
	}
	mustBal(t, l, "alice", Cash, 25000-30000)
	mustBal(t, l, "bob", Cash, -50000+(-1*20300-(-2*20500+20600))*50)
	mustBal(t, l, "carol", Cash, 25000+(-2*20300-(-1*20500-20600))*50)
	r := mustReconcile(t, l)
	if r.Entries != 2 {
		t.Fatalf("entries %d, want one per settlement", r.Entries)
	}
	if err := l.PostBatch(ctx, 0, 9, nil, []Settle{{Shard: 0, Seq: 10, Symbol: sym, PriceCents: 1, Size: 50}}); err == nil {
		t.Fatal("settlement beyond the cursor accepted")
	}
	if err := l.PostBatch(ctx, 1, 20, nil, []Settle{st2}); err == nil {
		t.Fatal("settlement for another shard accepted")
	}
	// Tampering with a cost reset is caught by reconciliation.
	if _, err := l.DB.Exec(`ALTER TABLE cost_resets DISABLE TRIGGER USER`); err != nil {
		t.Fatal(err)
	}
	if _, err := l.DB.Exec(`UPDATE cost_resets SET delta_cost = delta_cost + 1 WHERE account = 'alice'`); err != nil {
		t.Fatal(err)
	}
	if r, _ := l.Reconcile(ctx); !strings.Contains(r.String(), "cost resets") {
		t.Fatalf("tampered reset not detected: %s", r)
	}
}
