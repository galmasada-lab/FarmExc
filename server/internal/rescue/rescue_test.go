package rescue

import (
	"context"
	"math/rand"
	"slices"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

func TestSeedLoadsAndBacksCatalog(t *testing.T) {
	orgs, err := SeedOrgs()
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[Kind]int{}
	for _, o := range orgs {
		if len(o.Country) != 2 || o.Name == "" {
			t.Fatalf("bad org %+v", o)
		}
		if k, ok := OrgKind(o.Type); ok {
			kinds[k]++
		}
	}
	if len(orgs) < 150 || kinds[Commercial] == 0 || kinds[Processor] == 0 || kinds[Humanitarian] == 0 || kinds[FoodBank] == 0 {
		t.Fatalf("directory: %d orgs, %v", len(orgs), kinds)
	}
	rows, err := SeedPathways()
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, r := range rows {
		have[r.Commodity+"|"+r.Pathway] = true
	}
	// Every catalogue pathway is backed by the research map (dates are not in it yet).
	for _, p := range DefaultCatalog() {
		if p.SeedCommodity == "" {
			continue
		}
		for _, pw := range p.Pathways {
			if !have[p.SeedCommodity+"|"+pw.Code] {
				t.Errorf("%s pathway %s has no research row", p.Code, pw.Code)
			}
		}
	}
}

func TestCatalogSane(t *testing.T) {
	for _, p := range DefaultCatalog() {
		if p.ShelfDays[Cold] < p.ShelfDays[Ambient] || p.ShelfDays[Ambient] <= 0 {
			t.Errorf("%s shelf life", p.Code)
		}
		hasFeed := false
		for _, pw := range p.Pathways {
			hasFeed = hasFeed || pw.Kind == Feed
			if pw.YieldPermille <= 0 || pw.YieldPermille > 1000 {
				t.Errorf("%s/%s yield", p.Code, pw.Code)
			}
		}
		if !hasFeed {
			t.Errorf("%s has no feed/compost rung", p.Code)
		}
	}
}

func TestClockAndReserve(t *testing.T) {
	env := Env{Catalog: DefaultCatalog(), Now: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)}
	l := Lot{Product: "tomato", Storage: Cold, HarvestedAt: env.Now.AddDate(0, 0, -5)}
	r, a, ok := env.Clock(l)
	if !ok || r != 16 || a != 7 {
		t.Fatalf("cold tomato: reefer %d ambient %d", r, a)
	}
	l.SellBy = env.Now.AddDate(0, 0, 3)
	if r, a, _ := env.Clock(l); r != 3 || a != 3 {
		t.Fatalf("window: %d %d", r, a)
	}
	l = Lot{Product: "tomato", Storage: Ambient, HarvestedAt: env.Now.AddDate(0, 0, -30)}
	if r, a, _ := env.Clock(l); r != 0 || a != 0 {
		t.Fatal("expired clock must be zero")
	}
	if ReservePrice(1000, 400, 10, 10) != 1000 || ReservePrice(1000, 400, 5, 10) != 700 || ReservePrice(1000, 400, 0, 10) != 400 {
		t.Fatal("reserve")
	}
}

func TestUnknownProductAndOnlyFallback(t *testing.T) {
	env := bdEnv(bdNow, 225000)
	if _, _, err := Evaluate(context.Background(), env, Lot{Product: "unobtainium"}, nil); err == nil {
		t.Fatal("unknown product")
	}
	l := bdLots()[0]
	l.Product = "onion"
	p, err := Optimise(context.Background(), env, []Lot{l}, bdDests(), OptimiseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Assignments) != 1 || p.Assignments[0].DestID != FallbackID(l.ID) || p.TotalKg != l.Kg || p.NetCents != 0 {
		t.Fatalf("fallback plan %+v", p.Assignments)
	}
	if len(p.Rejections[l.ID]) != len(bdDests()) {
		t.Fatal("every destination should be rejected (wrong product)")
	}
}

func TestFloorAndBlockedCorridor(t *testing.T) {
	env := bdEnv(bdNow, 225000)
	l := bdLots()[0]
	l.FloorCentsPerT = 13000 // above the export net (~12,400): commercial rungs refuse, aid rungs remain
	opts, rej, _ := Evaluate(context.Background(), env, l, bdDests())
	if opts[0].Kind == Commercial {
		t.Fatalf("floor ignored: %+v", opts[0])
	}
	if !slices.ContainsFunc(rej, func(r Rejection) bool { return r.DestID == "my-importer" && r.Reason == RejFloor }) {
		t.Fatalf("%+v", rej)
	}
	env.Corridors = logistics.NewCorridors(logistics.CorridorRule{From: "BD", To: "MY", Product: "potato", Status: logistics.Blocked})
	_, rej, _ = Evaluate(context.Background(), env, bdLots()[0], bdDests())
	if !slices.ContainsFunc(rej, func(r Rejection) bool { return r.DestID == "my-importer" && r.Reason == RejCorridor }) {
		t.Fatalf("%+v", rej)
	}
}

func TestConsolidationRepricesPartLoads(t *testing.T) {
	// One 5 t lot alone for export would pay a whole container: the optimiser must see the real
	// cost and keep it home.
	env := bdEnv(bdNow, 225000)
	l := bdLots()[0]
	l.Kg = 5000
	p, err := Optimise(context.Background(), env, []Lot{l}, bdDests(), OptimiseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if kgTo(p, "my-importer") != 0 || kgTo(p, "flakes") != 5000 {
		t.Fatalf("plan %+v", p.Assignments)
	}
	for _, a := range p.Assignments {
		if a.NetCents < 0 {
			t.Fatalf("negative net %+v", a)
		}
	}
}

// brute force for tiny instances: every unit picks one option.
func bruteBest(units []int64, net [][]int64, capU []int64) int64 {
	var flat []int
	for i, u := range units {
		for k := int64(0); k < u; k++ {
			flat = append(flat, i)
		}
	}
	best := int64(-1 << 62)
	used := make([]int64, len(capU))
	var rec func(int, int64)
	rec = func(i int, acc int64) {
		if i == len(flat) {
			best = max(best, acc)
			return
		}
		for d := range capU {
			if used[d] < capU[d] {
				used[d]++
				rec(i+1, acc+net[flat[i]][d])
				used[d]--
			}
		}
	}
	rec(0, 0)
	return best
}

func TestMCFMatchesBruteForce(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for trial := 0; trial < 300; trial++ {
		nl, nd := 1+r.Intn(3), 1+r.Intn(3)
		units := make([]int64, nl)
		var total int64
		for i := range units {
			units[i] = 1 + r.Int63n(3)
			total += units[i]
		}
		capU := make([]int64, nd+1)
		for d := 0; d < nd; d++ {
			capU[d] = r.Int63n(4)
		}
		capU[nd] = total // fallback
		net := make([][]int64, nl)
		m := newMCF(2 + nl + nd + 1)
		sink := 1 + nl + nd + 1
		for i := range net {
			net[i] = make([]int64, nd+1)
			m.add(0, 1+i, units[i], 0)
			for d := 0; d < nd; d++ {
				net[i][d] = r.Int63n(200) - 50
				m.add(1+i, 1+nl+d, units[i], -net[i][d])
			}
			m.add(1+i, 1+nl+nd, units[i], 0)
		}
		for d := 0; d <= nd; d++ {
			m.add(1+nl+d, sink, capU[d], 0)
		}
		flow, cost := m.run(0, sink, total)
		if flow != total {
			t.Fatalf("trial %d: flow %d of %d", trial, flow, total)
		}
		if want := bruteBest(units, net, capU); -cost != want {
			t.Fatalf("trial %d: mcf %d brute %d", trial, -cost, want)
		}
	}
}

func TestInstantOffer(t *testing.T) {
	now := bdNow
	opts, _, _ := Evaluate(context.Background(), bdEnv(now, 225000), bdLots()[0], bdDests())
	o := NewInstantOffer("o1", opts, 26000, 3, now, 15*time.Minute)
	if len(o.Prices) != 3 || !o.Simulated || o.LotID != "L1" {
		t.Fatalf("%+v", o)
	}
	if o.Accept("biogas", now) != ErrNotOffered {
		t.Fatal("not offered")
	}
	if err := o.Accept("flakes", now.Add(time.Minute)); err != nil || o.Winner != "flakes" {
		t.Fatal(err)
	}
	if o.Accept("my-importer", now.Add(2*time.Minute)) != ErrOfferClosed {
		t.Fatal("first to accept wins")
	}
	o2 := NewInstantOffer("o2", opts, 26000, 3, now, 15*time.Minute)
	if o2.Accept("flakes", now.Add(15*time.Minute)) != ErrOfferClosed || o2.State != OfferExpired {
		t.Fatal("timer")
	}
}

func TestClockAuction(t *testing.T) {
	b := bdNow
	a := NewClockAuction("a1", "L1", 26000, 30000, 18000, b, b.Add(12*time.Hour), time.Hour)
	if a.PriceAt(b) != 30000 || a.PriceAt(b.Add(6*time.Hour)) != 24000 || a.PriceAt(b.Add(6*time.Hour+59*time.Minute)) != 24000 || a.PriceAt(b.Add(13*time.Hour)) != 18000 {
		t.Fatal("price path")
	}
	for h := 0; h <= 12; h++ {
		if p := a.PriceAt(b.Add(time.Duration(h) * time.Hour)); p < 18000 || p > 30000 {
			t.Fatalf("hour %d price %d", h, p)
		}
	}
	p, err := a.Bid("buyer", b.Add(3*time.Hour))
	if err != nil || p != 27000 || a.Winner != "buyer" {
		t.Fatal(p, err)
	}
	if _, err := a.Bid("late", b.Add(4*time.Hour)); err != ErrOfferClosed {
		t.Fatal("sold")
	}
	a2 := NewClockAuction("a2", "L1", 1, 30000, 18000, b, b.Add(time.Hour), time.Minute)
	if _, err := a2.Bid("x", b.Add(time.Hour)); err != ErrOfferClosed || a2.State != OfferExpired {
		t.Fatal("no sale after end")
	}
}

func TestStandingOrders(t *testing.T) {
	env := bdEnv(bdNow, 225000)
	so := StandingOrder{ID: "s1", DiscountBps: 1500, RemainingKg: 30000, Active: true,
		Buyer: Destination{Name: "Starch plant standing order", Kind: Processor, Product: "potato", Pathway: "flakes_flour_starch", Location: bogura}}
	d, ok := so.Destination(12000)
	if !ok || d.PriceCentsPerT != 10200 || d.CapacityKg != 30000 || d.ID != "standing:s1" {
		t.Fatalf("%+v", d)
	}
	lots := bdLots()[4:5] // 30 t grade C in Bogura: standing order next door beats Dhaka
	p, err := Optimise(context.Background(), env, lots, append(bdDests(), d), OptimiseOptions{})
	if err != nil || kgTo(p, "standing:s1") != 30000 {
		t.Fatalf("%v %+v", err, p.Assignments)
	}
	left := Fill([]StandingOrder{so}, p)
	if left[0].RemainingKg != 0 || left[0].Active {
		t.Fatalf("%+v", left[0])
	}
	if _, ok := left[0].Destination(12000); ok {
		t.Fatal("filled order must not match again")
	}
}

func TestOptimiseRandomInvariants(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	env := bdEnv(bdNow, 225000)
	for trial := 0; trial < 40; trial++ {
		var lots []Lot
		var total int64
		for i := 0; i < 1+r.Intn(6); i++ {
			l := bdLots()[r.Intn(6)]
			l.ID = l.ID + "-" + string(rune('a'+i))
			l.Kg = 500 + r.Int63n(60000)
			lots = append(lots, l)
			total += l.Kg
		}
		dests := bdDests()
		for i := range dests {
			if dests[i].CapacityKg > 0 {
				dests[i].CapacityKg = r.Int63n(80000)
			}
		}
		p, err := Optimise(context.Background(), env, lots, dests, OptimiseOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if p.TotalKg != total {
			t.Fatalf("trial %d: placed %d of %d kg", trial, p.TotalKg, total)
		}
		per := map[string]int64{}
		for _, a := range p.Assignments {
			per[a.DestID] += a.Kg
			if a.Kg <= 0 {
				t.Fatalf("empty assignment %+v", a)
			}
		}
		for _, d := range dests {
			// Sub-unit remainders may only use room that is really left.
			if d.CapacityKg > 0 && per[d.ID] > d.CapacityKg {
				t.Fatalf("trial %d: %s over capacity %d > %d", trial, d.ID, per[d.ID], d.CapacityKg)
			}
		}
		lotKg := map[string]int64{}
		for _, a := range p.Assignments {
			lotKg[a.LotID] += a.Kg
		}
		for _, l := range lots {
			if lotKg[l.ID] != l.Kg {
				t.Fatalf("lot %s placed %d of %d", l.ID, lotKg[l.ID], l.Kg)
			}
		}
	}
}
