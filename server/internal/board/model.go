// Package board is the FarmExc offer and request board: any farmer, co-op or trader lists what
// they want to sell (or a buyer what they want to buy) for any of the 299 catalogue products,
// now or before harvest, with a full deal card (delivery term, place, packaging, quality by the
// product's own parameters, payment timing and what happens if the goods are rejected). The other
// side answers with a bid, the two counter until one accepts, and the accepted bid becomes a deal
// whose payment is held in escrow (package escrow, sandbox in simulation mode, D1).
//
// Prices are integer minor units of the listing's currency per tonne (D3); the site shows them in
// the reader's own unit (kg, quintal, 90 kg bag, bushel) and currency. Simulation only: no real
// money moves, and every reply is marked "mode":"simulation".
package board

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Sides of a listing.
const (
	Sell = "sell"
	Buy  = "buy"
)

// Price types: a firm asking/bid price, or "make me an offer".
const (
	Fixed = "fixed"
	Open  = "open"
)

// Listing statuses.
const (
	ListingOpen      = "open"
	ListingClosed    = "closed" // fully sold or bought
	ListingWithdrawn = "withdrawn"
	ListingExpired   = "expired"
)

// Bid statuses.
const (
	BidOpen      = "open"
	BidCountered = "countered"
	BidAccepted  = "accepted"
	BidRejected  = "rejected"
	BidWithdrawn = "withdrawn"
)

// Payment methods.
const (
	PayOnDelivery   = "escrow_on_delivery"   // buyer pays into escrow; released when goods arrive
	PayOnInspection = "escrow_on_inspection" // released after the buyer's inspection window
	PayAdvance      = "advance_balance"      // part released at signing (pre-harvest), the rest on delivery
)

// Remedies when delivered goods are outside the agreed quality.
const (
	RemedyDiscount    = "price_discount" // price reduced by the agreed schedule
	RemedyReturn      = "return"         // buyer may refuse; seller takes the goods back
	RemedyArbitration = "arbitration"    // an independent inspector or arbitrator decides
)

// Packaging codes.
var Packaging = []string{"bulk", "bag25", "bag50", "bag60", "bag90", "bigbag", "crate", "carton", "tank", "reefer_container", "live", "other"}

// Incoterms 2020.
var Incoterms = []string{"EXW", "FCA", "CPT", "CIP", "DAP", "DPU", "DDP", "FAS", "FOB", "CFR", "CIF"}

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("not allowed for this account")
	ErrState     = errors.New("not allowed in the current state")
	ErrInvalid   = errors.New("invalid request")
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Terms is the deal card: everything a professional buyer checks before committing.
type Terms struct {
	Incoterm  string `json:"incoterm"`
	Place     string `json:"place"` // named place or port, e.g. "Mombasa port" or "farm gate, Nakuru"
	Packaging string `json:"packaging"`
	// DeliverFrom and DeliverTo bound the delivery window (YYYY-MM-DD).
	DeliverFrom string `json:"deliverFrom"`
	DeliverTo   string `json:"deliverTo"`

	PaymentMethod string `json:"paymentMethod"`
	// AdvancePct is the share released to the seller at signing (PayAdvance only, 0-50).
	AdvancePct int `json:"advancePct,omitempty"`
	// PayDays is how many days after release the money reaches the seller's account (0-60).
	PayDays int `json:"payDays"`

	InspectionHours int    `json:"inspectionHours"` // buyer's window after arrival (24-720)
	TolerancePct    int    `json:"tolerancePct"`    // quantity tolerance, more or less (0-10)
	Remedy          string `json:"remedy"`

	Grade          string           `json:"grade,omitempty"`
	Quality        map[string]int64 `json:"quality,omitempty"` // parameter code → hundredths
	Certifications []string         `json:"certifications,omitempty"`

	// Origin and Destination are the countries the goods leave and reach (ISO alpha-2). Empty
	// means the listing's own country, so a deal is domestic unless a side names another. They
	// decide the trade documents the escrow waits for (package tradedocs).
	Origin      string `json:"origin,omitempty"`
	Destination string `json:"destination,omitempty"`
}

// Listing is one offer to sell or request to buy.
type Listing struct {
	ID       string `json:"id"`
	Side     string `json:"side"`
	Owner    string `json:"owner,omitempty"` // shown only to the owner and the operator
	FAO      int    `json:"fao"`
	Product  string `json:"product"`
	Group    string `json:"group"`
	Variety  string `json:"variety,omitempty"`
	Country  string `json:"country"` // where the goods are (sell) or are wanted (buy), ISO alpha-2
	Region   string `json:"region,omitempty"`
	QtyKg    int64  `json:"qtyKg"`
	MinKg    int64  `json:"minKg"`
	LeftKg   int64  `json:"leftKg"`
	Currency string `json:"currency"`
	Unit     string `json:"unit"` // the unit the lister thinks in (display only)

	PriceType      string `json:"priceType"`
	PriceMinorPerT int64  `json:"priceMinorPerT,omitempty"`

	// Forward is true when the goods are not harvested yet (pre-harvest sale).
	Forward     bool   `json:"forward"`
	HarvestDate string `json:"harvestDate,omitempty"`

	Terms     Terms     `json:"terms"`
	Note      string    `json:"note,omitempty"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	// Bids is the number of open bids (public); Mine is set when the reader owns the listing.
	Bids int  `json:"bids"`
	Mine bool `json:"mine,omitempty"`
}

// Bid is one step of a negotiation on a listing between its owner and one counterparty.
type Bid struct {
	ID        string `json:"id"`
	ListingID string `json:"listingId"`
	// Party is the counterparty of the thread (never the listing's owner).
	Party          string    `json:"party,omitempty"`
	By             string    `json:"by"` // "owner" or "party"
	QtyKg          int64     `json:"qtyKg"`
	PriceMinorPerT int64     `json:"priceMinorPerT"`
	Terms          Terms     `json:"terms"`
	Note           string    `json:"note,omitempty"`
	Status         string    `json:"status"`
	At             time.Time `json:"at"`
	ReplyTo        string    `json:"replyTo,omitempty"`
}

// Deal is an accepted bid.
type Deal struct {
	ID             string `json:"id"`
	ListingID      string `json:"listingId"`
	BidID          string `json:"bidId"`
	Seller         string `json:"seller"`
	Buyer          string `json:"buyer"`
	FAO            int    `json:"fao"`
	Product        string `json:"product"`
	QtyKg          int64  `json:"qtyKg"`
	PriceMinorPerT int64  `json:"priceMinorPerT"`
	Currency       string `json:"currency"`
	AmountMinor    int64  `json:"amountMinor"`
	Terms          Terms  `json:"terms"`
	Forward        bool   `json:"forward"`
	EscrowID       string `json:"escrowId,omitempty"`
	EscrowNote     string `json:"escrowNote,omitempty"`
	// Documents are the trade documents (tradedocs codes) the escrow waits for before release.
	Documents []string  `json:"documents,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

const (
	maxKg        = 100_000_000_000 // 100 million tonnes: catches typing mistakes
	maxPricePerT = 1_000_000_000_000
	maxNote      = 500
	dayFmt       = "2006-01-02"
)

var (
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	countryRe  = regexp.MustCompile(`^[A-Z]{2}$`)
	unitRe     = regexp.MustCompile(`^[a-z0-9]{1,12}$`)
)

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func text(field, v string, max int, required bool) (string, error) {
	v = strings.TrimSpace(v)
	if required && v == "" {
		return "", invalid("%s is required", field)
	}
	if utf8.RuneCountInString(v) > max {
		return "", invalid("%s is longer than %d characters", field, max)
	}
	for _, r := range v {
		if r < 0x20 && r != '\n' {
			return "", invalid("%s has control characters", field)
		}
	}
	return v, nil
}

// CheckTerms validates and normalises a deal card for a product group; today is the date used for
// the delivery window.
func CheckTerms(t *Terms, group string, today time.Time) error {
	t.Incoterm = strings.ToUpper(strings.TrimSpace(t.Incoterm))
	if !contains(Incoterms, t.Incoterm) {
		return invalid("terms.incoterm must be an Incoterms 2020 code (%s)", strings.Join(Incoterms, ", "))
	}
	for _, c := range []*string{&t.Origin, &t.Destination} {
		*c = strings.ToUpper(strings.TrimSpace(*c))
		if *c != "" && !countryRe.MatchString(*c) {
			return invalid("terms.origin and terms.destination must be ISO 3166 two-letter country codes")
		}
	}
	var err error
	if t.Place, err = text("terms.place", t.Place, 120, true); err != nil {
		return err
	}
	if !contains(Packaging, t.Packaging) {
		return invalid("terms.packaging must be one of %s", strings.Join(Packaging, ", "))
	}
	from, err1 := time.Parse(dayFmt, t.DeliverFrom)
	to, err2 := time.Parse(dayFmt, t.DeliverTo)
	if err1 != nil || err2 != nil {
		return invalid("terms.deliverFrom and terms.deliverTo must be dates (YYYY-MM-DD)")
	}
	day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	if from.Before(day) || to.Before(from) || to.After(day.AddDate(2, 0, 0)) {
		return invalid("the delivery window must start today or later, end after it starts and within two years")
	}
	switch t.PaymentMethod {
	case PayOnDelivery, PayOnInspection:
		if t.AdvancePct != 0 {
			return invalid("terms.advancePct is only for %s", PayAdvance)
		}
	case PayAdvance:
		if t.AdvancePct < 1 || t.AdvancePct > 50 {
			return invalid("terms.advancePct must be 1-50")
		}
	default:
		return invalid("terms.paymentMethod must be %s, %s or %s", PayOnDelivery, PayOnInspection, PayAdvance)
	}
	if t.PayDays < 0 || t.PayDays > 60 {
		return invalid("terms.payDays must be 0-60")
	}
	if t.InspectionHours == 0 {
		t.InspectionHours = 72
	}
	if t.InspectionHours < 24 || t.InspectionHours > 720 {
		return invalid("terms.inspectionHours must be 24-720")
	}
	if t.TolerancePct < 0 || t.TolerancePct > 10 {
		return invalid("terms.tolerancePct must be 0-10")
	}
	if !contains([]string{RemedyDiscount, RemedyReturn, RemedyArbitration}, t.Remedy) {
		return invalid("terms.remedy must be %s, %s or %s", RemedyDiscount, RemedyReturn, RemedyArbitration)
	}
	sp := specs[group]
	if t.Grade != "" && !contains(sp.Grades, t.Grade) {
		return invalid("terms.grade must be one of: %s", strings.Join(sp.Grades, "; "))
	}
	for code, v := range t.Quality {
		var p *Param
		for i := range sp.Params {
			if sp.Params[i].Code == code {
				p = &sp.Params[i]
			}
		}
		if p == nil {
			return invalid("terms.quality.%s is not a quality parameter of %s products", code, group)
		}
		if v < 0 || v > p.Hi {
			return invalid("terms.quality.%s must be 0-%d hundredths of %s", code, p.Hi, p.Unit)
		}
	}
	if len(t.Quality) == 0 {
		t.Quality = nil
	}
	seen := map[string]bool{}
	for _, c := range t.Certifications {
		if !contains(Certifications, c) || seen[c] {
			return invalid("terms.certifications: %q is not a known certification or is repeated", c)
		}
		seen[c] = true
	}
	return nil
}

// QualitySpec is the deal card's quality in one line, for the escrow record.
func (t Terms) QualitySpec(group string) string {
	var parts []string
	if t.Grade != "" {
		parts = append(parts, t.Grade)
	}
	for _, p := range specs[group].Params {
		if v, ok := t.Quality[p.Code]; ok {
			sign := map[string]string{"max": "≤", "min": "≥", "about": "≈"}[p.Limit]
			parts = append(parts, fmt.Sprintf("%s %s %d.%02d %s", p.Label, sign, v/100, v%100, p.Unit))
		}
	}
	if t.TolerancePct > 0 {
		parts = append(parts, fmt.Sprintf("quantity ±%d%%", t.TolerancePct))
	}
	s := strings.Join(parts, "; ")
	if utf8.RuneCountInString(s) > 240 {
		s = string([]rune(s)[:240])
	}
	return s
}
