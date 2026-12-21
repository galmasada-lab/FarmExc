// Package inputs is FarmExc's farm inputs desk (ARCHITECTURE.md §13): input suppliers list seed,
// fertiliser, crop protection, feed, veterinary products, equipment hire and services; farmers
// order them; sponsors (impact investors, NGOs, governments) give farmers input vouchers that pay
// part of an order; and a farmer can ask for input credit that funders answer with terms, repaid
// from the farmer's own forward sale on the offer board.
//
// Simulation mode (D1): no money moves, nothing is lent and no voucher has cash value. Input
// credit offers are indicative terms for the farmer to compare; a real loan needs a licensed
// lender. Money is integer minor units of one currency per offer, order, voucher and request (D3).
package inputs

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Categories of farm input.
var Categories = []string{"seed", "fertiliser", "crop_protection", "feed", "veterinary", "equipment_hire",
	"irrigation", "packaging", "services"}

// Units an input is sold in.
var Units = []string{"kg", "t", "l", "bag25", "bag50", "unit", "hour", "day", "ha"}

// Disclaimer goes with every financing reply.
const Disclaimer = "Simulation: FarmExc does not lend money and vouchers have no cash value. Funding offers are indicative terms to compare; a real loan needs a licensed lender."

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("not allowed for this account")
	ErrState     = errors.New("not allowed in the current state")
	ErrInvalid   = errors.New("invalid request")
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

var (
	countryRe  = regexp.MustCompile(`^[A-Z]{2}$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	accountRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,31}$`)
)

const (
	maxMinor = 1_000_000_000_000_000
	maxQty   = 1_000_000_000
	maxText  = 500
	dayFmt   = "2006-01-02"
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

func currency(v string) (string, error) {
	v = strings.ToUpper(strings.TrimSpace(v))
	if !currencyRe.MatchString(v) {
		return v, invalid("currency must be an ISO 4217 code")
	}
	return v, nil
}

// mulCheck multiplies two non-negative integers, refusing results above maxMinor.
func mulCheck(a, b int64) (int64, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	if a > maxMinor/b {
		return 0, false
	}
	return a * b, true
}

// --- supplier offers ---

// OfferRequest is the body of POST /api/v1/inputs/offers.
type OfferRequest struct {
	Category   string   `json:"category"`
	Name       string   `json:"name"`
	Brand      string   `json:"brand"`
	Countries  []string `json:"countries"` // where the supplier delivers (ISO alpha-2)
	Unit       string   `json:"unit"`
	Currency   string   `json:"currency"`
	PriceMinor int64    `json:"priceMinor"` // per unit
	MinQty     int64    `json:"minQty"`
	LeadDays   int      `json:"leadDays"`  // days from confirmation to delivery
	Certified  string   `json:"certified"` // e.g. "certified seed, KEPHIS lot 1234"; free text
	Note       string   `json:"note"`
}

// Offer is one input a supplier sells.
type Offer struct {
	ID         string    `json:"id"`
	Supplier   string    `json:"supplier"` // suppliers are businesses: their account is public
	Mine       bool      `json:"mine,omitempty"`
	Category   string    `json:"category"`
	Name       string    `json:"name"`
	Brand      string    `json:"brand,omitempty"`
	Countries  []string  `json:"countries"`
	Unit       string    `json:"unit"`
	Currency   string    `json:"currency"`
	PriceMinor int64     `json:"priceMinor"`
	MinQty     int64     `json:"minQty"`
	LeadDays   int       `json:"leadDays"`
	Certified  string    `json:"certified,omitempty"`
	Note       string    `json:"note,omitempty"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"createdAt"`
}

// BuildOffer validates an offer request.
func BuildOffer(r OfferRequest, now time.Time) (Offer, error) {
	o := Offer{Category: r.Category, Unit: r.Unit, PriceMinor: r.PriceMinor, MinQty: r.MinQty, LeadDays: r.LeadDays,
		Status: "open", CreatedAt: now}
	if !contains(Categories, o.Category) {
		return o, invalid("category must be one of %s", strings.Join(Categories, ", "))
	}
	if !contains(Units, o.Unit) {
		return o, invalid("unit must be one of %s", strings.Join(Units, ", "))
	}
	var err error
	if o.Currency, err = currency(r.Currency); err != nil {
		return o, err
	}
	if o.Name, err = text("name", r.Name, 80, true); err != nil {
		return o, err
	}
	if o.Brand, err = text("brand", r.Brand, 60, false); err != nil {
		return o, err
	}
	if o.Certified, err = text("certified", r.Certified, 120, false); err != nil {
		return o, err
	}
	if o.Note, err = text("note", r.Note, maxText, false); err != nil {
		return o, err
	}
	if len(r.Countries) < 1 || len(r.Countries) > 30 {
		return o, invalid("countries must list 1-30 countries the supplier delivers to")
	}
	for _, c := range r.Countries {
		c = strings.ToUpper(strings.TrimSpace(c))
		if !countryRe.MatchString(c) {
			return o, invalid("countries must be ISO 3166 alpha-2 codes")
		}
		if !contains(o.Countries, c) {
			o.Countries = append(o.Countries, c)
		}
	}
	if o.PriceMinor < 1 || o.PriceMinor > maxMinor {
		return o, invalid("priceMinor must be a positive price per unit")
	}
	if o.MinQty == 0 {
		o.MinQty = 1
	}
	if o.MinQty < 1 || o.MinQty > maxQty {
		return o, invalid("minQty must be 1-%d", maxQty)
	}
	if o.LeadDays < 0 || o.LeadDays > 180 {
		return o, invalid("leadDays must be 0-180")
	}
	return o, nil
}

// --- vouchers ---

// VoucherRequest is the body of POST /api/v1/inputs/vouchers.
type VoucherRequest struct {
	Farmer      string   `json:"farmer"`
	Currency    string   `json:"currency"`
	AmountMinor int64    `json:"amountMinor"`
	Categories  []string `json:"categories"` // empty = any input
	Days        int      `json:"days"`       // valid for (7-365, default 120)
	Note        string   `json:"note"`       // e.g. "Drought recovery seed programme"
}

// Voucher is an input voucher a sponsor gives a farmer.
type Voucher struct {
	ID             string    `json:"id"`
	Sponsor        string    `json:"sponsor"`
	Farmer         string    `json:"farmer"`
	Currency       string    `json:"currency"`
	AmountMinor    int64     `json:"amountMinor"`
	RemainingMinor int64     `json:"remainingMinor"`
	Categories     []string  `json:"categories,omitempty"`
	Note           string    `json:"note,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	ExpiresAt      time.Time `json:"expiresAt"`
	Expired        bool      `json:"expired,omitempty"`
}

// --- orders ---

// OrderRequest is the body of POST /api/v1/inputs/offers/{id}/orders.
type OrderRequest struct {
	Qty       int64  `json:"qty"`
	Country   string `json:"country"` // delivery country
	Place     string `json:"place"`   // delivery place
	VoucherID string `json:"voucherId"`
	Note      string `json:"note"`
}

// Order statuses.
const (
	Requested = "requested"
	Confirmed = "confirmed"
	Delivered = "delivered"
	Cancelled = "cancelled"
)

// Order is a farmer's order of one input.
type Order struct {
	ID           string     `json:"id"`
	OfferID      string     `json:"offerId"`
	Input        string     `json:"input"`
	Category     string     `json:"category"`
	Farmer       string     `json:"farmer"`
	Supplier     string     `json:"supplier"`
	Qty          int64      `json:"qty"`
	Unit         string     `json:"unit"`
	Currency     string     `json:"currency"`
	PriceMinor   int64      `json:"priceMinor"` // per unit, as offered when ordered
	TotalMinor   int64      `json:"totalMinor"`
	VoucherID    string     `json:"voucherId,omitempty"`
	VoucherMinor int64      `json:"voucherMinor,omitempty"` // part the voucher pays
	DueMinor     int64      `json:"dueMinor"`               // part the farmer pays
	Country      string     `json:"country"`
	Place        string     `json:"place"`
	Note         string     `json:"note,omitempty"`
	Status       string     `json:"status"`
	DeliverBy    string     `json:"deliverBy,omitempty"` // set on confirmation
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    *time.Time `json:"updatedAt,omitempty"`
}

// --- input credit ---

// FinanceRequest statuses.
const (
	FinOpen      = "open"
	FinAgreed    = "agreed"
	FinWithdrawn = "withdrawn"
)

// MaxAdvancePct is the largest share of a forward sale's value input credit may be (the rest is the
// funder's margin against a lower harvest or price).
const MaxAdvancePct = 60

// FinanceRequestBody is the body of POST /api/v1/finance/requests.
type FinanceRequestBody struct {
	Currency    string `json:"currency"`
	AmountMinor int64  `json:"amountMinor"`
	Purpose     string `json:"purpose"`
	TenorDays   int    `json:"tenorDays"` // until repayment (30-540)
	// SaleListing is the farmer's own forward sell listing on the offer board that repays the credit
	// (optional but funders weigh it heavily).
	SaleListing string `json:"saleListing"`
	Country     string `json:"country"`
}

// Collateral is the forward sale that repays the credit, as the board shows it.
type Collateral struct {
	ListingID   string `json:"listingId"`
	Product     string `json:"product"`
	QtyKg       int64  `json:"qtyKg"`
	HarvestDate string `json:"harvestDate,omitempty"`
	ValueMinor  int64  `json:"valueMinor"` // quantity times asking price
	AdvancePct  int    `json:"advancePct"` // the request as a share of the value
}

// FinanceRequest is a farmer's request for input credit.
type FinanceRequest struct {
	ID          string      `json:"id"`
	Farmer      string      `json:"farmer,omitempty"` // shown to the farmer, funders who offered and the operator
	Mine        bool        `json:"mine,omitempty"`
	Country     string      `json:"country"`
	Currency    string      `json:"currency"`
	AmountMinor int64       `json:"amountMinor"`
	Purpose     string      `json:"purpose"`
	TenorDays   int         `json:"tenorDays"`
	Collateral  *Collateral `json:"collateral,omitempty"`
	Status      string      `json:"status"`
	Offers      int         `json:"offers"`
	AgreedOffer string      `json:"agreedOffer,omitempty"`
	CreatedAt   time.Time   `json:"createdAt"`
	Disclaimer  string      `json:"disclaimer"`
}

// FinanceOfferBody is the body of POST /api/v1/finance/requests/{id}/offers.
type FinanceOfferBody struct {
	// RateBpsYear is the yearly interest rate in basis points (1200 = 12% a year).
	RateBpsYear int64  `json:"rateBpsYear"`
	FeeMinor    int64  `json:"feeMinor"`
	Note        string `json:"note"`
}

// FinanceOffer is a funder's indicative terms for one request.
type FinanceOffer struct {
	ID          string `json:"id"`
	RequestID   string `json:"requestId"`
	Funder      string `json:"funder"`
	RateBpsYear int64  `json:"rateBpsYear"`
	FeeMinor    int64  `json:"feeMinor"`
	Note        string `json:"note,omitempty"`
	Currency    string `json:"currency"`
	// InterestMinor and RepayMinor are worked out for the request's amount and tenor.
	InterestMinor int64 `json:"interestMinor"`
	RepayMinor    int64 `json:"repayMinor"`
	// CostBpsYear is the all-in yearly cost including the fee, so offers compare on one number.
	CostBpsYear int64     `json:"costBpsYear"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Price works out an offer's interest, repayment and all-in yearly cost (simple interest on the
// amount for the tenor, actual/365, rounded half up; the cost is rounded down).
func Price(amountMinor int64, tenorDays int, rateBpsYear, feeMinor int64) (interest, repay, costBps int64) {
	if amountMinor <= 0 || tenorDays <= 0 {
		return 0, amountMinor + feeMinor, 0
	}
	a, d := big.NewInt(amountMinor), big.NewInt(int64(tenorDays))
	den := big.NewInt(10_000 * 365)
	n := new(big.Int).Mul(a, big.NewInt(rateBpsYear))
	n.Mul(n, d)
	n.Add(n, new(big.Int).Rsh(den, 1))
	interest = n.Div(n, den).Int64()
	repay = amountMinor + interest + feeMinor
	c := big.NewInt(interest + feeMinor)
	c.Mul(c, big.NewInt(10_000*365))
	c.Div(c, new(big.Int).Mul(a, d))
	return interest, repay, c.Int64()
}

// BuildFinanceRequest validates a request (collateral is checked by the service).
func BuildFinanceRequest(r FinanceRequestBody, now time.Time) (FinanceRequest, error) {
	f := FinanceRequest{AmountMinor: r.AmountMinor, TenorDays: r.TenorDays, Status: FinOpen, CreatedAt: now, Disclaimer: Disclaimer}
	var err error
	if f.Currency, err = currency(r.Currency); err != nil {
		return f, err
	}
	if f.Purpose, err = text("purpose", r.Purpose, maxText, true); err != nil {
		return f, err
	}
	f.Country = strings.ToUpper(strings.TrimSpace(r.Country))
	if !countryRe.MatchString(f.Country) {
		return f, invalid("country must be an ISO 3166 alpha-2 code")
	}
	if f.AmountMinor < 1 || f.AmountMinor > maxMinor {
		return f, invalid("amountMinor must be a positive amount")
	}
	if f.TenorDays < 30 || f.TenorDays > 540 {
		return f, invalid("tenorDays must be 30-540")
	}
	return f, nil
}
