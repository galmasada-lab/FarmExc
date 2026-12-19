// Package rescue is the No Harvest Wasted engine (ARCHITECTURE.md D11, §12;
// docs/research/surplus-rescue-engine.md). Every surplus lot gets a shelf-life clock and is routed
// to the destination that returns the most to the farmer before the clock runs out, along the
// ladder commercial buyer elsewhere → processor → humanitarian buyer → food bank → feed/compost.
// The ladder is not hard-coded: it emerges from net value, the clock and each destination's
// specs, and the last rungs are guaranteed fallbacks so that no lot ends in the bin.
//
// Integers throughout (D3): money in US cents (D8), quantities in kg, days as whole days,
// temperatures in whole °C. Everything runs in simulation mode (D1): offers, auctions and
// bookings are simulated until licensed partners handle real money.
package rescue

import "fmt"

// Kind is a rung of the rescue ladder; lower is preferred when net values tie.
type Kind int

// Ladder rungs.
const (
	Commercial   Kind = 1 // commercial buyer in another region or country
	Processor    Kind = 2
	Humanitarian Kind = 3 // durable goods: WFP, donor states
	FoodBank     Kind = 4 // fresh, short shelf life
	Feed         Kind = 5 // feed, biogas, compost: always available
)

var kindNames = map[Kind]string{Commercial: "commercial", Processor: "processor", Humanitarian: "humanitarian", FoodBank: "food_bank", Feed: "feed_compost"}

func (k Kind) String() string { return kindNames[k] }

// MarshalText implements encoding.TextMarshaler.
func (k Kind) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler.
func (k *Kind) UnmarshalText(b []byte) error {
	for v, n := range kindNames {
		if n == string(b) {
			*k = v
			return nil
		}
	}
	return fmt.Errorf("rescue: unknown kind %q", b)
}

// Storage is how a lot is kept now.
type Storage string

// Storage conditions.
const (
	Cold    Storage = "cold"
	Ambient Storage = "ambient"
)

// Pathway is one use of a product and what a lot needs to qualify for it (§11).
type Pathway struct {
	Code   string   `json:"code"` // matches seed/use_pathways.psv
	Kind   Kind     `json:"kind"`
	Grades []string `json:"grades,omitempty"` // accepted grades; empty = any
	// Lots kept in cold storage below this temperature are rejected (potatoes accumulate sugars
	// below ~7–8 °C and brown when fried). Only checked when CheckColdTemp is set.
	CheckColdTemp    bool  `json:"-"`
	MinColdStoreC    int64 `json:"minColdStoreC,omitempty"`
	MinDaysAtArrival int64 `json:"minDaysAtArrival"` // shelf life that must remain on delivery
	PrepCentsPerT    int64 `json:"prepCentsPerT"`    // sorting, grading, bagging borne by the seller
	YieldPermille    int64 `json:"yieldPermille"`    // output per input tonne (impact figures)
}

// ShelfAfter is how a pathway's output keeps, as a class (no day counts are claimed): frozen,
// dried, canned, concentrate, shelf_stable, milled, industrial, feed or fresh.
func (p Pathway) ShelfAfter() string {
	switch p.Code {
	case "fries_crisps":
		return "frozen"
	case "flakes_flour_starch", "dehydrated_flakes_powder":
		return "dried"
	case "paste_puree_canning":
		return "canned"
	case "juice_concentrate":
		return "concentrate"
	case "paste":
		return "shelf_stable"
	case "milling_flour", "parboiling_flour":
		return "milled"
	case "starch_ethanol":
		return "industrial"
	case "food_bank_humanitarian":
		return "fresh"
	}
	if p.Kind == Feed {
		return "feed"
	}
	return "fresh"
}

// Product holds the engine's machine rules for one product.
type Product struct {
	Code          string            `json:"code"`
	Name          string            `json:"name"`
	SeedCommodity string            `json:"seedCommodity,omitempty"` // row key in seed/use_pathways.psv
	FAOItem       int               `json:"faoItem,omitempty"`       // FAOSTAT item code (reference history, demand markets)
	ShelfDays     map[Storage]int64 `json:"shelfDays"`               // from harvest (or outturn) at that storage
	LossBpsPerDay int64             `json:"lossBpsPerDay"`           // expected weight/quality loss in transit
	Pathways      []Pathway         `json:"pathways"`
}

// Pathway returns the product's pathway by code and rung (food banks and humanitarian buyers
// share one research pathway row with different rules).
func (p Product) Pathway(code string, k Kind) (Pathway, bool) {
	for _, x := range p.Pathways {
		if x.Code == code && x.Kind == k {
			return x, true
		}
	}
	return Pathway{}, false
}

// Catalog is the product knowledge base.
type Catalog map[string]Product

// Common pathway rows shared by products.
func foodBank(min int64) Pathway {
	return Pathway{Code: "food_bank_humanitarian", Kind: FoodBank, MinDaysAtArrival: min, YieldPermille: 1000}
}
func humanit(min int64) Pathway {
	return Pathway{Code: "food_bank_humanitarian", Kind: Humanitarian, MinDaysAtArrival: min, YieldPermille: 1000}
}
func feed(code string) Pathway { return Pathway{Code: code, Kind: Feed, YieldPermille: 1000} }
func fresh(code string, min, prep int64, grades ...string) Pathway {
	return Pathway{Code: code, Kind: Commercial, Grades: grades, MinDaysAtArrival: min, PrepCentsPerT: prep, YieldPermille: 1000}
}
func proc(code string, min, yield int64, grades ...string) Pathway {
	return Pathway{Code: code, Kind: Processor, Grades: grades, MinDaysAtArrival: min, YieldPermille: yield}
}

// DefaultCatalog is the first set of products (PROGRESS.md Phase 5: potato, tomato, onion,
// citrus, dates, wheat, maize, rice). Shelf lives and loss rates are public rule-of-thumb figures
// (FAO post-harvest compendia, USDA Handbook 66) and are refined by the learning loop later. A
// product has the humanitarian rung only when it is durable enough for aid pipelines.
func DefaultCatalog() Catalog {
	ps := []Product{
		{Code: "potato", FAOItem: 116, Name: "Potatoes", SeedCommodity: "potatoes",
			ShelfDays: map[Storage]int64{Cold: 300, Ambient: 35}, LossBpsPerDay: 15,
			Pathways: []Pathway{
				fresh("fresh", 7, 2000, "A", "B"), // grading/bagging US$0.02/kg (worked example)
				{Code: "fries_crisps", Kind: Processor, Grades: []string{"A", "B"}, CheckColdTemp: true, MinColdStoreC: 7, MinDaysAtArrival: 5, YieldPermille: 500},
				proc("flakes_flour_starch", 2, 200),
				humanit(14), foodBank(3), feed("feed_biogas"),
			}},
		{Code: "tomato", FAOItem: 388, Name: "Tomatoes", SeedCommodity: "tomatoes",
			ShelfDays: map[Storage]int64{Cold: 21, Ambient: 7}, LossBpsPerDay: 150,
			Pathways: []Pathway{fresh("fresh", 3, 1500, "A", "B"), proc("paste_puree_canning", 1, 167), foodBank(2), feed("feed_biogas")}},
		{Code: "onion", FAOItem: 403, Name: "Onions", SeedCommodity: "onions",
			ShelfDays: map[Storage]int64{Cold: 240, Ambient: 90}, LossBpsPerDay: 10,
			Pathways: []Pathway{fresh("fresh", 10, 1500, "A", "B"), proc("dehydrated_flakes_powder", 3, 110), humanit(30), foodBank(5), feed("feed_biogas")}},
		{Code: "citrus", FAOItem: 490, Name: "Oranges and other citrus", SeedCommodity: "oranges",
			ShelfDays: map[Storage]int64{Cold: 70, Ambient: 21}, LossBpsPerDay: 50,
			Pathways: []Pathway{fresh("fresh", 7, 1800, "A", "B"), proc("juice_concentrate", 2, 90), foodBank(4), feed("feed_biogas")}},
		{Code: "dates", FAOItem: 577, Name: "Dates", // no rows in the research database yet (outreach backlog)
			ShelfDays: map[Storage]int64{Cold: 365, Ambient: 180}, LossBpsPerDay: 2,
			Pathways: []Pathway{fresh("fresh", 30, 1000, "A", "B"), proc("paste", 10, 900), humanit(90), foodBank(14), feed("feed_biogas")}},
		{Code: "wheat", FAOItem: 15, Name: "Wheat", SeedCommodity: "wheat",
			ShelfDays: map[Storage]int64{Cold: 720, Ambient: 540}, LossBpsPerDay: 1,
			Pathways: []Pathway{fresh("grain_trade", 60, 0), proc("milling_flour", 30, 740), humanit(180), foodBank(60), feed("feed_grade")}},
		{Code: "maize", FAOItem: 56, Name: "Maize", SeedCommodity: "maize",
			ShelfDays: map[Storage]int64{Cold: 540, Ambient: 365}, LossBpsPerDay: 1,
			Pathways: []Pathway{fresh("grain_trade", 60, 0), proc("milling_flour", 30, 800), proc("starch_ethanol", 10, 650), humanit(180), foodBank(60), feed("feed_mills")}},
		{Code: "rice", FAOItem: 27, Name: "Rice (paddy)", SeedCommodity: "rice",
			ShelfDays: map[Storage]int64{Cold: 720, Ambient: 365}, LossBpsPerDay: 1,
			Pathways: []Pathway{fresh("paddy_milled_trade", 60, 0), proc("parboiling_flour", 30, 667), humanit(180), foodBank(60), feed("feed_biogas")}},
	}
	c := Catalog{}
	for _, p := range ps {
		c[p.Code] = p
	}
	return c
}
