package rescue

// Acceptance test: the Bangladesh potato surplus (docs/research/worked-example-bangladesh-potatoes.md).
// ~1 Mt of potatoes stranded in northern cold stores in Dec 2026; gate price Tk 7–9/kg; new crop
// mid-December. Prices converted at Tk 120 = US$1; (A) marks the worked example's assumptions.

import (
	"context"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

func loc(name, cc string, lat, lon float64) logistics.Location {
	return logistics.Location{Name: name, Country: cc, Point: logistics.Point{LatE6: int64(lat * 1e6), LonE6: int64(lon * 1e6)}}
}

var (
	bdNow     = time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	bdHarvest = time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	bdSellBy  = time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC) // new crop arrives; window closes
	bogura    = loc("Bogura cold store", "BD", 24.85, 89.37)
	joypurhat = loc("Joypurhat cold store", "BD", 25.10, 89.02)
	naogaon   = loc("Naogaon cold store", "BD", 24.80, 88.93)
	dhaka     = loc("Dhaka", "BD", 23.81, 90.41)
	coxs      = loc("Cox's Bazar", "BD", 21.43, 92.01)
	klang     = logistics.Location{Name: "Port Klang importer", Country: "MY", Port: "MYPKG", Point: logistics.Point{LatE6: 3000000, LonE6: 101390000}}
)

const tk = 100000 / 120 // US cents per tonne for Tk 1/kg: 1,000 Tk/t ÷ 120 = US$8.33 = 833 cents

func bdLots() []Lot {
	lot := func(id string, l logistics.Location, grade string, t, tempC int64) Lot {
		return Lot{ID: id, Owner: "coop-" + id, Product: "potato", Variety: "Diamant", Grade: grade, Kg: t * 1000,
			Location: l, Storage: Cold, StorageTempC: tempC, HarvestedAt: bdHarvest, SellBy: bdSellBy}
	}
	near := joypurhat
	near.Name, near.Point.LatE6 = "Joypurhat cold store 2", near.Point.LatE6+100000
	return []Lot{
		lot("L1", bogura, "A", 52, 3),
		lot("L2", joypurhat, "A", 18, 3),
		lot("L3", near, "A", 8, 3),
		lot("L4", naogaon, "B", 40, 3),
		lot("L5", bogura, "C", 30, 3),
		lot("L6", bogura, "A", 20, 9), // kept warm enough for fries and crisps
	}
}

func bdDests() []Destination {
	return []Destination{
		{ID: "my-importer", Name: "Port Klang importer", Kind: Commercial, Product: "potato", Pathway: "fresh", Location: klang,
			PriceCentsPerT: 29000, CapacityKg: 78000, Grades: []string{"A"}, RiskBps: 300, Simulated: true}, // US$0.28–0.30/kg
		{ID: "fries", Name: "Crisps plant, Dhaka", Kind: Processor, Product: "potato", Pathway: "fries_crisps", Location: dhaka,
			PriceCentsPerT: 14 * tk, CapacityKg: 20000, Simulated: true}, // Tk 14/kg (A)
		{ID: "flakes", Name: "Flakes and starch plant, Dhaka", Kind: Processor, Product: "potato", Pathway: "flakes_flour_starch", Location: dhaka,
			PriceCentsPerT: 12 * tk, CapacityKg: 60000, Simulated: true}, // Tk 12/kg (A)
		{ID: "wfp-bd", Name: "WFP Bangladesh (Cox's Bazar local purchase)", Kind: Humanitarian, Product: "potato", Pathway: "food_bank_humanitarian",
			Location: coxs, PriceCentsPerT: 11 * tk, CapacityKg: 20000, Grades: []string{"A", "B"}, Simulated: true},
		{ID: "foodbank", Name: "Food bank, Dhaka", Kind: FoodBank, Product: "potato", Pathway: "food_bank_humanitarian", Location: dhaka,
			PriceCentsPerT: 4 * tk, CapacityKg: 15000, Simulated: true},
		{ID: "biogas", Name: "Biogas plant, Bogura", Kind: Feed, Product: "potato", Pathway: "feed_biogas", Location: bogura,
			PriceCentsPerT: 1 * tk, Simulated: true},
	}
}

// bdEnv prices Chattogram → Port Klang at exactly oceanCents per 40' ventilated container (a
// reefer container at 1.4× that).
func bdEnv(now time.Time, oceanCents int64) Env {
	t := logistics.DefaultTables()
	for i := range t.Lanes {
		if ln := &t.Lanes[i]; ln.From == "BDCGP" && ln.To == "MYPKG" {
			c := oceanCents
			if ln.Reefer {
				c = c * 14 / 10
			}
			ln.CentsLow, ln.CentsHigh = c, c
		}
	}
	return Env{Catalog: DefaultCatalog(), Rates: t, Corridors: t.Corridors, Now: now}
}

func kgTo(p *Plan, dest string) int64 {
	var kg int64
	for _, a := range p.Assignments {
		if a.DestID == dest {
			kg += a.Kg
		}
	}
	return kg
}

func TestBangladeshRanking(t *testing.T) {
	env := bdEnv(bdNow, 225000)
	opts, rej, err := Evaluate(context.Background(), env, bdLots()[0], bdDests())
	if err != nil {
		t.Fatal(err)
	}
	// The ladder emerges from net value: export > processor > humanitarian > food bank > feed > fallback.
	want := []string{"my-importer", "flakes", "wfp-bd", "foodbank", "biogas", FallbackID("L1")}
	if len(opts) != len(want) {
		t.Fatalf("options %d: %+v", len(opts), opts)
	}
	for i, id := range want {
		if opts[i].DestID != id {
			t.Fatalf("rank %d: got %s want %s", i, opts[i].DestID, id)
		}
	}
	// Cold-stored at 3 °C: the fries plant must reject it (§11).
	if len(rej) != 1 || rej[0].DestID != "fries" || rej[0].Reason != RejColdTemp {
		t.Fatalf("rejections %+v", rej)
	}
	ex := opts[0]
	// Landed cost per 40' container (26 t) must match the worked example's US$0.19–0.26/kg:
	// potatoes at Tk 9/kg + grading + truck + port + ocean + clearance.
	landed := 9*tk*26 + (ex.PrepCentsPerT+ex.FreightCentsPerT)*26
	if landed < 19*26000 || landed > 26*26000 {
		t.Fatalf("landed %d cents per container (US$%d.%02d/kg)", landed, landed/26000, landed/260%100)
	}
	// The farmer nets more than the Tk 9/kg cold-store gate price.
	if ex.NetCentsPerT <= 9*tk {
		t.Fatalf("export net %d ≤ gate %d", ex.NetCentsPerT, 9*tk)
	}
	if ex.Corridor != logistics.Allowed || len(ex.Documents) == 0 || ex.DaysLeft < 7 {
		t.Fatalf("export option %+v", ex)
	}
}

func TestBangladeshPlanCheapFreight(t *testing.T) {
	env := bdEnv(bdNow, 225000)
	lots := bdLots()
	p, err := Optimise(context.Background(), env, lots, bdDests(), OptimiseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, l := range lots {
		total += l.Kg
	}
	if p.TotalKg != total || kgTo(p, "my-importer")+kgTo(p, "fries")+kgTo(p, "flakes")+kgTo(p, "wfp-bd")+kgTo(p, "foodbank")+kgTo(p, "biogas") != total {
		t.Fatalf("every kg must be placed with a real buyer: %+v", p.KgByKind)
	}
	// All 78 t of grade A in the cold stores fills the importer: 3 full containers, the two
	// Joypurhat lots pooled into one.
	if kgTo(p, "my-importer") != 78000 {
		t.Fatalf("export %d kg", kgTo(p, "my-importer"))
	}
	var exportLoads int
	for _, ld := range p.Loads {
		if ld.DestID == "my-importer" {
			exportLoads++
			if ld.Load.Kg != 26000 {
				t.Fatalf("part-empty container %+v", ld.Load)
			}
		}
	}
	if exportLoads != 3 {
		t.Fatalf("export containers %d", exportLoads)
	}
	// The warm-stored lot is the only one the crisps plant can take.
	if kgTo(p, "fries") != 20000 {
		t.Fatalf("fries %d", kgTo(p, "fries"))
	}
	for _, a := range p.Assignments {
		if a.DestID == "fries" && a.LotID != "L6" {
			t.Fatalf("cold-stored lot sent to fries: %+v", a)
		}
	}
	// Flakes plant is full; grade C (no humanitarian outlet) gets priority there, grade B's
	// overflow goes to WFP: lot L4 is split.
	if kgTo(p, "flakes") != 60000 || kgTo(p, "wfp-bd") != 10000 {
		t.Fatalf("flakes %d wfp %d", kgTo(p, "flakes"), kgTo(p, "wfp-bd"))
	}
	if s := Splits(p)["L4"]; len(s) != 2 || s[0].Kind != Processor || s[1].Kind != Humanitarian {
		t.Fatalf("L4 split %+v", s)
	}
	if kgTo(p, FallbackID("L5"))+kgTo(p, "foodbank")+kgTo(p, "biogas") != 0 {
		t.Fatal("nothing should need the bottom rungs in this scenario")
	}
	im := ImpactOf(p)
	if im.RescuedKg != total || im.FoodKg != total || im.Meals != 10000*1000/544 || im.FarmerCents != p.NetCents || !p.Simulated {
		t.Fatalf("impact %+v", im)
	}
	// Real freight equals the sum of booked loads.
	var fr, lf int64
	for _, a := range p.Assignments {
		fr += a.FreightCents
	}
	for _, l := range p.Loads {
		lf += l.FreightCents
	}
	if d := lf - fr; d < 0 || d > int64(len(p.Loads)) {
		t.Fatalf("freight allocated %d vs loads %d", fr, lf)
	}
}

func TestBangladeshExpensiveFreightKeepsItHome(t *testing.T) {
	// At US$3,500 per container processing at home beats export for each lot (the worked
	// example: "freight decides").
	env := bdEnv(bdNow, 350000)
	opts, _, err := Evaluate(context.Background(), env, bdLots()[0], bdDests())
	if err != nil {
		t.Fatal(err)
	}
	if opts[0].DestID != "flakes" || opts[1].DestID != "my-importer" {
		t.Fatalf("ranking at expensive freight: %s, %s", opts[0].DestID, opts[1].DestID)
	}
	// With processing capacity to spare, nothing is exported.
	dests := bdDests()
	dests[2].CapacityKg = 0
	p, err := Optimise(context.Background(), env, bdLots(), dests, OptimiseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if kgTo(p, "my-importer") != 0 || p.TotalKg != 168000 {
		t.Fatalf("export at expensive freight: %d kg", kgTo(p, "my-importer"))
	}
	// But when the processors are full, export is still the best home for grade A even at
	// US$3,500: the optimiser looks at all lots together, not one at a time.
	p, _ = Optimise(context.Background(), env, bdLots(), bdDests(), OptimiseOptions{})
	cheap, _ := Optimise(context.Background(), bdEnv(bdNow, 225000), bdLots(), bdDests(), OptimiseOptions{})
	if kgTo(p, "my-importer") != 78000 || p.NetCents >= cheap.NetCents {
		t.Fatalf("export %d kg, net %d vs cheap %d", kgTo(p, "my-importer"), p.NetCents, cheap.NetCents)
	}
}

func TestBangladeshClockClosesExport(t *testing.T) {
	// On 20 Dec only 11 days remain before the new crop: the 15-day sea route can't make it.
	env := bdEnv(time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), 225000)
	_, rej, err := Evaluate(context.Background(), env, bdLots()[0], bdDests())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rej {
		if r.DestID == "my-importer" && r.Reason == RejClock {
			found = true
		}
	}
	if !found {
		t.Fatalf("export must be rejected on the clock: %+v", rej)
	}
	// After the window, every lot still has its guaranteed fallback.
	env.Now = time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	p, err := Optimise(context.Background(), env, bdLots(), bdDests(), OptimiseOptions{})
	if err != nil || p.TotalKg != 168000 {
		t.Fatalf("%v %+v", err, p)
	}
}
