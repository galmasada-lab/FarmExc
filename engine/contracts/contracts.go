// Package contracts is the FarmExc product and contract registry (ARCHITECTURE.md §1).
// Money is integer US cents; engine prices are integer ticks.
package contracts

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
)

// Settlement method of a product's contracts.
type Settlement uint8

const (
	Physical Settlement = iota + 1 // delivery against warehouse receipt / certificate
	Cash                           // cash settled against a FarmExc index
	SpotOnly                       // no futures; spot with T+2 physical settlement
)

// Group of products.
type Group string

const (
	Grains    Group = "Grains & Oilseeds"
	Softs     Group = "Softs & Specialty"
	Livestock Group = "Livestock & Dairy"
	Inputs    Group = "Agri-Inputs & Logistics"
)

// Product is one tradable commodity.
type Product struct {
	Code        string // e.g. "WHT"; instrument symbols are FX-<Code>-<month> and FX-<Code>-SPOT
	Name        string
	Group       Group
	Size        int64  // units per contract
	Unit        string // "t", "ML", "FEU"
	SizeLabel   string // as written in ARCHITECTURE.md, e.g. "20 t live weight"
	TickCents   int64  // minimum price step, US cents per unit
	LimitCents  int64  // daily price limit, US cents per unit, either side of settlement
	Algo        book.MatchAlgo
	Settlement  Settlement
	Months      []time.Month // futures months; empty for SpotOnly
	SettleLabel string       // settlement description as in ARCHITECTURE.md
}

var (
	grainMonths     = []time.Month{time.March, time.May, time.July, time.September, time.December}
	livestockMonths = []time.Month{time.February, time.April, time.June, time.August, time.October, time.December}
	allMonths       = []time.Month{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
)

// Products is the registry, in the order of ARCHITECTURE.md §1.
var Products = []Product{
	{"WHT", "Milling wheat", Grains, 50, "t", "50 t", 25, 2_500, book.FIFO, Physical, grainMonths, "Physical, warehouse receipt"},
	{"CRN", "Yellow corn", Grains, 50, "t", "50 t", 25, 2_000, book.FIFO, Physical, grainMonths, "Physical, warehouse receipt"},
	{"SOY", "Soybeans", Grains, 50, "t", "50 t", 25, 4_000, book.FIFO, Physical, grainMonths, "Physical, warehouse receipt"},
	{"RCE", "Rough rice", Grains, 20, "t", "20 t", 50, 3_000, book.FIFO, Physical, grainMonths, "Physical, warehouse receipt"},
	{"BRL", "Feed barley", Grains, 50, "t", "50 t", 25, 2_000, book.FIFO, Physical, grainMonths, "Physical, warehouse receipt"},
	{"CNL", "Canola / rapeseed", Grains, 20, "t", "20 t", 10, 4_500, book.FIFO, Physical, grainMonths, "Physical, warehouse receipt"},
	{"KCA", "Arabica coffee (green)", Softs, 10, "t", "10 t", 100, 80_000, book.ProRata, Physical, grainMonths, "Physical, certified warehouse"},
	{"CCO", "Cocoa beans", Softs, 10, "t", "10 t", 100, 100_000, book.ProRata, Physical, grainMonths, "Physical, certified warehouse"},
	{"SGR", "Raw sugar", Softs, 50, "t", "50 t", 10, 4_000, book.ProRata, Physical, grainMonths, "Physical, FOB port"},
	{"CTN", "Cotton lint", Softs, 20, "t", "20 t", 50, 10_000, book.FIFO, Physical, grainMonths, "Physical, certified warehouse"},
	{"OLV", "Extra virgin olive oil", Softs, 10, "t", "10 t", 500, 60_000, book.FIFO, Physical, grainMonths, "Physical, bonded tank"},
	{"DTE", "Medjool dates", Softs, 5, "t", "5 t", 1_000, 80_000, book.FIFO, SpotOnly, nil, "Spot only, cold store receipt"},
	{"OJC", "Frozen concentrated orange juice", Softs, 5, "t", "5 t", 500, 40_000, book.FIFO, Physical, grainMonths, "Physical, cold store"},
	{"LCT", "Live cattle", Livestock, 20, "t", "20 t live weight", 100, 15_000, book.FIFO, Physical, livestockMonths, "Physical, approved yards"},
	{"FCT", "Feeder cattle", Livestock, 20, "t", "20 t live weight", 100, 20_000, book.FIFO, Cash, livestockMonths, "Cash vs FarmExc feeder index"},
	{"LHG", "Lean hogs", Livestock, 20, "t", "20 t carcass", 100, 15_000, book.FIFO, Cash, livestockMonths, "Cash vs FarmExc hog index"},
	{"MLK", "Raw milk (3.5% fat)", Livestock, 100, "t", "100 t", 50, 6_000, book.FIFO, Cash, allMonths, "Cash vs FarmExc milk index"},
	{"URE", "Granular urea", Inputs, 100, "t", "100 t", 50, 6_000, book.FIFO, Cash, allMonths, "Cash vs FarmExc urea index"},
	{"POT", "Potash (MOP)", Inputs, 100, "t", "100 t", 50, 5_000, book.FIFO, Cash, allMonths, "Cash vs FarmExc potash index"},
	{"H2O", "Water entitlement", Inputs, 10, "ML", "10 ML", 100, 10_000, book.FIFO, SpotOnly, nil, "Spot transfer, jurisdiction-specific registry"},
	{"RFR", "Reefer freight (40 ft, route index)", Inputs, 1, "FEU", "1 FEU", 500, 50_000, book.FIFO, Cash, allMonths, "Cash vs FarmExc route index"},
}

// Lookup returns a product by code.
func Lookup(code string) (Product, bool) {
	for _, p := range Products {
		if p.Code == code {
			return p, true
		}
	}
	return Product{}, false
}

// TickValueCents is the money value of one tick on one contract.
func (p Product) TickValueCents() int64 { return p.TickCents * p.Size }

// LimitTicks is the daily limit expressed in ticks.
func (p Product) LimitTicks() int64 { return p.LimitCents / p.TickCents }

// ToTicks converts a price in cents per unit to ticks; it fails if the price is not on the tick grid.
func (p Product) ToTicks(cents int64) (int64, error) {
	if cents <= 0 || cents%p.TickCents != 0 {
		return 0, fmt.Errorf("%s: price %d cents is not a positive multiple of the %d-cent tick", p.Code, cents, p.TickCents)
	}
	return cents / p.TickCents, nil
}

// ToCents converts ticks to cents per unit.
func (p Product) ToCents(ticks int64) int64 { return ticks * p.TickCents }

// NotionalCents is the value of qty contracts at a price in ticks.
func (p Product) NotionalCents(ticks, qty int64) int64 { return ticks * p.TickCents * p.Size * qty }

// monthCodes are the standard futures month letters.
var monthCodes = map[time.Month]byte{1: 'F', 2: 'G', 3: 'H', 4: 'J', 5: 'K', 6: 'M', 7: 'N', 8: 'Q', 9: 'U', 10: 'V', 11: 'X', 12: 'Z'}

// Contract is one listed instrument: a futures month or the spot market.
type Contract struct {
	Product Product
	Symbol  string    // FX-WHT-Z26 or FX-WHT-SPOT
	Month   time.Time // first day of the delivery month (zero for spot)
	LastDay time.Time // last trading day (zero for spot)
}

// IsSpot reports whether the contract is the spot market.
func (c Contract) IsSpot() bool { return c.Month.IsZero() }

// LastTradingDay is the business day (Monday–Friday) before the 15th of the contract month.
// FarmExc design rule; exchange holidays are added when a holiday calendar exists.
func LastTradingDay(year int, month time.Month) time.Time {
	d := time.Date(year, month, 15, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// SpotSymbol returns the spot instrument symbol.
func (p Product) SpotSymbol() string { return "FX-" + p.Code + "-SPOT" }

// FuturesSymbol returns e.g. FX-WHT-Z26.
func (p Product) FuturesSymbol(year int, month time.Month) string {
	return fmt.Sprintf("FX-%s-%c%02d", p.Code, monthCodes[month], year%100)
}

// Listed returns the spot market plus every futures contract whose month starts within
// `horizon` months of `now` and whose last trading day has not passed, nearest first.
func (p Product) Listed(now time.Time, horizon int) []Contract {
	now = now.UTC()
	out := []Contract{{Product: p, Symbol: p.SpotSymbol()}}
	if p.Settlement == SpotOnly {
		return out
	}
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i <= horizon; i++ {
		m := start.AddDate(0, i, 0)
		if !p.hasMonth(m.Month()) {
			continue
		}
		last := LastTradingDay(m.Year(), m.Month())
		if now.After(last.Add(24*time.Hour - time.Nanosecond)) {
			continue
		}
		out = append(out, Contract{Product: p, Symbol: p.FuturesSymbol(m.Year(), m.Month()), Month: m, LastDay: last})
	}
	return out
}

func (p Product) hasMonth(m time.Month) bool {
	for _, x := range p.Months {
		if x == m {
			return true
		}
	}
	return false
}

// Spec builds the engine configuration for a contract, given its settlement price in cents
// (0 if none yet). Dynamic band = a quarter of the daily limit; market protection = a tenth.
func (c Contract) Spec(settlementCents int64) (book.Spec, error) {
	p := c.Product
	s := book.Spec{
		Symbol:           c.Symbol,
		Algo:             p.Algo,
		MaxOrderQty:      5_000,
		PriceLimit:       p.LimitTicks(),
		DynamicBand:      max(p.LimitTicks()/4, 1),
		MarketProtection: max(p.LimitTicks()/10, 1),
	}
	if settlementCents > 0 {
		t, err := p.ToTicks(settlementCents)
		if err != nil {
			return s, err
		}
		s.Settlement = t
	}
	return s, nil
}

// All lists every contract for every product, sorted by symbol.
func All(now time.Time, horizon int) []Contract {
	var out []Contract
	for _, p := range Products {
		out = append(out, p.Listed(now, horizon)...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	return out
}

// ParseSymbol resolves an instrument symbol back to its product and month.
func ParseSymbol(sym string) (Contract, error) {
	parts := strings.Split(sym, "-")
	if len(parts) != 3 || parts[0] != "FX" {
		return Contract{}, fmt.Errorf("bad symbol %q", sym)
	}
	p, ok := Lookup(parts[1])
	if !ok {
		return Contract{}, fmt.Errorf("unknown product in %q", sym)
	}
	if parts[2] == "SPOT" {
		return Contract{Product: p, Symbol: sym}, nil
	}
	if len(parts[2]) != 3 || p.Settlement == SpotOnly {
		return Contract{}, fmt.Errorf("bad contract month in %q", sym)
	}
	var month time.Month
	for m, code := range monthCodes {
		if code == parts[2][0] {
			month = m
		}
	}
	var yy int
	if _, err := fmt.Sscanf(parts[2][1:], "%02d", &yy); err != nil || month == 0 || !p.hasMonth(month) {
		return Contract{}, fmt.Errorf("bad contract month in %q", sym)
	}
	year := 2000 + yy
	m := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	return Contract{Product: p, Symbol: sym, Month: m, LastDay: LastTradingDay(year, month)}, nil
}
