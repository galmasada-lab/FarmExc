package rescue

import (
	"context"
	"slices"
	"strings"
	"time"
)

// LotDetails are the No Harvest Wasted record fields of a surplus lot: what kind of surplus it
// is, where in the chain it sits, why it is surplus, and whether it happens every season.
type LotDetails struct {
	Category     string `json:"category,omitempty"`     // Categories
	ChainStage   string `json:"chainStage,omitempty"`   // ChainStages
	Region       string `json:"region,omitempty"`       // growing area, e.g. "Bogura"
	Reason       string `json:"reason,omitempty"`       // Reasons
	ReasonNote   string `json:"reasonNote,omitempty"`   // the seller's own words
	Recurrence   string `json:"recurrence,omitempty"`   // Recurrences
	SeasonMonths []int  `json:"seasonMonths,omitempty"` // months (1–12) it recurs in
}

// Allowed values of the record fields.
var (
	Categories  = []string{"surplus", "non_standard", "by_product", "fresh"}
	ChainStages = []string{"field", "packhouse", "warehouse", "port"}
	Reasons     = []string{"oversupply", "price_collapse", "cosmetic_grade", "cancelled_order", "logistics", "weather", "quality", "other"}
	Recurrences = []string{"once", "yearly", "unknown"}
)

func oneOf(field, v string, allowed []string) error {
	if v != "" && !slices.Contains(allowed, v) {
		return invalid("%s must be one of %s", field, strings.Join(allowed, ", "))
	}
	return nil
}

func validDetails(d LotDetails) (LotDetails, error) {
	d.Region, d.ReasonNote = strings.TrimSpace(d.Region), strings.TrimSpace(d.ReasonNote)
	for _, c := range []struct {
		f, v    string
		allowed []string
	}{{"category", d.Category, Categories}, {"chain stage", d.ChainStage, ChainStages}, {"reason", d.Reason, Reasons}, {"recurrence", d.Recurrence, Recurrences}} {
		if err := oneOf(c.f, c.v, c.allowed); err != nil {
			return d, err
		}
	}
	if err := text("region", d.Region, 80, false); err != nil {
		return d, err
	}
	if err := text("reason note", d.ReasonNote, 200, false); err != nil {
		return d, err
	}
	if len(d.SeasonMonths) > 12 {
		return d, invalid("at most 12 season months")
	}
	seen := map[int]bool{}
	for _, m := range d.SeasonMonths {
		if m < 1 || m > 12 || seen[m] {
			return d, invalid("season months must be distinct numbers 1 to 12")
		}
		seen[m] = true
	}
	if d.Recurrence != "yearly" {
		d.SeasonMonths = nil
	}
	slices.Sort(d.SeasonMonths)
	return d, nil
}

// Ref says where a record comes from, so that every figure can be checked.
type Ref struct {
	Kind    string `json:"kind"`              // live | reference
	Source  string `json:"source"`            // e.g. "FAO FAOSTAT" or "FarmExc seller report"
	Dataset string `json:"dataset,omitempty"` // e.g. "Supply Utilization Accounts (SCL)"
	Year    int    `json:"year,omitempty"`    // year of the figure
	Date    string `json:"date,omitempty"`    // YYYY-MM-DD of a report or release
	ID      string `json:"id,omitempty"`      // the source's identifier for the record
	URL     string `json:"url,omitempty"`
	Licence string `json:"licence,omitempty"`
	// Flag is the publisher's own quality mark (FAOSTAT: A official, E estimated, I imputed,
	// X from an international organisation).
	Flag string `json:"flag,omitempty"`
}

func sellerRef(id string, updated time.Time) Ref {
	r := Ref{Kind: DataLive, Source: "FarmExc seller report (simulated market)", ID: id, URL: "/rescue/"}
	if !updated.IsZero() {
		r.Date = updated.Format("2006-01-02")
	}
	return r
}

// ConfirmInput is a seller's "still available" confirmation, optionally with less left.
type ConfirmInput struct {
	KgLeft int64 `json:"kgLeft,omitempty"` // 0 = unchanged; else the kg still for sale (may only fall)
}

// Confirm records that the owner's open lot is still there, restarting its live clock, and
// optionally lowers what is left (sold or used elsewhere).
func (s *Service) Confirm(ctx context.Context, owner, id string, in ConfirmInput) (LotView, error) {
	v, err := s.Get(ctx, id)
	if err != nil {
		return LotView{}, err
	}
	if v.Owner != owner {
		return LotView{}, ErrNotFound
	}
	if v.Status != LotOpen {
		return LotView{}, ErrState
	}
	if v.Freshness.Status == FreshExpired {
		return LotView{}, invalid("the lot's sale window is over; it goes to its fallback")
	}
	if in.KgLeft < 0 || in.KgLeft > v.Kg || (in.KgLeft > 0 && in.KgLeft < 100) {
		return LotView{}, invalid("kgLeft must be 100 kg up to the %d kg left", v.Kg)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return LotView{}, err
	}
	defer tx.Rollback()
	now := s.now().UnixMilli()
	q := `UPDATE rescue_lots SET updated_ms = $2 WHERE id = $1 AND status = 'open'`
	args := []any{id, now}
	if in.KgLeft > 0 {
		q = `UPDATE rescue_lots SET updated_ms = $2, kg = sold_kg + $3 WHERE id = $1 AND status = 'open' AND kg - sold_kg >= $3`
		args = append(args, in.KgLeft)
	}
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return LotView{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return LotView{}, ErrState
	}
	if err := s.event(ctx, tx, owner, "lot_confirmed", id, in); err != nil {
		return LotView{}, err
	}
	if err := tx.Commit(); err != nil {
		return LotView{}, err
	}
	return s.Get(ctx, id)
}
