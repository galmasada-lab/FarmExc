package logistics

// Seed figures for the v0 rate tables. Every figure is an estimate and every quote built from
// them is marked Estimate; live partner quotes replace them through RateSource. Sources are cited
// per row; (A) marks an assumption from docs/research/worked-example-bangladesh-potatoes.md.

const srcRoad = "estimate: road US$100 per load + US$0.90/km per 26 t load (A), checked against Hapag-Lloyd inland tariff Pangaon→Chittagong US$450/40' (Q4 2026)"

// DefaultRoad is the road rate for a 26 t load (one 40' container or a heavy truck).
func DefaultRoad() RoadRate {
	return RoadRate{LoadKg: 26000, FixedCents: 10000, CentsPerKm: 90, KmPerDay: 500,
		ReeferSurchargePermille: 250, Source: srcRoad}
}

// DefaultNodes are the seed ports and airports.
func DefaultNodes() map[string]Node {
	n := []Node{
		{Code: "BDCGP", Point: Point{22312000, 91800000}, Country: "BD", OriginCents: 30000, DestCents: 30000}, // Chattogram; port, THC, phyto, documents US$300 (A)
		{Code: "MYPKG", Point: Point{3000000, 101390000}, Country: "MY", OriginCents: 30000, DestCents: 30000}, // Port Klang; clearance and handling US$300 (A)
		{Code: "SGSIN", Point: Point{1264000, 103840000}, Country: "SG", OriginCents: 30000, DestCents: 30000},
		{Code: "AEJEA", Point: Point{25011000, 55061000}, Country: "AE", OriginCents: 30000, DestCents: 35000},
		{Code: "LKCMB", Point: Point{6950000, 79850000}, Country: "LK", OriginCents: 30000, DestCents: 30000},
		{Code: "DAC", Point: Point{23843000, 90398000}, Country: "BD", OriginCents: 15000, DestCents: 15000}, // per tonne (air)
		{Code: "KUL", Point: Point{2745000, 101710000}, Country: "MY", OriginCents: 15000, DestCents: 15000},
	}
	m := make(map[string]Node, len(n))
	for _, x := range n {
		m[x.Code] = x
	}
	return m
}

// DefaultLanes are the seed main-haul lanes.
func DefaultLanes() []Lane {
	const ocean = "estimate (A): Chattogram container freight, 40' ventilated, 26 t; worked example US$1,500–3,000"
	return []Lane{
		{Mode: Ocean, From: "BDCGP", To: "MYPKG", LoadKg: 26000, CentsLow: 150000, CentsHigh: 300000, TransitDays: 12, Source: ocean},
		{Mode: Ocean, From: "BDCGP", To: "SGSIN", LoadKg: 26000, CentsLow: 140000, CentsHigh: 280000, TransitDays: 11, Source: ocean},
		{Mode: Ocean, From: "BDCGP", To: "AEJEA", LoadKg: 26000, CentsLow: 180000, CentsHigh: 350000, TransitDays: 18, Source: ocean},
		{Mode: Ocean, From: "BDCGP", To: "LKCMB", LoadKg: 26000, CentsLow: 120000, CentsHigh: 240000, TransitDays: 8, Source: ocean},
		{Mode: Ocean, From: "BDCGP", To: "MYPKG", LoadKg: 26000, CentsLow: 260000, CentsHigh: 420000, TransitDays: 12, Reefer: true, Source: "estimate (A): 40' reefer ≈ 1.4× dry"},
		{Mode: Air, From: "DAC", To: "KUL", LoadKg: 1000, CentsLow: 120000, CentsHigh: 180000, TransitDays: 1, Reefer: true, Source: "estimate (A): general perishables air rate US$1.2–1.8/kg"},
	}
}

// DefaultCorridors are the seed corridor rules. International pairs not listed are flagged.
func DefaultCorridors() *Corridors {
	phyto := []string{"phytosanitary certificate", "certificate of origin", "commercial invoice", "packing list"}
	return NewCorridors(
		CorridorRule{From: "BD", To: "MY", Status: Allowed, Phyto: true, Documents: phyto, Note: "potatoes: MY import duty 0% (A); MAQIS import permit"},
		CorridorRule{From: "BD", To: "SG", Status: Allowed, Phyto: true, Documents: phyto},
		CorridorRule{From: "BD", To: "AE", Status: Allowed, Phyto: true, Documents: phyto},
		CorridorRule{From: "BD", To: "LK", Status: Allowed, Phyto: true, Documents: phyto},
		CorridorRule{From: "BD", To: "NP", Status: Flagged, Phyto: true, LandBorder: true, Documents: append(phyto, "Indian transit permit"),
			Note: "overland via India transit; check transit permit before offering"},
	)
}

// DefaultTables is the v0 rate engine with all seed tables.
func DefaultTables() *Tables {
	return &Tables{Road: DefaultRoad(), Lanes: DefaultLanes(), Nodes: DefaultNodes(), Corridors: DefaultCorridors()}
}
