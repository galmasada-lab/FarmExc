package risk

import (
	"errors"
	"math/rand"
	"testing"
)

func maint(t *testing.T, legs ...Leg) int64 {
	t.Helper()
	m, err := Maintenance(legs)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestScenarioGrid(t *testing.T) {
	if len(Scenarios) != 16 {
		t.Fatalf("%d scenarios, want 16", len(Scenarios))
	}
}

func TestMaintenanceExamples(t *testing.T) {
	// Wheat: 50 t, scan range = daily limit $25/t → $1,250 per contract.
	for _, c := range []struct {
		name string
		legs []Leg
		want int64
	}{
		{"flat", nil, 0},
		{"long 2 wheat", []Leg{{Symbol: "FX-WHT-H27", Pos: 2}}, 250_000},
		{"short 2 wheat", []Leg{{Symbol: "FX-WHT-H27", Pos: -2}}, 250_000},
		{"calendar spread: spread charge only (20% of $1,250)", []Leg{{Symbol: "FX-WHT-H27", Pos: 1}, {Symbol: "FX-WHT-K27", Pos: -1}}, 25_000},
		{"spot hedged by a future", []Leg{{Symbol: "FX-WHT-SPOT", Pos: 3}, {Symbol: "FX-WHT-Z27", Pos: -3}}, 75_000},
		{"uneven spread", []Leg{{Symbol: "FX-WHT-H27", Pos: 3}, {Symbol: "FX-WHT-K27", Pos: -1}}, 2*125_000 + 25_000},
		// Wheat $1,250 vs corn 50 t × $20 = $1,000; opposite directions: 35% of $1,000 credited once.
		{"wheat-corn inter-commodity credit", []Leg{{Symbol: "FX-WHT-H27", Pos: 1}, {Symbol: "FX-CRN-H27", Pos: -1}}, 125_000 + 100_000 - 35_000},
		{"same direction: no credit", []Leg{{Symbol: "FX-WHT-H27", Pos: 1}, {Symbol: "FX-CRN-H27", Pos: 1}}, 225_000},
		{"unrelated products add up", []Leg{{Symbol: "FX-WHT-H27", Pos: 1}, {Symbol: "FX-KCA-H27", Pos: -1}}, 125_000 + 10*80_000},
		{"open orders: worse side counts", []Leg{{Symbol: "FX-WHT-H27", OpenBuy: 3, OpenSell: 1}}, 375_000},
		{"long 2 with sell order for 2: buy side still the worse case", []Leg{{Symbol: "FX-WHT-H27", Pos: 2, OpenSell: 2}}, 250_000},
		{"long 2 with sell order for 5: short 3 is worse", []Leg{{Symbol: "FX-WHT-H27", Pos: 2, OpenSell: 5}}, 375_000},
	} {
		if got := maint(t, c.legs...); got != c.want {
			t.Errorf("%s: maintenance %d, want %d", c.name, got, c.want)
		}
	}
	if im, _ := Initial(250_000); im != 275_000 {
		t.Fatalf("initial = %d", im)
	}
	if im, _ := Initial(7); im != 8 {
		t.Fatalf("initial rounds up: %d", im)
	}
	if _, err := Maintenance([]Leg{{Symbol: "FX-NOPE-SPOT", Pos: 1}}); err == nil {
		t.Fatal("unknown product accepted")
	}
	if _, err := Maintenance([]Leg{{Symbol: "FX-KCA-H27", Pos: 1 << 50}}); !errors.Is(err, ErrOverflow) {
		t.Fatalf("overflow not detected: %v", err)
	}
}

// TestMaintenanceProperties checks invariants on random portfolios: never negative, symmetric
// under reversing every position and order, never reduced by adding open orders, never
// increased by closing part of a position (single-product portfolios), never more than the sum
// of each leg margined alone.
func TestMaintenanceProperties(t *testing.T) {
	syms := []string{"FX-WHT-H27", "FX-WHT-K27", "FX-WHT-SPOT", "FX-CRN-H27", "FX-BRL-H27", "FX-SOY-H27", "FX-CNL-H27", "FX-LCT-G27", "FX-FCT-G27", "FX-KCA-SPOT"}
	rng := rand.New(rand.NewSource(7))
	n := 20000
	if testing.Short() {
		n = 3000
	}
	for i := 0; i < n; i++ {
		var legs, rev, more []Leg
		var alone int64
		for _, s := range syms {
			if rng.Intn(3) == 0 {
				continue
			}
			l := Leg{Symbol: s, Pos: int64(rng.Intn(41) - 20), OpenBuy: int64(rng.Intn(5)), OpenSell: int64(rng.Intn(5))}
			legs = append(legs, l)
			rev = append(rev, Leg{Symbol: s, Pos: -l.Pos, OpenBuy: l.OpenSell, OpenSell: l.OpenBuy})
			more = append(more, Leg{Symbol: s, Pos: l.Pos, OpenBuy: l.OpenBuy + int64(rng.Intn(3)), OpenSell: l.OpenSell + int64(rng.Intn(3))})
			alone += maint(t, l)
		}
		m := maint(t, legs...)
		if m < 0 {
			t.Fatalf("negative margin %d for %v", m, legs)
		}
		if r := maint(t, rev...); r != m {
			t.Fatalf("not symmetric: %d vs %d for %v", m, r, legs)
		}
		if mo := maint(t, more...); mo < m {
			t.Fatalf("adding orders reduced margin %d → %d: %v", m, mo, more)
		}
		if m > alone {
			t.Fatalf("portfolio margin %d above sum of legs %d: %v", m, alone, legs)
		}
		one := Leg{Symbol: "FX-SOY-H27", Pos: int64(rng.Intn(41) - 20)}
		cut := one
		if cut.Pos > 0 {
			cut.Pos -= int64(rng.Intn(int(cut.Pos) + 1))
		} else if cut.Pos < 0 {
			cut.Pos += int64(rng.Intn(int(-cut.Pos) + 1))
		}
		if maint(t, cut) > maint(t, one) {
			t.Fatalf("closing part of %v increased margin", one)
		}
	}
}
