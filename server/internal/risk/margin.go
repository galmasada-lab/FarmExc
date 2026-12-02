// Package risk is the FarmExc risk engine (ARCHITECTURE.md §4): SPAN-style scenario margin and
// the pre-trade check. All amounts are integer US cents (ARCHITECTURE.md D3); in simulation
// mode all collateral is paper money (D1).
package risk

import (
	"errors"
	"math/bits"

	"github.com/galmasada-lab/farmexc/engine/contracts"
)

// ErrOverflow is returned when a portfolio is too large to evaluate in 64-bit cents.
var ErrOverflow = errors.New("risk: position too large to evaluate")

// Scenario is one price move of the scan range: Num/Den of the range, weighted WeightPct.
type Scenario struct {
	Num, Den  int64
	WeightPct int64
	Vol       int8 // +1 volatility up, -1 down, 0 extreme (futures ignore volatility until options)
}

// Scenarios is the 16-scenario SPAN-style grid: price unchanged and ±1/3, ±2/3, ±3/3 of the
// scan range with volatility up and down (14), plus two extreme moves of twice the range
// weighted 35%.
var Scenarios = func() []Scenario {
	var s []Scenario
	for _, vol := range []int8{1, -1} {
		for _, k := range []int64{0, 1, -1, 2, -2, 3, -3} {
			s = append(s, Scenario{Num: k, Den: 3, WeightPct: 100, Vol: vol})
		}
	}
	return append(s, Scenario{Num: 2, Den: 1, WeightPct: 35}, Scenario{Num: -2, Den: 1, WeightPct: 35})
}()

// InitialPct is initial margin as a percentage of maintenance margin.
const InitialPct = 110

// ScanCents is a product's price scan range in cents per unit: its daily price limit, the largest
// move the market can make in one session.
func ScanCents(p contracts.Product) int64 { return p.LimitCents }

// SpreadChargeCents is the intra-commodity spread charge per spread (one long month against one
// short month of the same product): 20% of one contract's scan risk, because months of one
// product do not move exactly together.
func SpreadChargeCents(p contracts.Product) int64 { return p.LimitCents * p.Size / 5 }

// Credit is an inter-commodity spread credit between two products held in opposite directions.
type Credit struct {
	A, B string
	Pct  int64
}

// Credits are applied in this order. When two products are held in opposite directions, the
// margin is reduced by Pct% of the smaller leg's remaining risk, and that amount is consumed
// from both legs' remaining risk, so later pairs cannot credit the same risk again (this keeps
// margin from ever falling when a position grows or an order is added).
var Credits = []Credit{
	{"WHT", "CRN", 35}, {"WHT", "BRL", 30}, {"CRN", "BRL", 30},
	{"SOY", "CNL", 25}, {"LCT", "FCT", 40}, {"LCT", "LHG", 15}, {"URE", "POT", 20},
}

// Leg is one instrument in a portfolio: the position and the open order quantity each way.
type Leg struct {
	Symbol   string
	Pos      int64 // net contracts, positive = long
	OpenBuy  int64 // remaining quantity of open buy orders
	OpenSell int64 // remaining quantity of open sell orders
}

func mul(a, b int64) (int64, bool) {
	neg := (a < 0) != (b < 0)
	ua, ub := uabs(a), uabs(b)
	hi, lo := bits.Mul64(ua, ub)
	if hi != 0 || lo > 1<<63-1 {
		return 0, false
	}
	if neg {
		return -int64(lo), true
	}
	return int64(lo), true
}

func uabs(a int64) uint64 {
	if a < 0 {
		return uint64(-a)
	}
	return uint64(a)
}

func add(a, b int64) (int64, bool) {
	c := a + b
	if (c > a) != (b > 0) {
		return 0, false
	}
	return c, true
}

func mulAll(xs ...int64) (int64, bool) {
	r := int64(1)
	for _, x := range xs {
		var ok bool
		if r, ok = mul(r, x); !ok {
			return 0, false
		}
	}
	return r, true
}

// ceilDiv divides rounding up for positive results (losses are rounded against the account).
func ceilDiv(n, d int64) int64 {
	q := n / d
	if n%d != 0 && (n > 0) == (d > 0) {
		q++
	}
	return q
}

// scanLoss is the worst scenario loss of a net position of q contracts (0 if every scenario gains).
func scanLoss(p contracts.Product, q int64) (int64, bool) {
	worst := int64(0)
	for _, s := range Scenarios {
		n, ok := mulAll(-q, p.Size, ScanCents(p), s.Num, s.WeightPct)
		if !ok {
			return 0, false
		}
		if l := ceilDiv(n, s.Den*100); l > worst {
			worst = l
		}
	}
	return worst, true
}

type productRisk struct {
	loss int64 // scan loss + spread charge, before inter-commodity credits
	dir  int64 // sign of the net position in the chosen case
}

// productCase evaluates one product with the given per-instrument net quantities.
func productCase(p contracts.Product, qs []int64) (productRisk, bool) {
	var net, long, short int64
	for _, q := range qs {
		var ok bool
		if net, ok = add(net, q); !ok {
			return productRisk{}, false
		}
		if q > 0 {
			long += q
		} else {
			short -= q
		}
	}
	loss, ok := scanLoss(p, net)
	if !ok {
		return productRisk{}, false
	}
	spreads := min(long, short)
	charge, ok := mul(spreads, SpreadChargeCents(p))
	if !ok {
		return productRisk{}, false
	}
	if loss, ok = add(loss, charge); !ok {
		return productRisk{}, false
	}
	dir := int64(0)
	if net > 0 {
		dir = 1
	} else if net < 0 {
		dir = -1
	}
	return productRisk{loss: loss, dir: dir}, true
}

// Maintenance returns the maintenance margin of a portfolio in cents. For each product it takes
// the worse of two cases, every open buy filling or every open sell filling, evaluates the
// scenario grid on the product's net position (months offset each other) plus the spread charge,
// then applies inter-commodity credits. Unknown symbols are an error.
func Maintenance(legs []Leg) (int64, error) {
	type agg struct {
		p          contracts.Product
		buys, sell []int64
	}
	byProd := map[string]*agg{}
	var order []string
	for _, l := range legs {
		c, err := contracts.ParseSymbol(l.Symbol)
		if err != nil {
			return 0, err
		}
		a := byProd[c.Product.Code]
		if a == nil {
			a = &agg{p: c.Product}
			byProd[c.Product.Code] = a
			order = append(order, c.Product.Code)
		}
		b, ok1 := add(l.Pos, l.OpenBuy)
		s, ok2 := add(l.Pos, -l.OpenSell)
		if !ok1 || !ok2 {
			return 0, ErrOverflow
		}
		a.buys, a.sell = append(a.buys, b), append(a.sell, s)
	}
	risk := map[string]*productRisk{}
	for _, code := range order {
		a := byProd[code]
		rb, ok1 := productCase(a.p, a.buys)
		rs, ok2 := productCase(a.p, a.sell)
		if !ok1 || !ok2 {
			return 0, ErrOverflow
		}
		r := rb
		if rs.loss > rb.loss {
			r = rs
		}
		if rb.dir != rs.dir {
			// Open orders could leave the product long or short: no inter-commodity credit,
			// which keeps margin from ever falling when orders are added.
			r.dir = 0
		}
		risk[code] = &r
	}
	var credits int64
	for _, c := range Credits {
		a, b := risk[c.A], risk[c.B]
		if a == nil || b == nil || a.dir == 0 || a.dir != -b.dir {
			continue
		}
		credit, ok := mul(min(a.loss, b.loss), c.Pct)
		if !ok {
			return 0, ErrOverflow
		}
		credit /= 100 // credits round down (in favour of the exchange)
		a.loss -= credit
		b.loss -= credit
		credits += credit
	}
	total := credits // each credit was consumed from both legs but counts once
	for _, code := range order {
		var ok bool
		if total, ok = add(total, risk[code].loss); !ok {
			return 0, ErrOverflow
		}
	}
	return total, nil
}

// Initial is the initial margin for a maintenance margin (rounded up).
func Initial(maintenance int64) (int64, error) {
	n, ok := mul(maintenance, InitialPct)
	if !ok {
		return 0, ErrOverflow
	}
	return ceilDiv(n, 100), nil
}
