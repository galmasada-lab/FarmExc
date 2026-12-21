package board

import "sort"

// Product-specific quality, so "grade A" means the same thing to the farmer and the buyer. Each
// catalogue group has the parameters traders actually write into contracts, with the limit's
// direction, and the official grade schemes that name classes (UNECE for fresh produce, Codex
// for grains, pulses and oils). Values on the wire are hundredths of the unit (D3).

type product struct {
	group string
	name  string
}

// Param is one measurable quality parameter.
type Param struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Unit  string `json:"unit"`
	// Limit says which way the stated value binds: "max" (at most), "min" (at least) or "about".
	Limit string `json:"limit"`
	// Typical is a common contract value in hundredths, shown as a hint.
	Typical int64 `json:"typical,omitempty"`
	// Hi is the largest value accepted (hundredths), to catch typing mistakes.
	Hi int64 `json:"hi"`
}

// Spec is the quality form of one product group.
type Spec struct {
	Group     string   `json:"group"`
	Params    []Param  `json:"params"`
	Grades    []string `json:"grades"`
	Standards []string `json:"standards"` // the official texts the grades come from
}

// Certifications a listing may claim (simulated: not verified in simulation mode).
var Certifications = []string{
	"globalgap", "organic_eu", "organic_usda", "organic_jas", "fairtrade", "rainforest_alliance",
	"halal", "kosher", "haccp", "iso22000", "brcgs", "fssc22000",
}

var (
	moisture  = Param{Code: "moisture_pct", Label: "Moisture", Unit: "%", Limit: "max", Typical: 1400, Hi: 9000}
	foreign   = Param{Code: "foreign_matter_pct", Label: "Foreign matter", Unit: "%", Limit: "max", Typical: 200, Hi: 5000}
	damaged   = Param{Code: "damaged_pct", Label: "Damaged or defective", Unit: "%", Limit: "max", Typical: 300, Hi: 10000}
	aflatoxin = Param{Code: "aflatoxin_ppb", Label: "Aflatoxin", Unit: "ppb", Limit: "max", Typical: 1000, Hi: 100000}
	size      = Param{Code: "size_mm", Label: "Size (diameter or caliber)", Unit: "mm", Limit: "min", Hi: 50000}
	defects   = Param{Code: "defects_pct", Label: "Defects (bruises, rot, pests)", Unit: "%", Limit: "max", Typical: 500, Hi: 10000}
)

var unece = []string{"UNECE Extra Class", "UNECE Class I", "UNECE Class II", "Processing grade"}

var specs = map[string]Spec{
	"cereals": {Params: []Param{moisture, foreign,
		{Code: "protein_pct", Label: "Protein (dry basis)", Unit: "%", Limit: "min", Typical: 1150, Hi: 3000},
		{Code: "test_weight_kghl", Label: "Test weight", Unit: "kg/hl", Limit: "min", Typical: 7600, Hi: 10000},
		{Code: "broken_pct", Label: "Broken grains", Unit: "%", Limit: "max", Typical: 300, Hi: 10000},
		{Code: "falling_number_s", Label: "Falling number", Unit: "s", Limit: "min", Typical: 25000, Hi: 100000},
		aflatoxin},
		Grades:    []string{"Grade 1", "Grade 2", "Grade 3", "Feed grade"},
		Standards: []string{"Codex CXS 199-1995 (wheat and durum)", "Codex CXS 153-1985 (maize)", "Codex CXS 198-1995 (rice)", "Codex CXS 172-1989 (sorghum)"}},
	"pulses": {Params: []Param{moisture, foreign, damaged,
		{Code: "split_pct", Label: "Split or broken", Unit: "%", Limit: "max", Typical: 200, Hi: 10000}},
		Grades:    []string{"Grade 1", "Grade 2", "Grade 3"},
		Standards: []string{"Codex CXS 171-1989 (certain pulses)"}},
	"oilseeds": {Params: []Param{moisture, foreign,
		{Code: "oil_pct", Label: "Oil content", Unit: "%", Limit: "min", Typical: 4000, Hi: 8000},
		{Code: "ffa_pct", Label: "Free fatty acids (as oleic)", Unit: "%", Limit: "max", Typical: 200, Hi: 5000},
		aflatoxin},
		Grades:    []string{"Grade 1", "Grade 2", "Crushing grade"},
		Standards: []string{"Codex CXS 210-1999 (named vegetable oils)", "Codex CXS 33-1981 (olive oils)"}},
	"nuts": {Params: []Param{moisture, damaged, aflatoxin,
		{Code: "kernel_count_per_kg", Label: "Kernels per kg", Unit: "count", Limit: "max", Hi: 100000000}},
		Grades:    []string{"UNECE Extra Class", "UNECE Class I", "UNECE Class II"},
		Standards: []string{"UNECE DDP standards (dry and dried produce)"}},
	"fruits": {Params: []Param{size, defects,
		{Code: "brix", Label: "Sugar (Brix)", Unit: "°Bx", Limit: "min", Hi: 9000},
		{Code: "firmness_kgcm2", Label: "Firmness", Unit: "kg/cm²", Limit: "min", Hi: 5000},
		moisture},
		Grades:    unece,
		Standards: []string{"UNECE FFV standards (fresh fruit and vegetables)", "Codex standards for fresh fruits"}},
	"vegetables": {Params: []Param{size, defects,
		{Code: "dry_matter_pct", Label: "Dry matter", Unit: "%", Limit: "min", Hi: 10000}},
		Grades:    unece,
		Standards: []string{"UNECE FFV standards (fresh fruit and vegetables)"}},
	"roots": {Params: []Param{size, defects,
		{Code: "dry_matter_pct", Label: "Dry matter", Unit: "%", Limit: "min", Typical: 2000, Hi: 10000}},
		Grades:    unece,
		Standards: []string{"UNECE FFV-52 (ware potatoes)", "Codex CXS 238-2003 (cassava)"}},
	"stimulants": {Params: []Param{moisture,
		{Code: "screen_size", Label: "Screen size (1/64 inch)", Unit: "screen", Limit: "min", Typical: 1500, Hi: 2500},
		{Code: "defects_per_300g", Label: "Defects per 300 g", Unit: "count", Limit: "max", Typical: 1200, Hi: 100000},
		{Code: "bean_count_per_100g", Label: "Bean count per 100 g", Unit: "count", Limit: "max", Typical: 10000, Hi: 100000},
		{Code: "mouldy_pct", Label: "Mouldy beans", Unit: "%", Limit: "max", Typical: 300, Hi: 10000}},
		Grades:    []string{"Grade 1 (specialty)", "Grade 2 (premium)", "Grade 3 (exchange)", "Grade 4 (standard)", "Off grade"},
		Standards: []string{"ISO 10470 (green coffee defect chart)", "ISO 2451 (cocoa beans)", "ISO 3720 (black tea)"}},
	"sugar": {Params: []Param{moisture,
		{Code: "polarization", Label: "Polarization", Unit: "°Z", Limit: "min", Typical: 9600, Hi: 10000}},
		Grades:    []string{"Raw (VHP)", "Refined"},
		Standards: []string{"Codex CXS 212-1999 (sugars)"}},
	"fibres": {Params: []Param{moisture,
		{Code: "staple_mm", Label: "Staple length", Unit: "mm", Limit: "min", Typical: 2800, Hi: 6000},
		{Code: "micronaire", Label: "Micronaire", Unit: "mic", Limit: "about", Typical: 420, Hi: 1000}},
		Grades:    []string{"Good Middling", "Strict Middling", "Middling", "Strict Low Middling"},
		Standards: []string{"USDA universal cotton standards"}},
	"dairy": {Params: []Param{
		{Code: "fat_pct", Label: "Fat", Unit: "%", Limit: "min", Typical: 350, Hi: 10000},
		{Code: "protein_pct", Label: "Protein", Unit: "%", Limit: "min", Typical: 320, Hi: 10000},
		{Code: "scc_k_ml", Label: "Somatic cells", Unit: "thousand/ml", Limit: "max", Typical: 40000, Hi: 10000000},
		{Code: "bacteria_k_ml", Label: "Bacteria (total plate count)", Unit: "thousand/ml", Limit: "max", Typical: 10000, Hi: 10000000}},
		Grades:    []string{"Grade A", "Manufacturing grade"},
		Standards: []string{"Codex CXS 206-1999 (milk and milk products)"}},
	"animals": {Params: []Param{
		{Code: "live_weight_kg", Label: "Average live weight", Unit: "kg", Limit: "about", Hi: 200000},
		{Code: "age_months", Label: "Average age", Unit: "months", Limit: "about", Hi: 30000}},
		Grades:    []string{"Prime", "Choice", "Standard", "Breeding stock"},
		Standards: []string{"WOAH Terrestrial Animal Health Code (health certification)"}},
	"meat": {Params: []Param{
		{Code: "fat_pct", Label: "Visible fat", Unit: "%", Limit: "max", Hi: 10000},
		{Code: "core_temp_c", Label: "Core temperature", Unit: "°C", Limit: "max", Typical: 400, Hi: 2000}},
		Grades:    []string{"Grade 1", "Grade 2", "Manufacturing"},
		Standards: []string{"UNECE meat standards (bovine, ovine, porcine, chicken)"}},
	"eggs": {Params: []Param{
		{Code: "egg_weight_g", Label: "Egg weight", Unit: "g", Limit: "min", Typical: 5300, Hi: 10000},
		defects},
		Grades:    []string{"XL", "L", "M", "S"},
		Standards: []string{"UNECE EGG-1 (hen eggs)"}},
	"animal-other": {Params: []Param{moisture, foreign}, Grades: []string{"Grade 1", "Grade 2"}},
	"processed":    {Params: []Param{moisture, foreign}, Grades: []string{"Grade 1", "Grade 2"}},
	"totals":       {Params: []Param{moisture, foreign}, Grades: []string{"Grade 1", "Grade 2"}},
}

// SpecFor returns the quality form of a product (FAO item code); ok is false for unknown codes.
func SpecFor(fao int) (Spec, bool) {
	p, ok := catalogue[fao]
	if !ok {
		return Spec{}, false
	}
	sp, ok := specs[p.group]
	if !ok {
		sp = specs["processed"]
	}
	sp.Group = p.group
	return sp, true
}

// ProductName returns the catalogue's English name of a product.
func ProductName(fao int) string { return catalogue[fao].name }

// Groups returns every group's spec, sorted by group (for the quality reference endpoint).
func Groups() []Spec {
	out := make([]Spec, 0, len(specs))
	for g, sp := range specs {
		sp.Group = g
		out = append(out, sp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out
}
