// Package escrow is FarmExc's payment and escrow provider layer (ARCHITECTURE.md §6a).
//
// One Provider interface covers the life of a deal escrow: create, mark funded, confirm a
// milestone (shipment, delivery, quality inspection or a custom one such as a phytosanitary
// certificate), release, dispute, resolve and status. Every implementation keeps its records in
// the same Store through Records, so the deal model, the status machine (machine.go), the fee
// split (fees.go) and the audit log (one hash-chained event per change) are the same whoever
// holds the money.
//
// Two providers ship. Sandbox (the default) holds no money and needs no external account; it
// moves the escrow through the same states a licensed partner would and computes the payout to
// the seller and the platform fee, for development, tests and the simulation (D1). Tazapay
// (tazapay.go, the owner's choice of partner) is off unless configured, uses Tazapay's sandbox
// unless set to production, and production needs the owner's real-money approval. Other partners
// plug in the same way: a Provider plus a WebhookAdapter (webhook.go), without changes to Deal.
//
// Amounts are integers in the currency's minor unit (cents for USD); no floats.
package escrow

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Status is where an escrow is in its life.
type Status string

// Statuses. Happy path: pending_funding → funded → in_transit → in_inspection → approved →
// released. See machine.go for every allowed move.
const (
	StatusPendingFunding Status = "pending_funding" // created, waiting for the buyer's money
	StatusFunded         Status = "funded"          // money held by the provider
	StatusInTransit      Status = "in_transit"      // seller confirmed shipment
	StatusInInspection   Status = "in_inspection"   // goods arrived; inspection window open
	StatusApproved       Status = "approved"        // inspection passed; ready to release
	StatusReleased       Status = "released"        // seller paid, fees taken (final)
	StatusDisputed       Status = "disputed"        // frozen until the operator resolves it
	StatusRefunded       Status = "refunded"        // buyer repaid (final)
	StatusSettled        Status = "settled"         // closed part paid to the seller, part refunded (final)
	StatusCancelled      Status = "cancelled"       // closed before funding (final)
)

// Statuses lists every status.
var Statuses = []Status{StatusPendingFunding, StatusFunded, StatusInTransit, StatusInInspection, StatusApproved,
	StatusReleased, StatusDisputed, StatusRefunded, StatusSettled, StatusCancelled}

// Final reports whether no further change is possible.
func (s Status) Final() bool {
	return s == StatusReleased || s == StatusRefunded || s == StatusSettled || s == StatusCancelled
}

// Errors. The API maps them to 404, 409 and 422; their text never carries secrets.
var (
	ErrNotFound  = errors.New("escrow not found")
	ErrState     = errors.New("not allowed in the escrow's current status")
	ErrInvalid   = errors.New("invalid escrow request")
	ErrConflict  = errors.New("an escrow with this reference already exists with different terms")
	ErrForbidden = errors.New("provider not available")
)

// Reference ties an escrow to the deal it pays for.
type Reference struct {
	// Kind is the deal type: spot_delivery (exchange spot trade), rescue_sale (No Harvest Wasted
	// sale), tender_award, or direct (a negotiated deal).
	Kind string `json:"kind"`
	// DealID is the FarmExc deal (e.g. a delivery escrow id s0:t17 or a rescue shipment id).
	DealID string `json:"dealId"`
	// OrderID is the buyer's order or purchase reference, if any.
	OrderID string `json:"orderId,omitempty"`
}

// ReferenceKinds are the allowed Reference.Kind values.
var ReferenceKinds = []string{"spot_delivery", "rescue_sale", "tender_award", "direct"}

// Terms are the release and inspection conditions agreed for the deal.
type Terms struct {
	// RequireInspection: release needs a passed inspection, or the inspection window to end
	// without a dispute (silence is acceptance). Without it, release is allowed once delivered.
	RequireInspection bool `json:"requireInspection"`
	// InspectionHours is the buyer's window after delivery (default 72, at most 720).
	InspectionHours int `json:"inspectionHours"`
	// FundingHours is how long the buyer has to fund (default 72, at most 720); the operator may
	// cancel an unfunded escrow after it.
	FundingHours int `json:"fundingHours"`
	// QualitySpec is the agreed quality (e.g. "Grade A or better, at most 5% out of spec").
	QualitySpec string `json:"qualitySpec,omitempty"`
	// Incoterm, if set, is the delivery term (e.g. FOB, CIF, DAP).
	Incoterm string `json:"incoterm,omitempty"`
	// RequiredMilestones are custom milestones (e.g. phytosanitary_certificate) that must be
	// confirmed before release.
	RequiredMilestones []string `json:"requiredMilestones,omitempty"`
	// Corridor, if set, is where the goods come from and go to. It decides the trade documents
	// the seller must deliver: package tradedocs adds them to RequiredMilestones before the
	// escrow is created, so release waits for every accepted document.
	Corridor *Corridor `json:"corridor,omitempty"`
}

// Corridor is a deal's trade lane: countries as ISO 3166 two-letter codes, the product as
// traded and, optionally, its trade-document category (tradedocs.Categories; "" = from the name).
type Corridor struct {
	Origin      string `json:"origin"`
	Destination string `json:"destination"`
	Product     string `json:"product"`
	Category    string `json:"category,omitempty"`
	Organic     bool   `json:"organic,omitempty"`
}

// CreateRequest opens an escrow.
type CreateRequest struct {
	Reference Reference `json:"reference"`
	Buyer     string    `json:"buyer"`
	Seller    string    `json:"seller"`
	// AmountMinor is the goods price in the currency's minor unit.
	AmountMinor int64  `json:"amountMinor"`
	Currency    string `json:"currency"`
	Terms       Terms  `json:"terms"`
	// ExtraFees are fees besides the platform and provider fees (e.g. inspection or logistics agent).
	ExtraFees []FeeLine `json:"extraFees,omitempty"`
	Actor     string    `json:"-"`
}

// MilestoneRecord is one confirmed milestone.
type MilestoneRecord struct {
	Kind   string    `json:"kind"`
	Passed bool      `json:"passed"`
	Note   string    `json:"note,omitempty"`
	Ref    string    `json:"ref,omitempty"` // e.g. bill of lading number or report SHA-256
	Actor  string    `json:"actor"`
	At     time.Time `json:"at"`
}

// Deal is one escrow: the provider-independent record.
type Deal struct {
	ID          string `json:"id"`
	Provider    string `json:"provider"`
	ProviderRef string `json:"providerRef"`
	// FundingURL is where the buyer pays (a provider's hosted checkout); empty in the sandbox.
	FundingURL  string    `json:"fundingUrl,omitempty"`
	Reference   Reference `json:"reference"`
	Buyer       string    `json:"buyer"`
	Seller      string    `json:"seller"`
	AmountMinor int64     `json:"amountMinor"`
	Currency    string    `json:"currency"`
	Terms       Terms     `json:"terms"`
	Split       Split     `json:"split"`
	// Payouts are the money movements out of escrow so far (partial releases, the final release,
	// settlement or refund); Totals sums them and keeps the balance still held.
	Payouts     []Payout          `json:"payouts"`
	Totals      Totals            `json:"totals"`
	Status      Status            `json:"status"`
	Milestones  []MilestoneRecord `json:"milestones"`
	FundingRef  string            `json:"fundingRef,omitempty"`
	Dispute     string            `json:"dispute,omitempty"`
	Resolution  string            `json:"resolution,omitempty"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
	FundBy      time.Time         `json:"fundBy"`
	FundedAt    *time.Time        `json:"fundedAt,omitempty"`
	DeliveredAt *time.Time        `json:"deliveredAt,omitempty"`
	InspectBy   *time.Time        `json:"inspectBy,omitempty"`
	ClosedAt    *time.Time        `json:"closedAt,omitempty"`
	Version     int64             `json:"version"`
}

// MinorDigits are the supported currencies and their minor-unit digits (ISO 4217).
var MinorDigits = map[string]int{
	"USD": 2, "EUR": 2, "GBP": 2, "ILS": 2, "INR": 2, "BRL": 2, "KES": 2, "NGN": 2, "CNY": 2,
	"AUD": 2, "CAD": 2, "SGD": 2, "BDT": 2, "ZAR": 2, "MXN": 2, "IDR": 2, "PHP": 2, "THB": 2,
	"MYR": 2, "AED": 2, "EGP": 2, "TRY": 2, "PKR": 2, "VND": 0, "JPY": 0, "KRW": 0, "UGX": 0,
}

// MaxAmountMinor bounds every amount so fee arithmetic cannot overflow (10^13 minor units).
const MaxAmountMinor = 10_000_000_000_000

var (
	partyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,63}$`)
	tokenRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}$`)
	refRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:._/-]{0,127}$`)
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// cleanText checks free text: one line, no markup, at most max characters.
func cleanText(field, v string, max int) (string, error) {
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) > max || strings.ContainsAny(v, "<>\x00\n\r") || !utf8.ValidString(v) {
		return "", invalid("%s must be at most %d characters on one line, without < or >", field, max)
	}
	return v, nil
}

func validRef(field, v string, required bool) error {
	if v == "" && !required {
		return nil
	}
	if !refRe.MatchString(v) {
		return invalid("%s must be 1-128 characters: letters, digits, ':', '.', '_', '/' or '-'", field)
	}
	return nil
}

// normalize checks a create request and fills defaults.
func (r *CreateRequest) normalize() error {
	if !contains(ReferenceKinds, r.Reference.Kind) {
		return invalid("reference.kind must be one of %s", strings.Join(ReferenceKinds, ", "))
	}
	if err := validRef("reference.dealId", r.Reference.DealID, true); err != nil {
		return err
	}
	if err := validRef("reference.orderId", r.Reference.OrderID, false); err != nil {
		return err
	}
	if !partyRe.MatchString(r.Buyer) || !partyRe.MatchString(r.Seller) {
		return invalid("buyer and seller must be account names (3-64 lowercase letters, digits, '-' or '_')")
	}
	if r.Buyer == r.Seller {
		return invalid("buyer and seller must differ")
	}
	r.Currency = strings.ToUpper(strings.TrimSpace(r.Currency))
	if _, ok := MinorDigits[r.Currency]; !ok {
		return invalid("currency %q is not supported", r.Currency)
	}
	if r.AmountMinor <= 0 || r.AmountMinor > MaxAmountMinor {
		return invalid("amountMinor must be from 1 to %d", int64(MaxAmountMinor))
	}
	t := &r.Terms
	for _, h := range []struct {
		name string
		v    *int
	}{{"terms.inspectionHours", &t.InspectionHours}, {"terms.fundingHours", &t.FundingHours}} {
		if *h.v == 0 {
			*h.v = 72
		}
		if *h.v < 1 || *h.v > 720 {
			return invalid("%s must be from 1 to 720", h.name)
		}
	}
	var err error
	if t.QualitySpec, err = cleanText("terms.qualitySpec", t.QualitySpec, 240); err != nil {
		return err
	}
	t.Incoterm = strings.ToUpper(strings.TrimSpace(t.Incoterm))
	if t.Incoterm != "" && !contains(Incoterms, t.Incoterm) {
		return invalid("terms.incoterm must be an Incoterms 2020 code")
	}
	if c := t.Corridor; c != nil {
		c.Origin, c.Destination = strings.ToUpper(strings.TrimSpace(c.Origin)), strings.ToUpper(strings.TrimSpace(c.Destination))
		if !countryRe.MatchString(c.Origin) || !countryRe.MatchString(c.Destination) {
			return invalid("terms.corridor origin and destination must be ISO 3166 two-letter country codes")
		}
		if c.Product, err = cleanText("terms.corridor.product", c.Product, 80); err != nil {
			return err
		}
		if c.Category != "" && !tokenRe.MatchString(c.Category) {
			return invalid("terms.corridor.category must be lowercase letters, digits or '_'")
		}
	}
	if len(t.RequiredMilestones) > 10 {
		return invalid("at most 10 required milestones")
	}
	for _, m := range t.RequiredMilestones {
		if !tokenRe.MatchString(m) || builtinMilestone(m) {
			return invalid("required milestone %q must be a custom name (lowercase letters, digits, '_')", m)
		}
	}
	if len(r.ExtraFees) > 5 {
		return invalid("at most 5 extra fees")
	}
	return nil
}

// Incoterms are the Incoterms 2020 codes.
var Incoterms = []string{"EXW", "FCA", "CPT", "CIP", "DAP", "DPU", "DDP", "FAS", "FOB", "CFR", "CIF"}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func newID(prefix string) string {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return prefix + hex.EncodeToString(b)
}
