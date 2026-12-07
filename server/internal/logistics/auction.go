package logistics

import (
	"errors"
	"sort"
)

// PartnerRecord is a carrier's or forwarder's delivery history.
type PartnerRecord struct {
	Shipments    int64
	OnTime       int64
	TempBreaches int64 // shipments with at least one breach
	Claims       int64 // shipments with a damage or loss claim
}

// Score rates a partner 0–1000 (blueprint §3 module 8). A partner with no history starts at 700 so
// that newcomers can win but do not outrank proven partners.
func (r PartnerRecord) Score() int64 {
	if r.Shipments <= 0 {
		return 700
	}
	s := 1000 * r.OnTime / r.Shipments
	s -= 2000 * r.TempBreaches / r.Shipments
	s -= 3000 * r.Claims / r.Shipments
	return max(0, min(1000, s))
}

// Bid is a carrier's price for a consolidated load on a lane and date.
type Bid struct {
	Carrier      string `json:"carrier"`
	CentsPerLoad int64  `json:"cents_per_load"`
	PickupDay    int64  `json:"pickup_day"` // days from now
}

// AuctionResult is the winning bid with its score-adjusted price.
type AuctionResult struct {
	Winner         Bid   `json:"winner"`
	Score          int64 `json:"score"`
	EffectiveCents int64 `json:"effective_cents"`
}

// ErrNoBid means no bid met the ceiling and the pick-up deadline.
var ErrNoBid = errors.New("logistics: no acceptable bid")

// ReverseAuction picks the carrier for a consolidated load (blueprint §2: Union Pacific-style
// capacity marketplace). Bids above ceilingCents or picking up after latestPickupDay are ignored.
// The winner has the lowest effective price: the bid plus a penalty of up to 50% for a weak score,
// so a reliable carrier can win with a slightly higher bid. Ties go to the earlier pick-up, then
// the carrier name.
func ReverseAuction(bids []Bid, records map[string]PartnerRecord, ceilingCents, latestPickupDay int64) (AuctionResult, error) {
	var ok []AuctionResult
	for _, b := range bids {
		if b.CentsPerLoad <= 0 || (ceilingCents > 0 && b.CentsPerLoad > ceilingCents) || b.PickupDay > latestPickupDay {
			continue
		}
		sc := records[b.Carrier].Score()
		ok = append(ok, AuctionResult{Winner: b, Score: sc, EffectiveCents: b.CentsPerLoad + b.CentsPerLoad*(1000-sc)/2000})
	}
	if len(ok) == 0 {
		return AuctionResult{}, ErrNoBid
	}
	sort.Slice(ok, func(i, j int) bool {
		a, b := ok[i], ok[j]
		if a.EffectiveCents != b.EffectiveCents {
			return a.EffectiveCents < b.EffectiveCents
		}
		if a.Winner.PickupDay != b.Winner.PickupDay {
			return a.Winner.PickupDay < b.Winner.PickupDay
		}
		return a.Winner.Carrier < b.Winner.Carrier
	})
	return ok[0], nil
}

// SimulatedBids returns deterministic simulated carrier bids around an estimate (±15%), for
// simulation mode before real carriers join.
func SimulatedBids(estimateCents int64, n int, seed uint64) []Bid {
	out := make([]Bid, 0, n)
	x := seed | 1
	for i := 0; i < n; i++ {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		dev := int64(x%301) - 150 // −150‰ … +150‰
		out = append(out, Bid{Carrier: "sim-carrier-" + string(rune('a'+i%26)),
			CentsPerLoad: estimateCents + estimateCents*dev/1000, PickupDay: int64(x>>32) % 4})
	}
	return out
}
