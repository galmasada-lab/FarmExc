package rescue

import (
	"context"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

func ship(farmer, buyer string, days int64, arriveAfter, inspectAfter time.Duration, esc Escrow) ShipmentView {
	t0 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	sh := logistics.Shipment{Quote: logistics.Quote{Days: days}, Events: []logistics.ShipmentEvent{{TS: t0, State: logistics.Booked}}}
	if arriveAfter > 0 {
		sh.Events = append(sh.Events, logistics.ShipmentEvent{TS: t0.Add(arriveAfter), State: logistics.Arrived})
		if inspectAfter > 0 {
			sh.Events = append(sh.Events, logistics.ShipmentEvent{TS: t0.Add(arriveAfter + inspectAfter), State: logistics.Inspected})
		}
	}
	return ShipmentView{Shipment: sh, Farmer: farmer, Buyer: buyer, Escrow: esc}
}

func TestScoreOf(t *testing.T) {
	day := 24 * time.Hour
	passed := Escrow{State: EscrowReleased, Inspection: &Inspection{Passed: true}}
	failedUpheld := Escrow{State: EscrowRefunded, Inspection: &Inspection{Passed: false}}
	failedOverruled := Escrow{State: EscrowReleased, Inspection: &Inspection{Passed: false}}
	open := Escrow{State: EscrowDisputed, Inspection: &Inspection{Passed: false}}

	if sc := ScoreOf("f", nil); sc.Grade != "new" || sc.ScoreBps != -1 || sc.Deals != 0 || !sc.Simulated {
		t.Fatalf("empty %+v", sc)
	}
	// A reliable seller: on time, passes, but only 2 deals → still new.
	two := []ShipmentView{ship("f", "b", 3, 3*day, day, passed), ship("f", "b", 3, 4*day, day, passed)}
	if sc := ScoreOf("f", two); sc.Grade != "new" || sc.ScoreBps != 10_000 || sc.Deals != 2 {
		t.Fatalf("two deals %+v", sc)
	}
	// Three deals, one late (5 days on a 3-day quote) and one failed and upheld for the buyer.
	three := append(two[:1:1], ship("f", "b", 3, 5*day, day, passed), ship("f", "b", 3, 3*day, day, failedUpheld))
	sc := ScoreOf("f", three)
	if sc.OnTimeBps != 6666 || sc.InspectionPassBps != 6666 || sc.PromptInspectionBps != -1 || sc.ScoreBps != 6666 || sc.Grade != "D" {
		t.Fatalf("seller %+v", sc)
	}
	// The buyer of the same three: prompt, and its one dispute was upheld → A.
	if sc := ScoreOf("b", three); sc.PromptInspectionBps != 10_000 || sc.UpheldDisputeBps != 10_000 || sc.Grade != "A" || sc.OnTimeBps != -1 {
		t.Fatalf("buyer %+v", sc)
	}
	// A slow buyer whose dispute was overruled; open disputes do not count either way.
	slow := []ShipmentView{ship("f", "b", 3, 3*day, 3*day, passed), ship("f", "b", 3, 3*day, day, failedOverruled),
		ship("f", "b", 3, 3*day, day, passed), ship("f", "b", 3, 3*day, day, open), ship("f", "b", 3, 0, 0, Escrow{State: EscrowHeld})}
	if sc := ScoreOf("b", slow); sc.Deals != 3 || sc.PromptInspectionBps != 7500 || sc.UpheldDisputeBps != 0 || sc.ScoreBps != 3750 || sc.Grade != "D" {
		t.Fatalf("slow buyer %+v", sc)
	}
}

// A buyer's poor grade lowers its rank: the ranking charges it as counterparty risk.
func TestGradeChargedInRanking(t *testing.T) {
	s, _ := openMarket(t)
	ctx := context.Background()
	for i, f := range []string{"farmer-x", "farmer-y", "farmer-z"} {
		d := standingSale(t, s, f, "A", int64(5000+i))
		arrive(t, s, d.Shipment.ID)
		if _, err := s.Inspect(ctx, "buyer-crisps", d.Shipment.ID, InspectionInput{Grade: "C"}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Resolve(ctx, "ops", d.Shipment.ID, Resolution{Outcome: "release", Note: "buyer's claim not upheld"}); err != nil {
			t.Fatal(err)
		}
	}
	sc, err := s.MyScore(ctx, "buyer-crisps")
	if err != nil || sc.Deals != 3 || sc.UpheldDisputeBps != 0 || sc.Grade != "D" {
		t.Fatalf("%+v %v", sc, err)
	}
	if f, _ := s.MyScore(ctx, "farmer-x"); f.Grade != "new" || f.InspectionPassBps != 10_000 {
		t.Fatalf("farmer %+v", f)
	}
	lot, _ := s.Submit(ctx, "farmer-a", bdInput("A", 20000, 8))
	v, err := s.Options(ctx, "farmer-a", lot.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range v.Options {
		if o.DestID == "sim-bd-crisps" {
			found = true
			if o.BuyerGrade != "D" || o.RiskCentsPerT != pct(o.PriceCentsPerT, mustDest(t, s, "sim-bd-crisps").RiskBps+gradeRiskBps["D"]) {
				t.Fatalf("crisps option %+v", o)
			}
		}
		if o.DestID == "sim-my-importer-potato" && o.BuyerGrade != "new" {
			t.Fatalf("importer grade %q", o.BuyerGrade)
		}
	}
	if !found {
		t.Fatal("crisps plant missing")
	}
}

func mustDest(t *testing.T, s *Service, id string) Destination {
	t.Helper()
	ds, err := s.Destinations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.ID == id {
			if d.BuyerGrade != "" {
				t.Fatal("grade stored with the destination")
			}
			return d
		}
	}
	t.Fatalf("no %s", id)
	return Destination{}
}
