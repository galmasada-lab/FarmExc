// Package delivery runs physical settlement of spot trades (ARCHITECTURE.md §6): digital
// warehouse receipts and the escrow state machine
//
//	funded → goods_in_transit → inspected → released
//	                 │               │
//	                 └──→ disputed ←─┘ → released | refunded
//	funded (past the T+2 deadline) → disputed
//
// The buyer's cash is moved into their settlement account when the trade is posted; release
// pays it to the seller and hands the receipt to the buyer, refund returns it to the buyer and
// the receipt (if any) to the seller. Either way both spot positions are closed, because the
// obligation is finished. In simulation mode every receipt is issued by FarmExc on paper and all
// money is paper money (ARCHITECTURE.md D1).
package delivery

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
)

// Escrow states.
const (
	Funded         = "funded"
	GoodsInTransit = "goods_in_transit"
	Inspected      = "inspected"
	Disputed       = "disputed"
	Released       = "released"
	Refunded       = "refunded"
)

// Errors returned to callers (the API maps them to 4xx).
var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("not allowed for this account")
	ErrState     = errors.New("not allowed in the escrow's current state")
	ErrInvalid   = errors.New("invalid request")
)

// Movement tells the risk engine about money and positions moved by a finished escrow.
type Movement struct {
	EscrowID      string
	Buyer, Seller string
	Symbol        string
	Qty           int64
	PriceCents    int64
	NotionalCents int64
	Released      bool // true: paid to the seller; false: refunded to the buyer
	// FeeRefundCents is the buyer's exchange trading fee paid back on a refund: the buyer is the
	// side not at fault (the seller did not deliver, or the goods failed inspection or the dispute).
	FeeRefundCents int64
	// AdjustmentCents is the grade and location adjustment on a release (contracts.Terms): the
	// seller receives NotionalCents + AdjustmentCents and the buyer's cash moves by −AdjustmentCents
	// (a discount comes back to the buyer, a premium is charged to them).
	AdjustmentCents int64
}

// Service implements receipts and escrows on the ledger database.
type Service struct {
	L       *ledger.Ledger
	Now     func() time.Time
	OnMoney func(Movement) // called after a release or refund commits
}

// Receipt is a digital warehouse receipt. Units are the product's unit (t, ML, FEU).
type Receipt struct {
	ID        int64  `json:"id"`
	Product   string `json:"product"`
	Grade     string `json:"grade"`
	Units     int64  `json:"units"`
	Location  string `json:"location"`
	Warehouse string `json:"warehouse"`
	Owner     string `json:"owner"`
	Status    string `json:"status"` // free | encumbered | split | cancelled
	Parent    int64  `json:"parent,omitempty"`
}

// Event is one state change of an escrow.
type Event struct {
	TS     time.Time `json:"ts"`
	Actor  string    `json:"actor"`
	From   string    `json:"from,omitempty"`
	To     string    `json:"to"`
	Detail string    `json:"detail,omitempty"`
}

// Inspection is an inspector's report on delivered goods.
type Inspection struct {
	Inspector    string    `json:"inspector"`
	TS           time.Time `json:"ts"`
	Passed       bool      `json:"passed"`
	Grade        string    `json:"grade"`
	Notes        string    `json:"notes,omitempty"`
	ReportSHA256 string    `json:"reportSha256"`
}

// Escrow is one spot trade's delivery.
type Escrow struct {
	ID            string `json:"id"`
	Symbol        string `json:"symbol"`
	Product       string `json:"product"`
	Buyer         string `json:"buyer"`
	Seller        string `json:"seller"`
	Qty           int64  `json:"qty"`
	Units         int64  `json:"units"`
	PriceCents    int64  `json:"priceCents"`
	NotionalCents int64  `json:"notionalCents"` // gross: what the buyer's cash moved into escrow
	// BuyerFeeCents and SellerFeeCents are the exchange trading fees (taker/maker, per contract)
	// each side was charged when the trade executed. They are not part of the escrow. On a refund
	// the buyer, who is not at fault, gets their fee back (Movement.FeeRefundCents); the seller's
	// fee stays charged.
	BuyerFeeCents  int64        `json:"buyerFeeCents"`
	SellerFeeCents int64        `json:"sellerFeeCents"`
	State          string       `json:"state"`
	ReceiptID      int64        `json:"receiptId,omitempty"`
	Deadline       time.Time    `json:"deadline"`
	Events         []Event      `json:"events,omitempty"`
	Inspections    []Inspection `json:"inspections,omitempty"`
}

var textRe = regexp.MustCompile(`^[\p{L}\p{N} .,:;()/'&+_-]{1,80}$`)

func cleanText(field, v string) (string, error) {
	v = strings.TrimSpace(v)
	if !textRe.MatchString(v) {
		return "", fmt.Errorf("%w: %s must be 1-80 letters, digits, spaces or basic punctuation", ErrInvalid, field)
	}
	return v, nil
}

// IssueReceipt records a receipt issued by a (simulated) approved warehouse operator.
func (s *Service) IssueReceipt(ctx context.Context, r Receipt) (Receipt, error) {
	if _, ok := contracts.Lookup(r.Product); !ok {
		return r, fmt.Errorf("%w: unknown product %q", ErrInvalid, r.Product)
	}
	if r.Units <= 0 || r.Units > 1_000_000 {
		return r, fmt.Errorf("%w: units must be 1 to 1,000,000", ErrInvalid)
	}
	var err error
	for _, f := range []struct {
		name string
		v    *string
	}{{"grade", &r.Grade}, {"location", &r.Location}, {"warehouse", &r.Warehouse}} {
		if *f.v, err = cleanText(f.name, *f.v); err != nil {
			return r, err
		}
	}
	if r.Owner == "" {
		return r, fmt.Errorf("%w: owner is required", ErrInvalid)
	}
	r.Status, r.Parent = "free", 0
	err = s.L.DB.QueryRowContext(ctx, `INSERT INTO receipts (product, grade, units, location, warehouse, owner, status)
		VALUES ($1, $2, $3, $4, $5, $6, 'free') RETURNING id`, r.Product, r.Grade, r.Units, r.Location, r.Warehouse, r.Owner).Scan(&r.ID)
	if err != nil {
		return r, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return r, nil
}

// Receipts lists an owner's receipts (free and encumbered).
func (s *Service) Receipts(ctx context.Context, owner string) ([]Receipt, error) {
	rows, err := s.L.DB.QueryContext(ctx, `SELECT id, product, grade, units, location, warehouse, owner, status, coalesce(parent, 0)
		FROM receipts WHERE owner = $1 AND status IN ('free', 'encumbered') ORDER BY id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Receipt{}
	for rows.Next() {
		var r Receipt
		if err := rows.Scan(&r.ID, &r.Product, &r.Grade, &r.Units, &r.Location, &r.Warehouse, &r.Owner, &r.Status, &r.Parent); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// tradeFee is minus the sum of an account's postings in the trade's ledger entry: the cash →
// settlement move of a spot buyer nets to zero, so only the trading fee remains.
const tradeFee = `COALESCE((SELECT -sum(p.amount_minor) FROM journal_entries je JOIN postings p ON p.entry_id = je.id
	JOIN accounts a ON a.id = p.account_id WHERE je.ref_type = 'trade' AND je.ref_id = escrows.id AND a.owner = escrows.%s), 0)`

var escrowCols = `id, symbol, product, buyer, seller, qty, units, price_cents, notional_cents, state, coalesce(receipt_id, 0), deadline, ` +
	fmt.Sprintf(tradeFee, "buyer") + `, ` + fmt.Sprintf(tradeFee, "seller")

type scanner interface{ Scan(...any) error }

func scanEscrow(r scanner) (Escrow, error) {
	var e Escrow
	err := r.Scan(&e.ID, &e.Symbol, &e.Product, &e.Buyer, &e.Seller, &e.Qty, &e.Units, &e.PriceCents, &e.NotionalCents, &e.State, &e.ReceiptID, &e.Deadline,
		&e.BuyerFeeCents, &e.SellerFeeCents)
	e.Deadline = e.Deadline.UTC()
	return e, err
}

// AllEscrows lists every escrow for the exchange operator, optionally in one state, oldest
// deadline first (the work queue order), at most 500.
func (s *Service) AllEscrows(ctx context.Context, state string) ([]Escrow, error) {
	switch state {
	case "", Funded, GoodsInTransit, Inspected, Disputed, Released, Refunded:
	default:
		return nil, fmt.Errorf("%w: unknown state %q", ErrInvalid, state)
	}
	rows, err := s.L.DB.QueryContext(ctx, `SELECT `+escrowCols+` FROM escrows WHERE $1 = '' OR state = $1
		ORDER BY deadline, id LIMIT 500`, state)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Escrow{}
	for rows.Next() {
		e, err := scanEscrow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Escrows lists escrows where account is buyer or seller, newest first (at most 200).
func (s *Service) Escrows(ctx context.Context, account string) ([]Escrow, error) {
	rows, err := s.L.DB.QueryContext(ctx, `SELECT `+escrowCols+` FROM escrows WHERE buyer = $1 OR seller = $1
		ORDER BY created_at DESC, id DESC LIMIT 200`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Escrow{}
	for rows.Next() {
		e, err := scanEscrow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Get returns one escrow with its history. account "" (admin) may read any escrow.
func (s *Service) Get(ctx context.Context, account, id string) (Escrow, error) {
	e, err := scanEscrow(s.L.DB.QueryRowContext(ctx, `SELECT `+escrowCols+` FROM escrows WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	if err != nil {
		return e, err
	}
	if account != "" && account != e.Buyer && account != e.Seller {
		return Escrow{}, ErrNotFound // do not reveal other accounts' escrows
	}
	rows, err := s.L.DB.QueryContext(ctx, `SELECT ts, actor, coalesce(from_state, ''), to_state, detail FROM escrow_events WHERE escrow_id = $1 ORDER BY id`, id)
	if err != nil {
		return e, err
	}
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.TS, &ev.Actor, &ev.From, &ev.To, &ev.Detail); err != nil {
			rows.Close()
			return e, err
		}
		ev.TS = ev.TS.UTC()
		e.Events = append(e.Events, ev)
	}
	rows.Close()
	rows, err = s.L.DB.QueryContext(ctx, `SELECT inspector, ts, passed, grade, notes, report_sha256 FROM inspections WHERE escrow_id = $1 ORDER BY id`, id)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	for rows.Next() {
		var in Inspection
		if err := rows.Scan(&in.Inspector, &in.TS, &in.Passed, &in.Grade, &in.Notes, &in.ReportSHA256); err != nil {
			return e, err
		}
		in.TS = in.TS.UTC()
		e.Inspections = append(e.Inspections, in)
	}
	return e, rows.Err()
}

// transition locks the escrow, checks fn's preconditions and applies its changes in one
// transaction, recording the state change.
func (s *Service) transition(ctx context.Context, id, actor string, fn func(tx *sql.Tx, e *Escrow) (to, detail string, err error)) (*Movement, error) {
	var mv *Movement
	err := s.L.InTx(ctx, func(tx *sql.Tx) error {
		mv = nil
		e, err := scanEscrow(tx.QueryRowContext(ctx, `SELECT `+escrowCols+` FROM escrows WHERE id = $1 FOR UPDATE`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		from := e.State
		to, detail, err := fn(tx, &e)
		if err != nil {
			return err
		}
		now := s.Now().UTC()
		if _, err := tx.ExecContext(ctx, `UPDATE escrows SET state = $2, receipt_id = nullif($3, 0), updated_at = $4 WHERE id = $1`,
			id, to, e.ReceiptID, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO escrow_events (escrow_id, ts, actor, from_state, to_state, detail) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, now, actor, from, to, detail); err != nil {
			return err
		}
		if to == Released || to == Refunded {
			m, err := s.finish(ctx, tx, e, to == Released, now)
			if err != nil {
				return err
			}
			mv = &m
		}
		return nil
	})
	if err == nil && mv != nil && s.OnMoney != nil {
		s.OnMoney(*mv)
	}
	return mv, err
}

// finish moves the money and the receipt, and closes both spot positions.
func (s *Service) finish(ctx context.Context, tx *sql.Tx, e Escrow, release bool, now time.Time) (Movement, error) {
	m := Movement{EscrowID: e.ID, Buyer: e.Buyer, Seller: e.Seller, Symbol: e.Symbol, Qty: e.Qty, PriceCents: e.PriceCents, NotionalCents: e.NotionalCents, Released: release}
	legs := []ledger.Leg{{Owner: e.Buyer, Kind: ledger.Settlement, Cents: -e.NotionalCents}}
	kind := "escrow_release"
	if release {
		adj, err := s.adjustment(ctx, tx, e)
		if err != nil {
			return m, err
		}
		m.AdjustmentCents = adj
		legs = append(legs, ledger.Leg{Owner: e.Seller, Kind: ledger.Cash, Cents: e.NotionalCents + adj})
		if adj != 0 {
			legs = append(legs, ledger.Leg{Owner: e.Buyer, Kind: ledger.Cash, Cents: -adj})
		}
	} else {
		kind = "escrow_refund"
		m.FeeRefundCents = max(e.BuyerFeeCents, 0)
		legs = append(legs, ledger.Leg{Owner: e.Buyer, Kind: ledger.Cash, Cents: e.NotionalCents + m.FeeRefundCents})
		if m.FeeRefundCents > 0 {
			legs = append(legs, ledger.Leg{Owner: ledger.System, Kind: ledger.Fees, Cents: -m.FeeRefundCents})
		}
	}
	if _, err := ledger.PostEntry(ctx, tx, kind, e.ID, now, legs); err != nil {
		return m, err
	}
	if e.ReceiptID != 0 {
		owner := e.Buyer
		if !release {
			owner = e.Seller
		}
		if _, err := tx.ExecContext(ctx, `UPDATE receipts SET owner = $2, status = 'free' WHERE id = $1`, e.ReceiptID, owner); err != nil {
			return m, err
		}
	}
	cost := e.Qty * e.PriceCents
	_, err := tx.ExecContext(ctx, `INSERT INTO position_adjustments (ref, account, symbol, qty, cost) VALUES
		($1, $2, $4, $5, $6), ($1, $3, $4, $7, $8)`,
		"delivery:"+e.ID, e.Buyer, e.Seller, e.Symbol, -e.Qty, -cost, e.Qty, cost)
	return m, err
}

// adjustment prices the delivered goods against the contract (contracts.Terms): the grade the
// inspector last certified (else the receipt's grade) and the receipt's location, per unit, times
// the units delivered. Grades or locations not in the product's terms adjust by zero. A discount
// never takes the seller's proceeds below zero.
func (s *Service) adjustment(ctx context.Context, tx *sql.Tx, e Escrow) (int64, error) {
	p, ok := contracts.Lookup(e.Product)
	if !ok || e.ReceiptID == 0 {
		return 0, nil
	}
	var grade, location string
	if err := tx.QueryRowContext(ctx, `SELECT grade, location FROM receipts WHERE id = $1`, e.ReceiptID).Scan(&grade, &location); err != nil {
		return 0, err
	}
	var inspected string
	err := tx.QueryRowContext(ctx, `SELECT grade FROM inspections WHERE escrow_id = $1 AND passed ORDER BY ts DESC LIMIT 1`, e.ID).Scan(&inspected)
	if err == nil {
		grade = inspected
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	var per int64
	if g, ok := p.GradeAdjustment(grade); ok {
		per += g.Cents
	}
	if pt, ok := p.PointDifferential(location); ok {
		per += pt.Cents
	}
	return max(per*e.Units, -e.NotionalCents), nil
}

// Ship attaches the seller's receipt to the escrow (funded → goods_in_transit). A larger
// receipt is split: the delivered part becomes a new receipt, the rest stays with the seller.
func (s *Service) Ship(ctx context.Context, seller, id string, receiptID int64) error {
	_, err := s.transition(ctx, id, seller, func(tx *sql.Tx, e *Escrow) (string, string, error) {
		if e.Seller != seller {
			return "", "", ErrForbidden
		}
		if e.State != Funded {
			return "", "", ErrState
		}
		var r Receipt
		err := tx.QueryRowContext(ctx, `SELECT id, product, grade, units, location, warehouse, owner, status FROM receipts WHERE id = $1 FOR UPDATE`, receiptID).
			Scan(&r.ID, &r.Product, &r.Grade, &r.Units, &r.Location, &r.Warehouse, &r.Owner, &r.Status)
		if errors.Is(err, sql.ErrNoRows) || err == nil && r.Owner != seller {
			return "", "", fmt.Errorf("%w: receipt %d is not yours", ErrInvalid, receiptID)
		}
		if err != nil {
			return "", "", err
		}
		switch {
		case r.Status != "free":
			return "", "", fmt.Errorf("%w: receipt %d is %s", ErrInvalid, r.ID, r.Status)
		case r.Product != e.Product:
			return "", "", fmt.Errorf("%w: receipt %d is for %s, the trade is %s", ErrInvalid, r.ID, r.Product, e.Product)
		case r.Units < e.Units:
			return "", "", fmt.Errorf("%w: receipt %d covers %d units, the trade needs %d", ErrInvalid, r.ID, r.Units, e.Units)
		}
		use := r.ID
		if r.Units > e.Units {
			if _, err := tx.ExecContext(ctx, `UPDATE receipts SET status = 'split' WHERE id = $1`, r.ID); err != nil {
				return "", "", err
			}
			if err := tx.QueryRowContext(ctx, `INSERT INTO receipts (product, grade, units, location, warehouse, owner, status, parent)
				VALUES ($1, $2, $3, $4, $5, $6, 'encumbered', $7) RETURNING id`, r.Product, r.Grade, e.Units, r.Location, r.Warehouse, seller, r.ID).Scan(&use); err != nil {
				return "", "", err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO receipts (product, grade, units, location, warehouse, owner, status, parent)
				VALUES ($1, $2, $3, $4, $5, $6, 'free', $7)`, r.Product, r.Grade, r.Units-e.Units, r.Location, r.Warehouse, seller, r.ID); err != nil {
				return "", "", err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE receipts SET status = 'encumbered' WHERE id = $1`, r.ID); err != nil {
			return "", "", err
		}
		e.ReceiptID = use
		return GoodsInTransit, fmt.Sprintf("receipt %d", use), nil
	})
	return err
}

var shaRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Inspect records an inspection (goods_in_transit → inspected, or disputed if it failed).
func (s *Service) Inspect(ctx context.Context, inspector, id string, in Inspection) error {
	if !shaRe.MatchString(in.ReportSHA256) {
		return fmt.Errorf("%w: reportSha256 must be 64 lowercase hex characters", ErrInvalid)
	}
	var err error
	if in.Grade, err = cleanText("grade", in.Grade); err != nil {
		return err
	}
	if in.Notes != "" {
		if in.Notes, err = cleanText("notes", in.Notes); err != nil {
			return err
		}
	}
	_, err = s.transition(ctx, id, inspector, func(tx *sql.Tx, e *Escrow) (string, string, error) {
		if e.State != GoodsInTransit {
			return "", "", ErrState
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inspections (escrow_id, inspector, ts, passed, grade, notes, report_sha256)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, inspector, s.Now().UTC(), in.Passed, in.Grade, in.Notes, in.ReportSHA256); err != nil {
			return "", "", err
		}
		if in.Passed {
			return Inspected, "grade " + in.Grade, nil
		}
		return Disputed, "inspection failed: grade " + in.Grade, nil
	})
	return err
}

// Accept is the buyer accepting inspected goods (inspected → released).
func (s *Service) Accept(ctx context.Context, buyer, id string) error {
	_, err := s.transition(ctx, id, buyer, func(_ *sql.Tx, e *Escrow) (string, string, error) {
		if e.Buyer != buyer {
			return "", "", ErrForbidden
		}
		if e.State != Inspected {
			return "", "", ErrState
		}
		return Released, "accepted by buyer", nil
	})
	return err
}

// Dispute is the buyer disputing a delivery (goods_in_transit or inspected → disputed).
func (s *Service) Dispute(ctx context.Context, buyer, id, reason string) error {
	reason, err := cleanText("reason", reason)
	if err != nil {
		return err
	}
	_, err = s.transition(ctx, id, buyer, func(_ *sql.Tx, e *Escrow) (string, string, error) {
		if e.Buyer != buyer {
			return "", "", ErrForbidden
		}
		if e.State != GoodsInTransit && e.State != Inspected {
			return "", "", ErrState
		}
		return Disputed, reason, nil
	})
	return err
}

// Resolve settles a dispute (disputed → released or refunded). Release needs a delivered receipt.
func (s *Service) Resolve(ctx context.Context, admin, id string, release bool, note string) error {
	note, err := cleanText("note", note)
	if err != nil {
		return err
	}
	_, err = s.transition(ctx, id, admin, func(_ *sql.Tx, e *Escrow) (string, string, error) {
		if e.State != Disputed {
			return "", "", ErrState
		}
		if release {
			if e.ReceiptID == 0 {
				return "", "", fmt.Errorf("%w: nothing was delivered; only a refund is possible", ErrState)
			}
			return Released, note, nil
		}
		return Refunded, note, nil
	})
	return err
}

// ExpireOverdue moves funded escrows past their deadline to disputed (the seller did not
// deliver). It returns how many expired.
func (s *Service) ExpireOverdue(ctx context.Context) (int, error) {
	rows, err := s.L.DB.QueryContext(ctx, `SELECT id FROM escrows WHERE state = 'funded' AND deadline < $1 ORDER BY id`, s.Now().UTC())
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	n := 0
	for _, id := range ids {
		_, err := s.transition(ctx, id, ledger.System, func(_ *sql.Tx, e *Escrow) (string, string, error) {
			if e.State != Funded || !e.Deadline.Before(s.Now()) {
				return "", "", ErrState // changed meanwhile
			}
			return Disputed, "seller did not deliver by the T+2 deadline", nil
		})
		if errors.Is(err, ErrState) {
			continue
		}
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
