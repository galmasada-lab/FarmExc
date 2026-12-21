package board

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/tradedocs"
)

//go:embed schema.sql
var schema string

// Escrow opens the payment hold for an accepted deal (escrow.Provider satisfies it).
type Escrow interface {
	CreateEscrow(ctx context.Context, req escrow.CreateRequest) (escrow.Deal, error)
}

// Service stores the board in PostgreSQL.
type Service struct {
	DB     *sql.DB
	Escrow Escrow // nil: deals are recorded without an escrow
	Now    func() time.Time
	Log    *slog.Logger
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Init creates the tables.
func (s *Service) Init(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("board schema: %w", err)
	}
	return nil
}

func newID(prefix string) string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b)
}

// ListingRequest is the body of POST /api/v1/board/listings.
type ListingRequest struct {
	Side           string `json:"side"`
	FAO            int    `json:"fao"`
	Variety        string `json:"variety"`
	Country        string `json:"country"`
	Region         string `json:"region"`
	QtyKg          int64  `json:"qtyKg"`
	MinKg          int64  `json:"minKg"`
	Currency       string `json:"currency"`
	Unit           string `json:"unit"`
	PriceType      string `json:"priceType"`
	PriceMinorPerT int64  `json:"priceMinorPerT"`
	HarvestDate    string `json:"harvestDate"`
	Days           int    `json:"days"` // how long the listing stays up (1-90, default 30)
	Terms          Terms  `json:"terms"`
	Note           string `json:"note"`
}

// Build validates a request into a listing (no ID or owner yet).
func Build(r ListingRequest, now time.Time) (Listing, error) {
	l := Listing{Side: r.Side, FAO: r.FAO, Currency: strings.ToUpper(strings.TrimSpace(r.Currency)),
		Unit: strings.TrimSpace(r.Unit), PriceType: r.PriceType, PriceMinorPerT: r.PriceMinorPerT,
		QtyKg: r.QtyKg, MinKg: r.MinKg, Terms: r.Terms, Status: ListingOpen, CreatedAt: now}
	if l.Side != Sell && l.Side != Buy {
		return l, invalid("side must be sell or buy")
	}
	p, ok := catalogue[r.FAO]
	if !ok {
		return l, invalid("fao must be a FAOSTAT item code from the product catalogue")
	}
	l.Product, l.Group = p.name, p.group
	var err error
	if l.Variety, err = text("variety", r.Variety, 60, false); err != nil {
		return l, err
	}
	if l.Region, err = text("region", r.Region, 60, false); err != nil {
		return l, err
	}
	if l.Note, err = text("note", r.Note, maxNote, false); err != nil {
		return l, err
	}
	l.Country = strings.ToUpper(strings.TrimSpace(r.Country))
	if !countryRe.MatchString(l.Country) {
		return l, invalid("country must be an ISO 3166 alpha-2 code")
	}
	if l.QtyKg < 1 || l.QtyKg > maxKg {
		return l, invalid("qtyKg must be 1-%d", int64(maxKg))
	}
	if l.MinKg == 0 {
		l.MinKg = l.QtyKg
	}
	if l.MinKg < 1 || l.MinKg > l.QtyKg {
		return l, invalid("minKg must be 1-qtyKg (the smallest part one buyer or seller may take)")
	}
	l.LeftKg = l.QtyKg
	if !currencyRe.MatchString(l.Currency) {
		return l, invalid("currency must be an ISO 4217 code")
	}
	if l.Unit == "" {
		l.Unit = "kg"
	}
	if !unitRe.MatchString(l.Unit) {
		return l, invalid("unit must be a unit code such as kg, t, q or bag90")
	}
	switch l.PriceType {
	case Fixed:
		if l.PriceMinorPerT < 1 || l.PriceMinorPerT > maxPricePerT {
			return l, invalid("priceMinorPerT must be 1-%d for a fixed price", int64(maxPricePerT))
		}
	case Open:
		if l.PriceMinorPerT != 0 {
			return l, invalid("an open listing has no price: leave priceMinorPerT at 0")
		}
	default:
		return l, invalid("priceType must be fixed or open")
	}
	if err := CheckTerms(&l.Terms, l.Group, now); err != nil {
		return l, err
	}
	from, _ := time.Parse(dayFmt, l.Terms.DeliverFrom)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if r.HarvestDate != "" {
		h, err := time.Parse(dayFmt, r.HarvestDate)
		if err != nil {
			return l, invalid("harvestDate must be a date (YYYY-MM-DD)")
		}
		if h.After(from) {
			return l, invalid("harvestDate must be on or before the delivery window starts")
		}
		if h.After(today) {
			l.Forward = true
		}
		l.HarvestDate = r.HarvestDate
	}
	if from.After(today.AddDate(0, 0, 14)) {
		l.Forward = true
	}
	if l.Terms.PaymentMethod == PayAdvance && !l.Forward {
		return l, invalid("an advance payment is for pre-harvest (forward) sales: set a harvest date or a later delivery window")
	}
	days := r.Days
	if days == 0 {
		days = 30
	}
	if days < 1 || days > 90 {
		return l, invalid("days must be 1-90")
	}
	l.ExpiresAt = now.AddDate(0, 0, days)
	return l, nil
}

func (s *Service) event(ctx context.Context, tx *sql.Tx, actor, kind, ref string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO board_events (at_ms, actor, kind, ref, data) VALUES ($1, $2, $3, $4, $5)`,
		s.now().UnixMilli(), actor, kind, ref, b)
	return err
}

// Create lists an offer or a request.
func (s *Service) Create(ctx context.Context, owner string, r ListingRequest) (Listing, error) {
	l, err := Build(r, s.now())
	if err != nil {
		return l, err
	}
	l.ID, l.Owner, l.Mine = newID("bl_"), owner, true
	b, err := json.Marshal(l)
	if err != nil {
		return l, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return l, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO board_listings (id, owner, side, fao, country, left_kg, status, expires_ms, data)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, l.ID, owner, l.Side, l.FAO, l.Country, l.LeftKg, l.Status, l.ExpiresAt.UnixMilli(), b); err != nil {
		return l, err
	}
	if err := s.event(ctx, tx, owner, "listing_created", l.ID, l); err != nil {
		return l, err
	}
	return l, tx.Commit()
}

// Filter selects listings on the public board.
type Filter struct {
	Side    string
	FAO     int
	Country string
	Forward string // "", "yes" (pre-harvest only), "no" (available now only)
	Limit   int
}

const listingCols = `l.data, l.owner, l.left_kg, l.status, l.expires_ms,
	(SELECT count(*) FROM board_bids b WHERE b.listing_id = l.id AND b.status = 'open')`

func (s *Service) scanListing(sc interface{ Scan(...any) error }, viewer string, operator bool) (Listing, error) {
	var l Listing
	var data []byte
	var owner, status string
	var left, exp int64
	if err := sc.Scan(&data, &owner, &left, &status, &exp, &l.Bids); err != nil {
		return l, err
	}
	bids := l.Bids
	if err := json.Unmarshal(data, &l); err != nil {
		return l, err
	}
	l.Bids, l.LeftKg, l.Status = bids, left, status
	if status == ListingOpen && exp <= s.now().UnixMilli() {
		l.Status = ListingExpired
	}
	l.Mine = viewer != "" && viewer == owner
	if l.Mine || operator {
		l.Owner = owner
	} else {
		l.Owner = ""
	}
	return l, nil
}

// List returns open listings, newest first; the owner is hidden from everyone but the owner.
func (s *Service) List(ctx context.Context, f Filter, viewer string) ([]Listing, error) {
	where := []string{"l.status = 'open'", "l.expires_ms > $1"}
	args := []any{s.now().UnixMilli()}
	if f.Side != "" {
		if f.Side != Sell && f.Side != Buy {
			return nil, invalid("side must be sell or buy")
		}
		args = append(args, f.Side)
		where = append(where, fmt.Sprintf("l.side = $%d", len(args)))
	}
	if f.FAO != 0 {
		args = append(args, f.FAO)
		where = append(where, fmt.Sprintf("l.fao = $%d", len(args)))
	}
	if f.Country != "" {
		c := strings.ToUpper(f.Country)
		if !countryRe.MatchString(c) {
			return nil, invalid("country must be an ISO 3166 alpha-2 code")
		}
		args = append(args, c)
		where = append(where, fmt.Sprintf("l.country = $%d", len(args)))
	}
	switch f.Forward {
	case "":
	case "yes":
		where = append(where, "(l.data->>'forward')::boolean")
	case "no":
		where = append(where, "NOT (l.data->>'forward')::boolean")
	default:
		return nil, invalid("forward must be yes or no")
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 100
	}
	args = append(args, f.Limit)
	rows, err := s.DB.QueryContext(ctx, `SELECT `+listingCols+` FROM board_listings l WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY l.seq DESC LIMIT $%d`, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Listing{}
	for rows.Next() {
		l, err := s.scanListing(rows, viewer, false)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Get returns one listing (any status).
func (s *Service) Get(ctx context.Context, id, viewer string, operator bool) (Listing, error) {
	l, err := s.scanListing(s.DB.QueryRowContext(ctx, `SELECT `+listingCols+` FROM board_listings l WHERE l.id = $1`, id), viewer, operator)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	return l, err
}

// lockListing reads a listing FOR UPDATE inside tx, returning it with its owner set.
func (s *Service) lockListing(ctx context.Context, tx *sql.Tx, id string) (Listing, error) {
	var data []byte
	var owner, status string
	var left, exp int64
	err := tx.QueryRowContext(ctx, `SELECT data, owner, left_kg, status, expires_ms FROM board_listings WHERE id = $1 FOR UPDATE`, id).
		Scan(&data, &owner, &left, &status, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return Listing{}, ErrNotFound
	}
	if err != nil {
		return Listing{}, err
	}
	var l Listing
	if err := json.Unmarshal(data, &l); err != nil {
		return l, err
	}
	l.Owner, l.LeftKg, l.Status = owner, left, status
	if status == ListingOpen && exp <= s.now().UnixMilli() {
		l.Status = ListingExpired
	}
	return l, nil
}

func (s *Service) saveListing(ctx context.Context, tx *sql.Tx, l Listing) error {
	l.Mine, l.Bids = false, 0
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE board_listings SET left_kg = $2, status = $3, data = $4 WHERE id = $1`, l.ID, l.LeftKg, l.Status, b)
	return err
}

// Withdraw takes a listing down; its open bids are rejected.
func (s *Service) Withdraw(ctx context.Context, id, actor string) (Listing, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Listing{}, err
	}
	defer tx.Rollback()
	l, err := s.lockListing(ctx, tx, id)
	if err != nil {
		return l, err
	}
	if l.Owner != actor {
		return l, ErrForbidden
	}
	if l.Status != ListingOpen && l.Status != ListingExpired {
		return l, fmt.Errorf("%w: the listing is %s", ErrState, l.Status)
	}
	l.Status = ListingWithdrawn
	if err := s.saveListing(ctx, tx, l); err != nil {
		return l, err
	}
	if err := s.closeOpenBids(ctx, tx, l.ID, ""); err != nil {
		return l, err
	}
	if err := s.event(ctx, tx, actor, "listing_withdrawn", l.ID, nil); err != nil {
		return l, err
	}
	l.Mine = true
	return l, tx.Commit()
}

// closeOpenBids rejects every open bid on a listing except keep.
func (s *Service) closeOpenBids(ctx context.Context, tx *sql.Tx, listing, keep string) error {
	_, err := tx.ExecContext(ctx, `UPDATE board_bids SET status = 'rejected', data = jsonb_set(data, '{status}', '"rejected"')
		WHERE listing_id = $1 AND status = 'open' AND id <> $2`, listing, keep)
	return err
}

// BidRequest is the body of POST /api/v1/board/listings/{id}/bids.
type BidRequest struct {
	// Party is required when the listing's owner counters: whose bid they answer.
	Party          string `json:"party,omitempty"`
	QtyKg          int64  `json:"qtyKg"`
	PriceMinorPerT int64  `json:"priceMinorPerT"`
	// Terms, if set, replace the listing's deal card for this bid (e.g. another delivery window
	// or payment term); unset keeps the listing's (or the last bid's) terms.
	Terms *Terms `json:"terms,omitempty"`
	Note  string `json:"note"`
}

// Bid places a bid or counter-offer. The counterparty opens a thread; after that the owner and
// the counterparty take turns: a new bid marks the other side's open bid as countered.
func (s *Service) Bid(ctx context.Context, actor, listingID string, r BidRequest) (Bid, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Bid{}, err
	}
	defer tx.Rollback()
	l, err := s.lockListing(ctx, tx, listingID)
	if err != nil {
		return Bid{}, err
	}
	if l.Status != ListingOpen {
		return Bid{}, fmt.Errorf("%w: the listing is %s", ErrState, l.Status)
	}
	b := Bid{ID: newID("bb_"), ListingID: l.ID, QtyKg: r.QtyKg, PriceMinorPerT: r.PriceMinorPerT, Status: BidOpen, At: s.now()}
	if actor == l.Owner {
		if r.Party == "" || r.Party == actor {
			return b, invalid("party is required: the counterparty whose bid you answer")
		}
		b.Party, b.By = r.Party, "owner"
	} else {
		if r.Party != "" && r.Party != actor {
			return b, ErrForbidden
		}
		b.Party, b.By = actor, "party"
	}
	// The thread's open bid, if any.
	var prev Bid
	var prevData []byte
	err = tx.QueryRowContext(ctx, `SELECT data FROM board_bids WHERE listing_id = $1 AND party = $2 AND status = 'open' FOR UPDATE`, l.ID, b.Party).Scan(&prevData)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if b.By == "owner" {
			return b, fmt.Errorf("%w: there is no open bid from %s to answer", ErrState, b.Party)
		}
	case err != nil:
		return b, err
	default:
		if err := json.Unmarshal(prevData, &prev); err != nil {
			return b, err
		}
		if prev.By == b.By {
			return b, fmt.Errorf("%w: your last bid is still open; wait for an answer or withdraw it", ErrState)
		}
	}
	if b.QtyKg < 1 || b.QtyKg > l.LeftKg {
		return b, invalid("qtyKg must be 1-%d (what is left)", l.LeftKg)
	}
	if b.QtyKg < l.MinKg && b.QtyKg != l.LeftKg {
		return b, invalid("qtyKg must be at least %d (the smallest part of this listing)", l.MinKg)
	}
	if b.PriceMinorPerT < 1 || b.PriceMinorPerT > maxPricePerT {
		return b, invalid("priceMinorPerT must be 1-%d", int64(maxPricePerT))
	}
	if b.Note, err = text("note", r.Note, maxNote, false); err != nil {
		return b, err
	}
	switch {
	case r.Terms != nil:
		b.Terms = *r.Terms
	case prev.ID != "":
		b.Terms = prev.Terms
	default:
		b.Terms = l.Terms
	}
	if err := CheckTerms(&b.Terms, l.Group, s.now()); err != nil {
		return b, err
	}
	if b.Terms.PaymentMethod == PayAdvance && !l.Forward {
		return b, invalid("an advance payment is only for pre-harvest (forward) listings")
	}
	if prev.ID != "" {
		b.ReplyTo = prev.ID
		prev.Status = BidCountered
		if err := s.saveBid(ctx, tx, prev); err != nil {
			return b, err
		}
	}
	data, err := json.Marshal(b)
	if err != nil {
		return b, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO board_bids (id, listing_id, party, status, data) VALUES ($1, $2, $3, $4, $5)`,
		b.ID, b.ListingID, b.Party, b.Status, data); err != nil {
		return b, err
	}
	if err := s.event(ctx, tx, actor, "bid_placed", b.ID, b); err != nil {
		return b, err
	}
	return b, tx.Commit()
}

func (s *Service) saveBid(ctx context.Context, tx *sql.Tx, b Bid) error {
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE board_bids SET status = $2, data = $3 WHERE id = $1`, b.ID, b.Status, data)
	return err
}

// Answer actions on a bid.
const (
	Accept   = "accept"
	Reject   = "reject"
	Withdraw = "withdraw"
)

// Answer accepts, rejects or withdraws an open bid. Only the other side may accept or reject;
// only the bid's author may withdraw. Accepting makes a deal and opens its escrow.
func (s *Service) Answer(ctx context.Context, actor, bidID, action string) (Bid, *Deal, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Bid{}, nil, err
	}
	defer tx.Rollback()
	var listingID string
	if err := tx.QueryRowContext(ctx, `SELECT listing_id FROM board_bids WHERE id = $1`, bidID).Scan(&listingID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Bid{}, nil, ErrNotFound
		}
		return Bid{}, nil, err
	}
	l, err := s.lockListing(ctx, tx, listingID) // listing first, then bid: one lock order everywhere
	if err != nil {
		return Bid{}, nil, err
	}
	var data []byte
	if err := tx.QueryRowContext(ctx, `SELECT data FROM board_bids WHERE id = $1 FOR UPDATE`, bidID).Scan(&data); err != nil {
		return Bid{}, nil, err
	}
	var b Bid
	if err := json.Unmarshal(data, &b); err != nil {
		return b, nil, err
	}
	if actor != l.Owner && actor != b.Party {
		return b, nil, ErrForbidden
	}
	actorSide := "party"
	if actor == l.Owner {
		actorSide = "owner"
	}
	if b.Status != BidOpen {
		return b, nil, fmt.Errorf("%w: the bid is %s", ErrState, b.Status)
	}
	var deal *Deal
	switch action {
	case Withdraw:
		if actorSide != b.By {
			return b, nil, ErrForbidden
		}
		b.Status = BidWithdrawn
	case Reject:
		if actorSide == b.By {
			return b, nil, ErrForbidden
		}
		b.Status = BidRejected
	case Accept:
		if actorSide == b.By {
			return b, nil, ErrForbidden
		}
		if l.Status != ListingOpen {
			return b, nil, fmt.Errorf("%w: the listing is %s", ErrState, l.Status)
		}
		if b.QtyKg > l.LeftKg {
			return b, nil, fmt.Errorf("%w: only %d kg are left", ErrState, l.LeftKg)
		}
		b.Status = BidAccepted
		l.LeftKg -= b.QtyKg
		if l.LeftKg == 0 || l.LeftKg < l.MinKg {
			l.Status = ListingClosed
		}
		if err := s.saveListing(ctx, tx, l); err != nil {
			return b, nil, err
		}
		if l.Status == ListingClosed {
			if err := s.closeOpenBids(ctx, tx, l.ID, b.ID); err != nil {
				return b, nil, err
			}
		}
		d := Deal{ID: newID("bd_"), ListingID: l.ID, BidID: b.ID, FAO: l.FAO, Product: l.Product, QtyKg: b.QtyKg,
			PriceMinorPerT: b.PriceMinorPerT, Currency: l.Currency, Terms: b.Terms, Forward: l.Forward, CreatedAt: s.now()}
		d.Seller, d.Buyer = l.Owner, b.Party
		if l.Side == Buy {
			d.Seller, d.Buyer = b.Party, l.Owner
		}
		d.AmountMinor = (b.QtyKg*b.PriceMinorPerT + 500) / 1000 // kg × per-tonne price, rounded
		dd, err := json.Marshal(d)
		if err != nil {
			return b, nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO board_deals (id, bid_id, seller, buyer, data) VALUES ($1, $2, $3, $4, $5)`,
			d.ID, d.BidID, d.Seller, d.Buyer, dd); err != nil {
			return b, nil, err
		}
		if err := s.event(ctx, tx, actor, "deal_made", d.ID, d); err != nil {
			return b, nil, err
		}
		deal = &d
	default:
		return b, nil, invalid("action must be accept, reject or withdraw")
	}
	if err := s.saveBid(ctx, tx, b); err != nil {
		return b, nil, err
	}
	if err := s.event(ctx, tx, actor, "bid_"+b.Status, b.ID, nil); err != nil {
		return b, nil, err
	}
	if err := tx.Commit(); err != nil {
		return b, nil, err
	}
	if deal != nil {
		s.openEscrow(ctx, deal, l)
	}
	return b, deal, nil
}

// openEscrow opens the deal's payment hold. A failure leaves the deal agreed with a note; the
// operator can open the escrow by hand from the deal escrows desk.
func (s *Service) openEscrow(ctx context.Context, d *Deal, l Listing) {
	note := ""
	switch {
	case s.Escrow == nil:
		note = "escrow not configured"
	case !escrowHolds(d.Currency):
		note = "escrow does not hold " + d.Currency + " yet: settle in a supported currency"
	default:
		t := d.Terms
		req := escrow.CreateRequest{
			Reference: escrow.Reference{Kind: "direct", DealID: "board:" + d.ID, OrderID: "board:" + d.BidID},
			Buyer:     d.Buyer, Seller: d.Seller, AmountMinor: d.AmountMinor, Currency: d.Currency,
			Terms: escrow.Terms{RequireInspection: t.PaymentMethod == PayOnInspection, InspectionHours: t.InspectionHours,
				QualitySpec: t.QualitySpec(l.Group), Incoterm: t.Incoterm, Corridor: CorridorOf(l, t)},
			Actor: "board",
		}
		// The lane's trade documents become release conditions: the money waits for each one.
		docs, err := tradedocs.ApplyCorridor(&req)
		if err == nil {
			for _, r := range docs {
				d.Documents = append(d.Documents, r.Code)
			}
			var e escrow.Deal
			e, err = s.Escrow.CreateEscrow(ctx, req)
			d.EscrowID = e.ID
		}
		if err != nil {
			s.log().Warn("board escrow", "deal", d.ID, "err", err)
			note = "escrow could not be opened: " + err.Error()
			d.EscrowID, d.Documents = "", nil
		}
	}
	d.EscrowNote = note
	dd, err := json.Marshal(d)
	if err == nil {
		_, err = s.DB.ExecContext(ctx, `UPDATE board_deals SET data = $2 WHERE id = $1`, d.ID, dd)
	}
	if err != nil {
		s.log().Warn("board escrow record", "deal", d.ID, "err", err)
	}
}

// CorridorOf is the deal's trade lane: from the terms, or the listing's own country for a side
// the terms leave open. Organic if any organic certification is claimed.
func CorridorOf(l Listing, t Terms) *escrow.Corridor {
	c := &escrow.Corridor{Origin: t.Origin, Destination: t.Destination, Product: l.Product}
	if c.Origin == "" {
		c.Origin = l.Country
	}
	if c.Destination == "" {
		c.Destination = l.Country
	}
	for _, x := range t.Certifications {
		if strings.HasPrefix(x, "organic_") {
			c.Organic = true
		}
	}
	return c
}

func escrowHolds(cur string) bool {
	_, ok := escrow.MinorDigits[cur]
	return ok
}

// Thread returns the bids of a listing the reader may see: the owner sees every thread, a
// counterparty only their own. Oldest first.
func (s *Service) Thread(ctx context.Context, listingID, viewer string) ([]Bid, error) {
	var owner string
	if err := s.DB.QueryRowContext(ctx, `SELECT owner FROM board_listings WHERE id = $1`, listingID).Scan(&owner); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	q := `SELECT data, status FROM board_bids WHERE listing_id = $1`
	args := []any{listingID}
	if viewer != owner {
		q += ` AND party = $2`
		args = append(args, viewer)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY seq`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bid{}
	for rows.Next() {
		var data []byte
		var st string
		if err := rows.Scan(&data, &st); err != nil {
			return nil, err
		}
		var b Bid
		if err := json.Unmarshal(data, &b); err != nil {
			return nil, err
		}
		b.Status = st
		out = append(out, b)
	}
	return out, rows.Err()
}

// Mine is everything on the board for one account.
type Mine struct {
	Listings []Listing `json:"listings"`
	Bids     []Bid     `json:"bids"` // the account's threads on others' listings (latest first)
	Deals    []Deal    `json:"deals"`
}

// MineFor returns the account's listings, its bids on others' listings and its deals.
func (s *Service) MineFor(ctx context.Context, account string) (Mine, error) {
	m := Mine{Listings: []Listing{}, Bids: []Bid{}, Deals: []Deal{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+listingCols+` FROM board_listings l WHERE l.owner = $1 ORDER BY l.seq DESC LIMIT 200`, account)
	if err != nil {
		return m, err
	}
	for rows.Next() {
		l, err := s.scanListing(rows, account, false)
		if err != nil {
			rows.Close()
			return m, err
		}
		m.Listings = append(m.Listings, l)
	}
	rows.Close()
	rows, err = s.DB.QueryContext(ctx, `SELECT data, status FROM board_bids WHERE party = $1 ORDER BY seq DESC LIMIT 200`, account)
	if err != nil {
		return m, err
	}
	for rows.Next() {
		var data []byte
		var st string
		var b Bid
		if err := rows.Scan(&data, &st); err == nil {
			err = json.Unmarshal(data, &b)
		}
		if err != nil {
			rows.Close()
			return m, err
		}
		b.Status = st
		m.Bids = append(m.Bids, b)
	}
	rows.Close()
	rows, err = s.DB.QueryContext(ctx, `SELECT data FROM board_deals WHERE seller = $1 OR buyer = $1 ORDER BY seq DESC LIMIT 200`, account)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var data []byte
		var d Deal
		if err := rows.Scan(&data); err == nil {
			err = json.Unmarshal(data, &d)
		}
		if err != nil {
			return m, err
		}
		m.Deals = append(m.Deals, d)
	}
	return m, rows.Err()
}
