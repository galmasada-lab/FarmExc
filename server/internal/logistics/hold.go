package logistics

// HoldInput compares "ship now" with "hold in cold storage and sell later" (blueprint §3 module 6:
// storage is a routing option, as Lineage and Americold run it).
type HoldInput struct {
	Kg                     int64
	NetNowCentsPerT        int64 // best net value per tonne if shipped now
	ExpectedLaterCentsPerT int64 // forecast net value per tonne after the hold (before storage costs)
	HoldDays               int64
	StorageCentsPerTDay    int64 // cold-store fee per tonne per day
	LossPermillePerDay     int64 // weight/quality loss per day in storage
	RemainingDays          int64 // shelf life left now if shipped now
	ExtensionPermille      int64 // how cold storage stretches the clock: 1000 = time stands still
	MinDaysLeftAfter       int64 // shelf life that must still remain after the hold to sell
}

// HoldDecision is the result.
type HoldDecision struct {
	Hold           bool   `json:"hold"`
	NowCents       int64  `json:"now_cents"`
	LaterCents     int64  `json:"later_cents"`
	StorageCents   int64  `json:"storage_cents"`
	RemainingAfter int64  `json:"remaining_days_after"`
	Reason         string `json:"reason"`
}

// DecideHold returns hold only when holding is feasible on the clock and returns strictly more.
func DecideHold(in HoldInput) HoldDecision {
	d := HoldDecision{NowCents: in.NetNowCentsPerT * in.Kg / 1000}
	// Clock: each day held consumes (1000 − extension)/1000 of a shelf-life day.
	used := ceilDiv(in.HoldDays*(1000-in.ExtensionPermille), 1000)
	d.RemainingAfter = in.RemainingDays - used
	if d.RemainingAfter < in.MinDaysLeftAfter {
		d.Reason = "holding would leave too little shelf life to sell"
		return d
	}
	keptKg := in.Kg - in.Kg*min(1000, in.LossPermillePerDay*in.HoldDays)/1000
	d.StorageCents = in.StorageCentsPerTDay * in.HoldDays * in.Kg / 1000
	d.LaterCents = in.ExpectedLaterCentsPerT*keptKg/1000 - d.StorageCents
	if d.LaterCents > d.NowCents {
		d.Hold, d.Reason = true, "holding returns more after storage cost and losses"
	} else {
		d.Reason = "shipping now returns at least as much"
	}
	return d
}
