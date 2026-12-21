// Package tradedocs is FarmExc's trade-document workflow (ARCHITECTURE.md §6c).
//
// A cross-border food deal is paid against documents: a phytosanitary certificate for plants, a
// veterinary health certificate for animal products, a certificate of origin for customs, a
// laboratory certificate of analysis for grains and nuts. This package decides which documents
// a deal's corridor (origin country, destination country, product) needs, adds them to the
// deal escrow's required milestones, and keeps the register of documents the seller hands in:
// the document's type, issuer, number, issue date and the SHA-256 fingerprint of the file. The
// buyer (or the operator) accepts or rejects each one; an accepted document confirms its
// escrow milestone, and the escrow cannot release the seller's money until every required
// document is accepted (package escrow, machine.go).
//
// Simulation mode (D1): FarmExc keeps only the fingerprint, never the file. The rules are a
// default checklist drawn from the international standards (IPPC ISPM 12 for phytosanitary
// certificates, WOAH for veterinary certificates) and a few well-known import rules; the
// importing country's authority has the final word, and the buyer may add documents.
package tradedocs

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// DocType is one kind of trade document.
type DocType struct {
	Code    string `json:"code"` // also the escrow milestone name
	Name    string `json:"name"`
	Issuer  string `json:"issuer"`  // who normally issues it
	Purpose string `json:"purpose"` // what it proves
}

// Document type codes.
const (
	Phyto        = "phytosanitary_certificate"
	Origin       = "certificate_of_origin"
	Health       = "health_certificate"
	Analysis     = "certificate_of_analysis"
	Fumigation   = "fumigation_certificate"
	Organic      = "organic_certificate"
	Catch        = "catch_certificate"
	Halal        = "halal_certificate"
	PriorNotice  = "fda_prior_notice"
	BillOfLading = "bill_of_lading"
	Invoice      = "commercial_invoice"
	PackingList  = "packing_list"
	Weight       = "weight_certificate"
	Quality      = "quality_certificate"
)

// Catalog lists every document type the register accepts.
var Catalog = []DocType{
	{Phyto, "Phytosanitary certificate", "National plant protection organisation of the exporting country",
		"The plants or plant products were inspected and are free of quarantine pests (IPPC ISPM 12)"},
	{Origin, "Certificate of origin", "Chamber of commerce or customs of the exporting country",
		"Where the goods were produced; decides the import duty and any trade-agreement preference"},
	{Health, "Veterinary health certificate", "Official veterinary authority of the exporting country",
		"The animals or animal products meet the importing country's animal and public health rules (WOAH)"},
	{Analysis, "Certificate of analysis", "Accredited laboratory (ISO/IEC 17025)",
		"Laboratory results: moisture, mycotoxins such as aflatoxin, pesticide residues, purity or composition"},
	{Fumigation, "Fumigation certificate", "Licensed fumigation company",
		"The goods or their wooden packaging were treated against pests (often required for grain and pulses)"},
	{Organic, "Organic certificate / certificate of inspection", "Accredited organic control body",
		"The goods were produced and certified organic under the destination's organic rules"},
	{Catch, "Catch certificate", "Flag state of the fishing vessel",
		"The fish was caught legally (EU IUU regulation 1005/2008)"},
	{Halal, "Halal certificate", "Halal certification body recognised by the importing country",
		"Slaughter and processing meet halal requirements"},
	{PriorNotice, "FDA prior notice confirmation", "Importer or agent, filed with the US FDA",
		"The US Food and Drug Administration was told about the food shipment before arrival"},
	{BillOfLading, "Bill of lading / transport document", "Carrier",
		"The goods were loaded for shipment; the title document under most documentary payments"},
	{Invoice, "Commercial invoice", "Seller", "The price, quantity and terms customs value the goods by"},
	{PackingList, "Packing list", "Seller", "What is in each package, pallet or container"},
	{Weight, "Weight certificate", "Independent surveyor or public weighbridge", "The weight loaded or landed"},
	{Quality, "Quality / inspection certificate", "Independent inspection company (e.g. a GAFTA or FOSFA approved superintendent)",
		"The goods matched the contract quality when loaded"},
}

// Doc returns the catalog entry for code.
func Doc(code string) (DocType, bool) {
	for _, d := range Catalog {
		if d.Code == code {
			return d, true
		}
	}
	return DocType{}, false
}

// Category is a product's trade-document category.
type Category string

// Categories.
const (
	FreshProduce   Category = "fresh_produce"   // fruit, vegetables, potatoes, flowers
	GrainsOilseeds Category = "grains_oilseeds" // cereals, pulses, oilseeds, nuts, coffee, cocoa, spices, dried fruit
	Seeds          Category = "seeds"           // seed for sowing
	LiveAnimals    Category = "live_animals"
	AnimalProducts Category = "animal_products" // meat, dairy, eggs, honey
	Fish           Category = "fish"
	Processed      Category = "processed_food" // oils, sugar, flour, juice, canned food
	Inputs         Category = "farm_inputs"    // fertiliser, feed additives, agrochemicals
)

// Categories lists every category.
var Categories = []Category{FreshProduce, GrainsOilseeds, Seeds, LiveAnimals, AnimalProducts, Fish, Processed, Inputs}

// ValidCategory reports whether c is a known category.
func ValidCategory(c string) bool { return slices.Contains(Categories, Category(c)) }

// keywords maps product words to categories; the first category whose word appears wins, in
// the order below (so "seed potatoes" is seeds and "potato flour" processed food).
var keywords = []struct {
	cat   Category
	words []string
}{
	{Seeds, []string{"seed for sowing", "seed potato", "seed potatoes", "planting seed", "seeds for sowing"}},
	{Inputs, []string{"fertiliser", "fertilizer", "urea", "potash", "phosphate", "pesticide", "herbicide", "agrochemical"}},
	{Processed, []string{"flour", "oil", "sugar", "juice", "canned", "frozen", "puree", "paste", "starch", "meal", "malt", "wine", "processed"}},
	{Fish, []string{"fish", "tuna", "salmon", "shrimp", "prawn", "tilapia", "sardine", "squid", "seafood", "crab", "lobster", "octopus"}},
	{LiveAnimals, []string{"live cattle", "live sheep", "live goats", "live pigs", "live poultry", "livestock", "feeder cattle", "calves", "lambs", "chicks"}},
	{AnimalProducts, []string{"beef", "pork", "mutton", "lamb meat", "goat meat", "chicken", "poultry", "meat", "milk", "dairy", "cheese", "butter", "egg", "honey", "wool", "hides", "skins"}},
	{GrainsOilseeds, []string{"wheat", "maize", "corn", "rice", "barley", "sorghum", "millet", "oat", "rye", "soy", "soybean", "rapeseed", "canola", "sunflower",
		"groundnut", "peanut", "sesame", "lentil", "chickpea", "bean", "pea", "cashew", "almond", "walnut", "hazelnut", "pistachio", "nut", "coffee",
		"cocoa", "tea", "pepper", "spice", "cumin", "turmeric", "ginger", "vanilla", "raisin", "date", "dried", "cotton", "copra", "grain", "pulse"}},
	{FreshProduce, []string{"potato", "tomato", "onion", "garlic", "cabbage", "carrot", "banana", "apple", "orange", "citrus", "mango", "avocado",
		"grape", "pineapple", "melon", "watermelon", "lemon", "lime", "berry", "berries", "strawberry", "cucumber", "pepper fresh", "lettuce",
		"cassava", "yam", "sweet potato", "papaya", "pear", "peach", "plum", "cherry", "kiwi", "flower", "vegetable", "fruit"}},
}

// matchers are the keywords as whole-word patterns (a plural "s" or "es" allowed), so "oil" does
// not match "oilseeds" and "pea" does not match "peanut".
var matchers = func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(keywords))
	for i, k := range keywords {
		ws := make([]string, len(k.words))
		for j, w := range k.words {
			ws[j] = regexp.QuoteMeta(w)
		}
		out[i] = regexp.MustCompile(`\b(?:` + strings.Join(ws, "|") + `)(?:s|es)?\b`)
	}
	return out
}()

// CategoryOf guesses a product's category from its name; it falls back to fresh produce (the
// strictest plant rules) when nothing matches.
func CategoryOf(product string) Category {
	p := strings.ToLower(strings.TrimSpace(product))
	for i, m := range matchers {
		if m.MatchString(p) {
			return keywords[i].cat
		}
	}
	return FreshProduce
}

// EU27 are the European Union member states (ISO codes; Greece is GR).
var EU27 = []string{"AT", "BE", "BG", "HR", "CY", "CZ", "DK", "EE", "FI", "FR", "DE", "GR", "HU", "IE", "IT", "LV", "LT",
	"LU", "MT", "NL", "PL", "PT", "RO", "SK", "SI", "ES", "SE"}

// halalImport are importing countries whose rules require a halal certificate for meat.
var halalImport = []string{"SA", "AE", "QA", "KW", "BH", "OM", "MY", "ID", "BN"}

// Requirement is one document a corridor needs, with the reason.
type Requirement struct {
	DocType
	Reason string `json:"reason"`
}

// Lane is what Required needs to know about a deal.
type Lane struct {
	Origin, Destination string // ISO 3166 two-letter codes
	Product             string
	Category            Category // "" = CategoryOf(Product)
	Organic             bool
}

// Required returns the documents a deal on lane must deliver before the seller is paid, in a
// stable order. A domestic deal needs none by default (an organic claim still needs its
// certificate); the buyer can always require more.
func Required(l Lane) ([]Requirement, error) {
	o, d := strings.ToUpper(l.Origin), strings.ToUpper(l.Destination)
	if len(o) != 2 || len(d) != 2 {
		return nil, fmt.Errorf("origin and destination must be ISO 3166 two-letter codes")
	}
	cat := l.Category
	if cat == "" {
		cat = CategoryOf(l.Product)
	}
	if !ValidCategory(string(cat)) {
		return nil, fmt.Errorf("unknown category %q", cat)
	}
	var out []Requirement
	add := func(code, reason string) {
		for _, r := range out {
			if r.Code == code {
				return
			}
		}
		dt, _ := Doc(code)
		out = append(out, Requirement{DocType: dt, Reason: reason})
	}
	euDest := slices.Contains(EU27, d)
	if o != d && !(euDest && slices.Contains(EU27, o)) { // EU single market: no border checks inside
		add(Origin, "Customs at destination need the origin to apply the right duty")
		switch cat {
		case FreshProduce, GrainsOilseeds, Seeds:
			add(Phyto, "Plants and plant products crossing a border need the exporting country's phytosanitary certificate (IPPC)")
		case LiveAnimals, AnimalProducts:
			add(Health, "Animals and animal products crossing a border need an official veterinary certificate (WOAH)")
		case Fish:
			add(Health, "Fishery products crossing a border need an official health certificate")
		}
		switch cat {
		case GrainsOilseeds:
			add(Analysis, "Grains, nuts and spices are checked for moisture, mycotoxins (aflatoxin) and pesticide residues at the border")
		case Seeds:
			add(Analysis, "Seed lots need germination and purity results (ISTA certificate)")
		case Processed, Inputs:
			add(Analysis, "Processed food and farm inputs are valued and checked by their composition")
		}
		if cat == Fish && euDest {
			add(Catch, "The EU admits wild-caught fish only with a flag-state catch certificate (regulation 1005/2008)")
		}
		if (cat == AnimalProducts || cat == LiveAnimals) && slices.Contains(halalImport, d) {
			add(Halal, "This destination admits meat and poultry only with a recognised halal certificate")
		}
		if d == "US" && cat != Inputs && cat != LiveAnimals && cat != Seeds {
			add(PriorNotice, "Every food shipment into the United States needs prior notice to the FDA before it arrives")
		}
	}
	if l.Organic {
		add(Organic, "The deal is sold as organic, so it must carry the organic certificate")
	}
	return out, nil
}

// Codes returns the document codes of reqs.
func Codes(reqs []Requirement) []string {
	out := make([]string, len(reqs))
	for i, r := range reqs {
		out[i] = r.Code
	}
	return out
}
