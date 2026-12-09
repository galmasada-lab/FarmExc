package escrow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Action types.
const (
	ActFund           = "fund"
	ActMilestone      = "milestone"
	ActPartialRelease = "partial_release" // pay the seller part of the goods amount; the rest stays held
	ActRelease        = "release"         // pay the seller everything still held
	ActRefund         = "refund"          // agreed refund of everything still held
	ActDispute        = "dispute"
	ActResolve        = "resolve" // outcome release | refund | settle
	ActCancel         = "cancel"
)

// Resolve outcomes.
const (
	OutcomeRelease = "release"
	OutcomeRefund  = "refund"
	OutcomeSettle  = "settle" // compromise: AmountMinor of the goods to the seller, the rest refunded
)

// Built-in milestones. Any other milestone name is custom: it is recorded without changing the
// status, and Terms.RequiredMilestones must all have passed before release.
const (
	MilestoneShipped    = "shipped"    // funded → in_transit
	MilestoneDelivered  = "delivered"  // funded | in_transit → in_inspection (window starts)
	MilestoneInspection = "inspection" // in_inspection → approved (passed) | disputed (failed)
)

func builtinMilestone(k string) bool {
	return k == MilestoneShipped || k == MilestoneDelivered || k == MilestoneInspection
}

// Sources of a change, kept in the audit log.
const (
	SourceAPI     = "api"
	SourceWebhook = "webhook"
	SourceSystem  = "system"
)

// Action is one requested change, from the API, a provider webhook or the system.
type Action struct {
	Type   string
	Actor  string
	Source string
	// fund
	FundingRef string
	// AmountMinor is, for fund, the amount received (0 = the full BuyerPaysMinor); for
	// partial_release and a settle resolution, the goods amount paid to the seller.
	AmountMinor int64
	Currency    string
	// ProviderFeeMinor, for fund from a provider webhook, is the fee the provider reports; it
	// must match the quoted split (-1 = not reported).
	ProviderFeeMinor int64
	// milestone
	Milestone string
	Passed    bool
	Ref       string
	// dispute reason, resolve and cancel note, milestone note
	Note string
	// resolve: release | refund | settle
	Outcome string
}

// Event is one audit-log entry: every status change, milestone and payout. Events of one escrow
// form a SHA-256 hash chain (Hash covers PrevHash and the event's canonical JSON), so a changed
// or deleted entry is detectable (Verify).
type Event struct {
	DealID   string         `json:"dealId"`
	Seq      int64          `json:"seq"`
	Type     string         `json:"type"`
	From     Status         `json:"from,omitempty"`
	To       Status         `json:"to"`
	Actor    string         `json:"actor"`
	Source   string         `json:"source"`
	Note     string         `json:"note,omitempty"`
	Data     map[string]any `json:"data,omitempty"`
	AtMs     int64          `json:"atMs"`
	PrevHash string         `json:"prevHash"`
	Hash     string         `json:"-"`
}

// Seal sets the event's position in its chain and returns the canonical body that was hashed.
func (e *Event) Seal(seq int64, prev string) (body string, err error) {
	e.Seq, e.PrevHash = seq, prev
	b, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(append([]byte(prev+"|"), b...))
	e.Hash = hex.EncodeToString(sum[:])
	return string(b), nil
}

// VerifyChain checks bodies (canonical JSON, oldest first) against their stored hashes.
func VerifyChain(bodies, hashes []string) error {
	prev := ""
	for i, b := range bodies {
		sum := sha256.Sum256(append([]byte(prev+"|"), b...))
		if h := hex.EncodeToString(sum[:]); h != hashes[i] {
			return fmt.Errorf("audit chain broken at entry %d", i+1)
		}
		var e Event
		if err := json.Unmarshal([]byte(b), &e); err != nil || e.PrevHash != prev || e.Seq != int64(i+1) {
			return fmt.Errorf("audit chain broken at entry %d", i+1)
		}
		prev = hashes[i]
	}
	return nil
}

func stateErr(d *Deal, what string) error {
	return fmt.Errorf("%w: cannot %s while %s", ErrState, what, d.Status)
}

func note(field string, v string, min, max int) (string, error) {
	v, err := cleanText(field, v, max)
	if err != nil {
		return "", err
	}
	if utf8.RuneCountInString(v) < min {
		return "", invalid("%s must be %d-%d characters", field, min, max)
	}
	return v, nil
}

// apply checks a against the deal's status and terms, changes d and returns the audit event.
// It is the one status machine every provider shares.
func apply(d *Deal, a Action, now time.Time) (Event, error) {
	now = now.UTC().Truncate(time.Millisecond)
	if a.Source == "" {
		a.Source = SourceAPI
	}
	if a.Actor == "" {
		return Event{}, invalid("actor is required")
	}
	ev := Event{DealID: d.ID, Type: a.Type, From: d.Status, Actor: a.Actor, Source: a.Source, AtMs: now.UnixMilli()}
	if d.Status.Final() {
		return Event{}, stateErr(d, a.Type)
	}
	var err error
	switch a.Type {
	case ActFund:
		if d.Status != StatusPendingFunding {
			return Event{}, stateErr(d, "fund")
		}
		if a.AmountMinor != 0 && a.AmountMinor != d.Split.BuyerPaysMinor {
			return Event{}, invalid("funded amount %d does not match the %d due (partial funding is not supported)", a.AmountMinor, d.Split.BuyerPaysMinor)
		}
		if a.Currency != "" && !strings.EqualFold(a.Currency, d.Currency) {
			return Event{}, invalid("funded currency does not match %s", d.Currency)
		}
		if err := validRef("fundingRef", a.FundingRef, false); err != nil {
			return Event{}, err
		}
		if a.ProviderFeeMinor > 0 && a.ProviderFeeMinor != d.Split.ProviderFeeMinor {
			return Event{}, invalid("provider reports a fee of %d but %d was quoted; reconcile the fee settings before funding", a.ProviderFeeMinor, d.Split.ProviderFeeMinor)
		}
		d.Status, d.FundingRef, d.FundedAt = StatusFunded, a.FundingRef, &now
		d.Totals.HeldMinor = d.Split.BuyerPaysMinor
		ev.Data = map[string]any{"amountMinor": d.Split.BuyerPaysMinor, "currency": d.Currency, "fundingRef": a.FundingRef}
	case ActMilestone:
		if ev.Note, err = cleanText("note", a.Note, 240); err != nil {
			return Event{}, err
		}
		if err := validRef("ref", a.Ref, false); err != nil {
			return Event{}, err
		}
		if !tokenRe.MatchString(a.Milestone) {
			return Event{}, invalid("milestone must be lowercase letters, digits or '_'")
		}
		rec := MilestoneRecord{Kind: a.Milestone, Passed: a.Passed, Note: ev.Note, Ref: a.Ref, Actor: a.Actor, At: now}
		switch a.Milestone {
		case MilestoneShipped:
			if d.Status != StatusFunded {
				return Event{}, stateErr(d, "confirm shipment")
			}
			rec.Passed = true
			d.Status = StatusInTransit
		case MilestoneDelivered:
			if d.Status != StatusFunded && d.Status != StatusInTransit {
				return Event{}, stateErr(d, "confirm delivery")
			}
			rec.Passed = true
			by := now.Add(time.Duration(d.Terms.InspectionHours) * time.Hour)
			d.Status, d.DeliveredAt, d.InspectBy = StatusInInspection, &now, &by
		case MilestoneInspection:
			if d.Status != StatusInInspection {
				return Event{}, stateErr(d, "record an inspection")
			}
			if a.Passed {
				d.Status = StatusApproved
			} else {
				if utf8.RuneCountInString(ev.Note) < 3 {
					return Event{}, invalid("a failed inspection needs a note of 3-240 characters")
				}
				d.Status, d.Dispute = StatusDisputed, "inspection failed: "+ev.Note
			}
		default:
			switch d.Status {
			case StatusFunded, StatusInTransit, StatusInInspection, StatusApproved:
			default:
				return Event{}, stateErr(d, "confirm a milestone")
			}
			if milestonePassed(d, a.Milestone) {
				return Event{}, fmt.Errorf("%w: milestone %s is already confirmed", ErrState, a.Milestone)
			}
			rec.Passed = true // confirming a custom milestone means it is met
		}
		d.Milestones = append(d.Milestones, rec)
		ev.Data = map[string]any{"milestone": a.Milestone, "passed": rec.Passed, "ref": a.Ref}
	case ActPartialRelease:
		if ev.Note, err = cleanText("note", a.Note, 240); err != nil {
			return Event{}, err
		}
		switch d.Status {
		case StatusFunded, StatusInTransit, StatusInInspection, StatusApproved:
		default:
			return Event{}, stateErr(d, "release part of the escrow")
		}
		left := d.Split.GrossMinor - d.Totals.Done()
		if a.AmountMinor <= 0 || a.AmountMinor >= left {
			return Event{}, invalid("a partial release must be from 1 to %d (less than the %d goods amount still held; release the rest with release)", left-1, left)
		}
		if err := pay(d, &ev, PayoutRelease, a.AmountMinor, now); err != nil {
			return Event{}, err
		}
	case ActRefund:
		if ev.Note, err = note("reason", a.Note, 3, 240); err != nil {
			return Event{}, err
		}
		switch d.Status {
		case StatusFunded, StatusInTransit, StatusInInspection, StatusApproved, StatusDisputed:
		default:
			return Event{}, stateErr(d, "refund (cancel an unfunded escrow instead)")
		}
		if left := d.Split.GrossMinor - d.Totals.Done(); a.AmountMinor != 0 && a.AmountMinor != left {
			return Event{}, invalid("refund of %d does not match the %d goods amount still held", a.AmountMinor, left)
		}
		d.Resolution = "refund: " + ev.Note
		if err := closeRefund(d, &ev, now); err != nil {
			return Event{}, err
		}
	case ActRelease:
		if ev.Note, err = cleanText("note", a.Note, 240); err != nil {
			return Event{}, err
		}
		switch {
		case d.Status == StatusApproved:
		case d.Status == StatusInInspection && !d.Terms.RequireInspection:
		case d.Status == StatusInInspection && d.InspectBy != nil && !now.Before(*d.InspectBy):
			ev.Data = map[string]any{"reason": "inspection window ended without a dispute"}
		case d.Status == StatusInInspection:
			return Event{}, fmt.Errorf("%w: release needs a passed inspection or the end of the inspection window", ErrState)
		default:
			return Event{}, stateErr(d, "release")
		}
		for _, m := range d.Terms.RequiredMilestones {
			if !milestonePassed(d, m) {
				return Event{}, fmt.Errorf("%w: milestone %s is required before release", ErrState, m)
			}
		}
		if left := d.Split.GrossMinor - d.Totals.Done(); a.AmountMinor != 0 && a.AmountMinor != left {
			return Event{}, invalid("release of %d does not match the %d goods amount still held", a.AmountMinor, left)
		}
		if err := release(d, &ev, now); err != nil {
			return Event{}, err
		}
	case ActDispute:
		if ev.Note, err = note("reason", a.Note, 3, 240); err != nil {
			return Event{}, err
		}
		switch d.Status {
		case StatusFunded, StatusInTransit, StatusInInspection, StatusApproved:
		default:
			return Event{}, stateErr(d, "dispute")
		}
		d.Status, d.Dispute = StatusDisputed, ev.Note
	case ActResolve:
		if ev.Note, err = note("note", a.Note, 3, 240); err != nil {
			return Event{}, err
		}
		if d.Status != StatusDisputed {
			return Event{}, stateErr(d, "resolve")
		}
		d.Resolution = a.Outcome + ": " + ev.Note
		switch a.Outcome {
		case OutcomeRelease:
			if d.DeliveredAt == nil {
				return Event{}, fmt.Errorf("%w: release only after delivery; refund or settle instead", ErrState)
			}
			if err := release(d, &ev, now); err != nil {
				return Event{}, err
			}
		case OutcomeRefund:
			if err := closeRefund(d, &ev, now); err != nil {
				return Event{}, err
			}
		case OutcomeSettle:
			left := d.Split.GrossMinor - d.Totals.Done()
			if a.AmountMinor <= 0 || a.AmountMinor >= left {
				return Event{}, invalid("a settlement pays the seller from 1 to %d of the %d still held (use release or refund for all of it)", left-1, left)
			}
			if err := pay(d, &ev, PayoutRelease, a.AmountMinor, now); err != nil {
				return Event{}, err
			}
			if err := closeRefund(d, &ev, now); err != nil {
				return Event{}, err
			}
		default:
			return Event{}, invalid("outcome must be release, refund or settle")
		}
	case ActCancel:
		if ev.Note, err = note("reason", a.Note, 3, 240); err != nil {
			return Event{}, err
		}
		if d.Status != StatusPendingFunding {
			return Event{}, stateErr(d, "cancel (only unfunded escrows; dispute and refund a funded one)")
		}
		d.Status, d.ClosedAt = StatusCancelled, &now
	default:
		return Event{}, invalid("unknown action %q", a.Type)
	}
	d.UpdatedAt = now
	d.Version++
	ev.To = d.Status
	return ev, nil
}

// pay records one payout of goods (release to the seller or refund to the buyer) on the deal and
// in the event. The seller and buyer lines carry the account names.
func pay(d *Deal, ev *Event, kind string, goods int64, now time.Time) error {
	p, err := PayoutFor(d.Split, kind, d.Totals.Done(), goods)
	if err != nil {
		return err
	}
	if d.Totals.HeldMinor == 0 && d.Totals.Done() == 0 && d.FundedAt != nil {
		d.Totals.HeldMinor = d.Split.BuyerPaysMinor // escrow funded before balances were kept
	}
	for i := range p.Lines {
		switch p.Lines[i].Party {
		case "seller":
			p.Lines[i].Party = d.Seller
		case "buyer":
			p.Lines[i].Party = d.Buyer
		}
	}
	p.AtMs, p.Note = now.UnixMilli(), ev.Note
	d.Payouts = append(d.Payouts, p)
	d.Totals.Add(p)
	if ev.Data == nil {
		ev.Data = map[string]any{}
	}
	list, _ := ev.Data["payouts"].([]Payout)
	ev.Data["payouts"] = append(list, p)
	ev.Data["currency"] = d.Currency
	return nil
}

// release pays the seller everything still held and closes the deal as released.
func release(d *Deal, ev *Event, now time.Time) error {
	if err := pay(d, ev, PayoutRelease, d.Split.GrossMinor-d.Totals.Done(), now); err != nil {
		return err
	}
	d.Status, d.ClosedAt = StatusReleased, &now
	return nil
}

// closeRefund refunds the buyer everything still held and closes the deal: refunded if the seller
// got nothing, settled if part was released before.
func closeRefund(d *Deal, ev *Event, now time.Time) error {
	if left := d.Split.GrossMinor - d.Totals.Done(); left > 0 {
		if err := pay(d, ev, PayoutRefund, left, now); err != nil {
			return err
		}
	}
	d.Status, d.ClosedAt = StatusRefunded, &now
	if d.Totals.ReleasedGoodsMinor > 0 {
		d.Status = StatusSettled
	}
	return nil
}

func milestonePassed(d *Deal, kind string) bool {
	for _, m := range d.Milestones {
		if m.Kind == kind && m.Passed {
			return true
		}
	}
	return false
}
