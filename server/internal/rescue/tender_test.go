package rescue

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func alertsOf(t *testing.T, s *Service, account string) []Alert {
	t.Helper()
	as, err := s.Alerts(context.Background(), account)
	if err != nil {
		t.Fatal(err)
	}
	return as
}

// R3 + R4: a buyer tenders, matching sellers are alerted and bid down, the buyer awards.
func TestTenderReverseAuction(t *testing.T) {
	s, c := openMarket(t)
	ctx := context.Background()

	// R4: a new lot alerts both FarmExc potato buyers, never its owner.
	a, _ := s.Submit(ctx, "farmer-a", bdInput("A", 20000, 8))
	b, _ := s.Submit(ctx, "farmer-b", bdInput("B", 30000, 8))
	if as := alertsOf(t, s, "buyer-crisps"); len(as) != 2 || as[0].Kind != AlertLot || as[0].Ref != b.ID || !strings.Contains(as[0].Text, "30 t of potato grade B in BD") {
		t.Fatalf("buyer alerts %+v", as)
	}
	if as := alertsOf(t, s, "farmer-a"); len(as) != 0 {
		t.Fatal("owner alerted about own lot")
	}

	in := TenderInput{DestinationID: "sim-bd-crisps", Grade: "A", Kg: 25000, DeliverBy: "2026-12-20", MaxCentsPerT: 14 * tk, OpenHours: 48}
	for _, bad := range []TenderInput{{DestinationID: "sim-my-importer-potato", Kg: 1000, DeliverBy: "2026-12-20", MaxCentsPerT: 1}, {DestinationID: "sim-bd-crisps", Kg: 50, DeliverBy: "2026-12-20", MaxCentsPerT: 1},
		{DestinationID: "sim-bd-crisps", Kg: 1000, DeliverBy: "2026-12-01", MaxCentsPerT: 1}, {DestinationID: "sim-bd-crisps", Kg: 1000, DeliverBy: "2026-12-20"},
		{DestinationID: "sim-bd-crisps", Kg: 1000, DeliverBy: "2026-12-20", MaxCentsPerT: 1, OpenHours: 200}} {
		if _, err := s.PostTender(ctx, "buyer-crisps", bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %+v: %v", bad, err)
		}
	}
	tn, err := s.PostTender(ctx, "buyer-crisps", in)
	if err != nil || tn.ID != "tender-1" || tn.State != TenderOpen || tn.RemainingKg != 25000 || tn.Product != "potato" {
		t.Fatalf("%+v %v", tn, err)
	}
	// Only grade A meets "A": farmer-a is alerted, farmer-b (grade B) is not.
	if as := alertsOf(t, s, "farmer-a"); len(as) != 1 || as[0].Kind != AlertTender || !strings.Contains(as[0].Text, a.ID) {
		t.Fatalf("seller alerts %+v", as)
	}
	if as := alertsOf(t, s, "farmer-b"); len(as) != 0 {
		t.Fatal("grade B lot alerted for a grade A tender")
	}
	// Sellers see the tender without the buyer's account; the buyer does not see its own.
	if ts, _ := s.OpenTenders(ctx, "farmer-a"); len(ts) != 1 || ts[0].Buyer != "" || ts[0].DestName == "" {
		t.Fatalf("open tenders %+v", ts)
	}
	if ts, _ := s.OpenTenders(ctx, "buyer-crisps"); len(ts) != 0 {
		t.Fatal("buyer sees its own tender as open to bid")
	}

	if _, err := s.PlaceBid(ctx, "farmer-b", tn.ID, BidInput{LotID: b.ID, CentsPerT: 10 * tk}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("grade B bid: %v", err)
	}
	if _, err := s.PlaceBid(ctx, "farmer-b", tn.ID, BidInput{LotID: a.ID, CentsPerT: 10 * tk}); !errors.Is(err, ErrNotFound) {
		t.Fatal("bid with someone else's lot")
	}
	if _, err := s.PlaceBid(ctx, "farmer-a", tn.ID, BidInput{LotID: a.ID, CentsPerT: 15 * tk}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bid above the maximum")
	}
	if _, err := s.PlaceBid(ctx, "buyer-crisps", tn.ID, BidInput{LotID: a.ID, CentsPerT: tk}); !errors.Is(err, ErrNotFound) {
		t.Fatal("buyer bid on its own tender")
	}
	bid, err := s.PlaceBid(ctx, "farmer-a", tn.ID, BidInput{LotID: a.ID, CentsPerT: 13 * tk})
	if err != nil || bid.Kg != 20000 || bid.ArrivalDays < 1 || bid.SellerGrade != "new" || bid.State != BidOpen {
		t.Fatalf("%+v %v", bid, err)
	}
	if _, err := s.PlaceBid(ctx, "farmer-a", tn.ID, BidInput{LotID: a.ID, CentsPerT: 13 * tk}); !errors.Is(err, ErrInvalid) {
		t.Fatal("a new bid must be lower")
	}
	bid2, err := s.PlaceBid(ctx, "farmer-a", tn.ID, BidInput{LotID: a.ID, Kg: 15000, CentsPerT: 12 * tk})
	if err != nil {
		t.Fatal(err)
	}
	if as := alertsOf(t, s, "buyer-crisps"); as[0].Kind != AlertBid || as[0].Ref != tn.ID {
		t.Fatalf("buyer bid alert %+v", as[0])
	}
	// A second seller bids lower with a grade A lot.
	d, _ := s.Submit(ctx, "farmer-d", bdInput("A", 12000, 8))
	bid3, err := s.PlaceBid(ctx, "farmer-d", tn.ID, BidInput{LotID: d.ID, CentsPerT: 11 * tk})
	if err != nil {
		t.Fatal(err)
	}
	mine, _ := s.MyTenders(ctx, "buyer-crisps")
	if len(mine) != 1 || len(mine[0].Bids) != 2 || mine[0].Bids[0].ID != bid3.ID || mine[0].Bids[1].ID != bid2.ID || mine[0].Bids[0].Seller != "" {
		t.Fatalf("buyer's view %+v", mine)
	}
	if ts, _ := s.OpenTenders(ctx, "farmer-a"); len(ts[0].Bids) != 1 || ts[0].Bids[0].ID != bid2.ID {
		t.Fatalf("seller's own bids %+v", ts[0].Bids)
	}
	if _, err := s.Award(ctx, "buyer-crisps", tn.ID, bid.ID); !errors.Is(err, ErrState) {
		t.Fatal("awarded a replaced bid")
	}
	if _, err := s.Award(ctx, "buyer-my", tn.ID, bid3.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("someone else awarded")
	}
	deal, err := s.Award(ctx, "buyer-crisps", tn.ID, bid3.ID)
	if err != nil || deal.Kg != 12000 || deal.PriceCentsPerT != 11*tk || deal.Shipment.Escrow.State != EscrowHeld || deal.Source != tn.ID {
		t.Fatalf("%+v %v", deal, err)
	}
	if as := alertsOf(t, s, "farmer-d"); as[0].Kind != AlertAwarded {
		t.Fatalf("winner alert %+v", as)
	}
	// 13 t still needed: farmer-a's 15 t bid no longer fits.
	if _, err := s.Award(ctx, "buyer-crisps", tn.ID, bid2.ID); !errors.Is(err, ErrState) {
		t.Fatal("awarded more than the tender needs")
	}
	if _, err := s.Award(ctx, "buyer-crisps", tn.ID, bid3.ID); !errors.Is(err, ErrState) {
		t.Fatal("awarded twice")
	}
	bid4, err := s.PlaceBid(ctx, "farmer-a", tn.ID, BidInput{LotID: a.ID, Kg: 13000, CentsPerT: 11*tk + 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Award(ctx, "buyer-crisps", tn.ID, bid4.ID); err != nil {
		t.Fatal(err)
	}
	mine, _ = s.MyTenders(ctx, "buyer-crisps")
	if mine[0].State != TenderFilled || mine[0].RemainingKg != 0 {
		t.Fatalf("filled %+v", mine[0])
	}
	if _, err := s.PlaceBid(ctx, "farmer-b", tn.ID, BidInput{LotID: b.ID, CentsPerT: tk}); !errors.Is(err, ErrState) {
		t.Fatal("bid on a filled tender")
	}

	// Expiry closes a tender and its open bids; the buyer can also close early.
	t2, _ := s.PostTender(ctx, "buyer-crisps", TenderInput{DestinationID: "sim-bd-crisps", Kg: 5000, DeliverBy: "2026-12-20", MaxCentsPerT: 14 * tk, OpenHours: 1})
	e, _ := s.Submit(ctx, "farmer-e", bdInput("B", 6000, 8))
	eb, err := s.PlaceBid(ctx, "farmer-e", t2.ID, BidInput{LotID: e.ID, CentsPerT: 12 * tk})
	if err != nil {
		t.Fatal(err)
	}
	c.add(2 * time.Hour)
	if ts, _ := s.OpenTenders(ctx, "farmer-e"); len(ts) != 0 {
		t.Fatal("expired tender still open")
	}
	if _, err := s.Award(ctx, "buyer-crisps", t2.ID, eb.ID); !errors.Is(err, ErrState) {
		t.Fatal("awarded on an expired tender")
	}
	t3, _ := s.PostTender(ctx, "buyer-crisps", TenderInput{DestinationID: "sim-bd-crisps", Kg: 5000, DeliverBy: "2026-12-20", MaxCentsPerT: 14 * tk})
	if _, err := s.CloseTender(ctx, "buyer-my", t3.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("closed someone else's tender")
	}
	if ct, err := s.CloseTender(ctx, "buyer-crisps", t3.ID); err != nil || ct.State != TenderClosed {
		t.Fatalf("%+v %v", ct, err)
	}
	if _, err := s.CloseTender(ctx, "buyer-crisps", t3.ID); !errors.Is(err, ErrState) {
		t.Fatal("closed twice")
	}

	// A delivery date the lot cannot make is refused with the reason.
	if _, err := s.PostTender(ctx, "buyer-crisps", TenderInput{DestinationID: "sim-bd-crisps", Kg: 5000, DeliverBy: c.now().Format("2006-01-02"), MaxCentsPerT: 14 * tk}); !errors.Is(err, ErrInvalid) {
		t.Fatal("delivery today accepted")
	}
	soon := c.now().AddDate(0, 0, 3).Format("2006-01-02")
	t5, err := s.PostTender(ctx, "buyer-my", TenderInput{DestinationID: "sim-my-importer-potato", Kg: 5000, DeliverBy: soon, MaxCentsPerT: 40_000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PlaceBid(ctx, "farmer-a", t5.ID, BidInput{LotID: a.ID, Kg: 5000, CentsPerT: 30_000}); err == nil || !strings.Contains(err.Error(), "after the delivery date") {
		t.Fatalf("late arrival: %v", err)
	}

	// Reading alerts.
	n, err := s.ReadAlerts(ctx, "buyer-crisps", 0)
	if err != nil || n == 0 {
		t.Fatalf("%d %v", n, err)
	}
	for _, a := range alertsOf(t, s, "buyer-crisps") {
		if !a.Read {
			t.Fatal("unread after reading all")
		}
	}
}
