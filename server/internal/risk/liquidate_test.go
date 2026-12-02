package risk

import (
	"context"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/posting"
	"github.com/galmasada-lab/farmexc/server/internal/session"
)

// TestLiquidationWaterfall drives an account below zero through two sessions, then checks one
// liquidation pass cancels its orders, closes its position inside the band, and covers the
// deficit from FarmExc's default fund, with ledger and risk engine agreeing throughout.
func TestLiquidationWaterfall(t *testing.T) {
	ctx := context.Background()
	l, err := ledger.Open(ctx, pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	g := newRig(t, t.TempDir(), l)
	if _, err := posting.CatchUp(ctx, l, g.r); err != nil {
		t.Fatal(err)
	}
	if err := g.risk.Load(ctx, l, g.r); err != nil {
		t.Fatal(err)
	}
	g.post.Start()
	if err := EnsureFund(ctx, l); err != nil {
		t.Fatal(err)
	}
	if err := EnsureFund(ctx, l); err != nil { // idempotent
		t.Fatal(err)
	}
	fund := func(a string, c int64) {
		if _, err := l.Fund(ctx, a, c, "initial:"+a); err != nil {
			t.Fatal(err)
		}
		g.risk.Deposit(a, c)
	}
	fund("dan", 1_400_00)
	fund("mm-sim-1", 10_000_000_00)
	fund("mm-sim-2", 10_000_000_00)
	const fut = "FX-WHT-H27"
	must := func(acct string, side book.Side, cents, qty int64) {
		t.Helper()
		if _, err := g.place(t, acct, fut, side, book.Limit, cents, qty); err != nil {
			t.Fatalf("%s %v %d: %v", acct, side, cents, err)
		}
	}
	trade := func(cents int64) { // the market makers print a trade at cents
		t.Helper()
		must("mm-sim-1", book.Buy, cents, 1)
		must("mm-sim-2", book.Sell, cents, 1)
	}
	must("mm-sim-1", book.Sell, 23000, 1)
	must("dan", book.Buy, 23000, 1)  // long 1 at $230; initial $1,375 of $1,400
	must("dan", book.Sell, 24000, 1) // a resting order the waterfall must cancel
	for _, px := range []int64{22500, 22000, 21500, 21000, 20500} {
		trade(px)
	}
	if _, err := (&session.Scheduler{Router: g.r}).EndAll(); err != nil {
		t.Fatal(err)
	}
	trade(20000)
	f, _ := g.risk.Summary("dan")
	// $1,400 − $1.50 − $1,250 variation − $250 unrealised = −$101.50.
	if f.Equity != 1_400_00-150-125_000-25_000 || !f.MarginCall {
		t.Fatalf("before liquidation: %+v", f)
	}
	q := &Liquidator{Risk: g.risk, Router: g.r, Ledger: l, Now: time.Now}

	// No bids yet: orders are cancelled, the position cannot be closed, nothing is covered.
	acts, err := q.Pass(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(acts) != 1 || acts[0].Account != "dan" || acts[0].Cancelled != 1 || acts[0].Closed != 0 || acts[0].Remaining != 1 || acts[0].Covered != 0 {
		t.Fatalf("pass without liquidity: %+v", acts)
	}
	// A bid at $199 appears; the liquidation sell (limit $200 − $6.25 band) takes it.
	must("mm-sim-1", book.Buy, 19900, 1)
	acts, err = q.Pass(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Loss: settled $205 → sold $199 = $300, fee $1.50 → equity −$153 covered by the fund.
	if len(acts) != 1 || acts[0].Closed != 1 || acts[0].Remaining != 0 || acts[0].Covered != 15_300 {
		t.Fatalf("liquidation pass: %+v", acts)
	}
	f, _ = g.risk.Summary("dan")
	if f.Equity != 0 || f.MarginCall || len(g.risk.Positions("dan")) != 0 {
		t.Fatalf("after liquidation: %+v %v", f, g.risk.Positions("dan"))
	}
	if acts, _ := q.Pass(ctx); len(acts) != 0 {
		t.Fatalf("healthy accounts liquidated: %+v", acts)
	}
	if err := g.post.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if b, _ := l.Balance(ctx, ledger.System, ledger.DefaultFund); b != DefaultFundCents-15_300 {
		t.Fatalf("default fund %d", b)
	}
	if b, _ := l.Balance(ctx, "dan", ledger.Cash); b != f.Cash {
		t.Fatalf("ledger cash %d, risk cash %d", b, f.Cash)
	}
	// The next close settles the realised loss; dan ends at exactly zero.
	if _, err := (&session.Scheduler{Router: g.r}).EndAll(); err != nil {
		t.Fatal(err)
	}
	if err := g.post.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if b, _ := l.Balance(ctx, "dan", ledger.Cash); b != 0 {
		t.Fatalf("dan's cash after the close: %d", b)
	}
	if r, err := l.Reconcile(ctx); err != nil || !r.OK() {
		t.Fatal(r, err)
	}
	loaded := New(ledger.DefaultFees)
	if err := loaded.Load(ctx, l, g.r); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"dan", "mm-sim-1", "mm-sim-2"} {
		x, _ := g.risk.Summary(a)
		y, _ := loaded.Summary(a)
		if x != y {
			t.Fatalf("%s live %+v loaded %+v", a, x, y)
		}
	}
}
