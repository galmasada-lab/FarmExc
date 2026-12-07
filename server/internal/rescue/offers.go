package rescue

import (
	"errors"
	"sort"
	"time"
)

// Fast-sale mechanisms (§3 layer 4). All are simulated in simulation mode (D1): nothing here
// moves goods or money; an accepted offer becomes a spot deal through the exchange's escrow.
// No agent ever accepts on a party's behalf: every accept is called by that party.

// Offer states.
const (
	OfferOpen      = "open"
	OfferAccepted  = "accepted"
	OfferExpired   = "expired"
	OfferWithdrawn = "withdrawn" // another buyer accepted first
)

// Errors.
var (
	ErrOfferClosed = errors.New("rescue: offer is no longer open")
	ErrNotOffered  = errors.New("rescue: this buyer was not offered the lot")
	ErrBelowFloor  = errors.New("rescue: price is below the farmer's floor")
)

// InstantOffer sends one lot (or part) to the top-ranked buyers at once: first to accept wins,
// before the timer runs out.
type InstantOffer struct {
	ID        string           `json:"id"`
	LotID     string           `json:"lot_id"`
	Kg        int64            `json:"kg"`
	Prices    map[string]int64 `json:"prices"` // buyer destination id → offered delivered price per tonne
	ExpiresAt time.Time        `json:"expires_at"`
	State     string           `json:"state"`
	Winner    string           `json:"winner,omitempty"`
	Simulated bool             `json:"simulated"`
}

// NewInstantOffer offers kg of a lot to the top n options (excluding the fallback) at their
// valued prices, open for ttl.
func NewInstantOffer(id string, opts []Option, kg int64, n int, now time.Time, ttl time.Duration) *InstantOffer {
	o := &InstantOffer{ID: id, Kg: kg, Prices: map[string]int64{}, ExpiresAt: now.Add(ttl), State: OfferOpen, Simulated: true}
	for _, op := range opts {
		if len(o.Prices) == n {
			break
		}
		if op.Fallback {
			continue
		}
		o.LotID = op.LotID
		o.Prices[op.DestID] = op.PriceCentsPerT
	}
	return o
}

// Accept records the buyer's acceptance; the first valid one wins.
func (o *InstantOffer) Accept(buyer string, now time.Time) error {
	o.Tick(now)
	if o.State != OfferOpen {
		return ErrOfferClosed
	}
	if _, ok := o.Prices[buyer]; !ok {
		return ErrNotOffered
	}
	o.State, o.Winner = OfferAccepted, buyer
	return nil
}

// Tick expires the offer once its timer has run out.
func (o *InstantOffer) Tick(now time.Time) {
	if o.State == OfferOpen && !now.Before(o.ExpiresAt) {
		o.State = OfferExpired
	}
}

// ClockAuction is a descending (Dutch) auction: the price steps down from Start towards the
// farmer's Floor as the shelf-life clock runs; the first bid at the current price buys the lot.
// At the floor it stops: it never sells below the floor, and if nobody bids by End the lot goes
// back to the optimiser's fallback rungs.
type ClockAuction struct {
	ID         string        `json:"id"`
	LotID      string        `json:"lot_id"`
	Kg         int64         `json:"kg"`
	StartCents int64         `json:"start_cents_per_t"`
	FloorCents int64         `json:"floor_cents_per_t"`
	Begin      time.Time     `json:"begin"`
	End        time.Time     `json:"end"`
	Step       time.Duration `json:"step"`
	State      string        `json:"state"`
	Winner     string        `json:"winner,omitempty"`
	SoldCents  int64         `json:"sold_cents_per_t,omitempty"`
	Simulated  bool          `json:"simulated"`
}

// NewClockAuction starts an auction.
func NewClockAuction(id, lotID string, kg, start, floor int64, begin, end time.Time, step time.Duration) *ClockAuction {
	return &ClockAuction{ID: id, LotID: lotID, Kg: kg, StartCents: start, FloorCents: min(start, floor),
		Begin: begin, End: end, Step: step, State: OfferOpen, Simulated: true}
}

// PriceAt is the current price: it falls in equal steps from Start at Begin to Floor at End.
func (a *ClockAuction) PriceAt(now time.Time) int64 {
	if !now.After(a.Begin) {
		return a.StartCents
	}
	if !now.Before(a.End) || a.Step <= 0 {
		return a.FloorCents
	}
	steps := int64(a.End.Sub(a.Begin) / a.Step)
	if steps <= 0 {
		return a.FloorCents
	}
	done := int64(now.Sub(a.Begin) / a.Step)
	return a.StartCents - (a.StartCents-a.FloorCents)*done/steps
}

// Bid buys the lot at the current price.
func (a *ClockAuction) Bid(buyer string, now time.Time) (int64, error) {
	if a.State != OfferOpen {
		return 0, ErrOfferClosed
	}
	if !now.Before(a.End) {
		a.State = OfferExpired
		return 0, ErrOfferClosed
	}
	p := a.PriceAt(now)
	if p < a.FloorCents {
		return 0, ErrBelowFloor
	}
	a.State, a.Winner, a.SoldCents = OfferAccepted, buyer, p
	return p, nil
}

// StandingOrder is a buyer's pre-commitment to take a product whenever surplus appears, at a
// formula price (reference price less a discount), for instant matching with no negotiation.
type StandingOrder struct {
	ID          string      `json:"id"`
	Buyer       Destination `json:"buyer"` // where, which pathway, grades; price comes from the formula
	DiscountBps int64       `json:"discount_bps"`
	RemainingKg int64       `json:"remaining_kg"`
	Active      bool        `json:"active"`
}

// Destination turns the standing order into a destination for the optimiser at today's
// reference price (e.g. the product's spot price on FarmExc or a public wholesale price).
func (s StandingOrder) Destination(refCentsPerT int64) (Destination, bool) {
	if !s.Active || s.RemainingKg <= 0 {
		return Destination{}, false
	}
	d := s.Buyer
	d.ID = "standing:" + s.ID
	d.PriceCentsPerT = refCentsPerT - pct(refCentsPerT, s.DiscountBps)
	d.CapacityKg = s.RemainingKg
	d.Simulated = true
	return d, true
}

// Fill records kg taken against standing orders after a plan is accepted.
func Fill(orders []StandingOrder, plan *Plan) []StandingOrder {
	out := append([]StandingOrder(nil), orders...)
	idx := map[string]int{}
	for i, s := range out {
		idx["standing:"+s.ID] = i
	}
	for _, a := range plan.Assignments {
		if i, ok := idx[a.DestID]; ok {
			out[i].RemainingKg -= a.Kg
			if out[i].RemainingKg <= 0 {
				out[i].RemainingKg, out[i].Active = 0, false
			}
		}
	}
	return out
}

// Splits groups a plan's assignments per lot: lots sold to several destinations (split lots).
func Splits(p *Plan) map[string][]Assignment {
	out := map[string][]Assignment{}
	for _, a := range p.Assignments {
		out[a.LotID] = append(out[a.LotID], a)
	}
	for k := range out {
		sort.SliceStable(out[k], func(i, j int) bool { return out[k][i].Kind < out[k][j].Kind })
	}
	return out
}
