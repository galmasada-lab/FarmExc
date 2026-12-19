package rescue

import "time"

// Live & Freshness. In No Harvest Wasted every hour counts, so every live surplus record carries
// when its seller last confirmed it, how old that confirmation is, the window it can still be
// sold in and when it expires. Only a lot that is both within its window and recently confirmed
// is shown as fresh produce available to trade now; everything else is labelled and kept apart.
//
// Live trading data (lots, offers, exchange listings) and reference data (FAOSTAT history,
// official prices) never share a list: reference records carry Kind "reference" and are served
// by their own endpoints.

// Freshness statuses.
const (
	FreshLive     = "live"     // confirmed, plenty of window left
	FreshUrgent   = "urgent"   // a quarter of the window or a week left, whichever is longer
	FreshExpiring = "expiring" // 48 hours or less left
	FreshExpired  = "expired"  // window over: goes to its fallback, never shown as fresh
	FreshStale    = "stale"    // not confirmed by its seller within ConfirmEvery: not tradable until confirmed
)

// Data kinds: every record says which side of the line it is on.
const (
	DataLive      = "live"      // supply or demand reported on FarmExc now
	DataReference = "reference" // reports, research and history: never tradable
)

// Freshness is the live state of one surplus record at a moment.
type Freshness struct {
	Status   string `json:"status"`
	Tradable bool   `json:"tradable"` // fresh and confirmed: may be offered, shared and bought now
	// UpdatedMs is when the seller last reported or confirmed the lot (the live timestamp).
	UpdatedMs  int64 `json:"updatedMs"`
	AgeMinutes int64 `json:"ageMinutes"` // age of that confirmation
	// ConfirmEveryHours is how often the seller must confirm the lot is still there (by product
	// perishability); StaleAtMs is when it turns stale without a confirmation.
	ConfirmEveryHours int64 `json:"confirmEveryHours"`
	StaleAtMs         int64 `json:"staleAtMs"`
	// ExpiresAtMs is the end of the sale window: shelf life at the lot's storage from harvest
	// (cold chain kept), capped by the seller's sell-by date. TTL is the time left to it.
	ExpiresAtMs int64 `json:"expiresAtMs"`
	HoursLeft   int64 `json:"hoursLeft"`
	WindowDays  int64 `json:"windowDays"` // the whole window, harvest to expiry
	AsOfMs      int64 `json:"asOfMs"`
}

// ConfirmEvery is how long a seller's report stays live without a fresh confirmation: a day for
// produce that keeps two weeks or less at ambient temperature, three days up to three months, a
// week for durable goods.
func ConfirmEvery(p Product) time.Duration {
	switch a := p.ShelfDays[Ambient]; {
	case a <= 14:
		return 24 * time.Hour
	case a <= 90:
		return 72 * time.Hour
	default:
		return 7 * 24 * time.Hour
	}
}

// Expiry is the end of a lot's sale window (zero if the product is unknown).
func (e Env) Expiry(l Lot) time.Time {
	p, ok := e.Catalog[l.Product]
	if !ok {
		return time.Time{}
	}
	end := l.HarvestedAt.AddDate(0, 0, int(p.ShelfDays[l.Storage]))
	if !l.SellBy.IsZero() && l.SellBy.Before(end) {
		end = l.SellBy
	}
	return end
}

// Freshness returns a lot's live state at e.Now. updated is the seller's last report or
// confirmation; zero means never (stale).
func (e Env) Freshness(l Lot, updated time.Time) Freshness {
	p := e.Catalog[l.Product]
	end := e.Expiry(l)
	every := ConfirmEvery(p)
	f := Freshness{UpdatedMs: updated.UnixMilli(), ConfirmEveryHours: int64(every / time.Hour), ExpiresAtMs: end.UnixMilli(), AsOfMs: e.Now.UnixMilli()}
	if updated.IsZero() {
		f.UpdatedMs = 0
	} else {
		f.AgeMinutes = max(0, int64(e.Now.Sub(updated)/time.Minute))
		f.StaleAtMs = updated.Add(every).UnixMilli()
	}
	left := end.Sub(e.Now)
	f.HoursLeft = max(0, int64(left/time.Hour))
	window := end.Sub(l.HarvestedAt)
	f.WindowDays = max(0, int64(window/(24*time.Hour)))
	switch {
	case left <= 0:
		f.Status = FreshExpired
	case updated.IsZero() || !e.Now.Before(updated.Add(every)):
		f.Status = FreshStale
	case left <= 48*time.Hour:
		f.Status = FreshExpiring
	case left <= max(window/4, 7*24*time.Hour):
		f.Status = FreshUrgent
	default:
		f.Status = FreshLive
	}
	f.Tradable = f.Status == FreshLive || f.Status == FreshUrgent || f.Status == FreshExpiring
	return f
}
