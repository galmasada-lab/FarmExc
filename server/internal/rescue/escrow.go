package rescue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Inspection-gated escrow for rescue deals (BACKLOG R5). Simulation only: the amount is paper
// money, held from the sale until the buyer's arrival inspection. A pass against the agreed spec
// releases it to the farmer; a fail opens a dispute that the operator settles (release or refund).
// No payment provider is involved; real money needs the owner's approval and a licensed partner (D1).

// Escrow states.
const (
	EscrowHeld     = "held"
	EscrowReleased = "released"
	EscrowDisputed = "disputed"
	EscrowRefunded = "refunded"
)

// DefaultMaxDefectBps is the agreed defect tolerance when the deal does not set one (5%).
const DefaultMaxDefectBps = 500

// Spec is what the buyer agreed to receive: the lot's grade (or better) and a defect tolerance.
type Spec struct {
	Grade        string `json:"grade,omitempty"` // "" = any grade
	MaxDefectBps int64  `json:"maxDefectBps"`
}

// InspectionInput is the buyer's arrival inspection.
type InspectionInput struct {
	Grade        string `json:"grade"`
	DefectBps    int64  `json:"defectBps"`              // share of the load out of spec, in basis points
	Note         string `json:"note,omitempty"`         // what was found
	ReportSHA256 string `json:"reportSha256,omitempty"` // fingerprint of a lab or surveyor report, if any
}

// Inspection is a recorded inspection with its verdict.
type Inspection struct {
	InspectionInput
	Passed bool   `json:"passed"`
	Reason string `json:"reason,omitempty"` // why it failed
	TSMs   int64  `json:"tsMs"`
}

// Escrow is a rescue deal's simulated escrow.
type Escrow struct {
	State       string      `json:"state"`
	AmountCents int64       `json:"amountCents"`
	Spec        Spec        `json:"spec"`
	Inspection  *Inspection `json:"inspection,omitempty"`
	Resolution  string      `json:"resolution,omitempty"` // the operator's note on a settled dispute
	Simulated   bool        `json:"simulated"`
}

// amountCents is kg × price per tonne, rounded to the cent.
func amountCents(kg, centsPerT int64) int64 { return (kg*centsPerT + 500) / 1000 }

func newEscrow(kg, centsPerT int64, grade string) Escrow {
	return Escrow{State: EscrowHeld, AmountCents: amountCents(kg, centsPerT), Spec: Spec{Grade: grade, MaxDefectBps: DefaultMaxDefectBps}, Simulated: true}
}

var (
	gradeRe  = regexp.MustCompile(`^[\p{L}\p{N} +-]{1,20}$`)
	sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// gradeMeets reports whether an inspected grade meets the agreed one. Single letters rank A best;
// anything else must match (case and spaces ignored).
func gradeMeets(got, want string) bool {
	if want == "" {
		return true
	}
	g, w := strings.ToUpper(strings.TrimSpace(got)), strings.ToUpper(strings.TrimSpace(want))
	if len(g) == 1 && len(w) == 1 && g[0] >= 'A' && g[0] <= 'Z' && w[0] >= 'A' && w[0] <= 'Z' {
		return g <= w
	}
	return g == w
}

// Verdict checks an inspection against the spec.
func (sp Spec) Verdict(in InspectionInput) (bool, string) {
	if !gradeMeets(in.Grade, sp.Grade) {
		return false, fmt.Sprintf("grade %s is below the agreed grade %s", in.Grade, sp.Grade)
	}
	if in.DefectBps > sp.MaxDefectBps {
		return false, fmt.Sprintf("%s out of spec is above the agreed %s", bpsText(in.DefectBps), bpsText(sp.MaxDefectBps))
	}
	return true, ""
}

func bpsText(bps int64) string {
	if bps%100 == 0 {
		return fmt.Sprintf("%d%%", bps/100)
	}
	return fmt.Sprintf("%d.%02d%%", bps/100, bps%100)
}

func (s *Service) lockShipment(ctx context.Context, tx *sql.Tx, id string) (ShipmentView, error) {
	v, err := scanShipment(tx.QueryRowContext(ctx, `SELECT `+shipCols+` FROM rescue_shipments WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ShipmentView{}, ErrNotFound
	}
	return v, err
}

func (s *Service) saveShipment(ctx context.Context, tx *sql.Tx, v ShipmentView) error {
	b, _ := json.Marshal(v.Shipment)
	e, _ := json.Marshal(v.Escrow)
	_, err := tx.ExecContext(ctx, `UPDATE rescue_shipments SET state = $2, data = $3, escrow = $4, escrow_state = $5 WHERE id = $1`,
		v.ID, v.State, b, e, v.Escrow.State)
	return err
}

// Inspect records the buyer's arrival inspection (arrived → inspected) and settles the escrow:
// released on a pass, disputed on a fail.
func (s *Service) Inspect(ctx context.Context, buyer, id string, in InspectionInput) (ShipmentView, error) {
	in.Grade = strings.TrimSpace(in.Grade)
	if !gradeRe.MatchString(in.Grade) {
		return ShipmentView{}, invalid("grade is required (letters, digits, spaces, + or -; at most 20)")
	}
	if in.DefectBps < 0 || in.DefectBps > 10_000 {
		return ShipmentView{}, invalid("defectBps must be between 0 and 10000")
	}
	if err := text("note", in.Note, 200, false); err != nil {
		return ShipmentView{}, err
	}
	if in.ReportSHA256 != "" && !sha256Re.MatchString(in.ReportSHA256) {
		return ShipmentView{}, invalid("reportSha256 must be 64 lowercase hex characters")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ShipmentView{}, err
	}
	defer tx.Rollback()
	v, err := s.lockShipment(ctx, tx, id)
	if err != nil {
		return ShipmentView{}, err
	}
	if v.Buyer != buyer {
		return ShipmentView{}, ErrNotFound
	}
	if v.Escrow.State != EscrowHeld {
		return ShipmentView{}, ErrState
	}
	now := s.now()
	ok, reason := v.Escrow.Spec.Verdict(in)
	note := in.Note
	if note == "" {
		note = "grade " + in.Grade
	}
	if err := v.Advance(logistics.Inspected, note, now); err != nil {
		return ShipmentView{}, fmt.Errorf("%w: %v", ErrState, err)
	}
	v.Escrow.Inspection = &Inspection{InspectionInput: in, Passed: ok, Reason: reason, TSMs: now.UnixMilli()}
	v.Escrow.State = EscrowReleased
	if !ok {
		v.Escrow.State = EscrowDisputed
	}
	if err := s.saveShipment(ctx, tx, v); err != nil {
		return ShipmentView{}, err
	}
	if err := s.event(ctx, tx, buyer, "escrow_"+v.Escrow.State, v.LotID, struct {
		ID         string     `json:"id"`
		Inspection Inspection `json:"inspection"`
	}{id, *v.Escrow.Inspection}); err != nil {
		return ShipmentView{}, err
	}
	return v, tx.Commit()
}

// Resolve is the operator settling a disputed escrow: release to the farmer or refund the buyer.
func (s *Service) Resolve(ctx context.Context, operator, id string, release bool, note string) (ShipmentView, error) {
	if err := text("note", note, 200, true); err != nil {
		return ShipmentView{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ShipmentView{}, err
	}
	defer tx.Rollback()
	v, err := s.lockShipment(ctx, tx, id)
	if err != nil {
		return ShipmentView{}, err
	}
	if v.Escrow.State != EscrowDisputed {
		return ShipmentView{}, ErrState
	}
	v.Escrow.State, v.Escrow.Resolution = EscrowRefunded, note
	if release {
		v.Escrow.State = EscrowReleased
	}
	if err := s.saveShipment(ctx, tx, v); err != nil {
		return ShipmentView{}, err
	}
	if err := s.event(ctx, tx, operator, "escrow_resolved_"+v.Escrow.State, v.LotID, struct {
		ID   string `json:"id"`
		Note string `json:"note"`
	}{id, note}); err != nil {
		return ShipmentView{}, err
	}
	return v, tx.Commit()
}

// Disputes lists disputed rescue escrows for the operator, oldest first.
func (s *Service) Disputes(ctx context.Context) ([]ShipmentView, error) {
	return s.shipmentsWhere(ctx, `escrow_state = 'disputed' ORDER BY seq LIMIT 200`)
}

func (s *Service) shipmentsWhere(ctx context.Context, where string, args ...any) ([]ShipmentView, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+shipCols+` FROM rescue_shipments WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ShipmentView{}
	for rows.Next() {
		v, err := scanShipment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
