// Package basis publishes regional basis (ARCHITECTURE.md §1a): the difference between an
// official local cash price for a product and FarmExc's nearest futures settlement, both in US
// cents per metric tonne. Local prices come from the official series already collected by package
// marketintel (ref_observations); currencies convert at the day's rates from package fx. The
// futures side is the simulated paper market (D1), so the basis is illustrative until FarmExc
// trades real money; the cash side is real official data with its publisher named.
package basis

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/fx"
)

// Commodities maps FarmExc products to marketintel commodity ids whose official prices are the
// same good (by mass). Products priced per head, per litre or per contract index are left out.
var Commodities = map[string]string{
	"WHT": "wheat", "CRN": "maize", "SOY": "soybeans", "RCE": "rice", "BRL": "barley", "CNL": "canola",
	"KCA": "coffee", "CCO": "cocoa", "SGR": "sugar", "CTN": "cotton", "OLV": "olive_oil",
}

// perTonne is how many of a publisher's units make one metric tonne (0 = not a mass unit FarmExc
// converts exactly).
func perTonne(unit string) int64 {
	u := strings.ToLower(strings.Join(strings.Fields(unit), ""))
	u = strings.TrimPrefix(strings.TrimPrefix(u, "nationalcurrency/"), "$/")
	switch u {
	case "kg", "1kg", "kilogram", "kilo":
		return 1000
	case "t", "mt", "tonne", "tonnes", "metricton", "metrictonne":
		return 1
	case "100kg", "quintal", "q", "dt":
		return 10
	}
	return 0
}

// Row is one official series' latest price and its basis.
type Row struct {
	Country      string `json:"country"`
	Market       string `json:"market,omitempty"`
	Source       string `json:"source"`
	Item         string `json:"item"`
	Stage        string `json:"stage,omitempty"`
	Period       string `json:"period"`
	Freq         string `json:"freq"`
	LocalValue   int64  `json:"localValue"` // hundredths of the local currency per Unit
	Currency     string `json:"currency"`
	Unit         string `json:"unit"`
	CashCents    int64  `json:"cashCents"`  // US cents per tonne
	BasisCents   int64  `json:"basisCents"` // cash − futures, US cents per tonne
	FuturesCents int64  `json:"futuresCents"`
}

// Table is a product's basis board.
type Table struct {
	Product      string   `json:"product"`
	Futures      string   `json:"futures"` // the futures month used
	FuturesCents int64    `json:"futuresCents"`
	Rows         []Row    `json:"rows"`
	FXUpdated    string   `json:"fxUpdated,omitempty"`
	Attributions []string `json:"attributions"`
	Note         string   `json:"note"`
	Simulated    bool     `json:"simulated"`
}

// Rates supplies exchange rates.
type Rates interface {
	Latest(ctx context.Context) (fx.Rates, error)
}

// Service builds basis tables.
type Service struct {
	DB  *sql.DB
	FX  Rates
	Now func() time.Time
}

// Errors.
var (
	ErrProduct = errors.New("no official cash prices are mapped for this product")
	ErrFutures = errors.New("no futures settlement for this product yet")
)

// Note is shown with every table.
const Note = "Basis = official local cash price − FarmExc futures settlement, both converted to US dollars per tonne. " +
	"Cash prices are the latest official observation of each series in the last 120 days (retail, wholesale and producer prices are shown as published). " +
	"The futures price is from the simulated FarmExc market, so the basis is illustrative."

// Table returns the basis of every official series of the product's commodity, by country,
// against the futures month sym settled at fut (US cents per tonne).
func (s *Service) Table(ctx context.Context, product, sym string, fut int64) (Table, error) {
	p, ok := contracts.Lookup(product)
	com := Commodities[product]
	if !ok || com == "" || p.Unit != "t" {
		return Table{}, ErrProduct
	}
	if fut <= 0 {
		return Table{}, ErrFutures
	}
	out := Table{Product: product, Futures: sym, FuturesCents: fut, Rows: []Row{}, Note: Note, Simulated: true}
	rates, err := s.FX.Latest(ctx)
	if err != nil {
		return out, err
	}
	out.FXUpdated, out.Attributions = rates.Updated, rates.Attributions
	since := s.Now().UTC().AddDate(0, 0, -120).Format("2006-01-02")
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT ON (source, country, market, item, stage, unit)
			source, country, market, item, stage, unit, currency, freq, to_char(period, 'YYYY-MM-DD'), value
		FROM ref_observations WHERE commodity = $1 AND period >= $2 AND currency <> ''
		ORDER BY source, country, market, item, stage, unit, period DESC`, com, since)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.Source, &r.Country, &r.Market, &r.Item, &r.Stage, &r.Unit, &r.Currency, &r.Freq, &r.Period, &r.LocalValue); err != nil {
			return out, err
		}
		n := perTonne(r.Unit)
		rate, ok := rates.Rates[strings.ToUpper(r.Currency)]
		if n == 0 || !ok || rate.PerUSD <= 0 || r.LocalValue <= 0 {
			continue
		}
		// Scale to a tonne first, then convert (hundredths of USD = US cents per tonne).
		r.CashCents = fx.ConvertWith(r.LocalValue*n, 2, rate.PerUSD, 2, fx.Micro)
		r.FuturesCents = fut
		r.BasisCents = r.CashCents - fut
		out.Rows = append(out.Rows, r)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i], out.Rows[j]
		if a.Country != b.Country {
			return a.Country < b.Country
		}
		return a.BasisCents < b.BasisCents
	})
	return out, nil
}
