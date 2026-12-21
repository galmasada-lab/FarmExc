package inputs

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/board"
)

//go:embed schema.sql
var schema string

// Board reads offer-board listings (board.Service satisfies it).
type Board interface {
	Get(ctx context.Context, id, viewer string, operator bool) (board.Listing, error)
}

// Service stores the inputs desk in PostgreSQL.
type Service struct {
	DB    *sql.DB
	Board Board // nil: input credit cannot name a forward sale
	Now   func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Init creates the tables.
func (s *Service) Init(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("inputs schema: %w", err)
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

func (s *Service) event(ctx context.Context, tx *sql.Tx, actor, kind, ref string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO input_events (at_ms, actor, kind, ref, data) VALUES ($1, $2, $3, $4, $5)`,
		s.now().UnixMilli(), actor, kind, ref, b)
	return err
}

// tx runs f in a transaction.
func (s *Service) tx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// lockJSON reads one row's data column FOR UPDATE into v.
func lockJSON(ctx context.Context, tx *sql.Tx, table, id string, v any) error {
	var b []byte
	err := tx.QueryRowContext(ctx, `SELECT data FROM `+table+` WHERE id = $1 FOR UPDATE`, id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func save(ctx context.Context, tx *sql.Tx, table, id, status string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE `+table+` SET status = $2, data = $3 WHERE id = $1`, id, status, b)
	return err
}

func queryJSON[T any](ctx context.Context, db *sql.DB, q string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var b []byte
		var v T
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// --- offers ---

// CreateOffer lists an input for sale.
func (s *Service) CreateOffer(ctx context.Context, supplier string, r OfferRequest) (Offer, error) {
	o, err := BuildOffer(r, s.now())
	if err != nil {
		return o, err
	}
	o.ID, o.Supplier, o.Mine = newID("io_"), supplier, true
	err = s.tx(ctx, func(tx *sql.Tx) error {
		b, err := json.Marshal(o)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO input_offers (id, supplier, category, status, data) VALUES ($1, $2, $3, 'open', $4)`,
			o.ID, supplier, o.Category, b); err != nil {
			return err
		}
		return s.event(ctx, tx, supplier, "offer_created", o.ID, o)
	})
	return o, err
}

// OfferFilter selects open offers.
type OfferFilter struct {
	Category string
	Country  string
	Limit    int
}

// ListOffers returns open offers, newest first.
func (s *Service) ListOffers(ctx context.Context, f OfferFilter, viewer string) ([]Offer, error) {
	where, args := []string{"status = 'open'"}, []any{}
	if f.Category != "" {
		if !contains(Categories, f.Category) {
			return nil, invalid("category must be one of %s", strings.Join(Categories, ", "))
		}
		args = append(args, f.Category)
		where = append(where, fmt.Sprintf("category = $%d", len(args)))
	}
	if f.Country != "" {
		c := strings.ToUpper(f.Country)
		if !countryRe.MatchString(c) {
			return nil, invalid("country must be an ISO 3166 alpha-2 code")
		}
		args = append(args, c)
		where = append(where, fmt.Sprintf("data->'countries' ? $%d", len(args)))
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 100
	}
	args = append(args, f.Limit)
	out, err := queryJSON[Offer](ctx, s.DB, `SELECT data FROM input_offers WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY seq DESC LIMIT $%d`, len(args)), args...)
	for i := range out {
		out[i].Mine = viewer != "" && out[i].Supplier == viewer
	}
	return out, err
}

// WithdrawOffer takes an offer down (orders already placed carry on).
func (s *Service) WithdrawOffer(ctx context.Context, id, actor string) (Offer, error) {
	var o Offer
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := lockJSON(ctx, tx, "input_offers", id, &o); err != nil {
			return err
		}
		if o.Supplier != actor {
			return ErrForbidden
		}
		if o.Status != "open" {
			return fmt.Errorf("%w: the offer is %s", ErrState, o.Status)
		}
		o.Status = "withdrawn"
		if err := save(ctx, tx, "input_offers", id, o.Status, o); err != nil {
			return err
		}
		return s.event(ctx, tx, actor, "offer_withdrawn", id, map[string]string{})
	})
	o.Mine = true
	return o, err
}

// --- vouchers ---

// CreateVoucher gives a farmer an input voucher (simulation: the sponsor's money does not move).
func (s *Service) CreateVoucher(ctx context.Context, sponsor string, r VoucherRequest) (Voucher, error) {
	now := s.now()
	v := Voucher{ID: newID("iv_"), Sponsor: sponsor, Farmer: strings.TrimSpace(r.Farmer), AmountMinor: r.AmountMinor,
		RemainingMinor: r.AmountMinor, CreatedAt: now}
	var err error
	if !accountRe.MatchString(v.Farmer) {
		return v, invalid("farmer must be a FarmExc account name")
	}
	if v.Farmer == sponsor {
		return v, invalid("a sponsor cannot give a voucher to their own account")
	}
	if v.Currency, err = currency(r.Currency); err != nil {
		return v, err
	}
	if v.AmountMinor < 1 || v.AmountMinor > maxMinor {
		return v, invalid("amountMinor must be a positive amount")
	}
	for _, c := range r.Categories {
		if !contains(Categories, c) {
			return v, invalid("categories must be from %s", strings.Join(Categories, ", "))
		}
		if !contains(v.Categories, c) {
			v.Categories = append(v.Categories, c)
		}
	}
	if v.Note, err = text("note", r.Note, 120, false); err != nil {
		return v, err
	}
	days := r.Days
	if days == 0 {
		days = 120
	}
	if days < 7 || days > 365 {
		return v, invalid("days must be 7-365")
	}
	v.ExpiresAt = now.Add(time.Duration(days) * 24 * time.Hour)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO input_vouchers (id, sponsor, farmer, remaining_minor, data) VALUES ($1, $2, $3, $4, $5)`,
			v.ID, sponsor, v.Farmer, v.RemainingMinor, b); err != nil {
			return err
		}
		return s.event(ctx, tx, sponsor, "voucher_created", v.ID, v)
	})
	return v, err
}

func (s *Service) voucherRows(ctx context.Context, where string, account string) ([]Voucher, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT data, remaining_minor FROM input_vouchers WHERE `+where+` = $1 ORDER BY seq DESC LIMIT 500`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Voucher{}
	for rows.Next() {
		var b []byte
		var v Voucher
		var rem int64
		if err := rows.Scan(&b, &rem); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &v); err != nil {
			return nil, err
		}
		v.RemainingMinor, v.Expired = rem, !v.ExpiresAt.After(s.now())
		out = append(out, v)
	}
	return out, rows.Err()
}

// --- orders ---

// Order places a farmer's order for an input, paying part of it with a voucher if one is named.
func (s *Service) Order(ctx context.Context, farmer, offerID string, r OrderRequest) (Order, error) {
	var o Order
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var of Offer
		var b []byte
		err := tx.QueryRowContext(ctx, `SELECT data FROM input_offers WHERE id = $1 FOR SHARE`, offerID).Scan(&b)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &of); err != nil {
			return err
		}
		if of.Supplier == farmer {
			return fmt.Errorf("%w: this is your own offer", ErrForbidden)
		}
		if of.Status != "open" {
			return fmt.Errorf("%w: the offer is %s", ErrState, of.Status)
		}
		if r.Qty < of.MinQty || r.Qty > maxQty {
			return invalid("qty must be %d-%d %s", of.MinQty, int64(maxQty), of.Unit)
		}
		country := strings.ToUpper(strings.TrimSpace(r.Country))
		if !contains(of.Countries, country) {
			return invalid("the supplier delivers only to %s", strings.Join(of.Countries, ", "))
		}
		total, ok := mulCheck(r.Qty, of.PriceMinor)
		if !ok {
			return invalid("the order is too large")
		}
		now := s.now()
		o = Order{ID: newID("ir_"), OfferID: of.ID, Input: of.Name, Category: of.Category, Farmer: farmer, Supplier: of.Supplier,
			Qty: r.Qty, Unit: of.Unit, Currency: of.Currency, PriceMinor: of.PriceMinor, TotalMinor: total, DueMinor: total,
			Country: country, Status: Requested, CreatedAt: now}
		if o.Place, err = text("place", r.Place, 120, true); err != nil {
			return err
		}
		if o.Note, err = text("note", r.Note, maxText, false); err != nil {
			return err
		}
		if r.VoucherID != "" {
			var v Voucher
			var rem int64
			err := tx.QueryRowContext(ctx, `SELECT data, remaining_minor FROM input_vouchers WHERE id = $1 FOR UPDATE`, r.VoucherID).Scan(&b, &rem)
			if errors.Is(err, sql.ErrNoRows) {
				return invalid("no such voucher")
			}
			if err != nil {
				return err
			}
			if err := json.Unmarshal(b, &v); err != nil {
				return err
			}
			switch {
			case v.Farmer != farmer:
				return invalid("no such voucher")
			case !v.ExpiresAt.After(now):
				return fmt.Errorf("%w: the voucher has expired", ErrState)
			case v.Currency != of.Currency:
				return invalid("the voucher is in %s and the offer in %s", v.Currency, of.Currency)
			case len(v.Categories) > 0 && !contains(v.Categories, of.Category):
				return invalid("the voucher is only for %s", strings.Join(v.Categories, ", "))
			case rem == 0:
				return fmt.Errorf("%w: the voucher is used up", ErrState)
			}
			o.VoucherID, o.VoucherMinor = v.ID, min(rem, total)
			o.DueMinor = total - o.VoucherMinor
			if _, err := tx.ExecContext(ctx, `UPDATE input_vouchers SET remaining_minor = remaining_minor - $2 WHERE id = $1`, v.ID, o.VoucherMinor); err != nil {
				return err
			}
		}
		b, err = json.Marshal(o)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO input_orders (id, offer_id, farmer, supplier, status, data) VALUES ($1, $2, $3, $4, $5, $6)`,
			o.ID, of.ID, farmer, of.Supplier, o.Status, b); err != nil {
			return err
		}
		return s.event(ctx, tx, farmer, "order_requested", o.ID, o)
	})
	return o, err
}

// OrderAction moves an order on: the supplier confirms it ("confirm"), the farmer confirms receipt
// ("received"), and either side cancels it before delivery ("cancel"), which gives back any voucher
// amount it used.
func (s *Service) OrderAction(ctx context.Context, actor, orderID, action string) (Order, error) {
	var o Order
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := lockJSON(ctx, tx, "input_orders", orderID, &o); err != nil {
			return err
		}
		if actor != o.Farmer && actor != o.Supplier {
			return ErrNotFound
		}
		now := s.now()
		switch action {
		case "confirm":
			if actor != o.Supplier {
				return ErrForbidden
			}
			if o.Status != Requested {
				return fmt.Errorf("%w: the order is %s", ErrState, o.Status)
			}
			var lead int
			if err := tx.QueryRowContext(ctx, `SELECT (data->>'leadDays')::int FROM input_offers WHERE id = $1`, o.OfferID).Scan(&lead); err != nil {
				return err
			}
			o.Status, o.DeliverBy = Confirmed, now.AddDate(0, 0, lead).Format(dayFmt)
		case "received":
			if actor != o.Farmer {
				return ErrForbidden
			}
			if o.Status != Confirmed {
				return fmt.Errorf("%w: the order is %s", ErrState, o.Status)
			}
			o.Status = Delivered
		case "cancel":
			if o.Status != Requested && o.Status != Confirmed {
				return fmt.Errorf("%w: the order is %s", ErrState, o.Status)
			}
			if o.VoucherMinor > 0 {
				if _, err := tx.ExecContext(ctx, `UPDATE input_vouchers SET remaining_minor = remaining_minor + $2 WHERE id = $1`, o.VoucherID, o.VoucherMinor); err != nil {
					return err
				}
			}
			o.Status = Cancelled
		default:
			return ErrNotFound
		}
		o.UpdatedAt = &now
		if err := save(ctx, tx, "input_orders", o.ID, o.Status, o); err != nil {
			return err
		}
		return s.event(ctx, tx, actor, "order_"+action, o.ID, map[string]string{"status": o.Status})
	})
	return o, err
}

// Desk is an account's inputs desk.
type Desk struct {
	Offers        []Offer   `json:"offers"`        // the account's own offers (supplier)
	Orders        []Order   `json:"orders"`        // orders the account placed (farmer)
	Incoming      []Order   `json:"incoming"`      // orders for the account's offers (supplier)
	Vouchers      []Voucher `json:"vouchers"`      // vouchers the account received
	VouchersGiven []Voucher `json:"vouchersGiven"` // vouchers the account sponsored
}

// DeskFor returns the account's inputs desk.
func (s *Service) DeskFor(ctx context.Context, account string) (Desk, error) {
	var d Desk
	var err error
	if d.Offers, err = queryJSON[Offer](ctx, s.DB, `SELECT data FROM input_offers WHERE supplier = $1 ORDER BY seq DESC LIMIT 200`, account); err != nil {
		return d, err
	}
	for i := range d.Offers {
		d.Offers[i].Mine = true
	}
	if d.Orders, err = queryJSON[Order](ctx, s.DB, `SELECT data FROM input_orders WHERE farmer = $1 ORDER BY seq DESC LIMIT 500`, account); err != nil {
		return d, err
	}
	if d.Incoming, err = queryJSON[Order](ctx, s.DB, `SELECT data FROM input_orders WHERE supplier = $1 ORDER BY seq DESC LIMIT 500`, account); err != nil {
		return d, err
	}
	if d.Vouchers, err = s.voucherRows(ctx, "farmer", account); err != nil {
		return d, err
	}
	d.VouchersGiven, err = s.voucherRows(ctx, "sponsor", account)
	return d, err
}

// --- input credit ---

// RequestFinance posts a farmer's request for input credit. A named forward sale must be the
// farmer's own open, pre-harvest sell listing with a fixed price in the same currency, and the
// request may be at most MaxAdvancePct of its value.
func (s *Service) RequestFinance(ctx context.Context, farmer string, r FinanceRequestBody) (FinanceRequest, error) {
	f, err := BuildFinanceRequest(r, s.now())
	if err != nil {
		return f, err
	}
	if id := strings.TrimSpace(r.SaleListing); id != "" {
		if s.Board == nil {
			return f, invalid("the offer board is not available to check the forward sale")
		}
		l, err := s.Board.Get(ctx, id, farmer, false)
		if errors.Is(err, board.ErrNotFound) {
			return f, invalid("no such forward sale on the offer board")
		}
		if err != nil {
			return f, err
		}
		switch {
		case !l.Mine:
			return f, invalid("the forward sale must be your own listing")
		case l.Side != board.Sell || !l.Forward || l.Status != board.ListingOpen:
			return f, invalid("the forward sale must be an open pre-harvest offer to sell")
		case l.PriceType != board.Fixed:
			return f, invalid("the forward sale needs a fixed asking price to value it")
		case l.Currency != f.Currency:
			return f, invalid("ask in the forward sale's currency (%s)", l.Currency)
		}
		value := saleValue(l.LeftKg, l.PriceMinorPerT)
		if value <= 0 {
			return f, invalid("the forward sale has no value left")
		}
		pct := f.AmountMinor * 100 / value
		if f.AmountMinor*100 > value*MaxAdvancePct {
			return f, invalid("input credit can be at most %d%% of the forward sale's value (%d %s)", MaxAdvancePct, value*MaxAdvancePct/100, f.Currency)
		}
		f.Collateral = &Collateral{ListingID: l.ID, Product: l.Product, QtyKg: l.LeftKg, HarvestDate: l.HarvestDate, ValueMinor: value, AdvancePct: int(pct)}
	}
	f.ID, f.Farmer, f.Mine = newID("fr_"), farmer, true
	err = s.tx(ctx, func(tx *sql.Tx) error {
		b, err := json.Marshal(f)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO finance_requests (id, farmer, status, data) VALUES ($1, $2, 'open', $3)`, f.ID, farmer, b); err != nil {
			return err
		}
		return s.event(ctx, tx, farmer, "finance_requested", f.ID, f)
	})
	return f, err
}

const financeCols = `r.data, r.farmer, r.status,
	(SELECT count(*) FROM finance_offers o WHERE o.request_id = r.id AND o.status IN ('open', 'accepted'))`

func (s *Service) scanFinance(sc interface{ Scan(...any) error }, viewer string) (FinanceRequest, error) {
	var f FinanceRequest
	var b []byte
	var farmer, status string
	var n int
	if err := sc.Scan(&b, &farmer, &status, &n); err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, err
	}
	f.Status, f.Offers, f.Disclaimer = status, n, Disclaimer
	f.Mine = viewer != "" && viewer == farmer
	if !f.Mine {
		f.Farmer = ""
	}
	return f, nil
}

// ListFinance returns open requests, newest first (the farmer's account is not shown).
func (s *Service) ListFinance(ctx context.Context, viewer string, limit int) ([]FinanceRequest, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+financeCols+` FROM finance_requests r WHERE r.status = 'open' ORDER BY r.seq DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FinanceRequest{}
	for rows.Next() {
		f, err := s.scanFinance(rows, viewer)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// OfferFinance sends a farmer indicative terms for their request.
func (s *Service) OfferFinance(ctx context.Context, funder, requestID string, r FinanceOfferBody) (FinanceOffer, error) {
	var o FinanceOffer
	if r.RateBpsYear < 0 || r.RateBpsYear > 10_000 {
		return o, invalid("rateBpsYear must be 0-10000 (0-100%% a year)")
	}
	note, err := text("note", r.Note, maxText, false)
	if err != nil {
		return o, err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var f FinanceRequest
		if err := lockJSON(ctx, tx, "finance_requests", requestID, &f); err != nil {
			return err
		}
		if f.Farmer == funder {
			return fmt.Errorf("%w: this is your own request", ErrForbidden)
		}
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM finance_requests WHERE id = $1`, requestID).Scan(&status); err != nil {
			return err
		}
		if status != FinOpen {
			return fmt.Errorf("%w: the request is %s", ErrState, status)
		}
		if r.FeeMinor < 0 || r.FeeMinor > f.AmountMinor/10 {
			return invalid("feeMinor must be 0 to 10%% of the amount")
		}
		interest, repay, cost := Price(f.AmountMinor, f.TenorDays, r.RateBpsYear, r.FeeMinor)
		o = FinanceOffer{ID: newID("fo_"), RequestID: requestID, Funder: funder, RateBpsYear: r.RateBpsYear, FeeMinor: r.FeeMinor,
			Note: note, Currency: f.Currency, InterestMinor: interest, RepayMinor: repay, CostBpsYear: cost, Status: "open", CreatedAt: s.now()}
		b, err := json.Marshal(o)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO finance_offers (id, request_id, funder, status, data) VALUES ($1, $2, $3, 'open', $4)`,
			o.ID, requestID, funder, b); err != nil {
			if strings.Contains(err.Error(), "finance_offers_one_open") {
				return fmt.Errorf("%w: you already have an open offer on this request", ErrState)
			}
			return err
		}
		return s.event(ctx, tx, funder, "finance_offered", o.ID, o)
	})
	return o, err
}

// AnswerFinance: the farmer accepts or declines an offer, or the funder withdraws it. Accepting
// agrees the request (simulation) and declines the other open offers.
func (s *Service) AnswerFinance(ctx context.Context, actor, offerID, action string) (FinanceOffer, error) {
	var o FinanceOffer
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := lockJSON(ctx, tx, "finance_offers", offerID, &o); err != nil {
			return err
		}
		var f FinanceRequest
		if err := lockJSON(ctx, tx, "finance_requests", o.RequestID, &f); err != nil {
			return err
		}
		var rstatus string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM finance_requests WHERE id = $1`, f.ID).Scan(&rstatus); err != nil {
			return err
		}
		switch action {
		case "accept", "decline":
			if actor != f.Farmer {
				if actor == o.Funder {
					return ErrForbidden
				}
				return ErrNotFound
			}
		case "withdraw":
			if actor != o.Funder {
				if actor == f.Farmer {
					return ErrForbidden
				}
				return ErrNotFound
			}
		default:
			return ErrNotFound
		}
		if o.Status != "open" {
			return fmt.Errorf("%w: the offer is %s", ErrState, o.Status)
		}
		if action == "accept" && rstatus != FinOpen {
			return fmt.Errorf("%w: the request is %s", ErrState, rstatus)
		}
		o.Status = map[string]string{"accept": "accepted", "decline": "declined", "withdraw": "withdrawn"}[action]
		if err := save(ctx, tx, "finance_offers", o.ID, o.Status, o); err != nil {
			return err
		}
		if action == "accept" {
			f.Status, f.AgreedOffer = FinAgreed, o.ID
			if err := save(ctx, tx, "finance_requests", f.ID, f.Status, f); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE finance_offers SET status = 'declined', data = data || '{"status":"declined"}'
				WHERE request_id = $1 AND status = 'open'`, f.ID); err != nil {
				return err
			}
		}
		return s.event(ctx, tx, actor, "finance_"+o.Status, o.ID, map[string]string{"request": f.ID})
	})
	return o, err
}

// WithdrawFinance takes the farmer's open request down and declines its open offers.
func (s *Service) WithdrawFinance(ctx context.Context, actor, requestID string) (FinanceRequest, error) {
	var f FinanceRequest
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := lockJSON(ctx, tx, "finance_requests", requestID, &f); err != nil {
			return err
		}
		if f.Farmer != actor {
			return ErrNotFound
		}
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM finance_requests WHERE id = $1`, requestID).Scan(&status); err != nil {
			return err
		}
		if status != FinOpen {
			return fmt.Errorf("%w: the request is %s", ErrState, status)
		}
		f.Status = FinWithdrawn
		if err := save(ctx, tx, "finance_requests", f.ID, f.Status, f); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE finance_offers SET status = 'declined', data = data || '{"status":"declined"}'
			WHERE request_id = $1 AND status = 'open'`, f.ID); err != nil {
			return err
		}
		return s.event(ctx, tx, actor, "finance_withdrawn", f.ID, map[string]string{})
	})
	f.Mine, f.Disclaimer = true, Disclaimer
	return f, err
}

// FinanceDesk is an account's input-credit desk.
type FinanceDesk struct {
	Requests []FinanceRequest `json:"requests"` // the farmer's own requests
	Received []FinanceOffer   `json:"received"` // offers on those requests
	Made     []FinanceOffer   `json:"made"`     // offers the account made as a funder
}

// FinanceDeskFor returns the account's input-credit desk.
func (s *Service) FinanceDeskFor(ctx context.Context, account string) (FinanceDesk, error) {
	d := FinanceDesk{Requests: []FinanceRequest{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+financeCols+` FROM finance_requests r WHERE r.farmer = $1 ORDER BY r.seq DESC LIMIT 200`, account)
	if err != nil {
		return d, err
	}
	for rows.Next() {
		f, err := s.scanFinance(rows, account)
		if err != nil {
			rows.Close()
			return d, err
		}
		d.Requests = append(d.Requests, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return d, err
	}
	if d.Received, err = queryJSON[FinanceOffer](ctx, s.DB, `SELECT o.data FROM finance_offers o JOIN finance_requests r ON r.id = o.request_id
		WHERE r.farmer = $1 ORDER BY o.seq DESC LIMIT 500`, account); err != nil {
		return d, err
	}
	d.Made, err = queryJSON[FinanceOffer](ctx, s.DB, `SELECT data FROM finance_offers WHERE funder = $1 ORDER BY seq DESC LIMIT 500`, account)
	return d, err
}

// saleValue is kg times a price per tonne, in minor units, capped at maxMinor.
func saleValue(kg, perT int64) int64 {
	v := new(big.Int).Mul(big.NewInt(kg), big.NewInt(perT))
	v.Quo(v, big.NewInt(1000))
	if !v.IsInt64() || v.Int64() > maxMinor {
		return maxMinor
	}
	return v.Int64()
}
