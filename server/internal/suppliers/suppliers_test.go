package suppliers

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"github.com/galmasada-lab/farmexc/server/internal/kyc"
	"github.com/galmasada-lab/farmexc/server/internal/ledger"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/rescue"
	"github.com/galmasada-lab/farmexc/server/internal/sanctions"
	"github.com/galmasada-lab/farmexc/server/internal/tradedocs"
)

func TestProfile(t *testing.T) {
	ctx := context.Background()
	l, err := ledger.Open(ctx, pgtest.DSN(t), ledger.DefaultFees)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	tick := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { tick = tick.Add(time.Minute); return tick }
	store := &escrow.PGStore{DB: l.DB}
	if err := store.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rescue.NewService(l.DB, now).Init(ctx, false); err != nil {
		t.Fatal(err)
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := escrow.Build(escrow.Config{Provider: "sandbox", Fees: escrow.DefaultFeePolicy}, &escrow.Records{Store: store, Now: now, Log: quiet}).Provider
	scr := &sanctions.Service{DB: l.DB, Now: now, Log: quiet}
	k := &kyc.Service{DB: l.DB, Now: now, Screener: scr}
	docs := &tradedocs.Service{DB: l.DB, Deals: p, Now: now}
	svc := &Service{DB: l.DB, Screenings: scr}

	if _, err := svc.Get(ctx, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := svc.Get(ctx, "Bad Name!"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bad account: %v", err)
	}
	if _, err := k.Submit(ctx, "farmer1", kyc.Input{AccountType: "farmer", LegalName: "Rahima Begum", Country: "BD"}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Submit(ctx, "coop1", kyc.Input{AccountType: "cooperative", LegalName: "Abdul Karim", Organisation: "Bogura Potato Growers", Country: "BD"}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Decide(ctx, "op", "coop1", true, ""); err != nil {
		t.Fatal(err)
	}
	// A farmer's name stays private without consent; unverified profiles show as such.
	f, err := svc.Get(ctx, "farmer1")
	if err != nil || f.Name != "" || f.Verified || f.AccountType != "farmer" || f.Country != "BD" || f.MemberSince == 0 {
		t.Fatalf("farmer: %+v %v", f, err)
	}
	if _, err := l.DB.Exec(`INSERT INTO data_consents (account, share_with_buyers, contact_by_partners, updated_ms) VALUES ('farmer1', true, false, 1)`); err != nil {
		t.Fatal(err)
	}
	if f, _ = svc.Get(ctx, "farmer1"); f.Name != "Rahima Begum" {
		t.Fatalf("consented name: %+v", f)
	}
	// Two deals for the co-op: one completed with a document rejected then accepted and an
	// organic certificate; one refunded after a dispute.
	mk := func(id string) escrow.Deal {
		req := escrow.CreateRequest{Reference: escrow.Reference{Kind: "direct", DealID: id}, Buyer: "buyer1", Seller: "coop1", AmountMinor: 100_000, Currency: "USD",
			Actor: "operator:op", Terms: escrow.Terms{Corridor: &escrow.Corridor{Origin: "BD", Destination: "MY", Product: "Potatoes", Organic: true}}}
		if _, err := tradedocs.ApplyCorridor(&req); err != nil {
			t.Fatal(err)
		}
		d, err := p.CreateEscrow(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.MarkFunded(ctx, d.ID, escrow.Funding{Actor: "operator:op"}); err != nil {
			t.Fatal(err)
		}
		return d
	}
	d1 := mk("deal-1")
	submit := func(deal, typ, sha string) tradedocs.Document {
		doc, err := docs.Submit(ctx, deal, "coop1", tradedocs.Input{Type: typ, Issuer: "Bangladesh Standards Body", Number: "N-1", IssuedOn: "2026-12-20", SHA256: strings.Repeat(sha, 64)})
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	bad := submit(d1.ID, tradedocs.Phyto, "a")
	if _, err := docs.Decide(ctx, d1.ID, bad.ID, "buyer1", false, "Wrong consignee"); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{tradedocs.Phyto, tradedocs.Origin, tradedocs.Organic} {
		d := submit(d1.ID, typ, "b")
		if _, err := docs.Decide(ctx, d1.ID, d.ID, "buyer1", true, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []string{"shipped", "delivered", "inspection"} {
		if _, err := p.ConfirmMilestone(ctx, d1.ID, escrow.Milestone{Actor: "operator:op", Kind: m, Passed: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Release(ctx, d1.ID, "operator:op", ""); err != nil {
		t.Fatal(err)
	}
	d2 := mk("deal-2")
	if _, err := p.OpenDispute(ctx, d2.ID, "operator:op", "Goods never shipped"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ResolveDispute(ctx, d2.ID, "operator:op", escrow.Resolution{Outcome: "refund", Note: "Refund agreed"}); err != nil {
		t.Fatal(err)
	}
	c, err := svc.Get(ctx, "coop1")
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Bogura Potato Growers" || !c.Verified || c.VerifiedMs == 0 {
		t.Fatalf("coop identity: %+v", c)
	}
	if c.Deals != (Deals{Total: 2, Completed: 1, Refunded: 1, Disputed: 1}) {
		t.Fatalf("deals: %+v", c.Deals)
	}
	if c.Documents != (Documents{Submitted: 4, Accepted: 3, Rejected: 1, FirstTimePct: 66}) {
		t.Fatalf("documents: %+v", c.Documents)
	}
	if len(c.Certificates) != 1 || c.Certificates[0].Type != tradedocs.Organic || c.Certificates[0].Issuer == "" {
		t.Fatalf("certificates: %+v", c.Certificates)
	}
	// No lists loaded: screened "not_screened", which is not published as clear.
	if c.Screening != nil {
		t.Fatalf("screening shown before any list was loaded: %+v", c.Screening)
	}
	// Rejected identities are not shown.
	if _, err := k.Submit(ctx, "trader9", kyc.Input{AccountType: "trader", LegalName: "Some Trader", Country: "AE"}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Decide(ctx, "op", "trader9", false, "Documents missing"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, "trader9"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rejected profile shown: %v", err)
	}
}

func TestListsOf(t *testing.T) {
	if got := listsOf("un:1 eu:2 ofac:3"); strings.Join(got, ",") != "un,eu,ofac" {
		t.Fatal(got)
	}
	if got := listsOf(""); len(got) != 0 {
		t.Fatal(got)
	}
}
