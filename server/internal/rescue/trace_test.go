package rescue

import (
	"context"
	"errors"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

func TestValidTrace(t *testing.T) {
	pt := logistics.Point{LatE6: 24_850_000, LonE6: 89_370_000}
	good := []Trace{{}, {FarmID: " BD-BOG-0042 "}, {Plot: []logistics.Point{pt}}, {Plot: []logistics.Point{pt, pt, pt}}, {MemberID: "m-7"}}
	for _, tr := range good {
		got, err := validTrace(tr)
		if err != nil {
			t.Fatalf("%+v: %v", tr, err)
		}
		if got.FarmID != "" && got.FarmID != "BD-BOG-0042" {
			t.Fatal("not trimmed")
		}
	}
	big := make([]logistics.Point, MaxPlotPoints+1)
	bad := []Trace{{FarmID: "has space"}, {FarmID: "<script>"}, {MemberID: "x y"}, {Plot: []logistics.Point{pt, pt}}, {Plot: big},
		{Plot: []logistics.Point{{LatE6: 91_000_000}}}}
	for _, tr := range bad {
		if _, err := validTrace(tr); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %+v", tr)
		}
	}
	if (Trace{MemberID: "m"}).Traceable() || !(Trace{FarmID: "f"}).Traceable() || (Trace{}).empty() != true {
		t.Fatal("Traceable/empty")
	}
}

// R1 + R2: a co-op registers a member's traceable lot; buyers see only "traceable" until they
// buy; the shipment then carries farm, plot and member.
func TestCoopTraceToShipment(t *testing.T) {
	s, _ := openMarket(t)
	ctx := context.Background()
	if ms, err := s.Members(ctx, "coop-bogura"); err != nil || len(ms) != 0 {
		t.Fatalf("%v %v", ms, err)
	}
	for _, in := range []MemberInput{{ID: "", Name: "A"}, {ID: "m-1", Name: ""}, {ID: "m 1", Name: "Rahim"}} {
		if _, err := s.PutMember(ctx, "coop-bogura", in); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %+v", in)
		}
	}
	m, err := s.PutMember(ctx, "coop-bogura", MemberInput{ID: "m-1", Name: "Rahim Uddin", Village: "Shibganj"})
	if err != nil || !m.Active {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := s.PutMember(ctx, "coop-bogura", MemberInput{ID: "m-2", Name: "Karima Begum"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveMember(ctx, "coop-bogura", "m-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveMember(ctx, "coop-other", "m-1"); !errors.Is(err, ErrNotFound) {
		t.Fatal("removed another co-op's member")
	}
	ms, _ := s.Members(ctx, "coop-bogura")
	if len(ms) != 2 || ms[0].ID != "m-1" || ms[1].Active {
		t.Fatalf("members %+v", ms)
	}
	// Renaming keeps the creation time and reactivates.
	if again, _ := s.PutMember(ctx, "coop-bogura", MemberInput{ID: "m-2", Name: "Karima B."}); !again.Active || again.CreatedMs != ms[1].CreatedMs {
		t.Fatalf("%+v", again)
	}
	s.RemoveMember(ctx, "coop-bogura", "m-2")

	plot := []logistics.Point{{LatE6: 24_850_000, LonE6: 89_370_000}, {LatE6: 24_851_000, LonE6: 89_370_000}, {LatE6: 24_851_000, LonE6: 89_371_000}}
	in := bdInput("A", 9000, 8)
	in.Trace = Trace{FarmID: "BD-BOG-0042", Plot: plot, MemberID: "m-2"}
	if _, err := s.Submit(ctx, "coop-bogura", in); !errors.Is(err, ErrInvalid) {
		t.Fatal("inactive member accepted")
	}
	in.Trace.MemberID = "m-1"
	if _, err := s.Submit(ctx, "farmer-a", in); !errors.Is(err, ErrInvalid) {
		t.Fatal("member of someone else's co-op accepted")
	}
	lot, err := s.Submit(ctx, "coop-bogura", in)
	if err != nil || lot.Trace.MemberID != "m-1" || len(lot.Trace.Plot) != 3 {
		t.Fatalf("%+v %v", lot.Trace, err)
	}
	feed, _ := s.Feed(ctx, "")
	for _, f := range feed {
		if f.ID == lot.ID && !f.Traceable {
			t.Fatal("feed does not say traceable")
		}
	}
	so, _ := s.PlaceStanding(ctx, "buyer-crisps", StandingInput{DestinationID: "sim-bd-crisps", Kg: 9000})
	d, err := s.SellToStanding(ctx, "coop-bogura", lot.ID, SellInput{DestID: "standing:" + so.ID})
	if err != nil || d.Shipment.Trace == nil || d.Shipment.Trace.FarmID != "BD-BOG-0042" {
		t.Fatalf("%+v %v", d.Shipment.Trace, err)
	}
	sh, _ := s.Shipments(ctx, "buyer-crisps")
	if len(sh) != 1 || sh[0].Trace == nil || sh[0].Trace.MemberID != "m-1" || len(sh[0].Trace.Plot) != 3 {
		t.Fatalf("stored trace %+v", sh)
	}
	// A lot without a trace ships without one.
	d2 := standingSale(t, s, "farmer-b", "A", 4000)
	if d2.Shipment.Trace != nil {
		t.Fatal("empty trace on shipment")
	}
	if sh, _ := s.Shipments(ctx, "farmer-b"); sh[0].Trace != nil {
		t.Fatal("empty trace stored")
	}
}
