// Package options prices FarmExc's "minimum price" puts: European put options on a futures
// month, valued with Black-76 (ARCHITECTURE.md §1, options). A farmer who buys a put with strike
// K pays a premium now and is guaranteed K minus the premium as a floor for the contract month,
// while keeping any upside. Quotes only, in simulation (D1): prices are computed from the
// simulated futures settlement and a published design volatility per product group.
//
// Pricing uses float64 (a valuation, not money movement); every amount returned is rounded to
// whole US cents per unit and per contract (D3 applies to matching, margin and the ledger).
package options

import (
	"errors"
	"math"
	"time"

	"github.com/galmasada-lab/farmexc/engine/contracts"
)

// RatePct is the annual interest rate used to discount premiums (simulation design value).
const RatePct = 4.0

// Vol is the annual design volatility per product group, in percent.
var Vol = map[contracts.Group]float64{
	contracts.Grains:    25,
	contracts.Softs:     35,
	contracts.Livestock: 15,
	contracts.Inputs:    30,
}

// Expiry is when the option on a futures month expires: the last trading day of the month
// before the contract month (the futures still trade for a month after, so the farmer can roll
// into the cash sale), at 12:00 UTC.
func Expiry(c contracts.Contract) time.Time {
	prev := c.Month.AddDate(0, -1, 0)
	return contracts.LastTradingDay(prev.Year(), prev.Month()).Add(contracts.LastDayClose)
}

func normCDF(x float64) float64 { return 0.5 * math.Erfc(-x/math.Sqrt2) }

// Black76Put returns the put premium per unit and its delta for futures price f, strike k,
// years to expiry t, annual volatility sigma and rate r (decimals).
func Black76Put(f, k, t, sigma, r float64) (premium, delta float64) {
	df := math.Exp(-r * t)
	if t <= 0 || sigma <= 0 {
		if k > f {
			return df * (k - f), -df
		}
		return 0, 0
	}
	sd := sigma * math.Sqrt(t)
	d1 := (math.Log(f/k) + 0.5*sd*sd) / sd
	d2 := d1 - sd
	return df * (k*normCDF(-d2) - f*normCDF(-d1)), -df * normCDF(-d1)
}

// Quote is one minimum-price put.
type Quote struct {
	Symbol       string  `json:"symbol"`
	Expiry       string  `json:"expiry"` // RFC 3339
	FuturesCents int64   `json:"futuresCents"`
	StrikeCents  int64   `json:"strikeCents"`
	PremiumCents int64   `json:"premiumCents"` // per unit
	PerContract  int64   `json:"premiumPerContractCents"`
	FloorCents   int64   `json:"floorCents"` // strike − premium: the guaranteed minimum per unit
	Delta        float64 `json:"delta"`
	VolPct       float64 `json:"volPct"`
	Moneyness    int     `json:"moneynessPct"` // strike as % of the futures price
	DaysToExpiry int     `json:"daysToExpiry"`
}

// Errors.
var (
	ErrSpot    = errors.New("minimum-price options are on futures months, not spot")
	ErrExpired = errors.New("the option on this month has expired")
	ErrPrice   = errors.New("no futures price yet")
)

// Price quotes a put on c at strike (cents per unit) given the futures price (cents per unit).
func Price(c contracts.Contract, futuresCents, strikeCents int64, now time.Time) (Quote, error) {
	if c.IsSpot() {
		return Quote{}, ErrSpot
	}
	if futuresCents <= 0 || strikeCents <= 0 {
		return Quote{}, ErrPrice
	}
	exp := Expiry(c)
	t := exp.Sub(now).Hours() / 24 / 365
	if t <= 0 {
		return Quote{}, ErrExpired
	}
	vol := Vol[c.Product.Group]
	prem, delta := Black76Put(float64(futuresCents), float64(strikeCents), t, vol/100, RatePct/100)
	p := int64(math.Ceil(prem)) // round the premium up to the cent: FarmExc never quotes below value
	return Quote{Symbol: c.Symbol, Expiry: exp.Format(time.RFC3339), FuturesCents: futuresCents, StrikeCents: strikeCents,
		PremiumCents: p, PerContract: p * c.Product.Size, FloorCents: strikeCents - p, Delta: math.Round(delta*1000) / 1000,
		VolPct: vol, Moneyness: int(math.Round(100 * float64(strikeCents) / float64(futuresCents))),
		DaysToExpiry: int(math.Ceil(exp.Sub(now).Hours() / 24))}, nil
}

// Chain quotes strikes every 2% of the futures price from 80% to 100%, on the tick grid.
func Chain(c contracts.Contract, futuresCents int64, now time.Time) ([]Quote, error) {
	var out []Quote
	for pct := int64(80); pct <= 100; pct += 2 {
		k := futuresCents * pct / 100 / c.Product.TickCents * c.Product.TickCents
		q, err := Price(c, futuresCents, k, now)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, nil
}
