package escrow

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Webhook errors. Their text is safe to return to the caller.
var (
	ErrUnknownProvider = errors.New("unknown webhook provider")
	ErrSignature       = errors.New("invalid webhook signature")
	ErrWebhookOff      = errors.New("webhooks are not configured")
)

// Normalised webhook event types. Each provider adapter maps its own event names to these.
const (
	WebhookFunded           = "funded"
	WebhookShipped          = "shipped"
	WebhookDelivered        = "delivered"
	WebhookInspectionPassed = "inspection_passed"
	WebhookInspectionFailed = "inspection_failed"
	WebhookMilestone        = "milestone"
	WebhookPartialRelease   = "partially_released" // amountMinor: goods amount paid to the seller
	WebhookReleased         = "released"
	WebhookDisputed         = "disputed"
	WebhookSettled          = "settled" // amountMinor: goods amount paid to the seller, the rest refunded
	WebhookRefunded         = "refunded"
	WebhookCancelled        = "cancelled"
	// WebhookNotice is information only (e.g. a provider's payout status); it changes nothing and
	// is kept in the receipts. A Note starting with "attention:" is logged as a warning.
	WebhookNotice = "notice"
)

// WebhookEvent is a provider notification in FarmExc's terms.
type WebhookEvent struct {
	ID          string `json:"id"`   // the provider's event id (deduplication key)
	Type        string `json:"type"` // one of the Webhook* constants
	EscrowID    string `json:"escrowId,omitempty"`
	ProviderRef string `json:"providerRef,omitempty"`
	// AmountMinor is, for funded, the amount received; for partially_released and settled, the
	// goods amount paid to the seller; for released and refunded, if set, the goods amount the
	// provider paid out (it must equal what is still held).
	AmountMinor int64  `json:"amountMinor,omitempty"`
	Currency    string `json:"currency,omitempty"`
	// ProviderFeeMinor, on funded, is the fee the provider charged; it must match the quote.
	ProviderFeeMinor int64  `json:"providerFeeMinor,omitempty"`
	FundingRef       string `json:"fundingRef,omitempty"`
	Milestone        string `json:"milestone,omitempty"`
	Ref              string `json:"ref,omitempty"`
	Note             string `json:"note,omitempty"`
}

// WebhookAdapter turns one provider's webhooks into WebhookEvents. A licensed partner adds its
// own adapter (its signature scheme and event names); nothing else changes.
type WebhookAdapter interface {
	Provider() string
	// Verify authenticates the request (signature or token) before the body is parsed.
	Verify(h http.Header, body []byte, now time.Time) error
	Parse(body []byte) (WebhookEvent, error)
}

// SignatureHeader carries FarmExc-format signatures: "t=<unix seconds>,v1=<hex HMAC-SHA256 of
// "<t>.<body>">" (the scheme Stripe uses; replay window SignatureTolerance).
const SignatureHeader = "FarmExc-Signature"

// SignatureTolerance is how old (or how far in the future) a signed timestamp may be.
const SignatureTolerance = 5 * time.Minute

// Sign returns the SignatureHeader value for body at time t.
func Sign(secret []byte, t time.Time, body []byte) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	return "t=" + ts + ",v1=" + mac(secret, ts, body)
}

func mac(secret []byte, ts string, body []byte) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(ts + "."))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// HMACAdapter accepts webhooks in FarmExc's own normalised JSON (WebhookEvent) signed with
// SignatureHeader. The sandbox uses it; so can a partner that lets us choose the format.
type HMACAdapter struct {
	Name   string
	Secret []byte
}

// Provider implements WebhookAdapter.
func (a *HMACAdapter) Provider() string { return a.Name }

// Configured reports whether the webhook secret is set.
func (a *HMACAdapter) Configured() bool { return len(a.Secret) > 0 }

// Verify implements WebhookAdapter: constant-time HMAC check within SignatureTolerance.
func (a *HMACAdapter) Verify(h http.Header, body []byte, now time.Time) error {
	if len(a.Secret) == 0 {
		return ErrWebhookOff
	}
	var ts string
	var sigs []string
	for _, part := range strings.Split(h.Get(SignatureHeader), ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sigs = append(sigs, v)
		}
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || len(sigs) == 0 {
		return ErrSignature
	}
	if d := now.Sub(time.Unix(sec, 0)); d > SignatureTolerance || d < -SignatureTolerance {
		return ErrSignature
	}
	want := mac(a.Secret, ts, body)
	for _, s := range sigs {
		if hmac.Equal([]byte(s), []byte(want)) {
			return nil
		}
	}
	return ErrSignature
}

// Parse implements WebhookAdapter.
func (a *HMACAdapter) Parse(body []byte) (WebhookEvent, error) {
	var e WebhookEvent
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&e); err != nil {
		return e, invalid("webhook body is not a valid event")
	}
	return e, nil
}

// WebhookResult is what processing a webhook did.
type WebhookResult struct {
	EventID   string `json:"eventId"`
	Duplicate bool   `json:"duplicate"`
	EscrowID  string `json:"escrowId,omitempty"`
	Outcome   string `json:"outcome"` // applied | ignored: <reason> | duplicate
}

// Webhooks verifies, deduplicates and applies provider webhooks to the escrows, and records
// every one it accepted (escrow_webhooks) besides the escrow's own audit chain.
type Webhooks struct {
	Records  *Records
	Adapters map[string]WebhookAdapter
}

// Handle processes one webhook body for provider. Errors: ErrUnknownProvider, ErrWebhookOff,
// ErrSignature, ErrInvalid (bad body; the provider should not retry); any other error is
// temporary (the provider should retry, nothing was recorded).
func (w *Webhooks) Handle(ctx context.Context, provider string, h http.Header, body []byte) (WebhookResult, error) {
	a, ok := w.Adapters[provider]
	if !ok {
		return WebhookResult{}, ErrUnknownProvider
	}
	r := w.Records
	now := r.now()
	if err := a.Verify(h, body, now); err != nil {
		r.log().Warn("escrow webhook rejected", "provider", provider, "err", err)
		return WebhookResult{}, err
	}
	ev, err := a.Parse(body)
	if err != nil {
		return WebhookResult{}, err
	}
	if err := validRef("id", ev.ID, true); err != nil {
		return WebhookResult{}, err
	}
	res := WebhookResult{EventID: ev.ID}
	if seen, err := r.Store.WebhookSeen(ctx, provider, ev.ID); err != nil {
		return WebhookResult{}, err
	} else if seen {
		res.Duplicate, res.Outcome = true, "duplicate"
		return res, nil
	}
	outcome := "applied"
	d, err := w.find(ctx, provider, ev)
	switch {
	case errors.Is(err, ErrNotFound):
		outcome = "ignored: unknown escrow"
	case err != nil:
		return WebhookResult{}, err
	case ev.Type == WebhookNotice:
		res.EscrowID = d.ID
		outcome = "notice: " + oneLine(ev.Note, 200)
	default:
		res.EscrowID = d.ID
		act, aerr := toAction(provider, ev)
		if aerr == nil {
			_, aerr = r.Apply(ctx, d.ID, act)
		}
		switch {
		case aerr == nil:
		case errors.Is(aerr, ErrState), errors.Is(aerr, ErrInvalid):
			// The provider and our records disagree: keep the receipt, flag it for the operator.
			outcome = "ignored: " + aerr.Error()
		default:
			return WebhookResult{}, aerr
		}
	}
	sum := sha256.Sum256(body)
	fresh, err := r.Store.RecordWebhook(ctx, WebhookRecord{Provider: provider, EventID: ev.ID, Type: ev.Type, DealID: res.EscrowID,
		Outcome: outcome, BodySHA256: hex.EncodeToString(sum[:]), AtMs: now.UnixMilli()})
	if err != nil {
		return WebhookResult{}, err
	}
	if !fresh {
		res.Duplicate, res.Outcome = true, "duplicate"
		return res, nil
	}
	level := slog.LevelInfo
	if outcome != "applied" && (ev.Type != WebhookNotice || strings.HasPrefix(ev.Note, "attention")) {
		level = slog.LevelWarn
	}
	r.log().Log(ctx, level, "escrow webhook", "provider", provider, "event", ev.ID, "type", ev.Type, "escrow", res.EscrowID, "outcome", outcome)
	res.Outcome = outcome
	return res, nil
}

func (w *Webhooks) find(ctx context.Context, provider string, ev WebhookEvent) (Deal, error) {
	if ev.EscrowID != "" {
		d, err := w.Records.Store.Get(ctx, ev.EscrowID)
		if err == nil && d.Provider != provider {
			return Deal{}, ErrNotFound
		}
		return d, err
	}
	if ev.ProviderRef != "" {
		return w.Records.Store.ByProviderRef(ctx, provider, ev.ProviderRef)
	}
	return Deal{}, ErrNotFound
}

func toAction(provider string, ev WebhookEvent) (Action, error) {
	a := Action{Actor: "provider:" + provider, Source: SourceWebhook, Note: ev.Note, Ref: ev.Ref}
	switch ev.Type {
	case WebhookFunded:
		a.Type, a.FundingRef, a.AmountMinor, a.Currency, a.ProviderFeeMinor = ActFund, ev.FundingRef, ev.AmountMinor, ev.Currency, ev.ProviderFeeMinor
	case WebhookShipped:
		a.Type, a.Milestone = ActMilestone, MilestoneShipped
	case WebhookDelivered:
		a.Type, a.Milestone = ActMilestone, MilestoneDelivered
	case WebhookInspectionPassed, WebhookInspectionFailed:
		a.Type, a.Milestone, a.Passed = ActMilestone, MilestoneInspection, ev.Type == WebhookInspectionPassed
	case WebhookMilestone:
		if builtinMilestone(ev.Milestone) {
			return a, invalid("use the %s event type", ev.Milestone)
		}
		a.Type, a.Milestone, a.Passed = ActMilestone, ev.Milestone, true
	case WebhookPartialRelease:
		a.Type, a.AmountMinor = ActPartialRelease, ev.AmountMinor
	case WebhookReleased:
		a.Type, a.AmountMinor = ActRelease, ev.AmountMinor
	case WebhookSettled:
		a.Type, a.Outcome, a.AmountMinor = ActResolve, OutcomeSettle, ev.AmountMinor
		if a.Note == "" {
			a.Note = "settled by provider"
		}
	case WebhookDisputed:
		a.Type = ActDispute
	case WebhookRefunded:
		a.Type, a.AmountMinor = ActRefund, ev.AmountMinor
		if a.Note == "" {
			a.Note = "refunded by provider"
		}
	case WebhookCancelled:
		a.Type = ActCancel
		if a.Note == "" {
			a.Note = "cancelled by provider"
		}
	default:
		return a, invalid("unknown webhook event type %q", ev.Type)
	}
	if a.Type == ActDispute && a.Note == "" {
		a.Note = "dispute opened at provider"
	}
	return a, nil
}

// String describes the result for logs.
func (r WebhookResult) String() string {
	return fmt.Sprintf("%s %s %s", r.EventID, r.EscrowID, r.Outcome)
}
