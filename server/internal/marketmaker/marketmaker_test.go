package marketmaker

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/refdata"
	"github.com/galmasada-lab/farmexc/server/internal/risk"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

var day = time.Date(2027, 1, 12, 10, 0, 0, 0, time.UTC)

type world struct {
	r    *shard.Router
	rk   *risk.Engine
	bot  *Bot
	dir  string
	now  time.Time
	user map[string]int // orders seen per account
}

func open(t *testing.T, dir string, seed uint64) *world {
	t.Helper()
	w := &world{dir: dir, now: day, user: map[string]int{}}
	w.rk = risk.New(ledger.DefaultFees)
	r, err := shard.Open(dir, 2, contracts.All(day, 12), refdata.Opening, shard.Options{Now: func() time.Time { return w.now },
		OnCommit: func(id int, e *book.Engine, applied []shard.Applied) {
			w.rk.OnCommit(id, e, applied)
			for _, a := range applied {
				if a.Cmd.Kind == book.CmdNewOrder {
					w.user[a.Cmd.Account]++
				}
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	w.r = r
	w.bot = New(RouterExchange{Router: r, Horizon: 12}, RiskLedger{w.rk}, seed)
	w.bot.Now = func() time.Time { return w.now }
	w.bot.File = filepath.Join(dir, "marketmaker.json")
	if err := w.bot.Load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return w
}

func (w *world) ticks(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		w.now = w.now.Add(10 * time.Second)
		if err := w.bot.Tick(); err != nil {
			t.Fatal(err)
		}
	}
}

func (w *world) quote(t *testing.T, sym string) Quote {
	q, ok := RouterExchange{Router: w.r}.Quote(sym)
	if !ok {
		t.Fatalf("no book %s", sym)
	}
	return q
}

func TestQuotesEveryActiveBookTwoSided(t *testing.T) {
	w := open(t, t.TempDir(), 1)
	books := w.bot.active(w.now)
	if len(books) < 40 {
		t.Fatalf("only %d active books", len(books))
	}
	w.ticks(t, (len(books)+w.bot.PerTick-1)/w.bot.PerTick+1)
	for _, c := range books {
		q := w.quote(t, c.Symbol)
		if q.BestBid == 0 || q.BestAsk == 0 || q.BestBid >= q.BestAsk {
			t.Fatalf("%s not quoted two-sided: %+v", c.Symbol, q)
		}
		lim := c.Product.LimitTicks()
		if q.BestBid < q.Settlement-lim || q.BestAsk > q.Settlement+lim {
			t.Fatalf("%s quotes outside the daily limit: %+v (limit %d)", c.Symbol, q, lim)
		}
	}
	for acct := range w.user {
		if !strings.HasPrefix(acct, "mm-sim-") {
			t.Fatalf("bot traded as %q", acct)
		}
	}
	st := w.bot.Status()
	for _, b := range st.Books {
		if !b.Quoting || b.Orders < 2 || b.Orders > 2*st.Settings.Levels {
			t.Fatalf("status %+v", b)
		}
	}
}

// A long run: prices move, flow trades happen, inventory stays bounded, quotes stay sane, and the
// number of resting maker orders never grows (orders are amended, not piled up).
func TestLongRunBoundedAndMoving(t *testing.T) {
	seeds := []uint64{2, 3, 4}
	if testing.Short() {
		seeds = seeds[:1]
	}
	for _, seed := range seeds {
		w := open(t, t.TempDir(), seed)
		start := map[string]int64{}
		for _, c := range w.bot.active(w.now) {
			start[c.Symbol] = w.quote(t, c.Symbol).Settlement
		}
		w.ticks(t, 600)
		if w.bot.Status().FlowTrades < 100 {
			t.Fatalf("seed %d: only %d flow trades in 600 ticks", seed, w.bot.Status().FlowTrades)
		}
		moved := 0
		set := w.bot.Settings()
		for _, c := range w.bot.active(w.now) {
			q := w.quote(t, c.Symbol)
			if q.Last != 0 && q.Last != start[c.Symbol] {
				moved++
			}
			n := 0
			for _, o := range w.rk.OpenOrders(Maker) {
				if o.Symbol == c.Symbol {
					n++
				}
			}
			if n > 2*set.Levels {
				t.Fatalf("seed %d: %d maker orders resting in %s", seed, n, c.Symbol)
			}
			pos := RiskLedger{w.rk}.Position(Maker, c.Symbol)
			if pos > set.MaxPos+int64(set.Levels)*set.SizeLots*int64(set.Levels) || -pos > set.MaxPos+int64(set.Levels)*set.SizeLots*int64(set.Levels) {
				t.Fatalf("seed %d: maker inventory %d in %s", seed, pos, c.Symbol)
			}
		}
		if moved < 20 {
			t.Fatalf("seed %d: only %d books traded away from settlement", seed, moved)
		}
	}
}

func TestDisablePauseAndRestart(t *testing.T) {
	dir := t.TempDir()
	w := open(t, dir, 5)
	w.ticks(t, 15)
	if len(w.rk.OpenOrders(Maker)) == 0 {
		t.Fatal("nothing quoted")
	}
	s := w.bot.Settings()
	s.Paused = []string{"WHT"}
	if err := w.bot.Update(s, "ops"); err != nil {
		t.Fatal(err)
	}
	w.ticks(t, 15)
	for _, o := range w.rk.OpenOrders(Maker) {
		if strings.HasPrefix(o.Symbol, "FX-WHT-") {
			t.Fatalf("paused product still quoted: %s", o.Symbol)
		}
	}
	s.Enabled = false
	if err := w.bot.Update(s, "ops"); err != nil {
		t.Fatal(err)
	}
	w.ticks(t, 1)
	if n := len(w.rk.OpenOrders(Maker)); n != 0 {
		t.Fatalf("disabled bot left %d orders", n)
	}
	// Settings survive a restart (file next to the journal).
	s.Enabled = true
	s.SpreadBps = 100
	if err := w.bot.Update(s, "ops"); err != nil {
		t.Fatal(err)
	}
	w.ticks(t, 12)
	before := len(w.rk.OpenOrders(Maker))
	w.r.Close()
	w2 := open(t, dir, 6)
	if got := w2.bot.Settings(); got.SpreadBps != 100 || len(got.Paused) != 1 {
		t.Fatalf("settings after restart: %+v", got)
	}
	_ = before
}

func TestSettingsValidate(t *testing.T) {
	good := DefaultSettings()
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []func(*Settings){
		func(s *Settings) { s.SpreadBps = 1 },
		func(s *Settings) { s.Levels = 0 },
		func(s *Settings) { s.Levels = 6 },
		func(s *Settings) { s.SizeLots = 0 },
		func(s *Settings) { s.VolPct = -1 },
		func(s *Settings) { s.MaxPos = 0 },
		func(s *Settings) { s.Paused = []string{"XYZ"} },
	}
	for i, f := range bad {
		s := DefaultSettings()
		f(&s)
		if s.Validate() == nil {
			t.Fatalf("case %d accepted: %+v", i, s)
		}
	}
}

// Grain prices move more in the northern summer weather market than in winter.
func TestSeasonalVolatility(t *testing.T) {
	c := contracts.All(day, 12)[0]
	if c.Product.Group != contracts.Grains {
		t.Skip("first product is not a grain")
	}
	spread := func(month time.Month) int64 {
		b := New(nil, nil, 7)
		q := Quote{Settlement: 100_000}
		var total int64
		prev := q.Settlement
		b.fair[c.Symbol] = prev
		for i := 0; i < 5000; i++ {
			f := b.moveFair(c, q, time.Date(2027, month, 10, 0, 0, 0, 0, time.UTC))
			d := f - prev
			if d < 0 {
				d = -d
			}
			total += d
			prev = f
		}
		return total
	}
	jan, jul := spread(time.January), spread(time.July)
	if jul*10 < jan*15 { // July's table value is 2× January's; demand at least 1.5×
		t.Fatalf("July moves %d, January %d: no seasonal volatility", jul, jan)
	}
}
