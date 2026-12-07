package rescue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Buyer tenders (BACKLOG R3): a reverse auction. A buyer that acts for a destination posts a
// need (product, grade, quantity, delivery date and a maximum delivered price). Sellers with a
// matching open lot bid a delivered price per tonne at or below the maximum, and may only lower
// their own bid. Every bid is checked by the routing engine: the lot must qualify for the
// destination, clear the farmer's floor, and arrive by the delivery date with shelf life left.
// The buyer awards bids (lowest first is shown first); each award is a sale with a simulated
// shipment and escrow like any other rescue deal. Simulation only.

// Tender states.
const (
	TenderOpen   = "open"
	TenderFilled = "filled"
	TenderClosed = "closed" // by the buyer, or expired
)

// Bid states.
const (
	BidOpen     = "open"
	BidAwarded  = "awarded"
	BidReplaced = "replaced"
	BidLost     = "lost" // tender closed without awarding this bid
)

// TenderInput is a buyer's need.
type TenderInput struct {
	DestinationID string `json:"destinationId"`
	Grade         string `json:"grade,omitempty"` // minimum grade; "" = what the destination accepts
	Kg            int64  `json:"kg"`
	DeliverBy     string `json:"deliverBy"` // YYYY-MM-DD
	MaxCentsPerT  int64  `json:"maxCentsPerT"`
	OpenHours     int64  `json:"openHours"` // 1–168; 0 = 24
}

// Tender is a stored tender. Buyers see their own in full; sellers see open tenders with the
// destination's name, kind and country but not the buyer's account.
type Tender struct {
	ID           string `json:"id"`
	Buyer        string `json:"buyer,omitempty"`
	DestID       string `json:"destId"`
	DestName     string `json:"destName"`
	Kind         Kind   `json:"kind"`
	Country      string `json:"country"`
	Product      string `json:"product"`
	Grade        string `json:"grade,omitempty"`
	Kg           int64  `json:"kg"`
	RemainingKg  int64  `json:"remainingKg"`
	DeliverBy    string `json:"deliverBy"`
	MaxCentsPerT int64  `json:"maxCentsPerT"`
	State        string `json:"state"`
	ClosesMs     int64  `json:"closesMs"`
	CreatedMs    int64  `json:"createdMs"`
	Bids         []Bid  `json:"bids,omitempty"` // the buyer's view: open bids, lowest first; a seller's view: its own
	Simulated    bool   `json:"simulated"`
}

// BidInput is a seller's bid.
type BidInput struct {
	LotID     string `json:"lotId"`
	Kg        int64  `json:"kg"` // 0 = as much as the lot and the tender allow
	CentsPerT int64  `json:"centsPerT"`
}

// Bid is a stored bid with what the buyer needs to choose.
type Bid struct {
	ID          string          `json:"id"`
	TenderID    string          `json:"tenderId"`
	Seller      string          `json:"seller,omitempty"` // shown to the seller itself only
	LotID       string          `json:"lotId"`
	Lot         FeedItem        `json:"lot"`
	Kg          int64           `json:"kg"`
	CentsPerT   int64           `json:"centsPerT"`
	ArrivalDays int64           `json:"arrivalDays"`
	Quote       logistics.Quote `json:"quote"`
	SellerGrade string          `json:"sellerGrade"` // R6
	State       string          `json:"state"`
	CreatedMs   int64           `json:"createdMs"`
}

const (
	defaultTenderHours = 24
	maxTenderHours     = 168
)

func (s *Service) destination(ctx context.Context, id string) (Destination, error) {
	ds, err := s.Destinations(ctx)
	if err != nil {
		return Destination{}, err
	}
	for _, d := range ds {
		if d.ID == id {
			return d, nil
		}
	}
	return Destination{}, ErrNotFound
}

// PostTender opens a tender for one of the buyer's destinations and alerts matching sellers.
func (s *Service) PostTender(ctx context.Context, buyer string, in TenderInput) (Tender, error) {
	d, err := s.destination(ctx, in.DestinationID)
	if errors.Is(err, ErrNotFound) || (err == nil && d.Account != buyer) {
		return Tender{}, invalid("you do not act for destination %q", in.DestinationID)
	}
	if err != nil {
		return Tender{}, err
	}
	if in.Grade != "" {
		if err := text("grade", in.Grade, 8, true); err != nil {
			return Tender{}, err
		}
	}
	if in.Kg < 100 || in.Kg > 100_000_000 {
		return Tender{}, invalid("quantity must be 100 kg to 100,000 t")
	}
	if in.MaxCentsPerT <= 0 || in.MaxCentsPerT > 100_000_000 {
		return Tender{}, invalid("maximum price out of range")
	}
	hours := in.OpenHours
	if hours == 0 {
		hours = defaultTenderHours
	}
	if hours < 1 || hours > maxTenderHours {
		return Tender{}, invalid("a tender stays open 1 to %d hours", maxTenderHours)
	}
	by, err := day("delivery date", in.DeliverBy)
	if err != nil {
		return Tender{}, err
	}
	now := s.now()
	if !by.After(now) {
		return Tender{}, invalid("the delivery date must be in the future")
	}
	t := Tender{DestID: d.ID, DestName: d.Name, Kind: d.Kind, Country: d.Location.Country, Product: d.Product, Grade: in.Grade,
		Kg: in.Kg, RemainingKg: in.Kg, DeliverBy: in.DeliverBy, MaxCentsPerT: in.MaxCentsPerT, State: TenderOpen,
		ClosesMs: now.Add(time.Duration(hours) * time.Hour).UnixMilli(), CreatedMs: now.UnixMilli(), Buyer: buyer, Simulated: true}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Tender{}, err
	}
	defer tx.Rollback()
	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT nextval(pg_get_serial_sequence('rescue_tenders', 'seq'))`).Scan(&seq); err != nil {
		return Tender{}, err
	}
	t.ID = fmt.Sprintf("tender-%d", seq)
	if err := s.saveTender(ctx, tx, t, true); err != nil {
		return Tender{}, err
	}
	if err := s.event(ctx, tx, buyer, "tender_posted", "", t); err != nil {
		return Tender{}, err
	}
	// R4: tell the owners of matching open lots.
	lots, err := s.lots(ctx, `status = 'open' AND product = $1 AND kg > sold_kg`, t.Product)
	if err != nil {
		return Tender{}, err
	}
	told := map[string]bool{}
	for _, l := range lots {
		if l.Owner == buyer || told[l.Owner] || !gradeMeets(l.Grade, t.Grade) || !accepts(d.Grades, l.Grade) {
			continue
		}
		told[l.Owner] = true
		if err := s.alert(ctx, tx, l.Owner, AlertTender, t.ID, fmt.Sprintf("Tender: %s wants %s of %s by %s, up to %s/t. Your lot %s matches.",
			t.DestName, kgText(t.Kg), t.Product, t.DeliverBy, centsText(t.MaxCentsPerT), l.ID)); err != nil {
			return Tender{}, err
		}
	}
	return t, tx.Commit()
}

func (s *Service) saveTender(ctx context.Context, tx *sql.Tx, t Tender, insert bool) error {
	t.Bids = nil
	b, _ := json.Marshal(t)
	if insert {
		seq := 0
		fmt.Sscanf(t.ID, "tender-%d", &seq)
		_, err := tx.ExecContext(ctx, `INSERT INTO rescue_tenders (seq, id, buyer, product, state, closes_ms, data) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			seq, t.ID, t.Buyer, t.Product, t.State, t.ClosesMs, b)
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE rescue_tenders SET state = $2, data = $3 WHERE id = $1`, t.ID, t.State, b)
	return err
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) loadTender(ctx context.Context, q rowQuerier, id string, lock bool) (Tender, error) {
	sqlText := `SELECT data FROM rescue_tenders WHERE id = $1`
	if lock {
		sqlText += ` FOR UPDATE`
	}
	var b []byte
	if err := q.QueryRowContext(ctx, sqlText, id).Scan(&b); errors.Is(err, sql.ErrNoRows) {
		return Tender{}, ErrNotFound
	} else if err != nil {
		return Tender{}, err
	}
	var t Tender
	return t, json.Unmarshal(b, &t)
}

// expire closes an open tender past its closing time (and its open bids) inside tx.
func (s *Service) expire(ctx context.Context, tx *sql.Tx, t *Tender) error {
	if t.State != TenderOpen || s.now().UnixMilli() < t.ClosesMs {
		return nil
	}
	return s.closeTender(ctx, tx, t, TenderClosed)
}

func (s *Service) closeTender(ctx context.Context, tx *sql.Tx, t *Tender, state string) error {
	t.State = state
	if err := s.saveTender(ctx, tx, *t, false); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE rescue_tender_bids SET state = $2 WHERE tender_id = $1 AND state = 'open'`, t.ID, BidLost)
	return err
}

func (s *Service) bids(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, where string, args ...any) ([]Bid, error) {
	rows, err := q.QueryContext(ctx, `SELECT data, state FROM rescue_tender_bids WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bid{}
	for rows.Next() {
		var b []byte
		var bid Bid
		if err := rows.Scan(&b, &bid.State); err != nil {
			return nil, err
		}
		state := bid.State
		if err := json.Unmarshal(b, &bid); err != nil {
			return nil, err
		}
		bid.State = state
		out = append(out, bid)
	}
	return out, rows.Err()
}

func sortBids(bs []Bid) {
	sort.SliceStable(bs, func(i, j int) bool {
		if bs[i].CentsPerT != bs[j].CentsPerT {
			return bs[i].CentsPerT < bs[j].CentsPerT
		}
		return bs[i].CreatedMs < bs[j].CreatedMs
	})
}

// closeExpired closes every open tender past its time.
func (s *Service) closeExpired(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM rescue_tenders WHERE state = 'open' AND closes_ms <= $1`, s.now().UnixMilli())
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		t, err := s.loadTender(ctx, tx, id, true)
		if err == nil {
			err = s.expire(ctx, tx, &t)
		}
		if err == nil {
			err = tx.Commit()
		}
		tx.Rollback()
		if err != nil {
			return err
		}
	}
	return nil
}

// MyTenders lists the buyer's tenders, newest first, each with its open bids lowest first.
func (s *Service) MyTenders(ctx context.Context, buyer string) ([]Tender, error) {
	if err := s.closeExpired(ctx); err != nil {
		return nil, err
	}
	ts, err := s.tenders(ctx, `buyer = $1 ORDER BY seq DESC LIMIT 100`, buyer)
	if err != nil {
		return nil, err
	}
	for i := range ts {
		bs, err := s.bids(ctx, s.DB, `tender_id = $1 AND state IN ('open', 'awarded') ORDER BY seq`, ts[i].ID)
		if err != nil {
			return nil, err
		}
		for j := range bs {
			bs[j].Seller = ""
		}
		sortBids(bs)
		ts[i].Bids = bs
	}
	return ts, nil
}

// OpenTenders lists open tenders someone else posted, most urgent delivery first, with the
// seller's own bids on each.
func (s *Service) OpenTenders(ctx context.Context, seller string) ([]Tender, error) {
	if err := s.closeExpired(ctx); err != nil {
		return nil, err
	}
	ts, err := s.tenders(ctx, `state = 'open' AND buyer <> $1 ORDER BY seq LIMIT 200`, seller)
	if err != nil {
		return nil, err
	}
	for i := range ts {
		ts[i].Buyer = ""
		bs, err := s.bids(ctx, s.DB, `tender_id = $1 AND seller = $2 AND state <> 'replaced' ORDER BY seq`, ts[i].ID, seller)
		if err != nil {
			return nil, err
		}
		ts[i].Bids = bs
	}
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].DeliverBy < ts[j].DeliverBy })
	return ts, nil
}

func (s *Service) tenders(ctx context.Context, where string, args ...any) ([]Tender, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT data FROM rescue_tenders WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Tender{}
	for rows.Next() {
		var b []byte
		var t Tender
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// PlaceBid bids one of the seller's open lots into a tender. A seller's new bid on the same
// tender replaces its open one and must be lower.
func (s *Service) PlaceBid(ctx context.Context, seller, tenderID string, in BidInput) (Bid, error) {
	if in.CentsPerT <= 0 {
		return Bid{}, invalid("the price must be above zero")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Bid{}, err
	}
	defer tx.Rollback()
	t, err := s.loadTender(ctx, tx, tenderID, true)
	if err != nil {
		return Bid{}, err
	}
	if t.Buyer == seller {
		return Bid{}, ErrNotFound
	}
	if err := s.expire(ctx, tx, &t); err != nil {
		return Bid{}, err
	}
	if t.State != TenderOpen {
		if err := tx.Commit(); err != nil {
			return Bid{}, err
		}
		return Bid{}, fmt.Errorf("%w: the tender is %s", ErrState, t.State)
	}
	if in.CentsPerT > t.MaxCentsPerT {
		return Bid{}, invalid("the buyer pays at most %s/t", centsText(t.MaxCentsPerT))
	}
	lot, err := s.scanLot(tx.QueryRowContext(ctx, `SELECT `+lotCols+` FROM rescue_lots WHERE id = $1`, in.LotID))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && lot.Owner != seller) {
		return Bid{}, ErrNotFound
	}
	if err != nil {
		return Bid{}, err
	}
	if lot.Status != LotOpen || lot.Kg <= 0 {
		return Bid{}, ErrState
	}
	if lot.Product != t.Product || !gradeMeets(lot.Grade, t.Grade) {
		return Bid{}, invalid("the lot is not the %s grade %s this tender asks for", t.Product, orAny(t.Grade))
	}
	kg := in.Kg
	if kg == 0 {
		kg = min(lot.Kg, t.RemainingKg)
	}
	if kg <= 0 || kg > lot.Kg || kg > t.RemainingKg {
		return Bid{}, invalid("kg must be at most the %d kg left on the lot and the %d kg the tender still needs", lot.Kg, t.RemainingKg)
	}
	opt, err := s.tenderOption(ctx, t, lot.Lot, in.CentsPerT)
	if err != nil {
		return Bid{}, err
	}
	prev, err := s.bids(ctx, tx, `tender_id = $1 AND seller = $2 AND state = 'open'`, t.ID, seller)
	if err != nil {
		return Bid{}, err
	}
	for _, p := range prev {
		if in.CentsPerT >= p.CentsPerT {
			return Bid{}, invalid("a new bid must be lower than your open bid of %s/t", centsText(p.CentsPerT))
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE rescue_tender_bids SET state = $3 WHERE tender_id = $1 AND seller = $2 AND state = 'open'`,
		t.ID, seller, BidReplaced); err != nil {
		return Bid{}, err
	}
	sc, err := s.Scores(ctx, []string{seller})
	if err != nil {
		return Bid{}, err
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT nextval(pg_get_serial_sequence('rescue_tender_bids', 'seq'))`).Scan(&seq); err != nil {
		return Bid{}, err
	}
	bid := Bid{ID: fmt.Sprintf("bid-%d", seq), TenderID: t.ID, Seller: seller, LotID: lot.ID, Lot: feedItem(lot), Kg: kg,
		CentsPerT: in.CentsPerT, ArrivalDays: opt.ArrivalDays, Quote: opt.Quote, SellerGrade: sc[seller].Grade, State: BidOpen,
		CreatedMs: s.now().UnixMilli()}
	b, _ := json.Marshal(bid)
	if _, err := tx.ExecContext(ctx, `INSERT INTO rescue_tender_bids (seq, id, tender_id, seller, lot_id, cents_t, state, data)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, seq, bid.ID, t.ID, seller, lot.ID, bid.CentsPerT, bid.State, b); err != nil {
		return Bid{}, err
	}
	if err := s.alert(ctx, tx, t.Buyer, AlertBid, t.ID, fmt.Sprintf("New bid on %s: %s at %s/t, arriving in about %d days.",
		t.ID, kgText(kg), centsText(bid.CentsPerT), bid.ArrivalDays)); err != nil {
		return Bid{}, err
	}
	if err := s.event(ctx, tx, seller, "tender_bid", lot.ID, bid); err != nil {
		return Bid{}, err
	}
	return bid, tx.Commit()
}

// tenderOption values the lot for the tender's destination at the bid price.
func (s *Service) tenderOption(ctx context.Context, t Tender, lot Lot, price int64) (Option, error) {
	d, err := s.destination(ctx, t.DestID)
	if errors.Is(err, ErrNotFound) {
		return Option{}, invalid("the tender's destination is no longer active")
	}
	if err != nil {
		return Option{}, err
	}
	d.PriceCentsPerT = price
	opts, rej, err := Evaluate(ctx, s.env(), lot, []Destination{d})
	if err != nil {
		return Option{}, err
	}
	if len(rej) > 0 {
		return Option{}, invalid("this lot cannot serve the tender: %s", rej[0].Reason)
	}
	o := opts[0]
	by, _ := day("delivery date", t.DeliverBy)
	if s.now().Add(time.Duration(o.ArrivalDays) * 24 * time.Hour).After(by.Add(24 * time.Hour)) {
		return Option{}, invalid("this lot would arrive in about %d days, after the delivery date %s", o.ArrivalDays, t.DeliverBy)
	}
	return o, nil
}

// Award is the buyer accepting a bid: a sale of the bid's kg at the bid price, delivered.
func (s *Service) Award(ctx context.Context, buyer, tenderID, bidID string) (Deal, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Deal{}, err
	}
	defer tx.Rollback()
	t, err := s.loadTender(ctx, tx, tenderID, true)
	if err != nil || t.Buyer != buyer {
		return Deal{}, ErrNotFound
	}
	if err := s.expire(ctx, tx, &t); err != nil {
		return Deal{}, err
	}
	if t.State != TenderOpen {
		if err := tx.Commit(); err != nil {
			return Deal{}, err
		}
		return Deal{}, fmt.Errorf("%w: the tender is %s", ErrState, t.State)
	}
	bs, err := s.bids(ctx, tx, `tender_id = $1 AND id = $2 FOR UPDATE`, t.ID, bidID)
	if err != nil {
		return Deal{}, err
	}
	if len(bs) == 0 {
		return Deal{}, ErrNotFound
	}
	bid := bs[0]
	if bid.State != BidOpen {
		return Deal{}, fmt.Errorf("%w: the bid is %s", ErrState, bid.State)
	}
	lot, err := s.lockLot(ctx, tx, bid.LotID)
	if err != nil {
		return Deal{}, err
	}
	if lot.Status != LotOpen || lot.Kg < bid.Kg || t.RemainingKg < bid.Kg {
		return Deal{}, fmt.Errorf("%w: the lot no longer has this quantity", ErrState)
	}
	d, err := s.sell(ctx, tx, lot, t.ID, buyer, bid.Kg, bid.CentsPerT, bid.Quote, "simulated carrier")
	if err != nil {
		return Deal{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE rescue_tender_bids SET state = $2 WHERE id = $1`, bid.ID, BidAwarded); err != nil {
		return Deal{}, err
	}
	t.RemainingKg -= bid.Kg
	if t.RemainingKg < 100 {
		err = s.closeTender(ctx, tx, &t, TenderFilled)
	} else {
		err = s.saveTender(ctx, tx, t, false)
	}
	if err != nil {
		return Deal{}, err
	}
	if err := s.alert(ctx, tx, lot.Owner, AlertAwarded, t.ID, fmt.Sprintf("Your bid on %s was accepted: %s at %s/t. Shipment %s is booked (simulated).",
		t.ID, kgText(bid.Kg), centsText(bid.CentsPerT), d.Shipment.ID)); err != nil {
		return Deal{}, err
	}
	return d, tx.Commit()
}

// CloseTender is the buyer closing its open tender early.
func (s *Service) CloseTender(ctx context.Context, buyer, id string) (Tender, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Tender{}, err
	}
	defer tx.Rollback()
	t, err := s.loadTender(ctx, tx, id, true)
	if err != nil || t.Buyer != buyer {
		return Tender{}, ErrNotFound
	}
	if t.State != TenderOpen {
		return Tender{}, ErrState
	}
	if err := s.closeTender(ctx, tx, &t, TenderClosed); err != nil {
		return Tender{}, err
	}
	return t, tx.Commit()
}

func orAny(g string) string {
	if g == "" {
		return "(any)"
	}
	return g
}

func kgText(kg int64) string {
	if kg%1000 == 0 {
		return fmt.Sprintf("%d t", kg/1000)
	}
	return fmt.Sprintf("%d kg", kg)
}

func centsText(c int64) string { return fmt.Sprintf("$%d.%02d", c/100, c%100) }
