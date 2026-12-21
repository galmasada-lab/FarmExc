package contracts

import (
	"fmt"
	"strings"
)

// ---- Spreads ----

// spreadFamilies are products that can trade as inter-commodity spreads: substitutes with the
// same contract size and tick, so one spread price (leg 1 − leg 2, per unit) means the same
// thing on both legs. The shard router keeps each family in one engine so a spread is atomic.
var spreadFamilies = [][]string{
	{"WHT", "CRN", "BRL"}, // feed grains
	{"LCT", "FCT", "LHG"}, // livestock
	{"URE", "POT"},        // fertiliser
}

// Family returns the product's spread family key (its first member), or the code itself.
func Family(code string) string {
	for _, f := range spreadFamilies {
		for _, c := range f {
			if c == code {
				return f[0]
			}
		}
	}
	return code
}

// SpreadKind is "calendar" (two months of one product) or "inter-commodity".
func SpreadKind(a, b Contract) string {
	if a.Product.Code == b.Product.Code {
		return "calendar"
	}
	return "inter-commodity"
}

// CheckSpread reports whether a and b may trade as one spread order.
func CheckSpread(a, b Contract) error {
	switch {
	case a.IsSpot() || b.IsSpot():
		return fmt.Errorf("spreads are between futures months, not spot")
	case a.Symbol == b.Symbol:
		return fmt.Errorf("the two legs must differ")
	case a.Product.Code == b.Product.Code:
		return nil
	case Family(a.Product.Code) != Family(b.Product.Code):
		return fmt.Errorf("%s and %s are not a listed inter-commodity spread", a.Product.Code, b.Product.Code)
	case a.Product.TickCents != b.Product.TickCents || a.Product.Size != b.Product.Size:
		return fmt.Errorf("%s and %s have different contract sizes or ticks", a.Product.Code, b.Product.Code)
	}
	return nil
}

// ---- Delivery points and grades ----

// Grade is a deliverable quality with its price adjustment against the contract price.
type Grade struct {
	Name  string `json:"name"`
	Cents int64  `json:"adjustmentCents"` // per unit: 0 = par, negative = discount, positive = premium
	Spec  string `json:"spec"`            // what the grade means, in plain words
}

// Point is a delivery location with its location differential against the contract price.
type Point struct {
	Name    string `json:"name"`
	Country string `json:"country"` // ISO 3166-1 alpha-2
	Cents   int64  `json:"differentialCents"`
}

// Terms are a product's delivery terms. Futures that settle physically deliver at these points
// in these grades; spot deliveries through escrow use the same table, so a buyer pays the
// contract price adjusted for the grade the inspector certified and the location of the
// warehouse receipt.
type Terms struct {
	Grades []Grade `json:"grades"`
	Points []Point `json:"points"`
	Note   string  `json:"note,omitempty"`
}

var terms = map[string]Terms{
	"WHT": {Grades: []Grade{{"No. 2 milling", 0, "protein ≥ 11.5%, moisture ≤ 13.5%, test weight ≥ 76 kg/hl"}, {"No. 1 milling", 500, "protein ≥ 12.5%, test weight ≥ 78 kg/hl"}, {"No. 3 milling", -800, "protein ≥ 10.5%, test weight ≥ 74 kg/hl"}, {"feed grade", -2500, "sound wheat below milling grade"}},
		Points: []Point{{"Ashdod port", "IL", 0}, {"Constanta port", "RO", -300}, {"Rouen port", "FR", 0}, {"Gulf of Mexico (Houston)", "US", 200}, {"Novorossiysk port", "RU", -500}}},
	"CRN": {Grades: []Grade{{"No. 2 yellow", 0, "moisture ≤ 15%, damaged kernels ≤ 5%"}, {"No. 1 yellow", 200, "damaged kernels ≤ 3%"}, {"No. 3 yellow", -400, "damaged kernels ≤ 7%"}},
		Points: []Point{{"Gulf of Mexico (Houston)", "US", 0}, {"Santos port", "BR", -200}, {"Odesa port", "UA", -300}, {"Ashdod port", "IL", 600}}},
	"SOY": {Grades: []Grade{{"No. 2 yellow", 0, "moisture ≤ 13%, foreign material ≤ 2%"}, {"No. 1 yellow", 300, "foreign material ≤ 1%"}, {"No. 3 yellow", -600, "foreign material ≤ 3%"}},
		Points: []Point{{"Gulf of Mexico (Houston)", "US", 0}, {"Paranaguá port", "BR", -300}, {"Rosario", "AR", -500}}},
	"RCE": {Grades: []Grade{{"No. 2 long grain rough", 0, "milling yield ≥ 65/70"}, {"No. 1 long grain rough", 400, "milling yield ≥ 68/72"}, {"No. 3 long grain rough", -700, "milling yield ≥ 62/68"}},
		Points: []Point{{"Bangkok", "TH", 0}, {"Ho Chi Minh City", "VN", -200}, {"Stuttgart, Arkansas", "US", 500}}},
	"BRL": {Grades: []Grade{{"Feed barley", 0, "test weight ≥ 62 kg/hl, moisture ≤ 14.5%"}, {"Malting barley", 3000, "germination ≥ 95%, protein 9.5–11.5%"}},
		Points: []Point{{"Rouen port", "FR", 0}, {"Constanta port", "RO", -300}, {"Geelong port", "AU", 200}}},
	"CNL": {Grades: []Grade{{"No. 1 canola", 0, "oil ≥ 40%, green seed ≤ 2%"}, {"No. 2 canola", -1500, "green seed ≤ 6%"}},
		Points: []Point{{"Vancouver", "CA", 0}, {"Hamburg port", "DE", 500}, {"Kwinana", "AU", -200}}},
	"KCA": {Grades: []Grade{{"Exchange grade washed arabica", 0, "screen 15+, ≤ 23 defects per 300 g, cup clean"}, {"Specialty (SCA 80+)", 30000, "cupping score ≥ 80"}, {"Below exchange grade", -40000, "24–40 defects per 300 g"}},
		Points: []Point{{"Antwerp", "BE", 0}, {"Hamburg port", "DE", 0}, {"New York", "US", 2000}, {"Santos port", "BR", -5000}}},
	"CCO": {Grades: []Grade{{"Good fermented main crop", 0, "≤ 5% mouldy, ≤ 5% slaty, ≤ 100 beans per 100 g"}, {"Fair fermented", -15000, "≤ 10% slaty"}},
		Points: []Point{{"Amsterdam", "NL", 0}, {"Antwerp", "BE", 0}, {"Abidjan", "CI", -8000}, {"Tema", "GH", -8000}}},
	"SGR": {Grades: []Grade{{"Raw cane 96° pol", 0, "polarisation 96°"}, {"Raw cane 98° pol", 300, "polarisation 98°, 0.3 premium per degree"}},
		Points: []Point{{"Santos FOB", "BR", 0}, {"Bangkok FOB", "TH", 400}, {"Durban FOB", "ZA", 200}}},
	"CTN": {Grades: []Grade{{"Strict low middling 1-1/16\"", 0, "staple 1-1/16 in, micronaire 3.5–4.9"}, {"Middling 1-1/8\"", 4000, "staple 1-1/8 in"}, {"Low middling 1\"", -6000, "staple 1 in"}},
		Points: []Point{{"Memphis", "US", 0}, {"Izmir", "TR", 1500}, {"Karachi", "PK", -1000}}},
	"OLV": {Grades: []Grade{{"Extra virgin", 0, "free acidity ≤ 0.8%, peroxide ≤ 20, panel test fault-free"}, {"Virgin", -60000, "free acidity ≤ 2.0%"}},
		Points: []Point{{"Jaén", "ES", 0}, {"Bari", "IT", 20000}, {"Sfax", "TN", -30000}, {"Kalamata", "GR", 10000}}},
	"DTE": {Grades: []Grade{{"Medjool large", 0, "18–22 fruit per 500 g, moisture 21–26%"}, {"Medjool jumbo", 100000, "≤ 17 fruit per 500 g"}, {"Medjool medium", -80000, "23–28 fruit per 500 g"}},
		Points: []Point{{"Jordan Valley", "IL", 0}, {"Jericho", "PS", -20000}, {"Coachella Valley", "US", 50000}}},
	"OJC": {Grades: []Grade{{"FCOJ 65° Brix", 0, "Brix 65, US Grade A"}, {"FCOJ 66° Brix", 3000, "Brix 66"}},
		Points: []Point{{"Rotterdam cold store", "NL", 0}, {"Santos cold store", "BR", -8000}, {"Wilmington cold store", "US", 5000}}},
	"LCT": {Grades: []Grade{{"Choice/Select 55/45", 0, "live steers 475–680 kg"}, {"Choice 65+", 4000, "≥ 65% Choice"}, {"Select", -6000, "≤ 35% Choice"}},
		Points: []Point{{"Approved yards, Texas", "US", 0}, {"Approved yards, Nebraska", "US", 1000}, {"Approved yards, Queensland", "AU", -5000}}},
	"FCT": {Grades: []Grade{{"Medium & Large No. 1", 0, "feeder steers 315–385 kg"}}, Note: "Cash settled against the FarmExc feeder index: no delivery."},
	"LHG": {Grades: []Grade{{"Lean carcass", 0, "51–52% lean"}}, Note: "Cash settled against the FarmExc hog index: no delivery."},
	"MLK": {Grades: []Grade{{"3.5% fat, 3.2% protein", 0, "class III equivalent"}}, Note: "Cash settled against the FarmExc milk index: no delivery."},
	"URE": {Grades: []Grade{{"Granular urea 46% N", 0, "nitrogen ≥ 46%, biuret ≤ 1%"}}, Note: "Cash settled against the FarmExc urea index: no delivery."},
	"POT": {Grades: []Grade{{"Granular MOP 60% K2O", 0, "K2O ≥ 60%"}}, Note: "Cash settled against the FarmExc potash index: no delivery."},
	"H2O": {Grades: []Grade{{"General security", 0, "allocation reliability ≥ 50%"}, {"High security", 50000, "allocation reliability ≥ 90%"}},
		Points: []Point{{"Murray–Darling Basin registry", "AU", 0}, {"California water registry", "US", 30000}}},
	"RFR": {Grades: []Grade{{"40 ft reefer", 0, "high cube, −25 °C to +25 °C"}}, Note: "Cash settled against the FarmExc route index: no delivery."},
}

// DeliveryTerms returns the product's grades and delivery points.
func (p Product) DeliveryTerms() Terms { return terms[p.Code] }

func norm(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// GradeAdjustment is the per-unit price adjustment for a grade name (case and spacing ignored).
// Unknown grades return ok=false: they are not deliverable at a listed adjustment.
func (p Product) GradeAdjustment(name string) (Grade, bool) {
	for _, g := range terms[p.Code].Grades {
		if norm(g.Name) == norm(name) {
			return g, true
		}
	}
	return Grade{}, false
}

// PointDifferential is the per-unit location differential for a delivery point name.
func (p Product) PointDifferential(name string) (Point, bool) {
	for _, pt := range terms[p.Code].Points {
		if norm(pt.Name) == norm(name) {
			return pt, true
		}
	}
	return Point{}, false
}
