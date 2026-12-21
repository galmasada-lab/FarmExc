package refdata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/galmasada-lab/farmexc/engine/contracts"
)

// Official opening reference prices: when a contract is first listed, its opening settlement is
// the latest official world benchmark for the product (World Bank "Pink Sheet", monthly, USD,
// already collected by package marketintel into ref_observations) instead of the simulated value
// above. Products without a matching benchmark keep the simulated value.

// Benchmark names one official series.
type Benchmark struct {
	Source string // ref_observations.source
	Item   string // the publisher's series name
}

// Benchmarks maps product codes to the World Bank series that prices the same thing. Rough rice,
// orange juice concentrate, live and feeder cattle, hogs, milk, dates, olive oil, canola seed,
// water and freight have no matching series (the Pink Sheet prices milled rice, fresh oranges,
// beef meat and oils), so they keep the simulated value.
var Benchmarks = map[string]Benchmark{
	"WHT": {"worldbank-pink", "Wheat, US HRW"},
	"CRN": {"worldbank-pink", "Maize"},
	"SOY": {"worldbank-pink", "Soybeans"},
	"BRL": {"worldbank-pink", "Barley"},
	"KCA": {"worldbank-pink", "Coffee, Arabica"},
	"CCO": {"worldbank-pink", "Cocoa"},
	"SGR": {"worldbank-pink", "Sugar, world"},
	"CTN": {"worldbank-pink", "Cotton, A Index"},
	"URE": {"worldbank-pink", "Urea"},
	"POT": {"worldbank-pink", "Potassium chloride"},
}

// Reference is one product's official opening reference.
type Reference struct {
	Product    string `json:"product"`
	Cents      int64  `json:"cents"` // US cents per contract unit, on the tick grid
	Source     string `json:"source"`
	Item       string `json:"item"`
	Period     string `json:"period"` // YYYY-MM-DD
	Simulated  int64  `json:"simulatedCents"`
	OutOfRange bool   `json:"outOfRange,omitempty"` // ignored: more than 3× away from the simulated value
}

// perUnit converts a stored value (hundredths of the currency per the publisher's unit) to US
// cents per metric tonne; false for units it does not know.
func perUnit(unit string, value int64) (int64, bool) {
	switch unit {
	case "mt", "t", "tonne", "metric ton":
		return value, true
	case "kg":
		return value * 1000, true
	}
	return 0, false
}

// Official reads the latest benchmark of every product in Benchmarks from the official data
// table. Missing tables or series are not errors (the data may not have synced yet).
func Official(ctx context.Context, db *sql.DB) (map[string]Reference, error) {
	out := map[string]Reference{}
	for code, b := range Benchmarks {
		p, ok := contracts.Lookup(code)
		if !ok {
			continue
		}
		var unit, cur, period string
		var v int64
		err := db.QueryRowContext(ctx, `SELECT unit, currency, to_char(period, 'YYYY-MM-DD'), value FROM ref_observations
			WHERE source = $1 AND item = $2 ORDER BY period DESC LIMIT 1`, b.Source, b.Item).Scan(&unit, &cur, &period, &v)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return out, fmt.Errorf("official reference %s: %w", code, err)
		}
		if cur != "USD" || p.Unit != "t" {
			continue
		}
		c, ok := perUnit(unit, v)
		if !ok || c <= 0 {
			continue
		}
		c = c / p.TickCents * p.TickCents // down to the tick grid
		sim := OpeningCents[code]
		r := Reference{Product: code, Cents: c, Source: b.Source, Item: b.Item, Period: period, Simulated: sim}
		if c <= 0 || c > 3*sim || 3*c < sim {
			r.OutOfRange = true
		}
		out[code] = r
	}
	return out, nil
}

// OpeningWith returns an opening function that prefers the official reference (when present and
// in range) and falls back to the simulated value.
func OpeningWith(refs map[string]Reference) func(contracts.Contract) int64 {
	return func(c contracts.Contract) int64 {
		if r, ok := refs[c.Product.Code]; ok && !r.OutOfRange && r.Cents > 0 {
			return r.Cents
		}
		return Opening(c)
	}
}
