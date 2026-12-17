package rescue

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

func TestShipmentPassport(t *testing.T) {
	s, c := openMarket(t)
	ctx := context.Background()
	d := standingSale(t, s, "farmer-a", "A", 20000)
	id := d.Shipment.ID

	if _, err := s.IssuePassport(ctx, "buyer-my", id); !errors.Is(err, ErrNotFound) {
		t.Fatal("a stranger issued the passport")
	}
	sp, err := s.IssuePassport(ctx, "farmer-a", id)
	if err != nil || !ValidPassportCode(sp.Code) {
		t.Fatalf("%+v %v", sp, err)
	}
	again, err := s.IssuePassport(ctx, "buyer-crisps", id)
	if err != nil || again.Code != sp.Code || again.Digest != sp.Digest {
		t.Fatal("the buyer gets the same code and passport")
	}
	h := sha256.Sum256([]byte(sp.Body))
	if hex.EncodeToString(h[:]) != sp.Digest {
		t.Fatal("digest is not the SHA-256 of the body")
	}
	p := sp.Passport
	if p.ShipmentID != id || p.Kg != 20000 || p.Product != "potato" || p.Origin.Country != "BD" || p.Journey.State != logistics.Booked ||
		p.Payment != EscrowHeld || !p.Simulated || len(p.Timeline) != 1 || p.Inspection != nil {
		t.Fatalf("passport %+v", p)
	}
	for _, private := range []string{"farmer-a", "buyer-crisps", "priceCents", "amount"} {
		if strings.Contains(sp.Body, private) {
			t.Fatalf("public passport shows %q: %s", private, sp.Body)
		}
	}

	if _, err := s.PassportByCode(ctx, "not-a-code"); !errors.Is(err, ErrNotFound) {
		t.Fatal("bad code")
	}
	if _, err := s.PassportByCode(ctx, strings.Repeat("a", 26)); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown code")
	}

	// Customs, journey and inspection change the passport (and so its digest).
	for _, bad := range []CustomsInput{{Country: "Bangladesh", Direction: "export", Ref: "X1", Status: "cleared"},
		{Country: "BD", Direction: "out", Ref: "X1", Status: "cleared"}, {Country: "BD", Direction: "export", Ref: "<x>", Status: "cleared"},
		{Country: "BD", Direction: "export", Ref: "X1", Status: "ok"}} {
		if _, err := s.RecordCustoms(ctx, "ops", id, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %+v: %v", bad, err)
		}
	}
	if _, err := s.RecordCustoms(ctx, "ops", id, CustomsInput{Country: "bd", Direction: "export", Ref: "C-2026/118", Status: "cleared", Note: "Chattogram"}); err != nil {
		t.Fatal(err)
	}
	c.add(3600e9)
	arrive(t, s, id)
	if _, err := s.RecordCustoms(ctx, "ops", id, CustomsInput{Country: "MY", Direction: "import", Ref: "K1-778", Status: "cleared"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Inspect(ctx, "buyer-crisps", id, InspectionInput{Grade: "A", DefectBps: 150, ReportSHA256: strings.Repeat("ab", 32)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordCustoms(ctx, "ops", id, CustomsInput{Country: "MY", Direction: "import", Ref: "K1-779", Status: "cleared"}); !errors.Is(err, ErrState) {
		t.Fatal("customs after inspection")
	}
	pub, err := s.PassportByCode(ctx, sp.Code)
	if err != nil {
		t.Fatal(err)
	}
	q := pub.Passport
	if pub.Digest == sp.Digest || len(q.Customs) != 2 || q.Customs[0].Country != "BD" || q.Journey.State != logistics.Inspected ||
		q.Inspection == nil || !q.Inspection.Passed || q.Inspection.ReportSHA256 == "" || q.Payment != EscrowReleased || len(q.Timeline) != 4 {
		t.Fatalf("after the journey %+v", q)
	}

	leaves, err := s.PassportLeaves(ctx)
	if err != nil || len(leaves) != 1 || leaves[0].Ref != id || leaves[0].Digest != pub.Digest || leaves[0].Kind != "passport" {
		t.Fatalf("leaves %+v %v", leaves, err)
	}
}
