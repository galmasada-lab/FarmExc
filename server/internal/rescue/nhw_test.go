package rescue

import (
	"context"
	"errors"
	"testing"
	"time"
)

// No Harvest Wasted flows: record fields, Live & Freshness, market check, exchange sharing.

func TestLiveFreshnessFlow(t *testing.T) {
	s, c := openMarket(t)
	ctx := context.Background()
	in := bdInput("A", 52000, 8)
	in.Details = LotDetails{Category: "surplus", ChainStage: "warehouse", Region: "Bogura", Reason: "oversupply", Recurrence: "yearly", SeasonMonths: []int{11, 12}}
	lot, err := s.Submit(ctx, "farmer-a", in)
	if err != nil {
		t.Fatal(err)
	}
	f := lot.Freshness
	if lot.Kind != DataLive || lot.Ref.Kind != DataLive || lot.Ref.ID != lot.ID || lot.Details.Region != "Bogura" {
		t.Fatalf("record %+v", lot)
	}
	// Cold-stored potatoes, sell-by 31 Dec: window ends at the sell-by date, urgent (under a
	// quarter of the 291-day window), confirmed now, stale after 72 h.
	if f.Status != FreshUrgent || !f.Tradable || f.AgeMinutes != 0 || f.ConfirmEveryHours != 72 ||
		f.ExpiresAtMs != bdSellBy.UnixMilli() || f.UpdatedMs != bdNow.UnixMilli() {
		t.Fatalf("freshness %+v", f)
	}
	feed, _ := s.Feed(ctx, "")
	if len(feed) != 1 || feed[0].Region != "Bogura" || feed[0].Reason != "oversupply" || feed[0].Freshness.Status != FreshUrgent || feed[0].Kind != DataLive {
		t.Fatalf("feed %+v", feed)
	}

	// Three days without a confirmation: stale, out of the feed, not shareable as fresh.
	c.add(73 * time.Hour)
	if feed, _ := s.Feed(ctx, ""); len(feed) != 0 {
		t.Fatalf("stale lot in the feed: %+v", feed)
	}
	v, _ := s.Get(ctx, lot.ID)
	if v.Freshness.Status != FreshStale || v.Freshness.Tradable || v.Freshness.AgeMinutes != 73*60 {
		t.Fatalf("stale %+v", v.Freshness)
	}
	if _, err := s.Confirm(ctx, "farmer-b", lot.ID, ConfirmInput{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("only the owner confirms: %v", err)
	}
	if _, err := s.Confirm(ctx, "farmer-a", lot.ID, ConfirmInput{KgLeft: 60000}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("kg may only fall: %v", err)
	}
	v, err = s.Confirm(ctx, "farmer-a", lot.ID, ConfirmInput{KgLeft: 40000})
	if err != nil || v.Kg != 40000 || v.Freshness.Status != FreshUrgent || v.Freshness.AgeMinutes != 0 {
		t.Fatalf("confirm %+v %v", v, err)
	}
	if feed, _ := s.Feed(ctx, ""); len(feed) != 1 || feed[0].Kg != 40000 {
		t.Fatalf("confirmed lot back in the feed: %+v", feed)
	}
	// Past the sell-by date: expired, cannot be confirmed back to life.
	c.add(25 * 24 * time.Hour)
	if _, err := s.Confirm(ctx, "farmer-a", lot.ID, ConfirmInput{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expired lot confirmed: %v", err)
	}
	v, _ = s.Get(ctx, lot.ID)
	if v.Freshness.Status != FreshExpired || v.Freshness.HoursLeft != 0 {
		t.Fatalf("expired %+v", v.Freshness)
	}
}

func TestMarketCheck(t *testing.T) {
	s, _ := openMarket(t)
	ctx := context.Background()
	lot, err := s.Submit(ctx, "farmer-a", bdInput("A", 52000, 8))
	if err != nil {
		t.Fatal(err)
	}
	// Without reference data: processing routes still come from the catalogue.
	in, err := s.Insight(ctx, lot.ID)
	if err != nil || in.Problem == "" || in.Origin != nil || len(in.Processing) != 3 || in.Kind != DataReference {
		t.Fatalf("no reference %+v %v", in, err)
	}
	s.Reference = fakeRef{}
	in, err = s.Insight(ctx, lot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if in.Origin == nil || !in.Origin.Recurring || in.FAOItem != 116 || in.Lot.ID != lot.ID || in.Lot.Kind != DataLive {
		t.Fatalf("origin %+v", in)
	}
	if len(in.Markets) != 4 { // Bangladesh itself is not a destination
		t.Fatalf("markets %+v", in.Markets)
	}
	by := map[string]MarketCheck{}
	for _, m := range in.Markets {
		by[m.Country] = m
		if len(m.Refs) == 0 || m.Refs[0].Source != "FAO FAOSTAT" {
			t.Errorf("%s refs %+v", m.Country, m.Refs)
		}
	}
	my := by["MY"]
	// Malaysia: on the rate tables (Chattogram → Port Klang, 16 days door to door), priced, with
	// freight; 23 days of cold-chain life left less 7 needed on arrival leaves no slack.
	if my.TransitBasis != "rate_table" || my.FreightCentsPerT == nil || *my.GrossCentsPerT != 60000-18000 || my.NetCentsPerT == nil ||
		my.TransitDays != 16 || my.SlackDays != 0 || my.Verdict != VerdictMarginal || !contains(my.Reasons, "tight_time") {
		t.Errorf("MY %+v", my)
	}
	if my.ImportBps == nil || *my.ImportBps != 10000 { // no production on file: all supply imported
		t.Errorf("MY share %v", my.ImportBps)
	}
	// Belgium: no lane on file, distance estimate, no freight, marked.
	be := by["BE"]
	if be.TransitBasis != "distance_estimate" || be.FreightCentsPerT != nil || be.DistanceKm < 7000 || !contains(be.Reasons, "freight_not_on_file") ||
		be.Verdict != VerdictMarginal || !contains(be.Reasons, "air_only") {
		t.Errorf("BE %+v", be)
	}
	// Sri Lanka: destination producer price below origin: not economic raw.
	if lk := by["LK"]; lk.Verdict != VerdictNotViable {
		t.Errorf("LK %+v", lk)
	}
	// UAE: no reefer lane on file and no producer price: time fits, economics unknown.
	if ae := by["AE"]; ae.Verdict != VerdictMarginal || !contains(ae.Reasons, "no_price") || ae.ImportBps == nil || *ae.ImportBps != 9966 {
		t.Errorf("AE %+v", ae)
	}
	if in.FreshVerdict != VerdictMarginal {
		t.Errorf("best verdict %s", in.FreshVerdict)
	}
	for _, p := range in.Processing {
		if p.Pathway == "fries_crisps" && (p.ShelfAfter != "frozen" || !p.FitsNow || p.Destinations != 1) {
			t.Errorf("fries %+v", p)
		}
	}
	s.Reference = fakeRef{fail: true}
	if _, err := s.Insight(ctx, lot.ID); err == nil {
		t.Error("reference failure must surface")
	}
	if _, err := s.Insight(ctx, "lot-999"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing lot: %v", err)
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func TestExchangeSharing(t *testing.T) {
	s, c := openMarket(t)
	ctx := context.Background()
	wheat := LotInput{Product: "wheat", Grade: "A", Kg: 120000, Location: bogura, Storage: Ambient, StorageTempC: 25, HarvestedOn: "2026-11-01", FloorCentsPerT: 20000}
	lot, err := s.Submit(ctx, "farmer-a", wheat)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []ShareInput{{AskCentsPerT: 0}, {AskCentsPerT: 19999}, {Kg: 50, AskCentsPerT: 25000}, {Kg: 130000, AskCentsPerT: 25000}} {
		if _, err := s.Share(ctx, "farmer-a", lot.ID, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if _, err := s.Share(ctx, "farmer-b", lot.ID, ShareInput{AskCentsPerT: 25000}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("only the owner shares: %v", err)
	}
	c.add(time.Hour)
	l, err := s.Share(ctx, "farmer-a", lot.ID, ShareInput{Kg: 110000, AskCentsPerT: 25000})
	if err != nil {
		t.Fatal(err)
	}
	if l.Symbol != "FX-WHT-SPOT" || l.Board != "spot_book_linked" || l.ContractKg != 50000 || l.ContractLots != 2 || l.State != ShareListed ||
		l.Kind != DataLive || l.Fees.BookTakerCentsPerContract != 150 || l.ExpiresMs != l.Lot.Freshness.ExpiresAtMs || l.Lot.Freshness.AgeMinutes != 0 {
		t.Fatalf("listing %+v", l)
	}
	if _, err := s.Share(ctx, "farmer-a", lot.ID, ShareInput{AskCentsPerT: 25000}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("one listing per lot: %v", err)
	}
	b, err := s.Board(ctx, "FX-WHT-SPOT")
	if err != nil || len(b.Listings) != 1 || b.Kind != DataLive {
		t.Fatalf("board %+v %v", b, err)
	}
	if b, _ := s.Board(ctx, "rescue"); len(b.Listings) != 0 {
		t.Fatalf("wheat is not on the rescue-only board: %+v", b)
	}
	if _, err := s.Take(ctx, "farmer-a", l.ID, TakeInput{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("seller buys own listing: %v", err)
	}
	d, err := s.Take(ctx, "buyer-x", l.ID, TakeInput{Kg: 60000})
	if err != nil || d.Kg != 60000 || d.PriceCentsPerT != 25000 || d.Shipment.Escrow.State == "" {
		t.Fatalf("take %+v %v", d, err)
	}
	b, _ = s.Board(ctx, "")
	if len(b.Listings) != 1 || b.Listings[0].Kg != 50000 {
		t.Fatalf("after partial take %+v", b)
	}

	// A week without confirmation: the wheat lot turns stale and its listing pauses.
	c.add(8 * 24 * time.Hour)
	b, _ = s.Board(ctx, "")
	if len(b.Listings) != 0 || b.Paused != 1 {
		t.Fatalf("stale listing on the board %+v", b)
	}
	if _, err := s.Take(ctx, "buyer-x", l.ID, TakeInput{}); !errors.Is(err, ErrState) {
		t.Fatalf("stale lot bought: %v", err)
	}
	mine, _ := s.MyListings(ctx, "farmer-a")
	if len(mine) != 1 || mine[0].State != SharePaused {
		t.Fatalf("seller sees paused %+v", mine)
	}
	if _, err := s.Confirm(ctx, "farmer-a", lot.ID, ConfirmInput{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.Board(ctx, ""); len(b.Listings) != 1 {
		t.Fatalf("confirmed listing back %+v", b)
	}
	u, err := s.Unshare(ctx, "farmer-a", l.ID)
	if err != nil || u.State != ShareWithdrawn {
		t.Fatalf("unshare %+v %v", u, err)
	}
	if b, _ := s.Board(ctx, ""); len(b.Listings) != 0 {
		t.Fatal("withdrawn listing on the board")
	}
	// Products without a spot book go to the rescue board.
	tom, err := s.Submit(ctx, "farmer-a", LotInput{Product: "tomato", Grade: "B", Kg: 5000, Location: bogura, Storage: Ambient, StorageTempC: 20, HarvestedOn: c.now().Format("2006-01-02")})
	if err != nil {
		t.Fatal(err)
	}
	tl, err := s.Share(ctx, "farmer-a", tom.ID, ShareInput{AskCentsPerT: 30000})
	if err != nil || tl.Symbol != "" || tl.Board != "rescue_board" {
		t.Fatalf("tomato listing %+v %v", tl, err)
	}
	if b, _ := s.Board(ctx, "rescue"); len(b.Listings) != 1 {
		t.Fatalf("rescue board %+v", b)
	}
}
