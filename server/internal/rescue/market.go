package rescue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Fast sales on stored lots (§3 layer 4): instant offers, clock auctions and standing orders, and
// the shipments a sale creates. Simulation mode (D1): every deal and shipment is simulated, no
// goods or money move, and no carrier is booked. Nobody accepts on another party's behalf: a
// buyer accepts with its own account, and a standing order is the buyer's own acceptance given in
// advance.

// Offer kinds.
const (
	KindInstant = "instant"
	KindClock   = "clock"
)

// Limits.
const (
	maxTTL      = 24 * time.Hour
	minTTL      = 5 * time.Minute
	defaultTTL  = time.Hour
	defaultTopN = 3
	maxTopN     = 10
	clockSteps  = 12
)

// OfferInput is the farmer's request to sell (part of) a lot fast.
type OfferInput struct {
	Kind           string `json:"kind"`                     // instant | clock
	Kg             int64  `json:"kg"`                       // 0 = everything left
	TTLMinutes     int64  `json:"ttlMinutes"`               // 0 = 60
	TopN           int    `json:"topN,omitempty"`           // instant: buyers offered at once, 0 = 3
	StartCentsPerT int64  `json:"startCentsPerT,omitempty"` // clock: opening price, 0 = best net option
}

// offerData is what rescue_offers.data holds.
type offerData struct {
	Instant *InstantOffer     `json:"instant,omitempty"`
	Clock   *ClockAuction     `json:"clock,omitempty"`
	Options map[string]Option `json:"options,omitempty"` // instant: dest id → option when offered
	Buyers  map[string]string `json:"buyers,omitempty"`  // instant: dest id → buyer account
}

// OfferView is an offer as its farmer or a buyer sees it.
type OfferView struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	State     string   `json:"state"`
	Kg        int64    `json:"kg"`
	Lot       FeedItem `json:"lot"` // what buyers may see of the lot
	ExpiresMs int64    `json:"expiresMs"`
	CreatedMs int64    `json:"createdMs"`
	// PriceCentsPerT: instant — the price offered to this buyer (farmer view: the best one);
	// clock — the current clock price.
	PriceCentsPerT int64 `json:"priceCentsPerT"`
	// Farmer view only.
	Buyers     []OfferBuyer `json:"buyers,omitempty"`
	FloorCents int64        `json:"floorCentsPerT,omitempty"`
	Winner     string       `json:"winner,omitempty"`
	Simulated  bool         `json:"simulated"`
}

// OfferBuyer is one destination an instant offer went to (farmer view).
type OfferBuyer struct {
	DestID         string `json:"destId"`
	Name           string `json:"name"`
	Kind           Kind   `json:"kind"`
	PriceCentsPerT int64  `json:"priceCentsPerT"`
	NetCentsPerT   int64  `json:"netCentsPerT"`
	Grade          string `json:"grade,omitempty"` // the buyer's counterparty grade when offered (R6)
}

// Deal is the result of an accepted offer or a sale to a standing order.
type Deal struct {
	Source         string       `json:"source"` // offer or standing order id
	LotID          string       `json:"lotId"`
	Buyer          string       `json:"buyer"`
	Kg             int64        `json:"kg"`
	PriceCentsPerT int64        `json:"priceCentsPerT"`
	Shipment       ShipmentView `json:"shipment"`
	Simulated      bool         `json:"simulated"`
}

// ShipmentView is a stored shipment with its parties.
type ShipmentView struct {
	logistics.Shipment
	LotID          string `json:"lotId"`
	Source         string `json:"source"`
	Farmer         string `json:"farmer"`
	Buyer          string `json:"buyer"`
	Kg             int64  `json:"kg"`
	PriceCentsPerT int64  `json:"priceCentsPerT"`
	CreatedMs      int64  `json:"createdMs"`
	Escrow         Escrow `json:"escrow"`
	Trace          *Trace `json:"trace,omitempty"` // the lot's trace, for the buyer and the farmer (R1)
}

// marketDestinations is the active destinations plus every live standing order, priced from its
// destination's current price less the order's discount.
func (s *Service) marketDestinations(ctx context.Context) ([]Destination, error) {
	ds, err := s.Destinations(ctx)
	if err != nil {
		return nil, err
	}
	sos, err := s.standingOrders(ctx, `true`)
	if err != nil {
		return nil, err
	}
	byID := map[string]Destination{}
	for _, d := range ds {
		byID[d.ID] = d
	}
	for _, so := range sos {
		base, ok := byID[so.Buyer.ID]
		if !ok {
			continue // destination retired: the standing order sleeps
		}
		so.Buyer = base
		if d, ok := so.Destination(base.PriceCentsPerT); ok {
			ds = append(ds, d)
		}
	}
	return ds, s.gradeBuyers(ctx, ds)
}

func ttlOf(min int64) (time.Duration, error) {
	if min == 0 {
		return defaultTTL, nil
	}
	d := time.Duration(min) * time.Minute
	if d < minTTL || d > maxTTL {
		return 0, invalid("ttlMinutes must be between 5 and 1440")
	}
	return d, nil
}

// CreateOffer opens an instant offer or a clock auction on the owner's lot.
func (s *Service) CreateOffer(ctx context.Context, owner, lotID string, in OfferInput) (OfferView, error) {
	val, err := s.Options(ctx, owner, lotID)
	if err != nil {
		return OfferView{}, err
	}
	lot := val.Lot
	if lot.Status != LotOpen {
		return OfferView{}, ErrState
	}
	kg := in.Kg
	if kg == 0 {
		kg = lot.Kg
	}
	if kg <= 0 || kg > lot.Kg {
		return OfferView{}, invalid("kg must be between 1 and the %d kg left", lot.Kg)
	}
	ttl, err := ttlOf(in.TTLMinutes)
	if err != nil {
		return OfferView{}, err
	}
	now := s.now()
	if left := max(lot.DaysLeft, lot.DaysLeftCold); left <= 0 {
		return OfferView{}, invalid("the lot has no shelf life left; it goes to the fallback")
	}
	var d offerData
	switch in.Kind {
	case KindInstant:
		n := in.TopN
		if n == 0 {
			n = defaultTopN
		}
		if n < 1 || n > maxTopN {
			return OfferView{}, invalid("topN must be between 1 and %d", maxTopN)
		}
		ds, err := s.marketDestinations(ctx)
		if err != nil {
			return OfferView{}, err
		}
		accounts := map[string]string{}
		for _, dst := range ds {
			if dst.Account != "" && dst.Account != owner {
				accounts[dst.ID] = dst.Account
			}
		}
		var eligible []Option
		for _, o := range val.Options {
			// Standing orders sell without an offer (SellToStanding); fallback has no buyer.
			if _, ok := accounts[o.DestID]; ok && !o.Fallback && !strings.HasPrefix(o.DestID, "standing:") {
				eligible = append(eligible, o)
			}
		}
		if len(eligible) == 0 {
			return OfferView{}, invalid("no buyer on FarmExc can take this lot yet; the plan still routes it")
		}
		d.Instant = NewInstantOffer("", eligible, kg, n, now, ttl)
		d.Instant.LotID = lot.ID
		d.Options, d.Buyers = map[string]Option{}, map[string]string{}
		for id := range d.Instant.Prices {
			for _, o := range eligible {
				if o.DestID == id {
					d.Options[id] = o
				}
			}
			d.Buyers[id] = accounts[id]
		}
	case KindClock:
		var best, fallback int64
		for _, o := range val.Options {
			if o.Fallback {
				fallback = o.NetCentsPerT
			} else if o.NetCentsPerT > best {
				best = o.NetCentsPerT
			}
		}
		start := in.StartCentsPerT
		if start == 0 {
			start = best
		}
		floor := lot.FloorCentsPerT
		if floor == 0 {
			floor = max(fallback, 0)
		}
		if start <= floor {
			return OfferView{}, invalid("the opening price must be above the floor of %d cents per tonne", floor)
		}
		d.Clock = NewClockAuction("", lot.ID, kg, start, floor, now, now.Add(ttl), ttl/clockSteps)
	default:
		return OfferView{}, invalid("kind must be instant or clock")
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return OfferView{}, err
	}
	defer tx.Rollback()
	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT nextval(pg_get_serial_sequence('rescue_offers', 'seq'))`).Scan(&seq); err != nil {
		return OfferView{}, err
	}
	id := fmt.Sprintf("offer-%d", seq)
	expires := now.Add(ttl)
	if d.Instant != nil {
		d.Instant.ID = id
	} else {
		d.Clock.ID = id
	}
	// Offering the lot is the seller confirming it is still there (Live & Freshness).
	if _, err := tx.ExecContext(ctx, `UPDATE rescue_lots SET updated_ms = $2 WHERE id = $1`, lot.ID, now.UnixMilli()); err != nil {
		return OfferView{}, err
	}
	b, _ := json.Marshal(d)
	if _, err := tx.ExecContext(ctx, `INSERT INTO rescue_offers (seq, id, lot_id, kind, state, data, expires_ms, created_ms)
		VALUES ($1,$2,$3,$4,'open',$5,$6,$7)`, seq, id, lot.ID, in.Kind, b, expires.UnixMilli(), now.UnixMilli()); err != nil {
		return OfferView{}, err
	}
	if err := s.event(ctx, tx, owner, "offer_opened", lot.ID, struct {
		ID string `json:"id"`
		OfferInput
	}{id, in}); err != nil {
		return OfferView{}, err
	}
	if err := tx.Commit(); err != nil {
		return OfferView{}, err
	}
	return s.offer(ctx, owner, id)
}

type offerRow struct {
	id, lotID, kind, state string
	data                   offerData
	expiresMs, createdMs   int64
}

const offerCols = `id, lot_id, kind, state, data, expires_ms, created_ms`

func scanOffer(r scanner) (offerRow, error) {
	var o offerRow
	var b []byte
	if err := r.Scan(&o.id, &o.lotID, &o.kind, &o.state, &b, &o.expiresMs, &o.createdMs); err != nil {
		return o, err
	}
	return o, json.Unmarshal(b, &o.data)
}

// tick brings the stored state up to date with the clock (an expired offer stays 'open' in the
// table until something touches it; every view shows the true state).
func (o *offerRow) tick(now time.Time) {
	switch {
	case o.data.Instant != nil:
		o.data.Instant.Tick(now)
		o.state = o.data.Instant.State
	case o.data.Clock != nil:
		if o.data.Clock.State == OfferOpen && !now.Before(o.data.Clock.End) {
			o.data.Clock.State = OfferExpired
		}
		o.state = o.data.Clock.State
	}
}

func (o *offerRow) kg() int64 {
	if o.data.Instant != nil {
		return o.data.Instant.Kg
	}
	return o.data.Clock.Kg
}

// view renders the offer for viewer (the lot owner sees everything; a buyer sees its own price).
func (s *Service) view(o offerRow, lot LotView, viewer string) OfferView {
	now := s.now()
	o.tick(now)
	v := OfferView{ID: o.id, Kind: o.kind, State: o.state, Kg: o.kg(), ExpiresMs: o.expiresMs, CreatedMs: o.createdMs,
		Lot: feedItem(lot), Simulated: true}
	owner := viewer == lot.Owner
	switch {
	case o.data.Instant != nil:
		for id, acc := range o.data.Buyers {
			p := o.data.Instant.Prices[id]
			if acc == viewer {
				v.PriceCentsPerT = p
			}
			if owner {
				op := o.data.Options[id]
				v.Buyers = append(v.Buyers, OfferBuyer{DestID: id, Name: op.DestName, Kind: op.Kind, PriceCentsPerT: p, NetCentsPerT: op.NetCentsPerT, Grade: op.BuyerGrade})
				v.PriceCentsPerT = max(v.PriceCentsPerT, p)
			}
		}
		if owner {
			sortBuyers(v.Buyers)
			v.Winner = o.data.Instant.Winner
		}
	case o.data.Clock != nil:
		v.PriceCentsPerT = o.data.Clock.PriceAt(now)
		if o.data.Clock.State == OfferAccepted {
			v.PriceCentsPerT = o.data.Clock.SoldCents
		}
		if owner {
			v.FloorCents, v.Winner = o.data.Clock.FloorCents, o.data.Clock.Winner
		}
	}
	return v
}

func sortBuyers(bs []OfferBuyer) {
	for i := 1; i < len(bs); i++ {
		for j := i; j > 0 && (bs[j].NetCentsPerT > bs[j-1].NetCentsPerT || (bs[j].NetCentsPerT == bs[j-1].NetCentsPerT && bs[j].DestID < bs[j-1].DestID)); j-- {
			bs[j], bs[j-1] = bs[j-1], bs[j]
		}
	}
}

func feedItem(l LotView) FeedItem {
	return FeedItem{ID: l.ID, Product: l.Product, Variety: l.Variety, Grade: l.Grade, Kg: l.Kg, Country: l.Location.Country,
		Port: l.Location.Port, Storage: l.Storage, DaysLeft: max(l.DaysLeft, l.DaysLeftCold), CreatedMs: l.CreatedMs,
		Traceable: l.Trace.Traceable(), Simulated: true,
		Region: l.Details.Region, Category: l.Details.Category, ChainStage: l.Details.ChainStage, Reason: l.Details.Reason,
		Recurrence: l.Details.Recurrence, Freshness: l.Freshness, Kind: DataLive, Ref: l.Ref}
}

// offer returns one offer as viewer sees it: its lot's owner, a buyer it was made to, or (clock
// auctions) any participant.
func (s *Service) offer(ctx context.Context, viewer, id string) (OfferView, error) {
	o, err := scanOffer(s.DB.QueryRowContext(ctx, `SELECT `+offerCols+` FROM rescue_offers WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return OfferView{}, ErrNotFound
	}
	if err != nil {
		return OfferView{}, err
	}
	lot, err := s.Get(ctx, o.lotID)
	if err != nil {
		return OfferView{}, err
	}
	if !canSee(o, lot, viewer) {
		return OfferView{}, ErrNotFound
	}
	return s.view(o, lot, viewer), nil
}

func canSee(o offerRow, lot LotView, viewer string) bool {
	if viewer == lot.Owner || o.data.Clock != nil {
		return true
	}
	for _, acc := range o.data.Buyers {
		if acc == viewer {
			return true
		}
	}
	return false
}

// LotOffers lists the offers on the owner's lot, newest first.
func (s *Service) LotOffers(ctx context.Context, owner, lotID string) ([]OfferView, error) {
	lot, err := s.Get(ctx, lotID)
	if err != nil {
		return nil, err
	}
	if lot.Owner != owner {
		return nil, ErrNotFound
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+offerCols+` FROM rescue_offers WHERE lot_id = $1 ORDER BY seq DESC LIMIT 200`, lotID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OfferView{}
	for rows.Next() {
		o, err := scanOffer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s.view(o, lot, owner))
	}
	return out, rows.Err()
}

// OpenOffers lists the open offers a buyer can act on: instant offers made to one of its
// destinations and every clock auction on someone else's lot. Most urgent first.
func (s *Service) OpenOffers(ctx context.Context, buyer string) ([]OfferView, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+offerCols+` FROM rescue_offers WHERE state = 'open' AND expires_ms > $1
		ORDER BY expires_ms, seq LIMIT 200`, s.now().UnixMilli())
	if err != nil {
		return nil, err
	}
	var rs []offerRow
	for rows.Next() {
		o, err := scanOffer(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		rs = append(rs, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []OfferView{}
	for _, o := range rs {
		lot, err := s.Get(ctx, o.lotID)
		if err != nil {
			return nil, err
		}
		if lot.Owner == buyer || lot.Status != LotOpen || !canSee(o, lot, buyer) {
			continue
		}
		if v := s.view(o, lot, buyer); v.State == OfferOpen {
			out = append(out, v)
		}
	}
	return out, nil
}

// lockLot locks an open lot for a sale of kg and returns it.
func (s *Service) lockLot(ctx context.Context, tx *sql.Tx, id string) (LotView, error) {
	v, err := s.scanLot(tx.QueryRowContext(ctx, `SELECT `+lotCols+` FROM rescue_lots WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return LotView{}, ErrNotFound
	}
	return v, err
}

// sell records kg of the lot as sold and creates the simulated shipment.
func (s *Service) sell(ctx context.Context, tx *sql.Tx, lot LotView, source, buyer string, kg, price int64, q logistics.Quote, carrier string) (Deal, error) {
	now := s.now()
	if _, err := tx.ExecContext(ctx, `UPDATE rescue_lots SET sold_kg = sold_kg + $2,
		status = CASE WHEN sold_kg + $2 = kg THEN 'sold' ELSE status END WHERE id = $1`, lot.ID, kg); err != nil {
		return Deal{}, err
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT nextval(pg_get_serial_sequence('rescue_shipments', 'seq'))`).Scan(&seq); err != nil {
		return Deal{}, err
	}
	id := fmt.Sprintf("shp-%d", seq)
	sh := logistics.Book(id, "", carrier, q, logistics.Load{Kg: kg, Pieces: []logistics.Piece{{ID: lot.ID, Kg: kg}}}, now)
	b, _ := json.Marshal(sh)
	esc := newEscrow(kg, price, lot.Grade, s.fees(), now)
	e, _ := json.Marshal(esc)
	var trace *Trace
	if !lot.Trace.empty() {
		t := lot.Trace
		trace = &t
	}
	tr, _ := json.Marshal(trace)
	if _, err := tx.ExecContext(ctx, `INSERT INTO rescue_shipments (seq, id, lot_id, source, farmer, buyer, kg, price_cents_t, state, data, created_ms, escrow, escrow_state, trace)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, seq, id, lot.ID, source, lot.Owner, buyer, kg, price, sh.State, b, now.UnixMilli(), e, esc.State, tr); err != nil {
		return Deal{}, err
	}
	d := Deal{Source: source, LotID: lot.ID, Buyer: buyer, Kg: kg, PriceCentsPerT: price, Simulated: true,
		Shipment: ShipmentView{Shipment: *sh, LotID: lot.ID, Source: source, Farmer: lot.Owner, Buyer: buyer, Kg: kg,
			PriceCentsPerT: price, CreatedMs: now.UnixMilli(), Escrow: esc, Trace: trace}}
	return d, s.event(ctx, tx, buyer, "sale", lot.ID, d)
}

// Accept is a buyer taking an offer: the first acceptance of an instant offer it was made to, or
// a bid at the current price of a clock auction.
func (s *Service) Accept(ctx context.Context, buyer, offerID string) (Deal, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Deal{}, err
	}
	defer tx.Rollback()
	o, err := scanOffer(tx.QueryRowContext(ctx, `SELECT `+offerCols+` FROM rescue_offers WHERE id = $1 FOR UPDATE`, offerID))
	if errors.Is(err, sql.ErrNoRows) {
		return Deal{}, ErrNotFound
	}
	if err != nil {
		return Deal{}, err
	}
	lot, err := s.lockLot(ctx, tx, o.lotID)
	if err != nil {
		return Deal{}, err
	}
	if lot.Owner == buyer || !canSee(o, lot, buyer) {
		return Deal{}, ErrNotFound
	}
	now := s.now()
	close := func(state string, cause error) (Deal, error) {
		if o.data.Instant != nil {
			o.data.Instant.State = state
		} else {
			o.data.Clock.State = state
		}
		b, _ := json.Marshal(o.data)
		if _, err := tx.ExecContext(ctx, `UPDATE rescue_offers SET state = $2, data = $3 WHERE id = $1`, o.id, state, b); err != nil {
			return Deal{}, err
		}
		if err := tx.Commit(); err != nil {
			return Deal{}, err
		}
		return Deal{}, cause
	}
	o.tick(now)
	if o.state != OfferOpen {
		return close(o.state, fmt.Errorf("%w: offer is %s", ErrState, o.state))
	}
	if lot.Status != LotOpen || lot.Kg < o.kg() {
		return close(OfferWithdrawn, fmt.Errorf("%w: the lot no longer has this quantity", ErrState))
	}
	var price int64
	var q logistics.Quote
	carrier := "simulated carrier"
	switch {
	case o.data.Instant != nil:
		dest := ""
		for id, acc := range o.data.Buyers {
			if acc == buyer && (dest == "" || o.data.Instant.Prices[id] > o.data.Instant.Prices[dest]) {
				dest = id
			}
		}
		if err := o.data.Instant.Accept(dest, now); err != nil {
			return Deal{}, fmt.Errorf("%w: %v", ErrState, err)
		}
		price, q = o.data.Instant.Prices[dest], o.data.Options[dest].Quote
	default:
		p, err := o.data.Clock.Bid(buyer, now)
		if err != nil {
			return Deal{}, fmt.Errorf("%w: %v", ErrState, err)
		}
		price, carrier = p, "buyer collects" // clock prices are ex-farm
	}
	b, _ := json.Marshal(o.data)
	if _, err := tx.ExecContext(ctx, `UPDATE rescue_offers SET state = 'accepted', data = $2 WHERE id = $1`, o.id, b); err != nil {
		return Deal{}, err
	}
	d, err := s.sell(ctx, tx, lot, o.id, buyer, o.kg(), price, q, carrier)
	if err != nil {
		return Deal{}, err
	}
	return d, tx.Commit()
}

// StandingInput is a buyer's standing rescue order for one of its destinations.
type StandingInput struct {
	DestinationID string `json:"destinationId"`
	DiscountBps   int64  `json:"discountBps"` // off the destination's posted price
	Kg            int64  `json:"kg"`
}

// StandingView is a stored standing order.
type StandingView struct {
	StandingOrder
	Account   string `json:"account"`
	CreatedMs int64  `json:"createdMs"`
	Simulated bool   `json:"simulated"`
}

func (s *Service) standingOrders(ctx context.Context, where string, args ...any) ([]StandingView, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT account, data, created_ms FROM rescue_standing_orders WHERE `+where+` ORDER BY seq DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StandingView{}
	for rows.Next() {
		var v StandingView
		var b []byte
		if err := rows.Scan(&v.Account, &b, &v.CreatedMs); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &v.StandingOrder); err != nil {
			return nil, err
		}
		v.Simulated = true
		out = append(out, v)
	}
	return out, rows.Err()
}

// PlaceStanding stores a standing order for a destination the buyer's account acts for.
func (s *Service) PlaceStanding(ctx context.Context, buyer string, in StandingInput) (StandingView, error) {
	if in.Kg <= 0 || in.Kg > 1_000_000_000 {
		return StandingView{}, invalid("kg must be between 1 and 1,000,000,000")
	}
	if in.DiscountBps < 0 || in.DiscountBps >= 10000 {
		return StandingView{}, invalid("discountBps must be between 0 and 9999")
	}
	ds, err := s.Destinations(ctx)
	if err != nil {
		return StandingView{}, err
	}
	var dest *Destination
	for i := range ds {
		if ds[i].ID == in.DestinationID {
			dest = &ds[i]
		}
	}
	if dest == nil || dest.Account != buyer {
		return StandingView{}, invalid("destinationId must be a destination your account acts for")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return StandingView{}, err
	}
	defer tx.Rollback()
	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT nextval(pg_get_serial_sequence('rescue_standing_orders', 'seq'))`).Scan(&seq); err != nil {
		return StandingView{}, err
	}
	now := s.now()
	so := StandingOrder{ID: fmt.Sprintf("so-%d", seq), Buyer: *dest, DiscountBps: in.DiscountBps, RemainingKg: in.Kg, Active: true}
	b, _ := json.Marshal(so)
	if _, err := tx.ExecContext(ctx, `INSERT INTO rescue_standing_orders (seq, id, account, data, created_ms) VALUES ($1,$2,$3,$4,$5)`,
		seq, so.ID, buyer, b, now.UnixMilli()); err != nil {
		return StandingView{}, err
	}
	if err := s.event(ctx, tx, buyer, "standing_placed", "", so); err != nil {
		return StandingView{}, err
	}
	if err := tx.Commit(); err != nil {
		return StandingView{}, err
	}
	return StandingView{StandingOrder: so, Account: buyer, CreatedMs: now.UnixMilli(), Simulated: true}, nil
}

// MyStanding lists the buyer's standing orders.
func (s *Service) MyStanding(ctx context.Context, buyer string) ([]StandingView, error) {
	return s.standingOrders(ctx, `account = $1`, buyer)
}

// CancelStanding switches the buyer's standing order off.
func (s *Service) CancelStanding(ctx context.Context, buyer, id string) (StandingView, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return StandingView{}, err
	}
	defer tx.Rollback()
	v, err := s.lockStanding(ctx, tx, id)
	if err != nil {
		return StandingView{}, err
	}
	if v.Account != buyer {
		return StandingView{}, ErrNotFound
	}
	if !v.Active {
		return StandingView{}, ErrState
	}
	v.Active = false
	if err := s.saveStanding(ctx, tx, v.StandingOrder); err != nil {
		return StandingView{}, err
	}
	if err := s.event(ctx, tx, buyer, "standing_cancelled", "", struct {
		ID string `json:"id"`
	}{id}); err != nil {
		return StandingView{}, err
	}
	return v, tx.Commit()
}

func (s *Service) lockStanding(ctx context.Context, tx *sql.Tx, id string) (StandingView, error) {
	var v StandingView
	var b []byte
	err := tx.QueryRowContext(ctx, `SELECT account, data, created_ms FROM rescue_standing_orders WHERE id = $1 FOR UPDATE`, id).Scan(&v.Account, &b, &v.CreatedMs)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	v.Simulated = true
	return v, json.Unmarshal(b, &v.StandingOrder)
}

func (s *Service) saveStanding(ctx context.Context, tx *sql.Tx, so StandingOrder) error {
	b, _ := json.Marshal(so)
	_, err := tx.ExecContext(ctx, `UPDATE rescue_standing_orders SET data = $2 WHERE id = $1`, so.ID, b)
	return err
}

// SellInput is a farmer selling to a standing order.
type SellInput struct {
	DestID string `json:"destId"` // standing:<order id>, as listed in the lot's options
	Kg     int64  `json:"kg"`     // 0 = as much as the order and the lot allow
}

// SellToStanding sells the owner's lot to a standing order at once: the buyer accepted in advance,
// so there is no offer round. The price and route are the lot's current option for that order.
func (s *Service) SellToStanding(ctx context.Context, owner, lotID string, in SellInput) (Deal, error) {
	soID, ok := strings.CutPrefix(in.DestID, "standing:")
	if !ok {
		return Deal{}, invalid("destId must be a standing order (standing:<id>)")
	}
	val, err := s.Options(ctx, owner, lotID)
	if err != nil {
		return Deal{}, err
	}
	var opt *Option
	for i := range val.Options {
		if val.Options[i].DestID == in.DestID {
			opt = &val.Options[i]
		}
	}
	if opt == nil {
		return Deal{}, invalid("that standing order cannot take this lot (see the lot's options)")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Deal{}, err
	}
	defer tx.Rollback()
	so, err := s.lockStanding(ctx, tx, soID)
	if err != nil {
		return Deal{}, err
	}
	lot, err := s.lockLot(ctx, tx, lotID)
	if err != nil {
		return Deal{}, err
	}
	if lot.Owner != owner {
		return Deal{}, ErrNotFound
	}
	if so.Account == owner {
		return Deal{}, invalid("you cannot sell to your own standing order")
	}
	if lot.Status != LotOpen || !so.Active || so.RemainingKg <= 0 {
		return Deal{}, ErrState
	}
	kg := in.Kg
	if kg == 0 {
		kg = min(lot.Kg, so.RemainingKg)
	}
	if kg <= 0 || kg > lot.Kg || kg > so.RemainingKg {
		return Deal{}, invalid("kg must be at most the %d kg left on the lot and the %d kg left on the order", lot.Kg, so.RemainingKg)
	}
	so.RemainingKg -= kg
	if so.RemainingKg == 0 {
		so.Active = false
	}
	if err := s.saveStanding(ctx, tx, so.StandingOrder); err != nil {
		return Deal{}, err
	}
	d, err := s.sell(ctx, tx, lot, so.ID, so.Account, kg, opt.PriceCentsPerT, opt.Quote, "simulated carrier")
	if err != nil {
		return Deal{}, err
	}
	return d, tx.Commit()
}

const shipCols = `id, lot_id, source, farmer, buyer, kg, price_cents_t, data, created_ms, escrow, trace`

func scanShipment(r scanner) (ShipmentView, error) {
	var v ShipmentView
	var b, e, tr []byte
	if err := r.Scan(&v.ID, &v.LotID, &v.Source, &v.Farmer, &v.Buyer, &v.Kg, &v.PriceCentsPerT, &b, &v.CreatedMs, &e, &tr); err != nil {
		return v, err
	}
	if err := json.Unmarshal(tr, &v.Trace); err != nil {
		return v, err
	}
	if err := json.Unmarshal(e, &v.Escrow); err != nil {
		return v, err
	}
	if v.Escrow.State == "" { // shipment booked before escrows existed
		v.Escrow = newEscrow(v.Kg, v.PriceCentsPerT, "", escrow.DefaultFeePolicy, time.Time{})
	}
	return v, json.Unmarshal(b, &v.Shipment)
}

// Shipments lists the shipments the account sells or buys, newest first.
func (s *Service) Shipments(ctx context.Context, account string) ([]ShipmentView, error) {
	return s.shipmentsWhere(ctx, `farmer = $1 OR buyer = $1 ORDER BY seq DESC LIMIT 200`, account)
}

// AdvanceShipment records a carrier milestone for the operator (booked → goods_in_transit →
// arrived, or cancelled) until the tracking connectors do it (logistics/connect.Apply). The buyer
// records the arrival inspection with Inspect. A cancelled shipment refunds its escrow.
func (s *Service) AdvanceShipment(ctx context.Context, operator, id, to, note string) (ShipmentView, error) {
	if err := text("note", note, 200, false); err != nil {
		return ShipmentView{}, err
	}
	if to == logistics.Inspected {
		return ShipmentView{}, invalid("only the buyer records the inspection")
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
	now := s.now()
	if err := v.Advance(to, note, now); err != nil {
		return ShipmentView{}, fmt.Errorf("%w: %v", ErrState, err)
	}
	if to == logistics.Cancelled && v.Escrow.State == EscrowHeld {
		// Cancellation refunds everything held, with no platform fee.
		v.Escrow.price(s.fees(), now)
		if err := v.Escrow.pay(escrow.PayoutRefund, v.Escrow.left(), v.Farmer, v.Buyer, "shipment cancelled", now); err != nil {
			return ShipmentView{}, err
		}
		v.Escrow.State, v.Escrow.Resolution = EscrowRefunded, "shipment cancelled"
	}
	if err := s.saveShipment(ctx, tx, v); err != nil {
		return ShipmentView{}, err
	}
	if err := s.event(ctx, tx, operator, "shipment_"+to, v.LotID, struct {
		ID   string `json:"id"`
		Note string `json:"note,omitempty"`
	}{id, note}); err != nil {
		return ShipmentView{}, err
	}
	return v, tx.Commit()
}

// MyDestinations lists the active destinations the account acts for (where it may place standing
// orders and accept offers).
func (s *Service) MyDestinations(ctx context.Context, account string) ([]Destination, error) {
	ds, err := s.Destinations(ctx)
	if err != nil {
		return nil, err
	}
	out := []Destination{}
	for _, d := range ds {
		if d.Account == account {
			out = append(out, d)
		}
	}
	return out, nil
}
