package delivery

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

const sha = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"

var t0 = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

type env struct {
	l     *ledger.Ledger
	s     *Service
	moves []Movement
	mu    sync.Mutex
	now   time.Time
}

func setup(t *testing.T) *env {
	t.Helper()
	l, err := ledger.Open(context.Background(), pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	e := &env{l: l, now: t0}
	e.s = &Service{L: l, Now: func() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.now }, OnMoney: func(m Movement) {
		e.mu.Lock()
		e.moves = append(e.moves, m)
		e.mu.Unlock()
	}}
	for _, a := range []string{"alice", "bob"} {
		if _, err := l.Fund(context.Background(), a, 10_000_000_00, "initial:"+a); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

// spot posts a spot wheat trade (50 t contracts): buyer takes qty lots at cents/t.
func (e *env) spot(t *testing.T, id uint64, buyer, seller string, cents, qty int64) string {
	t.Helper()
	f := ledger.Fill{Shard: 0, TradeID: id, Seq: id, TSNanos: t0.UnixNano(), Symbol: "FX-WHT-SPOT", PriceCents: cents, Qty: qty,
		Taker: buyer, Maker: seller, TakerSide: "buy", NotionalCents: cents * 50 * qty, Spot: true}
	if err := e.l.PostTrades(context.Background(), 0, id, []ledger.Fill{f}); err != nil {
		t.Fatal(err)
	}
	return "s0:t" + strconv.FormatUint(id, 10)
}

func (e *env) bal(t *testing.T, owner, kind string) int64 {
	t.Helper()
	v, err := e.l.Balance(context.Background(), owner, kind)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (e *env) receipt(t *testing.T, owner, product string, units int64) int64 {
	t.Helper()
	r, err := e.s.IssueReceipt(context.Background(), Receipt{Product: product, Grade: "No. 2 milling", Units: units, Location: "Ashdod port", Warehouse: "Sim Grain Terminal", Owner: owner})
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func positions(t *testing.T, l *ledger.Ledger) []ledger.Position {
	t.Helper()
	ps, err := l.Positions(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func TestReleaseHappyPath(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	id := e.spot(t, 1, "alice", "bob", 23000, 2) // 100 t at $230 = $23,000
	const n = 23000 * 50 * 2
	es, err := e.s.Escrows(ctx, "alice")
	if err != nil || len(es) != 1 || es[0].ID != id || es[0].State != Funded || es[0].Units != 100 || es[0].NotionalCents != n ||
		!es[0].Deadline.Equal(t0.AddDate(0, 0, 2)) {
		t.Fatalf("escrow after the trade: %+v %v", es, err)
	}
	// Trading fees per side (alice took: taker $1.50 × 2; bob rested: maker $0.50 × 2).
	if es[0].BuyerFeeCents != 300 || es[0].SellerFeeCents != 100 {
		t.Fatalf("trading fees on the escrow: buyer %d seller %d", es[0].BuyerFeeCents, es[0].SellerFeeCents)
	}
	if e.bal(t, "alice", ledger.Settlement) != n {
		t.Fatal("buyer's cash not in escrow")
	}
	big := e.receipt(t, "bob", "WHT", 150)
	corn := e.receipt(t, "bob", "CRN", 100)
	small := e.receipt(t, "bob", "WHT", 99)
	alices := e.receipt(t, "alice", "WHT", 100)
	for name, c := range map[string]struct {
		who  string
		rcpt int64
		want error
	}{
		"buyer cannot ship":     {"alice", alices, ErrForbidden},
		"other's receipt":       {"bob", alices, ErrInvalid},
		"wrong product":         {"bob", corn, ErrInvalid},
		"receipt too small":     {"bob", small, ErrInvalid},
		"unknown receipt":       {"bob", 99999, ErrInvalid},
		"accept before shipped": {"", 0, ErrState},
	} {
		var err error
		if c.who == "" {
			err = e.s.Accept(ctx, "alice", id)
		} else {
			err = e.s.Ship(ctx, c.who, id, c.rcpt)
		}
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if err := e.s.Ship(ctx, "bob", id, big); err != nil {
		t.Fatal(err)
	}
	rs, _ := e.s.Receipts(ctx, "bob")
	var free, enc int64
	for _, r := range rs {
		if r.Product == "WHT" && r.Parent == big {
			if r.Status == "free" {
				free = r.Units
			} else if r.Status == "encumbered" {
				enc = r.Units
			}
		}
	}
	if free != 50 || enc != 100 {
		t.Fatalf("split receipt: free %d encumbered %d (%+v)", free, enc, rs)
	}
	if err := e.s.Ship(ctx, "bob", id, big); !errors.Is(err, ErrState) {
		t.Fatalf("second shipment: %v", err)
	}
	if err := e.s.Inspect(ctx, "inspector-1", id, Inspection{Passed: true, Grade: "No. 2 milling", ReportSHA256: "nothex"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad report hash accepted: %v", err)
	}
	if err := e.s.Inspect(ctx, "inspector-1", id, Inspection{Passed: true, Grade: "No. 2 milling", Notes: "moisture 12.5%", ReportSHA256: sha}); err == nil {
		t.Fatal("'%' accepted in notes") // notes are restricted to plain text
	}
	if err := e.s.Inspect(ctx, "inspector-1", id, Inspection{Passed: true, Grade: "No. 2 milling", Notes: "moisture 12.5 pct", ReportSHA256: sha}); err != nil {
		t.Fatal(err)
	}
	if err := e.s.Accept(ctx, "bob", id); !errors.Is(err, ErrForbidden) {
		t.Fatalf("seller accepted: %v", err)
	}
	bobCash := e.bal(t, "bob", ledger.Cash)
	if err := e.s.Accept(ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if e.bal(t, "bob", ledger.Cash) != bobCash+n || e.bal(t, "alice", ledger.Settlement) != 0 {
		t.Fatal("money not released to the seller")
	}
	if ps := positions(t, e.l); len(ps) != 0 {
		t.Fatalf("spot positions not closed by delivery: %v", ps)
	}
	rs, _ = e.s.Receipts(ctx, "alice")
	got := false
	for _, r := range rs {
		if r.Units == 100 && r.Parent == big && r.Status == "free" {
			got = true
		}
	}
	if !got {
		t.Fatalf("receipt not transferred to the buyer: %+v", rs)
	}
	full, err := e.s.Get(ctx, "alice", id)
	if err != nil || full.State != Released || len(full.Events) != 3 || len(full.Inspections) != 1 || full.Events[2].To != Released {
		t.Fatalf("history: %+v %v", full, err)
	}
	if _, err := e.s.Get(ctx, "carol", id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stranger read the escrow: %v", err)
	}
	if len(e.moves) != 1 || !e.moves[0].Released || e.moves[0].NotionalCents != n {
		t.Fatalf("risk engine notifications: %+v", e.moves)
	}
	if r, err := e.l.Reconcile(ctx); err != nil || !r.OK() {
		t.Fatal(r, err)
	}
}

func TestFailedInspectionRefund(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	id := e.spot(t, 1, "alice", "bob", 20000, 1)
	rc := e.receipt(t, "bob", "WHT", 50)
	if err := e.s.Ship(ctx, "bob", id, rc); err != nil {
		t.Fatal(err)
	}
	aliceCash := e.bal(t, "alice", ledger.Cash)
	if err := e.s.Inspect(ctx, "inspector-1", id, Inspection{Passed: false, Grade: "feed grade", ReportSHA256: sha}); err != nil {
		t.Fatal(err)
	}
	es, _ := e.s.Get(ctx, "", id)
	if es.State != Disputed {
		t.Fatalf("failed inspection left %s", es.State)
	}
	if err := e.s.Resolve(ctx, "admin", id, false, "goods below contract grade"); err != nil {
		t.Fatal(err)
	}
	// The buyer, who is not at fault, gets the goods money and the $1.50 taker fee back; the
	// seller's $0.50 maker fee stays with FarmExc.
	if e.bal(t, "alice", ledger.Cash) != aliceCash+20000*50+150 || e.bal(t, "alice", ledger.Settlement) != 0 {
		t.Fatal("buyer not refunded")
	}
	if got := e.bal(t, ledger.System, ledger.Fees); got != 50 {
		t.Fatalf("fees kept after the refund: %d, want the seller's 50", got)
	}
	if n := len(e.moves); n == 0 || e.moves[n-1].FeeRefundCents != 150 || e.moves[n-1].Released {
		t.Fatalf("movement %+v", e.moves)
	}
	rs, _ := e.s.Receipts(ctx, "bob")
	if len(rs) != 1 || rs[0].ID != rc || rs[0].Status != "free" {
		t.Fatalf("receipt not returned to the seller: %+v", rs)
	}
	if ps := positions(t, e.l); len(ps) != 0 {
		t.Fatalf("positions after refund: %v", ps)
	}
	if err := e.s.Resolve(ctx, "admin", id, true, "again"); !errors.Is(err, ErrState) {
		t.Fatalf("resolved twice: %v", err)
	}
}

func TestDeadlineExpiryAndDispute(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	late := e.spot(t, 1, "alice", "bob", 20000, 1)
	disputed := e.spot(t, 2, "alice", "bob", 20000, 1)
	if n, _ := e.s.ExpireOverdue(ctx); n != 0 {
		t.Fatal("expired before the deadline")
	}
	if err := e.s.Ship(ctx, "bob", disputed, e.receipt(t, "bob", "WHT", 50)); err != nil {
		t.Fatal(err)
	}
	if err := e.s.Dispute(ctx, "bob", disputed, "x"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("seller disputed: %v", err)
	}
	if err := e.s.Dispute(ctx, "alice", disputed, "truck never arrived"); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	e.now = t0.AddDate(0, 0, 3)
	e.mu.Unlock()
	if n, err := e.s.ExpireOverdue(ctx); err != nil || n != 1 {
		t.Fatalf("expired %d %v", n, err)
	}
	if err := e.s.Resolve(ctx, "admin", late, true, "pay anyway"); !errors.Is(err, ErrState) {
		t.Fatalf("release without delivery: %v", err)
	}
	if err := e.s.Resolve(ctx, "admin", late, false, "seller defaulted"); err != nil {
		t.Fatal(err)
	}
	if err := e.s.Resolve(ctx, "admin", disputed, true, "delivery confirmed by warehouse"); err != nil {
		t.Fatal(err)
	}
	if e.bal(t, "alice", ledger.Settlement) != 0 {
		t.Fatal("escrow not empty")
	}
	if r, err := e.l.Reconcile(ctx); err != nil || !r.OK() {
		t.Fatal(r, err)
	}
}

// TestConcurrentAccept: many simultaneous accepts move the money exactly once.
func TestConcurrentAccept(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	id := e.spot(t, 1, "alice", "bob", 20000, 1)
	if err := e.s.Ship(ctx, "bob", id, e.receipt(t, "bob", "WHT", 50)); err != nil {
		t.Fatal(err)
	}
	if err := e.s.Inspect(ctx, "inspector-1", id, Inspection{Passed: true, Grade: "ok", ReportSHA256: sha}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := e.s.Accept(ctx, "alice", id); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 || len(e.moves) != 1 {
		t.Fatalf("%d accepts succeeded, %d movements", ok, len(e.moves))
	}
	if r, err := e.l.Reconcile(ctx); err != nil || !r.OK() {
		t.Fatal(r, err)
	}
}

func TestIssueReceiptValidation(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for name, r := range map[string]Receipt{
		"unknown product": {Product: "XXX", Grade: "a", Units: 1, Location: "a", Warehouse: "a", Owner: "bob"},
		"zero units":      {Product: "WHT", Grade: "a", Units: 0, Location: "a", Warehouse: "a", Owner: "bob"},
		"markup in grade": {Product: "WHT", Grade: "<script>", Units: 1, Location: "a", Warehouse: "a", Owner: "bob"},
		"no owner":        {Product: "WHT", Grade: "a", Units: 1, Location: "a", Warehouse: "a"},
		"bad owner":       {Product: "WHT", Grade: "a", Units: 1, Location: "a", Warehouse: "a", Owner: "Bob!"},
	} {
		if _, err := e.s.IssueReceipt(ctx, r); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Grade and location adjustments (contracts.Terms): No. 3 milling (−$8/t) delivered at
// Constanta (−$3/t) on 50 t: the seller receives $550 less and the buyer gets it back.
func TestGradeAndLocationAdjustment(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	id := e.spot(t, 1, "alice", "bob", 23000, 1)
	r, err := e.s.IssueReceipt(ctx, Receipt{Product: "WHT", Grade: "No. 2 milling", Units: 50, Location: "Constanta port", Warehouse: "Sim Black Sea", Owner: "bob"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.Ship(ctx, "bob", id, r.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.s.Inspect(ctx, "inspector-1", id, Inspection{Passed: true, Grade: "no. 3  milling", ReportSHA256: sha}); err != nil {
		t.Fatal(err)
	}
	alice, bob := e.bal(t, "alice", ledger.Cash), e.bal(t, "bob", ledger.Cash)
	if err := e.s.Accept(ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	const adj = -(800 + 300) * 50
	if got := e.bal(t, "bob", ledger.Cash) - bob; got != 23000*50+adj {
		t.Fatalf("seller received %d", got)
	}
	if got := e.bal(t, "alice", ledger.Cash) - alice; got != -adj {
		t.Fatalf("buyer got back %d", got)
	}
	if m := e.moves[len(e.moves)-1]; m.AdjustmentCents != adj || !m.Released {
		t.Fatalf("movement %+v", m)
	}
}
