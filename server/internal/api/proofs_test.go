package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/anchor"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/logistics"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/rescue"
)

// pendingStamper answers like a calendar that has not reached Bitcoin yet.
type pendingStamper struct{}

func (pendingStamper) Stamp(_ context.Context, _ [32]byte) (*anchor.Timestamp, []string, error) {
	return &anchor.Timestamp{Attestations: []anchor.Attestation{anchor.PendingAttestation("https://cal.example")}}, []string{"https://cal.example"}, nil
}

func (pendingStamper) Upgrade(context.Context, *anchor.Timestamp, [32]byte) (bool, error) {
	return false, nil
}

func TestPassportAndProofEndpoints(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	now := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	svc := rescue.NewService(db, func() time.Time { return now })
	if err := svc.Init(ctx, true); err != nil {
		t.Fatal(err)
	}
	for _, d := range rescue.DemoDestinations() {
		if d.ID == "sim-bd-crisps" {
			d.Account = "buyer-crisps"
			if err := svc.PutDestination(ctx, "op", d); err != nil {
				t.Fatal(err)
			}
		}
	}
	so, err := svc.PlaceStanding(ctx, "buyer-crisps", rescue.StandingInput{DestinationID: "sim-bd-crisps", Kg: 20000})
	if err != nil {
		t.Fatal(err)
	}
	lot, err := svc.Submit(ctx, "farmer-a", rescue.LotInput{Product: "potato", Variety: "Diamant", Grade: "A", Kg: 20000, Storage: rescue.Cold, StorageTempC: 8,
		HarvestedOn: "2026-03-15", SellBy: "2026-12-31", Location: logistics.Location{Name: "Bogura cold store", Country: "BD", Point: logistics.Point{LatE6: 24850000, LonE6: 89370000}}})
	if err != nil {
		t.Fatal(err)
	}
	deal, err := svc.SellToStanding(ctx, "farmer-a", lot.ID, rescue.SellInput{DestID: "standing:" + so.ID})
	if err != nil {
		t.Fatal(err)
	}
	shp := deal.Shipment.ID
	an := &anchor.Service{DB: db, Stamper: pendingStamper{}, Now: func() time.Time { return now }, Calendars: []string{"https://cal.example"},
		Sources: []anchor.Source{svc.PassportLeaves}}
	if err := an.Init(ctx); err != nil {
		t.Fatal(err)
	}

	e := newEnv(t, t.TempDir())
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	e.ts = httptest.NewServer((&Server{Router: e.r, Signer: signer, Hub: e.hub, Rescue: svc, Anchor: an}).Handler())
	farmer, _, _ := signer.Issue("farmer-a", auth.RoleTrader)
	other, _, _ := signer.Issue("farmer-b", auth.RoleTrader)
	ops, _, _ := signer.Issue("ops", auth.RoleAdmin)

	if r := e.call("POST", "/api/v1/rescue/shipments/"+shp+"/passport", "", nil); r.Status != 401 {
		t.Fatalf("anonymous issue: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/rescue/shipments/"+shp+"/passport", other, nil); r.Status != 404 {
		t.Fatalf("stranger issue: %d", r.Status)
	}
	r := e.call("POST", "/api/v1/rescue/shipments/"+shp+"/passport", farmer, nil)
	var sp rescue.SignedPassport
	json.Unmarshal(r.Data, &sp)
	if r.Status != 200 || sp.Code == "" {
		t.Fatalf("issue: %d %s", r.Status, r.Data)
	}
	customs := map[string]any{"country": "BD", "direction": "export", "ref": "C-1", "status": "cleared"}
	if r := e.call("POST", "/api/v1/admin/rescue/shipments/"+shp+"/customs", farmer, customs); r.Status != 403 {
		t.Fatalf("farmer customs: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/admin/rescue/shipments/"+shp+"/customs", ops, map[string]any{"country": "BD"}); r.Status != 422 {
		t.Fatalf("bad customs: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/admin/rescue/shipments/"+shp+"/customs", ops, customs); r.Status != 200 {
		t.Fatalf("customs: %d %s", r.Status, r.Error)
	}

	// Public read before anchoring: no proof yet.
	r = e.call("GET", "/api/v1/passports/"+sp.Code, "", nil)
	var pv PassportView
	json.Unmarshal(r.Data, &pv)
	if r.Status != 200 || pv.Proof != nil || len(pv.Passport.Customs) != 1 || strings.Contains(string(r.Data), "farmer-a") {
		t.Fatalf("passport: %d %s", r.Status, r.Data)
	}
	if h := sha256.Sum256([]byte(pv.Body)); hex.EncodeToString(h[:]) != pv.Digest {
		t.Fatal("body does not hash to the digest")
	}
	if r := e.call("GET", "/api/v1/passports/"+strings.Repeat("b", 26), "", nil); r.Status != 404 {
		t.Fatalf("unknown passport: %d", r.Status)
	}
	if r := e.call("GET", "/api/v1/proofs/passport/"+shp, "", nil); r.Status != 404 {
		t.Fatalf("proof before anchoring: %d", r.Status)
	}

	if _, err := an.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	r = e.call("GET", "/api/v1/passports/"+sp.Code, "", nil)
	pv = PassportView{}
	json.Unmarshal(r.Data, &pv)
	if pv.Proof == nil || !pv.Current || pv.Proof.Leaf.Digest != pv.Digest || pv.Proof.Batch.Status != "pending" {
		t.Fatalf("anchored passport: %s", r.Data)
	}
	if r := e.call("GET", "/api/v1/proofs/passport/"+shp, "", nil); r.Status != 200 {
		t.Fatalf("proof: %d", r.Status)
	}
	for _, path := range []string{"/api/v1/proofs/ledger/x", "/api/v1/proofs/escrow/nope"} {
		if r := e.call("GET", path, "", nil); r.Status != 404 {
			t.Fatalf("%s: %d", path, r.Status)
		}
	}
	if r := e.call("GET", "/api/v1/anchor/status", "", nil); r.Status != 200 || !strings.Contains(string(r.Data), `"enabled":true`) {
		t.Fatalf("status: %d %s", r.Status, r.Data)
	}
	res, err := http.Get(e.ts.URL + "/api/v1/anchor/batches/" + "1" + "/ots")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(string(body), string(anchor.FileMagic)) {
		t.Fatalf("ots: %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if r := e.call("GET", "/api/v1/anchor/batches/99/ots", "", nil); r.Status != 404 {
		t.Fatalf("missing batch: %d", r.Status)
	}

	// The shipment moves on: the passport changes and the old proof is no longer current.
	if _, err := svc.AdvanceShipment(ctx, "ops", shp, logistics.GoodsInTransit, ""); err != nil {
		t.Fatal(err)
	}
	r = e.call("GET", "/api/v1/passports/"+sp.Code, "", nil)
	pv = PassportView{}
	json.Unmarshal(r.Data, &pv)
	if pv.Proof == nil || pv.Current {
		t.Fatalf("changed passport still current: %s", r.Data)
	}
}
