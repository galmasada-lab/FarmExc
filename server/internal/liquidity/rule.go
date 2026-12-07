package liquidity

import (
	"fmt"
	"time"
)

// Book states (D11). Every product is listed from day one for data, surplus matching and spot
// deals; its continuous order book is shown as a live market only in StateLive.
const (
	StateBuilding = "building" // orders are taken, but the book is shown as building, not as a live market
	StateLive     = "live"
)

// Operator modes.
const (
	ModeAuto   = "auto"   // the rule decides
	ModeOpen   = "open"   // forced live
	ModeClosed = "closed" // forced building
)

// Rule is the automatic order-book opening rule. Counts are real participants only (no simulated
// market makers), over the trailing Window.
type Rule struct {
	OpenParticipants  int64 // open when at least this many accounts trade or quote...
	OpenDeals         int64 // ...and at least this many deals were matched
	CloseParticipants int64 // a live book goes back to building below this many participants...
	MinLiveDays       int64 // ...but only after being live this long (no flapping)
}

// DefaultRule: five real participants and three real deals in a week open a book; a live book
// with fewer than two participants after a week goes back to building. Values follow the lessons
// in docs/research/lessons-from-failures.md (thin books kill credibility) and are reviewed on the
// liquidity dashboard.
var DefaultRule = Rule{OpenParticipants: 5, OpenDeals: 3, CloseParticipants: 2, MinLiveDays: 7}

// Decide returns the next automatic state and why.
func (r Rule) Decide(state string, since time.Time, m Metrics, now time.Time) (string, string) {
	switch state {
	case StateLive:
		if m.Participants < r.CloseParticipants && now.Sub(since) >= time.Duration(r.MinLiveDays)*24*time.Hour {
			return StateBuilding, fmt.Sprintf("%d participants in 7 days, below %d", m.Participants, r.CloseParticipants)
		}
		return StateLive, ""
	default:
		if m.Participants >= r.OpenParticipants && m.Deals >= r.OpenDeals {
			return StateLive, fmt.Sprintf("%d participants and %d deals in 7 days", m.Participants, m.Deals)
		}
		return StateBuilding, ""
	}
}

// Effective is the state shown to the public for a product's mode and automatic state.
func Effective(mode, state string) string {
	switch mode {
	case ModeOpen:
		return StateLive
	case ModeClosed:
		return StateBuilding
	}
	if state == StateLive {
		return StateLive
	}
	return StateBuilding
}
