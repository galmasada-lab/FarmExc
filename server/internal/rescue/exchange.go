package rescue

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Exchange sharing (No Harvest Wasted §5). A seller may share a live, confirmed lot with the
// FarmExc exchange: it is listed on the exchange's rescue board next to the product's spot book
// (when the exchange lists one), with its quantity, spec, freshness window, expiry, asking price
// and the fees that apply. A participant buys from the board at the asking price, ex-farm, as a
// normal rescue sale (shipment, inspection-gated escrow, fee split with the farmers' waiver).
//
// The listing is never turned into an order in the continuous book on anyone's behalf: spot
// contracts settle against warehouse receipts in whole contract sizes, which a field lot does not
// have. Listings follow the lot's Live & Freshness state: a stale lot is paused, an expired one
// leaves the board, and reference data can never be listed. Simulation mode (D1) applies.

// Listing states.
const (
	ShareListed    = "listed"
	ShareWithdrawn = "withdrawn"
	ShareSold      = "sold"
	ShareExpired   = "expired"
	SharePaused    = "paused" // shown only to its seller: the lot needs a fresh confirmation
)

// exchangeCodes maps rescue products to exchange products with a spot book (ARCHITECTURE.md §1).
var exchangeCodes = map[string]string{"wheat": "WHT", "maize": "CRN", "rice": "RCE", "dates": "DTE"}

// ExchangeProduct returns the exchange product a rescue product trades next to, if any.
func ExchangeProduct(product string) (contracts.Product, bool) {
	code, ok := exchangeCodes[product]
	if !ok {
		return contracts.Product{}, false
	}
	return contracts.Lookup(code)
}

// ShareInput is the seller's request to list a lot on the exchange.
type ShareInput struct {
	Kg           int64 `json:"kg"` // 0 = everything left
	AskCentsPerT int64 `json:"askCentsPerT"`
}

// ListingFees are the fees that would apply to a sale from the listing.
type ListingFees struct {
	// Rescue sale (unified fee engine): per tonne, seller's and buyer's part, and the waiver.
	SellerFeeCentsPerT int64  `json:"sellerFeeCentsPerT"`
	BuyerFeeCentsPerT  int64  `json:"buyerFeeCentsPerT"`
	Waiver             string `json:"waiver,omitempty"`
	// The exchange's own per-contract fees, for comparison when trading the spot book itself.
	BookTakerCentsPerContract int64 `json:"bookTakerCentsPerContract,omitempty"`
	BookMakerCentsPerContract int64 `json:"bookMakerCentsPerContract,omitempty"`
}

// Listing is a lot shared with the exchange.
type Listing struct {
	ID           string      `json:"id"`
	LotID        string      `json:"lotId"`
	Product      string      `json:"product"`
	Symbol       string      `json:"symbol,omitempty"`     // the spot book it sits next to (FX-WHT-SPOT)
	ContractKg   int64       `json:"contractKg,omitempty"` // the book's contract size
	ContractLots int64       `json:"contractLots"`         // whole contracts the quantity equals
	Board        string      `json:"board"`                // spot_book_linked | rescue_board
	Kg           int64       `json:"kg"`                   // left on the listing
	AskCentsPerT int64       `json:"askCentsPerT"`         // ex-farm
	State        string      `json:"state"`                // listed | paused | sold | withdrawn | expired
	ExpiresMs    int64       `json:"expiresMs"`            // the lot's sale-window end
	CreatedMs    int64       `json:"createdMs"`
	Lot          FeedItem    `json:"lot"`
	Fees         ListingFees `json:"fees"`
	Kind         string      `json:"kind"` // "live"
	Simulated    bool        `json:"simulated"`
}

type shareRow struct {
	id, lotID, owner, symbol, state string
	kg, ask, expiresMs, createdMs   int64
}

const shareCols = `id, lot_id, owner, symbol, kg, ask_cents_t, state, expires_ms, created_ms`

func scanShare(r scanner) (shareRow, error) {
	var x shareRow
	err := r.Scan(&x.id, &x.lotID, &x.owner, &x.symbol, &x.kg, &x.ask, &x.state, &x.expiresMs, &x.createdMs)
	return x, err
}

// listing renders a stored listing with its lot's live state.
func (s *Service) listing(x shareRow, lot LotView) (Listing, error) {
	l := Listing{ID: x.id, LotID: x.lotID, Product: lot.Product, Symbol: x.symbol, Board: "rescue_board", Kg: x.kg, AskCentsPerT: x.ask,
		State: x.state, ExpiresMs: x.expiresMs, CreatedMs: x.createdMs, Lot: feedItem(lot), Kind: DataLive, Simulated: true}
	if p, ok := ExchangeProduct(lot.Product); ok && p.Unit == "t" {
		l.Board, l.ContractKg = "spot_book_linked", p.Size*1000
		l.ContractLots = x.kg / l.ContractKg
		l.Fees.BookTakerCentsPerContract, l.Fees.BookMakerCentsPerContract = ledger.DefaultFees.TakerCents, ledger.DefaultFees.MakerCents
	}
	sp, err := escrow.ComputeSplit(x.ask, s.fees(), escrow.QuoteOptions{Kind: "rescue_sale", At: s.now()})
	if err != nil {
		return Listing{}, err
	}
	l.Fees.SellerFeeCentsPerT, l.Fees.BuyerFeeCentsPerT, l.Fees.Waiver = sp.SellerFeeMinor, sp.BuyerFeeMinor, sp.Waiver
	if l.State == ShareListed {
		switch {
		case lot.Status != LotOpen || lot.Freshness.Status == FreshExpired:
			l.State = ShareExpired
		case !lot.Freshness.Tradable:
			l.State = SharePaused
		}
	}
	return l, nil
}

// Share lists the owner's lot on the exchange's rescue board.
func (s *Service) Share(ctx context.Context, owner, lotID string, in ShareInput) (Listing, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Listing{}, err
	}
	defer tx.Rollback()
	lot, err := s.lockLot(ctx, tx, lotID)
	if err != nil {
		return Listing{}, err
	}
	if lot.Owner != owner {
		return Listing{}, ErrNotFound
	}
	if lot.Status != LotOpen {
		return Listing{}, ErrState
	}
	if lot.Freshness.Status == FreshExpired {
		return Listing{}, invalid("the lot's sale window is over; it cannot be offered as fresh produce")
	}
	kg := in.Kg
	if kg == 0 {
		kg = lot.Kg
	}
	if kg < 100 || kg > lot.Kg {
		return Listing{}, invalid("kg must be 100 up to the %d kg left", lot.Kg)
	}
	if in.AskCentsPerT <= 0 || in.AskCentsPerT > 100_000_000 {
		return Listing{}, invalid("askCentsPerT must be a positive price per tonne")
	}
	if lot.FloorCentsPerT > 0 && in.AskCentsPerT < lot.FloorCentsPerT {
		return Listing{}, invalid("the asking price is below your floor of %d cents per tonne", lot.FloorCentsPerT)
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM rescue_exchange_shares WHERE lot_id = $1 AND state = 'listed'`, lotID).Scan(&n); err != nil {
		return Listing{}, err
	}
	if n > 0 {
		return Listing{}, invalid("the lot is already listed on the exchange; withdraw that listing first")
	}
	now := s.now()
	// Sharing is the seller confirming the lot is there (Live & Freshness).
	if _, err := tx.ExecContext(ctx, `UPDATE rescue_lots SET updated_ms = $2 WHERE id = $1`, lotID, now.UnixMilli()); err != nil {
		return Listing{}, err
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT nextval(pg_get_serial_sequence('rescue_exchange_shares', 'seq'))`).Scan(&seq); err != nil {
		return Listing{}, err
	}
	symbol := ""
	if p, ok := ExchangeProduct(lot.Product); ok {
		symbol = p.SpotSymbol()
	}
	x := shareRow{id: fmt.Sprintf("xl-%d", seq), lotID: lotID, owner: owner, symbol: symbol, kg: kg, ask: in.AskCentsPerT,
		state: ShareListed, expiresMs: lot.Freshness.ExpiresAtMs, createdMs: now.UnixMilli()}
	if _, err := tx.ExecContext(ctx, `INSERT INTO rescue_exchange_shares (seq, `+shareCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		seq, x.id, x.lotID, x.owner, x.symbol, x.kg, x.ask, x.state, x.expiresMs, x.createdMs); err != nil {
		return Listing{}, err
	}
	if err := s.event(ctx, tx, owner, "exchange_shared", lotID, struct {
		ID string `json:"id"`
		ShareInput
	}{x.id, in}); err != nil {
		return Listing{}, err
	}
	if err := tx.Commit(); err != nil {
		return Listing{}, err
	}
	lot, err = s.Get(ctx, lotID)
	if err != nil {
		return Listing{}, err
	}
	return s.listing(x, lot)
}

func (s *Service) shares(ctx context.Context, where string, args ...any) ([]Listing, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+shareCols+` FROM rescue_exchange_shares WHERE `+where+` ORDER BY seq DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	var xs []shareRow
	for rows.Next() {
		x, err := scanShare(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		xs = append(xs, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Listing{}
	for _, x := range xs {
		lot, err := s.Get(ctx, x.lotID)
		if err != nil {
			return nil, err
		}
		l, err := s.listing(x, lot)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// ExchangeBoard is the exchange's live rescue board: listings whose lot is fresh and confirmed
// now, soonest expiry first. symbol filters to one spot book (FX-WHT-SPOT) or "rescue" for
// products without one; empty = all.
type ExchangeBoard struct {
	Kind      string    `json:"kind"` // "live"
	Listings  []Listing `json:"listings"`
	Paused    int       `json:"paused"` // listings waiting for their seller to confirm the lot
	AsOfMs    int64     `json:"asOfMs"`
	Simulated bool      `json:"simulated"`
}

// Board returns the live rescue board.
func (s *Service) Board(ctx context.Context, symbol string) (ExchangeBoard, error) {
	where, args := `state = 'listed'`, []any{}
	switch symbol {
	case "":
	case "rescue":
		where += ` AND symbol = ''`
	default:
		where, args = where+` AND symbol = $1`, append(args, symbol)
	}
	ls, err := s.shares(ctx, where, args...)
	if err != nil {
		return ExchangeBoard{}, err
	}
	b := ExchangeBoard{Kind: DataLive, Listings: []Listing{}, AsOfMs: s.now().UnixMilli(), Simulated: true}
	for _, l := range ls {
		switch l.State {
		case ShareListed:
			b.Listings = append(b.Listings, l)
		case SharePaused:
			b.Paused++
		}
	}
	sortListings(b.Listings)
	return b, nil
}

func sortListings(ls []Listing) {
	for i := 1; i < len(ls); i++ {
		for j := i; j > 0 && (ls[j].ExpiresMs < ls[j-1].ExpiresMs || (ls[j].ExpiresMs == ls[j-1].ExpiresMs && ls[j].ID < ls[j-1].ID)); j-- {
			ls[j], ls[j-1] = ls[j-1], ls[j]
		}
	}
}

// MyListings returns the seller's listings, newest first.
func (s *Service) MyListings(ctx context.Context, owner string) ([]Listing, error) {
	return s.shares(ctx, `owner = $1`, owner)
}

func (s *Service) lockShare(ctx context.Context, tx *sql.Tx, id string) (shareRow, error) {
	x, err := scanShare(tx.QueryRowContext(ctx, `SELECT `+shareCols+` FROM rescue_exchange_shares WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	return x, err
}

// Unshare withdraws the seller's listing.
func (s *Service) Unshare(ctx context.Context, owner, id string) (Listing, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Listing{}, err
	}
	defer tx.Rollback()
	x, err := s.lockShare(ctx, tx, id)
	if err != nil {
		return Listing{}, err
	}
	if x.owner != owner {
		return Listing{}, ErrNotFound
	}
	if x.state != ShareListed {
		return Listing{}, ErrState
	}
	if _, err := tx.ExecContext(ctx, `UPDATE rescue_exchange_shares SET state = 'withdrawn' WHERE id = $1`, id); err != nil {
		return Listing{}, err
	}
	if err := s.event(ctx, tx, owner, "exchange_unshared", x.lotID, struct {
		ID string `json:"id"`
	}{id}); err != nil {
		return Listing{}, err
	}
	if err := tx.Commit(); err != nil {
		return Listing{}, err
	}
	x.state = ShareWithdrawn
	lot, err := s.Get(ctx, x.lotID)
	if err != nil {
		return Listing{}, err
	}
	return s.listing(x, lot)
}

// TakeInput is a buyer's purchase from a listing.
type TakeInput struct {
	Kg int64 `json:"kg"` // 0 = everything on the listing
}

// Take buys from a listing at its asking price, ex-farm: a normal rescue sale with its
// simulated shipment and escrow. Only a fresh, confirmed lot can be bought.
func (s *Service) Take(ctx context.Context, buyer, id string, in TakeInput) (Deal, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Deal{}, err
	}
	defer tx.Rollback()
	x, err := s.lockShare(ctx, tx, id)
	if err != nil {
		return Deal{}, err
	}
	if x.owner == buyer {
		return Deal{}, ErrNotFound
	}
	lot, err := s.lockLot(ctx, tx, x.lotID)
	if err != nil {
		return Deal{}, err
	}
	if x.state != ShareListed || lot.Status != LotOpen {
		return Deal{}, fmt.Errorf("%w: the listing is %s", ErrState, x.state)
	}
	if !lot.Freshness.Tradable {
		return Deal{}, fmt.Errorf("%w: the lot is %s and cannot be bought as fresh produce now", ErrState, lot.Freshness.Status)
	}
	kg := in.Kg
	if kg == 0 {
		kg = min(x.kg, lot.Kg)
	}
	if kg <= 0 || kg > x.kg || kg > lot.Kg || (kg < 100 && kg != min(x.kg, lot.Kg)) {
		return Deal{}, invalid("kg must be 100 up to the %d kg listed", min(x.kg, lot.Kg))
	}
	left := x.kg - kg
	state := ShareListed
	if left < 100 || lot.Kg-kg < 100 {
		state = ShareSold
	}
	if _, err := tx.ExecContext(ctx, `UPDATE rescue_exchange_shares SET kg = $2, state = $3 WHERE id = $1`, id, max(left, 0), state); err != nil {
		return Deal{}, err
	}
	d, err := s.sell(ctx, tx, lot, id, buyer, kg, x.ask, logistics.Quote{}, "buyer collects")
	if err != nil {
		return Deal{}, err
	}
	return d, tx.Commit()
}
