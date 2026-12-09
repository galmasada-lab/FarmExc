package rescue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/escrow"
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
	EscrowSettled  = "settled" // dispute settled: part paid to the farmer, the rest refunded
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

// Escrow is a rescue deal's simulated escrow. Its money is priced by the unified fee engine
// (package escrow), the same split, payouts and balances a deal escrow with a provider has.
type Escrow struct {
	State       string `json:"state"`
	AmountCents int64  `json:"amountCents"` // goods amount (gross)
	// Split is the price of the deal: gross, the buyer's and seller's platform fee (the farmer's
	// waived in the first year), what the buyer funds and what the farmer nets.
	Split escrow.Split `json:"split"`
	// Payouts are the release, settlement or refund movements; Totals sums them.
	Payouts    []escrow.Payout `json:"payouts,omitempty"`
	Totals     escrow.Totals   `json:"totals"`
	Spec       Spec            `json:"spec"`
	Inspection *Inspection     `json:"inspection,omitempty"`
	Resolution string          `json:"resolution,omitempty"` // the operator's note on a settled dispute
	Simulated  bool            `json:"simulated"`
}

// amountCents is kg × price per tonne, rounded to the cent.
func amountCents(kg, centsPerT int64) int64 { return (kg*centsPerT + 500) / 1000 }

func newEscrow(kg, centsPerT int64, grade string, fees escrow.FeePolicy, at time.Time) Escrow {
	e := Escrow{State: EscrowHeld, AmountCents: amountCents(kg, centsPerT), Spec: Spec{Grade: grade, MaxDefectBps: DefaultMaxDefectBps}, Simulated: true}
	e.price(fees, at)
	return e
}

// price sets the split (once) and the held balance. A zero amount has no fees.
func (e *Escrow) price(fees escrow.FeePolicy, at time.Time) {
	if e.Split.GrossMinor != 0 || e.AmountCents <= 0 {
		return
	}
	sp, err := escrow.ComputeSplit(e.AmountCents, fees, escrow.QuoteOptions{Kind: "rescue_sale", At: at})
	if err != nil { // only an amount beyond escrow.MaxAmountMinor; keep it unpriced
		sp = escrow.Split{GrossMinor: e.AmountCents, BuyerPaysMinor: e.AmountCents, SellerNetMinor: e.AmountCents, Fees: []escrow.FeeAmount{}}
	}
	e.Split = sp
	if e.State == EscrowHeld || e.State == EscrowDisputed {
		e.Totals.HeldMinor = sp.BuyerPaysMinor
	}
}

// pay moves goods out of escrow to the farmer (release) or the buyer (refund).
func (e *Escrow) pay(kind string, goods int64, seller, buyer, note string, now time.Time) error {
	if goods == 0 {
		return nil
	}
	p, err := escrow.PayoutFor(e.Split, kind, e.Totals.Done(), goods)
	if err != nil {
		return err
	}
	for i := range p.Lines {
		switch p.Lines[i].Party {
		case "seller":
			p.Lines[i].Party = seller
		case "buyer":
			p.Lines[i].Party = buyer
		}
	}
	p.AtMs, p.Note = now.UnixMilli(), note
	e.Payouts = append(e.Payouts, p)
	e.Totals.Add(p)
	return nil
}

// left is the goods amount still held.
func (e *Escrow) left() int64 { return e.Split.GrossMinor - e.Totals.Done() }

// Resolution is the operator's decision on a disputed rescue escrow.
type Resolution struct {
	Outcome     string `json:"outcome"`               // release | refund | settle
	SellerCents int64  `json:"sellerCents,omitempty"` // settle: goods amount paid to the farmer
	Note        string `json:"note"`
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
	v.Escrow.price(s.fees(), now)
	v.Escrow.State = EscrowDisputed
	if ok {
		v.Escrow.State = EscrowReleased
		if err := v.Escrow.pay(escrow.PayoutRelease, v.Escrow.left(), v.Farmer, v.Buyer, "inspection passed", now); err != nil {
			return ShipmentView{}, err
		}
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

// Resolve is the operator settling a disputed escrow: release to the farmer, refund the buyer
// (no platform fee on a refund), or settle: SellerCents of the goods amount to the farmer, the rest
// refunded, with the fees scaled to each part.
func (s *Service) Resolve(ctx context.Context, operator, id string, r Resolution) (ShipmentView, error) {
	note := r.Note
	if err := text("note", note, 200, true); err != nil {
		return ShipmentView{}, err
	}
	switch r.Outcome {
	case escrow.OutcomeRelease, escrow.OutcomeRefund, escrow.OutcomeSettle:
	default:
		return ShipmentView{}, invalid("outcome must be release, refund or settle")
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
	now := s.now()
	v.Escrow.price(s.fees(), now)
	left := v.Escrow.left()
	toSeller := int64(0)
	switch r.Outcome {
	case escrow.OutcomeRelease:
		toSeller = left
	case escrow.OutcomeSettle:
		if r.SellerCents <= 0 || r.SellerCents >= left {
			return ShipmentView{}, invalid("a settlement pays the farmer from 1 to %d cents of the %d held (use release or refund for all of it)", left-1, left)
		}
		toSeller = r.SellerCents
	}
	if err := v.Escrow.pay(escrow.PayoutRelease, toSeller, v.Farmer, v.Buyer, note, now); err != nil {
		return ShipmentView{}, invalid("%v", err)
	}
	if err := v.Escrow.pay(escrow.PayoutRefund, left-toSeller, v.Farmer, v.Buyer, note, now); err != nil {
		return ShipmentView{}, invalid("%v", err)
	}
	v.Escrow.Resolution = note
	switch {
	case toSeller == left:
		v.Escrow.State = EscrowReleased
	case toSeller == 0:
		v.Escrow.State = EscrowRefunded
	default:
		v.Escrow.State = EscrowSettled
	}
	if err := s.saveShipment(ctx, tx, v); err != nil {
		return ShipmentView{}, err
	}
	if err := s.event(ctx, tx, operator, "escrow_resolved_"+v.Escrow.State, v.LotID, struct {
		ID          string `json:"id"`
		Note        string `json:"note"`
		SellerCents int64  `json:"sellerCents"`
	}{id, note, toSeller}); err != nil {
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
