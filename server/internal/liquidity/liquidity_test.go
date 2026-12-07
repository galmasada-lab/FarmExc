package liquidity

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

var t0 = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

const sym = "FX-WHT-SPOT"

type clk struct{ t time.Time }

func (c *clk) now() time.Time { return c.t }

// engine with one wheat spot book.
func newEngine(t *testing.T) *book.Engine {
	t.Helper()
	c, err := contracts.ParseSymbol(sym)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := c.Spec(25000)
	if err != nil {
		t.Fatal(err)
	}
	e := book.New(nil)
	if _, err := e.Apply(book.Command{Kind: book.CmdAddInstrument, Symbol: sym, Spec: &spec}); err != nil {
		t.Fatal(err)
	}
	return e
}

func place(t *testing.T, e *book.Engine, tr *Tracker, c *clk, acct string, side book.Side, px, qty int64) {
	t.Helper()
	cmd := book.Command{Kind: book.CmdNewOrder, TS: c.t.UnixNano(), Symbol: sym, Account: acct, Side: side, Type: book.Limit, TIF: book.GTC, Price: px, Qty: qty}
	evs, err := e.Apply(cmd)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev.Type == book.EvRejected {
			t.Fatalf("rejected: %+v", ev)
		}
	}
	tr.OnCommit(0, e, []shard.Applied{{Cmd: cmd, Events: evs}})
}

func TestTrackerFlows(t *testing.T) {
	c := &clk{t: t0}
	tr := NewTracker(c.now)
	e := newEngine(t)
	// A market maker quotes both sides: it makes the spread but never counts as a participant.
	place(t, e, tr, c, "mm-sim-1", book.Buy, 990, 10)
	place(t, e, tr, c, "mm-sim-1", book.Sell, 1010, 10)
	c.t = c.t.Add(2 * time.Minute)
	place(t, e, tr, c, "alice", book.Buy, 995, 4) // tighter bid
	c.t = c.t.Add(30 * time.Second)
	place(t, e, tr, c, "bob", book.Sell, 995, 2) // hits alice: alice matched after 30 s
	c.t = c.t.Add(2 * time.Minute)
	place(t, e, tr, c, "carol", book.Buy, 1010, 6) // lifts the MM offer at once
	f := tr.Flows()["WHT"]
	if len(f.Quoting) != 3 || f.Quoting[0] != "alice" || f.Orders != 3 {
		t.Fatalf("flow %+v", f)
	}
	// alice 2 of 4, bob 2 of 2, carol 6 of 6 → 10/12.
	if f.OrderQty != 12 || f.FilledQty != 10 || f.FillRatePermille != 833 {
		t.Fatalf("fill rate %+v", f)
	}
	if f.MedianMatchSecs != 0 { // alice 30 s, bob 0, carol 0 → median 0
		t.Fatalf("match %+v", f)
	}
	if f.MedianSpreadBps <= 0 || f.SpreadSamples < 2 {
		t.Fatalf("spread %+v", f)
	}
	// Everything ages out of the window.
	c.t = c.t.Add(Window + time.Hour)
	place(t, e, tr, c, "dave", book.Sell, 1020, 1)
	if f := tr.Flows()["WHT"]; f.Orders != 1 || f.Quoting[0] != "dave" || f.FillRatePermille != 0 || f.MedianMatchSecs != -1 {
		t.Fatalf("after the window %+v", f)
	}
	if median(nil) != -1 || median([]int64{3, 1, 2, 4}) != 2 {
		t.Fatal("median")
	}
	if ProductOf("nonsense") != "" || !IsMM("mm-sim-x") || IsMM("alice") {
		t.Fatal("helpers")
	}
}

func TestRule(t *testing.T) {
	r := DefaultRule
	m := Metrics{Participants: 5, Deals: 3}
	if s, why := r.Decide(StateBuilding, t0, m, t0); s != StateLive || why == "" {
		t.Fatalf("open: %s %q", s, why)
	}
	if s, _ := r.Decide(StateBuilding, t0, Metrics{Participants: 5, Deals: 2}, t0); s != StateBuilding {
		t.Fatal("too few deals")
	}
	if s, _ := r.Decide(StateBuilding, t0, Metrics{Participants: 4, Deals: 30}, t0); s != StateBuilding {
		t.Fatal("too few participants")
	}
	thin := Metrics{Participants: 1}
	if s, _ := r.Decide(StateLive, t0, thin, t0.Add(6*24*time.Hour)); s != StateLive {
		t.Fatal("no flapping within a week")
	}
	if s, why := r.Decide(StateLive, t0, thin, t0.Add(7*24*time.Hour)); s != StateBuilding || why == "" {
		t.Fatal("thin live book closes")
	}
	if s, _ := r.Decide(StateLive, t0, Metrics{Participants: 2}, t0.Add(30*24*time.Hour)); s != StateLive {
		t.Fatal("hysteresis: 2 participants keep it live")
	}
	for _, c := range []struct{ mode, state, want string }{{ModeOpen, StateBuilding, StateLive}, {ModeClosed, StateLive, StateBuilding},
		{ModeAuto, StateLive, StateLive}, {ModeAuto, "bogus", StateBuilding}} {
		if got := Effective(c.mode, c.state); got != c.want {
			t.Errorf("Effective(%s,%s) = %s", c.mode, c.state, got)
		}
	}
}

func TestServiceOpensAndClosesBooks(t *testing.T) {
	ctx := context.Background()
	l, err := ledger.Open(ctx, pgtest.DSN(t), ledger.FeeSchedule{})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c := &clk{t: t0}
	s := NewService(l.DB, nil, c.now)
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	st, _ := s.Status(ctx)
	if len(st) != len(contracts.Products) || st[0].State != StateBuilding {
		t.Fatalf("all building at start: %+v", st)
	}
	id := 0
	trade := func(at time.Time, symbol, buyer, seller string, qty int64) {
		id++
		if _, err := l.DB.ExecContext(ctx, `INSERT INTO trades (shard, trade_id, engine_seq, ts, ts_ns, symbol, price_cents, qty, buyer, seller, aggressor, notional_cents)
			VALUES (0, $1, $1, $2, $3, $4, 25000, $5, $6, $7, 'buy', $8)`, id, at, at.UnixNano(), symbol, qty, buyer, seller, 25000*qty*50); err != nil {
			t.Fatal(err)
		}
	}
	// Market makers trading with each other and with a few people: not enough.
	for i := 0; i < 20; i++ {
		trade(t0.Add(-time.Hour), sym, "mm-sim-1", "mm-sim-2", 5)
	}
	trade(t0.Add(-time.Hour), sym, "alice", "mm-sim-1", 1)
	trade(t0.Add(-time.Hour), "FX-WHT-H27", "bob", "carol", 1)
	trade(t0.Add(-8*24*time.Hour), sym, "old1", "old2", 1) // outside the window
	ms, err := s.Evaluate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	w := ms[0]
	if w.Product != "WHT" || w.Deals != 2 || w.DealQty != 2 || w.Traders != 3 || w.Participants != 3 || w.MMQtyPct != 99 || w.State != StateBuilding ||
		w.FillRatePermille != -1 {
		t.Fatalf("wheat %+v", w)
	}
	// Two more real traders and a third real deal open the book.
	trade(t0.Add(-time.Minute), sym, "dave", "erin", 3)
	ms, _ = s.Evaluate(ctx)
	if w := ms[0]; w.State != StateLive || w.Effective != StateLive || w.Reason == "" || w.SinceMs != t0.UnixMilli() {
		t.Fatalf("opened %+v", w)
	}
	if st, _ := s.Status(ctx); st[0].State != StateLive || st[1].State != StateBuilding {
		t.Fatalf("status %+v", st)
	}
	// Operator override wins over the rule, and back.
	if _, err := s.SetMode(ctx, "ops", "WHT", ModeClosed, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("reason required")
	}
	if _, err := s.SetMode(ctx, "ops", "XXX", ModeClosed, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown product")
	}
	if _, err := s.SetMode(ctx, "ops", "WHT", "maybe", "x"); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad mode")
	}
	if b, err := s.SetMode(ctx, "ops", "WHT", ModeClosed, "data review"); err != nil || b.State != StateBuilding {
		t.Fatalf("%+v %v", b, err)
	}
	if d, _ := s.Dashboard(ctx); d[0].State != StateLive || d[0].Effective != StateBuilding || d[0].Mode != ModeClosed {
		t.Fatalf("dashboard %+v", d[0])
	}
	s.SetMode(ctx, "ops", "WHT", ModeAuto, "review done")
	// A week later the people are gone: the book goes back to building.
	c.t = t0.Add(8 * 24 * time.Hour)
	ms, _ = s.Evaluate(ctx)
	if w := ms[0]; w.State != StateBuilding || w.Participants != 0 {
		t.Fatalf("closed %+v", w)
	}
	var events int
	l.DB.QueryRowContext(ctx, `SELECT count(*) FROM liquidity_events`).Scan(&events)
	if events != 4 { // opened, closed by mode, auto, closed by rule
		t.Fatalf("events %d", events)
	}
	if _, err := l.DB.ExecContext(ctx, `DELETE FROM liquidity_events`); err == nil {
		t.Fatal("events must be append-only")
	}
	// Run evaluates at once and stops.
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { s.Run(stop, time.Hour, func(err error) { t.Error(err) }); close(done) }()
	close(stop)
	<-done
}
