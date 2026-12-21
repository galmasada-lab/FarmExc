package session

import (
	"sort"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/engine/contracts"
)

// Settlement methods, in the order of the published hierarchy (Methodology).
const (
	MethodVWAP     = "vwap"      // volume-weighted average price of the session's trades
	MethodMid      = "mid"       // midpoint of a tight two-sided market at the close
	MethodThinVWAP = "thin_vwap" // VWAP of fewer than MinVWAPQty contracts
	MethodSpread   = "spread"    // prior settlement moved by the product's most active month
	MethodPrior    = "prior"     // unchanged from the prior settlement
	MethodNone     = "none"      // no price at all yet
)

// MinVWAPQty is the session volume (contracts) needed for a VWAP settlement to rank first.
const MinVWAPQty = 5

// Methodology is published with the settlement table (GET /api/v1/reports/settlements).
const Methodology = "FarmExc settles every contract once a day at the close, using the first rule that applies: " +
	"(1) the volume-weighted average price (VWAP) of all the session's trades, when at least 5 contracts traded; " +
	"(2) otherwise the midpoint of the best bid and offer at the close, when both exist and are no wider apart than the dynamic price band; " +
	"(3) otherwise the VWAP of the few contracts that did trade; " +
	"(4) otherwise, for a futures month, the prior settlement moved by the same amount as the product's most active month settled by rule 1 or 2 (calendar spread held constant); " +
	"(5) otherwise the prior settlement. " +
	"The result is rounded to the tick and kept inside the daily price limit. The next session's limit is a fixed percentage of the new settlement " +
	"(each product's percentage is on the contract page) and is expanded by half the day after a contract settles at its limit. " +
	"Futures positions are marked to the settlement (daily variation settlement) and margin is computed from it. Every row shows the rule used. " +
	"Prices are in US cents per contract unit and come from the simulated paper market, so they are not market quotes and must not be used as a reference for real trades."

// Input is one instrument's state at the close.
type Input struct {
	Contract contracts.Contract
	Prior    int64 // prior settlement, ticks (0 = none)
	Qty      int64 // session volume
	Ticks    int64 // Σ price ticks × qty over the session
	Bid, Ask int64 // best bid and offer, ticks (0 = none)
	Limit    int64 // current daily limit, ticks (0 = none)
	Band     int64 // current dynamic band, ticks
}

// Result is a settlement decision.
type Result struct {
	Price    int64 // ticks (0 = none)
	Method   string
	AtLimit  bool      // settled at the daily limit: the next limit is expanded
	Next     book.Spec // the next session's limits (PriceLimit, DynamicBand, MarketProtection)
	HasPrice bool
}

func divRound(a, b int64) int64 { return (a + b/2) / b }

// primary applies rules 1–3.
func primary(in Input) (int64, string) {
	switch {
	case in.Qty >= MinVWAPQty:
		return divRound(in.Ticks, in.Qty), MethodVWAP
	case in.Bid > 0 && in.Ask > 0 && in.Ask > in.Bid && in.Ask-in.Bid <= max(in.Band, 1):
		return divRound(in.Bid+in.Ask, 2), MethodMid
	case in.Qty > 0:
		return divRound(in.Ticks, in.Qty), MethodThinVWAP
	}
	return 0, ""
}

// Decide settles every instrument of one session. Inputs of one product are settled together so
// rule 4 can use the product's most active month.
func Decide(ins []Input) map[string]Result {
	out := make(map[string]Result, len(ins))
	type ref struct {
		qty, prior, px int64
		ok             bool
	}
	refs := map[string]ref{} // product code → most active futures month settled by rule 1 or 2
	first := map[string]struct {
		px     int64
		method string
	}{}
	for _, in := range ins {
		px, m := primary(in)
		first[in.Contract.Symbol] = struct {
			px     int64
			method string
		}{px, m}
		if in.Contract.IsSpot() || in.Prior <= 0 || (m != MethodVWAP && m != MethodMid) {
			continue
		}
		code := in.Contract.Product.Code
		if r := refs[code]; !r.ok || in.Qty > r.qty {
			refs[code] = ref{qty: in.Qty, prior: in.Prior, px: clamp(px, in), ok: true}
		}
	}
	for _, in := range ins {
		f := first[in.Contract.Symbol]
		px, m := f.px, f.method
		if m == "" {
			if r := refs[in.Contract.Product.Code]; r.ok && !in.Contract.IsSpot() && in.Prior > 0 {
				px, m = in.Prior+(r.px-r.prior), MethodSpread
			} else if in.Prior > 0 {
				px, m = in.Prior, MethodPrior
			} else {
				m = MethodNone
			}
		}
		res := Result{Method: m}
		if px > 0 {
			px = clamp(px, in)
			res.Price, res.HasPrice = px, true
			res.AtLimit = in.Prior > 0 && in.Limit > 0 && abs(px-in.Prior) >= in.Limit && m != MethodPrior
		} else if px < 0 { // a spread move below zero: keep the prior
			res.Price, res.HasPrice, res.Method = in.Prior, in.Prior > 0, MethodPrior
		}
		base := res.Price
		if !res.HasPrice {
			base = in.Prior
		}
		res.Next = in.Contract.Product.SessionLimits(base, res.AtLimit)
		out[in.Contract.Symbol] = res
	}
	return out
}

func clamp(px int64, in Input) int64 {
	if in.Prior > 0 && in.Limit > 0 {
		px = min(max(px, in.Prior-in.Limit), in.Prior+in.Limit)
	}
	return max(px, 1)
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// sortedSymbols is a helper for deterministic iteration.
func sortedSymbols(m map[string]Result) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
