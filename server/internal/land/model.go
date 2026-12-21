// Package land is FarmExc's agricultural land desk (ARCHITECTURE.md §13): landowners list land for
// sale or lease, and farmers or landowners who need capital list a farm partnership that an
// investor may join. Buyers, tenants and investors send an inquiry through FarmExc; the owner
// answers or declines it. Nobody's contact details are published.
//
// What FarmExc does not do, and every reply says so: it does not verify title (the owner declares
// it and the buyer checks it with the land registry and a lawyer), it holds no deposits, and a
// partnership listing is an introduction, not an offer of securities. Simulation mode (D1).
//
// Money is integer minor units of the listing's currency (D3); area is tenths of a hectare.
// The map position is rounded to 0.1 degree (about 11 km) so the plot cannot be found from it.
package land

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/galmasada-lab/farmexc/server/internal/board"
)

// Listing kinds.
const (
	Sale        = "sale"
	Lease       = "lease"
	Partnership = "partnership" // capital wanted for a farm: an investor joins the farm business
)

// Kinds lists every listing kind.
var Kinds = []string{Sale, Lease, Partnership}

// Listing statuses.
const (
	Open      = "open"
	Closed    = "closed" // the owner found a buyer, tenant or partner
	Withdrawn = "withdrawn"
)

// Price bases.
const (
	PerHa     = "per_ha"      // sale: price per hectare
	Total     = "total"       // sale: price for the whole plot
	PerHaYear = "per_ha_year" // lease: rent per hectare per year
)

// Water sources.
var Water = []string{"rainfed", "irrigated_canal", "irrigated_well", "irrigated_river", "drip", "none"}

// Title statuses, as the owner declares them.
var Titles = []string{"registered_freehold", "registered_leasehold", "customary", "communal", "pending_registration"}

// Partnership structures.
var Structures = []string{"equity_share", "crop_share", "lease_back", "revenue_share"}

// Disclaimer goes with every listing.
const Disclaimer = "FarmExc does not verify land title, hold deposits or offer investments. Check title with the land registry and a lawyer before you pay anything. Simulation mode: no money moves."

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
)

const (
	maxAreaHaE1 = 10_000_000 // 1 million ha
	maxMinor    = 1_000_000_000_000_000
	maxText     = 1000
)

// PartnershipTerms is what a partnership listing asks for and offers.
type PartnershipTerms struct {
	// SeekingMinor is the capital wanted, in the listing currency.
	SeekingMinor int64  `json:"seekingMinor"`
	Structure    string `json:"structure"`
	// SharePct is the share of the farm business (equity_share), of the crop (crop_share) or of
	// revenue (revenue_share) offered for the capital; 0 for lease_back.
	SharePct int `json:"sharePct,omitempty"`
	Years    int `json:"years"` // how long the partnership runs
	// Plan says what the money is for (irrigation, orchard planting, a pack house).
	Plan string `json:"plan"`
	// Crops are the FAOSTAT codes of what the partnership will grow.
	Crops []int `json:"crops,omitempty"`
}

// ListingRequest is the body of POST /api/v1/land/listings.
type ListingRequest struct {
	Kind        string            `json:"kind"`
	Title       string            `json:"title"`
	Country     string            `json:"country"`
	Region      string            `json:"region"`
	AreaHaE1    int64             `json:"areaHaE1"`
	Currency    string            `json:"currency"`
	PriceMinor  int64             `json:"priceMinor"` // sale or lease price; 0 = price on request
	PriceBasis  string            `json:"priceBasis"`
	LeaseYears  int               `json:"leaseYears"`
	Water       string            `json:"water"`
	Soil        string            `json:"soil"`
	CurrentUse  string            `json:"currentUse"`
	Suitable    []int             `json:"suitable"` // FAOSTAT codes of crops the land suits
	TitleStatus string            `json:"titleStatus"`
	LatE1       *int              `json:"latE1"` // latitude in tenths of a degree (optional)
	LonE1       *int              `json:"lonE1"`
	Partnership *PartnershipTerms `json:"partnership"`
	Note        string            `json:"note"`
	Days        int               `json:"days"` // how long the listing stays up (1-365, default 180)
}

// Listing is one land listing.
type Listing struct {
	ID          string            `json:"id"`
	Kind        string            `json:"kind"`
	Owner       string            `json:"owner,omitempty"` // shown only to the owner and the operator
	Mine        bool              `json:"mine,omitempty"`
	Title       string            `json:"title"`
	Country     string            `json:"country"`
	Region      string            `json:"region,omitempty"`
	AreaHaE1    int64             `json:"areaHaE1"`
	Currency    string            `json:"currency"`
	PriceMinor  int64             `json:"priceMinor,omitempty"`
	PriceBasis  string            `json:"priceBasis,omitempty"`
	LeaseYears  int               `json:"leaseYears,omitempty"`
	Water       string            `json:"water"`
	Soil        string            `json:"soil,omitempty"`
	CurrentUse  string            `json:"currentUse,omitempty"`
	Suitable    []Crop            `json:"suitable,omitempty"`
	TitleStatus string            `json:"titleStatus"`
	LatE1       *int              `json:"latE1,omitempty"`
	LonE1       *int              `json:"lonE1,omitempty"`
	Partnership *PartnershipTerms `json:"partnership,omitempty"`
	Note        string            `json:"note,omitempty"`
	Status      string            `json:"status"`
	Inquiries   int               `json:"inquiries"` // open inquiries (count only)
	CreatedAt   time.Time         `json:"createdAt"`
	ExpiresAt   time.Time         `json:"expiresAt"`
	Disclaimer  string            `json:"disclaimer"`
}

// Crop is a catalogue product.
type Crop struct {
	FAO  int    `json:"fao"`
	Name string `json:"name"`
}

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

func crops(field string, codes []int) ([]Crop, error) {
	if len(codes) > 20 {
		return nil, invalid("%s lists more than 20 crops", field)
	}
	seen := map[int]bool{}
	var out []Crop
	for _, c := range codes {
		name := board.ProductName(c)
		if name == "" {
			return nil, invalid("%s: %d is not a FAOSTAT item code from the product catalogue", field, c)
		}
		if !seen[c] {
			seen[c] = true
			out = append(out, Crop{FAO: c, Name: name})
		}
	}
	return out, nil
}

// Build validates a request into a listing (no ID or owner yet).
func Build(r ListingRequest, now time.Time) (Listing, error) {
	l := Listing{Kind: r.Kind, Currency: strings.ToUpper(strings.TrimSpace(r.Currency)), AreaHaE1: r.AreaHaE1,
		PriceMinor: r.PriceMinor, Water: r.Water, TitleStatus: r.TitleStatus, Status: Open, CreatedAt: now, Disclaimer: Disclaimer}
	if !contains(Kinds, l.Kind) {
		return l, invalid("kind must be sale, lease or partnership")
	}
	var err error
	if l.Title, err = text("title", r.Title, 80, true); err != nil {
		return l, err
	}
	if l.Region, err = text("region", r.Region, 60, false); err != nil {
		return l, err
	}
	if l.Soil, err = text("soil", r.Soil, 80, false); err != nil {
		return l, err
	}
	if l.CurrentUse, err = text("currentUse", r.CurrentUse, 80, false); err != nil {
		return l, err
	}
	if l.Note, err = text("note", r.Note, maxText, false); err != nil {
		return l, err
	}
	l.Country = strings.ToUpper(strings.TrimSpace(r.Country))
	if !countryRe.MatchString(l.Country) {
		return l, invalid("country must be an ISO 3166 alpha-2 code")
	}
	if !currencyRe.MatchString(l.Currency) {
		return l, invalid("currency must be an ISO 4217 code")
	}
	if l.AreaHaE1 < 1 || l.AreaHaE1 > maxAreaHaE1 {
		return l, invalid("areaHaE1 must be 1-%d (tenths of a hectare)", maxAreaHaE1)
	}
	if !contains(Water, l.Water) {
		return l, invalid("water must be one of %s", strings.Join(Water, ", "))
	}
	if !contains(Titles, l.TitleStatus) {
		return l, invalid("titleStatus must be one of %s", strings.Join(Titles, ", "))
	}
	if l.Suitable, err = crops("suitable", r.Suitable); err != nil {
		return l, err
	}
	if (r.LatE1 == nil) != (r.LonE1 == nil) {
		return l, invalid("give both latE1 and lonE1, or neither")
	}
	if r.LatE1 != nil {
		if *r.LatE1 < -900 || *r.LatE1 > 900 || *r.LonE1 < -1800 || *r.LonE1 > 1800 {
			return l, invalid("latE1 must be -900..900 and lonE1 -1800..1800 (tenths of a degree)")
		}
		lat, lon := *r.LatE1, *r.LonE1
		l.LatE1, l.LonE1 = &lat, &lon
	}
	if l.PriceMinor < 0 || l.PriceMinor > maxMinor {
		return l, invalid("priceMinor must be 0 (price on request) or a positive amount")
	}
	switch l.Kind {
	case Sale:
		if r.PriceBasis != PerHa && r.PriceBasis != Total {
			return l, invalid("a sale's priceBasis must be per_ha or total")
		}
		if r.LeaseYears != 0 || r.Partnership != nil {
			return l, invalid("leaseYears and partnership are not for a sale")
		}
		l.PriceBasis = r.PriceBasis
	case Lease:
		if r.PriceBasis != PerHaYear {
			return l, invalid("a lease's priceBasis must be per_ha_year")
		}
		if r.LeaseYears < 1 || r.LeaseYears > 99 {
			return l, invalid("leaseYears must be 1-99")
		}
		if r.Partnership != nil {
			return l, invalid("partnership is only for a partnership listing")
		}
		l.PriceBasis, l.LeaseYears = r.PriceBasis, r.LeaseYears
	case Partnership:
		if r.PriceMinor != 0 || r.PriceBasis != "" || r.LeaseYears != 0 {
			return l, invalid("a partnership has no price or lease; give partnership.seekingMinor")
		}
		p := r.Partnership
		if p == nil {
			return l, invalid("partnership is required")
		}
		cp := *p
		if cp.SeekingMinor < 1 || cp.SeekingMinor > maxMinor {
			return l, invalid("partnership.seekingMinor must be a positive amount")
		}
		if !contains(Structures, cp.Structure) {
			return l, invalid("partnership.structure must be one of %s", strings.Join(Structures, ", "))
		}
		if cp.Structure == "lease_back" {
			if cp.SharePct != 0 {
				return l, invalid("partnership.sharePct is not for lease_back")
			}
		} else if cp.SharePct < 1 || cp.SharePct > 100 {
			return l, invalid("partnership.sharePct must be 1-100")
		}
		if cp.Years < 1 || cp.Years > 30 {
			return l, invalid("partnership.years must be 1-30")
		}
		if cp.Plan, err = text("partnership.plan", cp.Plan, maxText, true); err != nil {
			return l, err
		}
		cs, err := crops("partnership.crops", cp.Crops)
		if err != nil {
			return l, err
		}
		cp.Crops = nil
		for _, c := range cs {
			cp.Crops = append(cp.Crops, c.FAO)
		}
		l.Partnership = &cp
	}
	days := r.Days
	if days == 0 {
		days = 180
	}
	if days < 1 || days > 365 {
		return l, invalid("days must be 1-365")
	}
	l.ExpiresAt = now.Add(time.Duration(days) * 24 * time.Hour)
	return l, nil
}

// Inquiry statuses.
const (
	InquiryOpen      = "open"
	InquiryAnswered  = "answered"
	InquiryDeclined  = "declined"
	InquiryWithdrawn = "withdrawn"
)

// InquiryRequest is the body of POST /api/v1/land/listings/{id}/inquiries.
type InquiryRequest struct {
	Message string `json:"message"`
	// OfferMinor is an indicative price (sale, lease) or capital (partnership); 0 = none yet.
	OfferMinor int64 `json:"offerMinor"`
	// Visit asks for a site visit.
	Visit bool `json:"visit"`
}

// Inquiry is one party's question or indicative offer to a listing's owner.
type Inquiry struct {
	ID         string     `json:"id"`
	ListingID  string     `json:"listingId"`
	Listing    string     `json:"listing,omitempty"` // the listing's title
	Party      string     `json:"party"`
	PartyType  string     `json:"partyType,omitempty"` // participant type of the sender, when known
	Message    string     `json:"message"`
	OfferMinor int64      `json:"offerMinor,omitempty"`
	Currency   string     `json:"currency"`
	Visit      bool       `json:"visit,omitempty"`
	Status     string     `json:"status"`
	Reply      string     `json:"reply,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	RepliedAt  *time.Time `json:"repliedAt,omitempty"`
}

// Filter selects open listings.
type Filter struct {
	Kind    string
	Country string
	FAO     int   // suits this crop
	MinHaE1 int64 // at least this area
	Limit   int
}
