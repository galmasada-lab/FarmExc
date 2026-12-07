package rescue

import "github.com/galmasada-lab/farmexc/server/internal/logistics"

func demoLoc(name, cc, port string, latE6, lonE6 int64) logistics.Location {
	return logistics.Location{Name: name, Country: cc, Port: port, Point: logistics.Point{LatE6: latE6, LonE6: lonE6}}
}

// DemoDestinations are simulated destinations for simulation mode, modelled on the Bangladesh
// potato worked example (docs/research/worked-example-bangladesh-potatoes.md): prices are the
// example's figures and assumptions at Tk 120 = US$1. Every name says "simulated"; real
// buyers replace them as they join.
func DemoDestinations() []Destination {
	const tk = 100000 / 120 // cents per tonne for Tk 1/kg
	dhaka := demoLoc("Dhaka", "BD", "", 23810000, 90410000)
	return []Destination{
		{ID: "sim-my-importer-potato", Name: "Simulated importer, Port Klang (Malaysia)", Kind: Commercial, Product: "potato", Pathway: "fresh",
			Location: demoLoc("Port Klang", "MY", "MYPKG", 3000000, 101390000), PriceCentsPerT: 29000, CapacityKg: 260000, Grades: []string{"A"}, RiskBps: 300},
		{ID: "sim-bd-crisps", Name: "Simulated crisps plant, Dhaka", Kind: Processor, Product: "potato", Pathway: "fries_crisps",
			Location: dhaka, PriceCentsPerT: 14 * tk, CapacityKg: 100000},
		{ID: "sim-bd-flakes", Name: "Simulated flakes and starch plant, Dhaka", Kind: Processor, Product: "potato", Pathway: "flakes_flour_starch",
			Location: dhaka, PriceCentsPerT: 12 * tk, CapacityKg: 300000},
		{ID: "sim-wfp-bd-potato", Name: "Simulated WFP local purchase, Cox's Bazar", Kind: Humanitarian, Product: "potato", Pathway: "food_bank_humanitarian",
			Location: demoLoc("Cox's Bazar", "BD", "", 21430000, 92010000), PriceCentsPerT: 11 * tk, CapacityKg: 100000, Grades: []string{"A", "B"}},
		{ID: "sim-bd-foodbank-potato", Name: "Simulated food bank, Dhaka", Kind: FoodBank, Product: "potato", Pathway: "food_bank_humanitarian",
			Location: dhaka, PriceCentsPerT: 4 * tk, CapacityKg: 50000},
		{ID: "sim-bd-biogas-potato", Name: "Simulated biogas plant, Bogura", Kind: Feed, Product: "potato", Pathway: "feed_biogas",
			Location: demoLoc("Bogura", "BD", "", 24850000, 89370000), PriceCentsPerT: 1 * tk},
	}
}
