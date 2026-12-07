package surveillance

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

const sym = "FX-WHT-SPOT" // tick 25 cents; settlement 1000 ticks = $250.00

var t0 = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

// rig drives a real engine and feeds every applied command to the detector, as a shard would.
type rig struct {
	t      *testing.T
	eng    *book.Engine
	det    *Detector
	alerts []Alert
	now    time.Time
}

func newRig(t *testing.T, cfg Config) *rig {
	t.Helper()
	r := &rig{t: t, eng: book.New(nil), now: t0}
	r.det = New(cfg, func(a Alert) { r.alerts = append(r.alerts, a) })
	c, err := contracts.ParseSymbol(sym)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := c.Spec(c.Product.TickCents * 1000)
	if err != nil {
		t.Fatal(err)
	}
	r.apply(book.Command{Kind: book.CmdAddInstrument, Symbol: sym, Spec: &spec})
	return r
}

func (r *rig) at(d time.Duration) *rig { r.now = r.now.Add(d); return r }

func (r *rig) apply(c book.Command) []book.Event {
	r.t.Helper()
	c.Seq = r.eng.Seq() + 1
	c.TS = r.now.UnixNano()
	ev, err := r.eng.Apply(c)
	if err != nil {
		r.t.Fatal(err)
	}
	r.det.OnCommit(0, r.eng, []shard.Applied{{Cmd: c, Events: ev}})
	return ev
}

// order places a GTC limit order and returns its id.
func (r *rig) order(acct string, side book.Side, price, qty int64) uint64 {
	r.t.Helper()
	ev := r.apply(book.Command{Kind: book.CmdNewOrder, Symbol: sym, Account: acct, Side: side, Type: book.Limit, TIF: book.GTC, Price: price, Qty: qty})
	if len(ev) == 0 || ev[0].Type != book.EvAccepted {
		r.t.Fatalf("order not accepted: %+v", ev)
	}
	return ev[0].OrderID
}

func (r *rig) cancel(acct string, id uint64) {
	r.t.Helper()
	ev := r.apply(book.Command{Kind: book.CmdCancel, Symbol: sym, Account: acct, OrderID: id})
	if len(ev) == 0 || ev[0].Type != book.EvCancelled {
		r.t.Fatalf("cancel: %+v", ev)
	}
}

func (r *rig) kinds() []string {
	var k []string
	for _, a := range r.alerts {
		k = append(k, a.Kind)
	}
	sort.Strings(k)
	return k
}

func TestSpoofingAndLayering(t *testing.T) {
	// The spoofer bids 30 lots under the market to suggest demand, sells 2 lots into a buyer, then
	// pulls the bid a second later.
	r := newRig(t, Config{})
	bid := r.order("spoofer", book.Buy, 990, 30)
	r.at(2*time.Second).order("spoofer", book.Sell, 1001, 2)
	r.at(time.Second).order("victim", book.Buy, 1001, 2)
	r.at(time.Second).cancel("spoofer", bid)
	if got := r.kinds(); len(got) != 1 || got[0] != Spoofing {
		t.Fatalf("alerts %v", got)
	}
	a := r.alerts[0]
	if a.Symbol != sym || len(a.Accounts) != 1 || a.Accounts[0] != "spoofer" || a.Detail["fillQty"] != 2 || a.Detail["cancelledQty"] != 30 ||
		a.Detail["msPlacedBeforeFill"] != 3000 || a.Detail["msCancelledAfterFill"] != 1000 || a.Ref != fmt.Sprintf("s0:q%d:spoofing", r.eng.Seq()) {
		t.Fatalf("alert %+v", a)
	}
	if !strings.Contains(a.Summary, "cancelled 30 lots of buy orders 1.0 s after its 2-lot sell fill") {
		t.Fatalf("summary %q", a.Summary)
	}

	// An earlier fill on the same side in the window does not hide the pattern (the episode is
	// extended; orders count against the latest fill).
	r = newRig(t, Config{})
	r.order("spoofer", book.Sell, 1001, 1)
	r.at(time.Second).order("victim", book.Buy, 1001, 1)
	bid = r.at(2*time.Second).order("spoofer", book.Buy, 990, 40)
	r.at(time.Second).order("spoofer", book.Sell, 1002, 2)
	r.order("victim", book.Buy, 1002, 2)
	r.at(time.Second).cancel("spoofer", bid)
	if got := r.kinds(); len(got) != 1 || got[0] != Spoofing || r.alerts[0].Detail["fillQty"] != 3 || r.alerts[0].Detail["msPlacedBeforeFill"] != 1000 {
		t.Fatalf("alerts after an earlier fill: %+v", r.alerts)
	}

	// Layering: three small bids at three prices, a fill on the offer, then all bids pulled.
	r = newRig(t, Config{})
	ids := []uint64{r.order("layer", book.Buy, 995, 2), r.order("layer", book.Buy, 994, 2), r.order("layer", book.Buy, 993, 2)}
	r.order("layer", book.Sell, 1002, 1)
	r.at(500*time.Millisecond).order("victim", book.Buy, 1002, 1)
	for _, id := range ids {
		r.at(100*time.Millisecond).cancel("layer", id)
	}
	if got := r.kinds(); len(got) != 1 || got[0] != Layering {
		t.Fatalf("alerts %v", got)
	}
	if d := r.alerts[0].Detail; d["priceLevels"] != 3 || d["cancelledOrders"] != 3 || d["cancelledQty"] != 6 {
		t.Fatalf("detail %+v", d)
	}
	if !strings.Contains(r.alerts[0].Summary, "at 3 price levels 300 ms after") {
		t.Fatalf("summary %q", r.alerts[0].Summary)
	}
}

func TestHonestCancelsRaiseNothing(t *testing.T) {
	cases := []struct {
		name string
		run  func(r *rig)
	}{
		{"cancel long after the fill", func(r *rig) {
			bid := r.order("a", book.Buy, 990, 30)
			r.order("a", book.Sell, 1001, 2)
			r.order("b", book.Buy, 1001, 2)
			r.at(11*time.Second).cancel("a", bid)
		}},
		{"order placed after the fill", func(r *rig) {
			r.order("a", book.Sell, 1001, 2)
			r.order("b", book.Buy, 1001, 2)
			bid := r.at(time.Second).order("a", book.Buy, 990, 30)
			r.at(time.Second).cancel("a", bid)
		}},
		{"order placed long before the fill", func(r *rig) {
			bid := r.order("a", book.Buy, 990, 30)
			r.at(time.Minute).order("a", book.Sell, 1001, 2)
			r.order("b", book.Buy, 1001, 2)
			r.at(time.Second).cancel("a", bid)
		}},
		{"cancel on the same side as the fill", func(r *rig) {
			bid := r.order("a", book.Buy, 990, 30)
			r.order("a", book.Buy, 1000, 2)
			r.order("b", book.Sell, 1000, 2)
			r.at(time.Second).cancel("a", bid)
		}},
		{"small cancel relative to the fill", func(r *rig) {
			bid := r.order("a", book.Buy, 990, 12)
			r.order("a", book.Sell, 1001, 3)
			r.order("b", book.Buy, 1001, 3)
			r.at(time.Second).cancel("a", bid)
		}},
		{"another account's cancel", func(r *rig) {
			bid := r.order("c", book.Buy, 990, 30)
			r.order("a", book.Sell, 1001, 2)
			r.order("b", book.Buy, 1001, 2)
			r.at(time.Second).cancel("c", bid)
		}},
		{"simulated market maker", func(r *rig) {
			bid := r.order("mm-sim-1", book.Buy, 990, 30)
			r.order("mm-sim-1", book.Sell, 1001, 2)
			r.order("b", book.Buy, 1001, 2)
			r.at(time.Second).cancel("mm-sim-1", bid)
		}},
		{"liquidation cancel", func(r *rig) {
			bid := r.order("a", book.Buy, 990, 30)
			r.order("a", book.Sell, 1001, 2)
			r.order("b", book.Buy, 1001, 2)
			r.at(time.Second).apply(book.Command{Kind: book.CmdCancel, Symbol: sym, Account: "a", OrderID: bid, Reason: "liquidation"})
		}},
		{"IOC remainder", func(r *rig) {
			r.order("a", book.Sell, 1001, 2)
			r.order("b", book.Buy, 1001, 2)
			r.apply(book.Command{Kind: book.CmdNewOrder, Symbol: sym, Account: "a", Side: book.Buy, Type: book.Limit, TIF: book.IOC, Price: 990, Qty: 30})
		}},
		{"two prices only", func(r *rig) {
			a, b := r.order("a", book.Buy, 995, 1), r.order("a", book.Buy, 994, 1)
			r.order("a", book.Sell, 1002, 1)
			r.order("v", book.Buy, 1002, 1)
			r.cancel("a", a)
			r.cancel("a", b)
		}},
	}
	for _, c := range cases {
		r := newRig(t, Config{})
		c.run(r)
		if len(r.alerts) != 0 {
			t.Errorf("%s: unexpected alerts %+v", c.name, r.alerts)
		}
	}
}

func TestWashTrades(t *testing.T) {
	r := newRig(t, Config{})
	r.det.SetOwners(map[string]string{"alpha": "acme farms", "beta": "acme farms", "gamma": "other co"})
	r.order("alpha", book.Sell, 1000, 3)
	r.order("beta", book.Buy, 1000, 3) // same owner
	r.order("gamma", book.Sell, 1001, 1)
	r.order("alpha", book.Buy, 1001, 1) // different owners
	r.order("delta", book.Sell, 1002, 1)
	r.order("beta", book.Buy, 1002, 1) // delta has no approved profile
	if got := r.kinds(); len(got) != 1 || got[0] != Wash {
		t.Fatalf("alerts %v", got)
	}
	a := r.alerts[0]
	if a.Accounts[0] != "beta" || a.Accounts[1] != "alpha" || a.Detail["qty"] != 3 || a.Detail["priceCents"] != 25000 || !strings.HasSuffix(a.Ref, ":wash_trade") {
		t.Fatalf("alert %+v", a)
	}
	if a.Summary != "beta bought 3 from alpha at $250.00; both accounts have the same beneficial owner" {
		t.Fatalf("summary %q", a.Summary)
	}
	// Owners are replaced, not merged: after beta's profile changes the pair is no longer linked.
	r.det.SetOwners(map[string]string{"alpha": "acme farms"})
	r.order("alpha", book.Sell, 1000, 1)
	r.order("beta", book.Buy, 1000, 1)
	if len(r.alerts) != 1 {
		t.Fatalf("alerts after owner change: %v", r.kinds())
	}
}

func TestOrderToTradeRatio(t *testing.T) {
	r := newRig(t, Config{OTRMinCancels: 10, OTRRatio: 4})
	r.order("x", book.Sell, 1001, 1)
	r.order("y", book.Buy, 1001, 1) // one fill for x
	for i := 0; i < 12; i++ {
		id := r.order("x", book.Buy, 900+int64(i), 1)
		r.at(time.Minute).cancel("x", id)
	}
	if got := r.kinds(); len(got) != 1 || got[0] != OrderToTrade {
		t.Fatalf("alerts %v", got)
	}
	a := r.alerts[0]
	if a.Ref != "otr:x:2026-12-07" || a.Detail["cancels"] != 10 || a.Detail["fills"] != 1 {
		t.Fatalf("alert %+v", a)
	}
	// A new UTC day starts a new count.
	r.now = t0.Add(24 * time.Hour)
	for i := 0; i < 10; i++ {
		r.cancel("x", r.order("x", book.Buy, 900, 1))
	}
	if len(r.alerts) != 2 || r.alerts[1].Ref != "otr:x:2026-12-08" {
		t.Fatalf("second day: %+v", r.alerts)
	}
}

// Randomised: many accounts trading and cancelling for an hour. The detector's order map tracks
// exactly the engine's resting orders, refs are unique, every alert is self-consistent, and the
// exempt market maker never appears in an order-based alert.
func TestRandomFlowInvariants(t *testing.T) {
	total := map[string]int{}
	for seed := int64(1); seed <= 8; seed++ {
		rng := rand.New(rand.NewSource(seed))
		r := newRig(t, Config{OTRMinCancels: 30, OTRRatio: 3})
		owners := map[string]string{"a0": "o1", "a1": "o1", "a2": "o2", "a3": "o3"}
		r.det.SetOwners(owners)
		accts := []string{"a0", "a1", "a2", "a3", "a4", "mm-sim-1"}
		live := map[uint64]string{}
		for i := 0; i < 4000; i++ {
			r.at(time.Duration(rng.Intn(2000)) * time.Millisecond)
			acct := accts[rng.Intn(len(accts))]
			if rng.Intn(3) == 0 && len(live) > 0 {
				ids := make([]uint64, 0, len(live))
				for id := range live {
					ids = append(ids, id)
				}
				sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
				id := ids[rng.Intn(len(ids))]
				r.apply(book.Command{Kind: book.CmdCancel, Symbol: sym, Account: live[id], OrderID: id})
			} else {
				side := book.Buy
				if rng.Intn(2) == 0 {
					side = book.Sell
				}
				tif := book.GTC
				if rng.Intn(5) == 0 {
					tif = book.IOC
				}
				r.apply(book.Command{Kind: book.CmdNewOrder, Symbol: sym, Account: acct, Side: side, Type: book.Limit, TIF: tif,
					Price: 990 + int64(rng.Intn(21)), Qty: 1 + int64(rng.Intn(40))})
			}
			live = map[uint64]string{}
			for _, o := range r.eng.Book(sym).Resting() {
				live[o.ID] = ""
			}
			for id, o := range r.det.shards[0].orders {
				if _, ok := live[id]; !ok {
					t.Fatalf("seed %d step %d: detector tracks order %d the book no longer has", seed, i, id)
				}
				live[id] = o.account
			}
			for id, a := range live {
				if a == "" {
					t.Fatalf("seed %d step %d: resting order %d unknown to the detector", seed, i, id)
				}
			}
		}
		seen := map[string]bool{}
		for _, a := range r.alerts {
			if seen[a.Ref] {
				t.Fatalf("seed %d: duplicate ref %s", seed, a.Ref)
			}
			seen[a.Ref] = true
			switch a.Kind {
			case Wash:
				if owners[a.Accounts[0]] == "" || owners[a.Accounts[0]] != owners[a.Accounts[1]] || a.Accounts[0] == a.Accounts[1] {
					t.Fatalf("seed %d: bad wash alert %+v", seed, a)
				}
			case Spoofing:
				d := a.Detail
				if d["cancelledQty"] < 10 || d["cancelledQty"] < 5*d["fillQty"] || d["msCancelledAfterFill"] > 10_000 || d["msPlacedBeforeFill"] > 10_000 {
					t.Fatalf("seed %d: bad spoofing alert %+v", seed, a)
				}
			case Layering:
				if a.Detail["priceLevels"] < 3 {
					t.Fatalf("seed %d: bad layering alert %+v", seed, a)
				}
			case OrderToTrade:
				if a.Detail["cancels"] < 30 || a.Detail["cancels"] <= 3*a.Detail["fills"] {
					t.Fatalf("seed %d: bad ratio alert %+v", seed, a)
				}
			}
			for _, acct := range a.Accounts {
				if a.Kind != Wash && strings.HasPrefix(acct, "mm-sim-") {
					t.Fatalf("seed %d: exempt account in %+v", seed, a)
				}
			}
		}
		for _, a := range r.alerts {
			total[a.Kind]++
		}
		if len(r.det.shards[0].episodes) > len(accts) {
			t.Fatalf("seed %d: %d episodes kept", seed, len(r.det.shards[0].episodes))
		}
	}
	t.Logf("alerts raised: %v", total)
	if total[Wash] == 0 || total[Spoofing] == 0 {
		t.Fatalf("the random flow should exercise the rules: %v", total)
	}
}
