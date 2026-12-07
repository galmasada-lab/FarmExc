// Package reports serves FarmExc's public market reports (BACKLOG G4, G5) and the verified
// participant lookup (G3), read straight from the ledger database. Everything is simulated (D1):
// the settlement prices come from the paper market's daily close, the stocks from simulated
// warehouse receipts, and "verified" means approved in FarmExc's simulated identity review.
package reports

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/lib/pq"
)

// Methodology explains how the daily settlement price is set (shown with the table).
const Methodology = "At the daily close FarmExc settles every contract at its last traded price of the session. " +
	"A contract that did not trade keeps its previous settlement price. Futures positions are marked to this price " +
	"(daily variation settlement) and margin is computed from it. Prices are in US cents per contract unit and come " +
	"from the simulated paper market, so they are not market quotes and must not be used as a reference for real trades."

// ErrInvalid is a bad request.
var ErrInvalid = errors.New("invalid request")

// Service reads reports from the ledger database.
type Service struct {
	DB  *sql.DB
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Settlement is one contract's settlement price on a day.
type Settlement struct {
	Symbol          string `json:"symbol"`
	Product         string `json:"product"`
	ProductName     string `json:"productName"`
	Unit            string `json:"unit"`
	Month           string `json:"month,omitempty"` // YYYY-MM; empty for spot
	SettlementCents int64  `json:"settlementCents"`
	TS              string `json:"ts"` // when the close posted it, RFC 3339
}

// SettlementDay is the table for one UTC date.
type SettlementDay struct {
	Date        string       `json:"date"`  // YYYY-MM-DD; empty when there are none yet
	Dates       []string     `json:"dates"` // recent dates with settlements, newest first (at most 30)
	Rows        []Settlement `json:"rows"`
	Methodology string       `json:"methodology"`
	Simulated   bool         `json:"simulated"`
}

// Settlements returns each contract's settlement price on date (YYYY-MM-DD, UTC), or on the
// latest date with settlements when date is empty. When a day had more than one close for a
// contract, the last one counts.
func (s *Service) Settlements(ctx context.Context, date string) (SettlementDay, error) {
	out := SettlementDay{Dates: []string{}, Rows: []Settlement{}, Methodology: Methodology, Simulated: true}
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT to_char(ts AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS d FROM settlements ORDER BY d DESC LIMIT 30`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			rows.Close()
			return out, err
		}
		out.Dates = append(out.Dates, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	if date == "" {
		if len(out.Dates) == 0 {
			return out, nil
		}
		date = out.Dates[0]
	}
	day, err := time.Parse("2006-01-02", date)
	if err != nil {
		return out, fmt.Errorf("%w: date must be YYYY-MM-DD", ErrInvalid)
	}
	out.Date = date
	rows, err = s.DB.QueryContext(ctx, `SELECT DISTINCT ON (symbol) symbol, ts, settlement_cents FROM settlements
		WHERE ts >= $1 AND ts < $2 ORDER BY symbol, ts DESC, engine_seq DESC`, day, day.AddDate(0, 0, 1))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Settlement
		var ts time.Time
		if err := rows.Scan(&r.Symbol, &ts, &r.SettlementCents); err != nil {
			return out, err
		}
		r.TS = ts.UTC().Format(time.RFC3339)
		if c, err := contracts.ParseSymbol(r.Symbol); err == nil {
			r.Product, r.ProductName, r.Unit = c.Product.Code, c.Product.Name, c.Product.Unit
			if !c.IsSpot() {
				r.Month = c.Month.Format("2006-01")
			}
		}
		out.Rows = append(out.Rows, r)
	}
	return out, rows.Err()
}

// StockRow is outstanding warehouse receipts for one product, grade and location.
type StockRow struct {
	Product     string `json:"product"`
	ProductName string `json:"productName"`
	Unit        string `json:"unit"`
	Grade       string `json:"grade"`
	Location    string `json:"location"`
	Receipts    int64  `json:"receipts"`
	Units       int64  `json:"units"`
	Encumbered  int64  `json:"encumbered"` // units tied to a delivery in progress
}

// StockReport is the weekly warehouse stock report. It names no accounts or warehouses' owners.
type StockReport struct {
	Week      string     `json:"week"` // ISO week, e.g. 2026-W50
	AsOf      string     `json:"asOf"` // RFC 3339
	Rows      []StockRow `json:"rows"`
	Simulated bool       `json:"simulated"`
}

// Stocks aggregates the receipts outstanding now (free or encumbered).
func (s *Service) Stocks(ctx context.Context) (StockReport, error) {
	now := s.now()
	y, w := now.ISOWeek()
	out := StockReport{Week: fmt.Sprintf("%d-W%02d", y, w), AsOf: now.Format(time.RFC3339), Rows: []StockRow{}, Simulated: true}
	rows, err := s.DB.QueryContext(ctx, `SELECT product, grade, location, count(*), sum(units),
		coalesce(sum(units) FILTER (WHERE status = 'encumbered'), 0)
		FROM receipts WHERE status IN ('free', 'encumbered') GROUP BY product, grade, location ORDER BY product, grade, location`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var r StockRow
		if err := rows.Scan(&r.Product, &r.Grade, &r.Location, &r.Receipts, &r.Units, &r.Encumbered); err != nil {
			return out, err
		}
		if p, ok := contracts.Lookup(r.Product); ok {
			r.ProductName, r.Unit = p.Name, p.Unit
		}
		out.Rows = append(out.Rows, r)
	}
	return out, rows.Err()
}

// MaxVerifiedLookup bounds one verified-participant lookup.
const MaxVerifiedLookup = 100

// Verified returns the participant type of each account whose profile is approved. Accounts
// without an approved profile are left out.
func (s *Service) Verified(ctx context.Context, accounts []string) (map[string]string, error) {
	out := map[string]string{}
	if len(accounts) == 0 {
		return out, nil
	}
	if len(accounts) > MaxVerifiedLookup {
		return nil, fmt.Errorf("%w: at most %d accounts", ErrInvalid, MaxVerifiedLookup)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT account, account_type FROM kyc_profiles WHERE status = 'approved' AND account = ANY($1)`, pq.Array(accounts))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a, t string
		if err := rows.Scan(&a, &t); err != nil {
			return nil, err
		}
		out[a] = t
	}
	return out, rows.Err()
}
