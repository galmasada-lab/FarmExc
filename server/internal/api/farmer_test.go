package api

import (
	"context"
	"crypto/hmac"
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

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/kyc"
	"github.com/galmasada-lab/farmexc/server/internal/onboard"
	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
	"github.com/galmasada-lab/farmexc/server/internal/rescue"
)

type statusProfiles map[string]kyc.Profile

func (p statusProfiles) Get(_ context.Context, a string) (kyc.Profile, error) {
	if x, ok := p[a]; ok {
		return x, nil
	}
	return kyc.Profile{Account: a, Status: kyc.None}, nil
}
func (statusProfiles) Submit(context.Context, string, kyc.Input) (kyc.Profile, error) {
	return kyc.Profile{}, nil
}
func (statusProfiles) Queue(context.Context, string) ([]kyc.Profile, error) { return nil, nil }
func (statusProfiles) Decide(context.Context, string, string, bool, string) (kyc.Profile, error) {
	return kyc.Profile{}, nil
}

type outbox struct{ msgs []onboard.Outbound }

func (o *outbox) Send(_ context.Context, m onboard.Outbound) error {
	o.msgs = append(o.msgs, m)
	return nil
}

func TestFarmerOnboardingEndpoints(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	rs := rescue.NewService(db, clock)
	if err := rs.Init(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	farmers := &onboard.Service{DB: db, Now: clock, Key: []byte(strings.Repeat("z", 32)), Demo: true}
	if err := farmers.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, t.TempDir())
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	profiles := statusProfiles{
		"coop-molo": {AccountType: "cooperative", Status: kyc.Approved, Organisation: "Molo Potato Growers", Country: "KE"},
		"coop-new":  {AccountType: "cooperative", Status: kyc.Submitted},
	}
	srv := &Server{Router: e.r, Signer: signer, Hub: e.hub, Rescue: rs, Farmers: farmers, Profiles: profiles}
	e.ts = httptest.NewServer(srv.Handler())

	if r := e.call("GET", "/api/v1/farmer/crops", "", nil); r.Status != 200 || !strings.Contains(string(r.Data), `"potatoes"`) {
		t.Fatalf("crops: %d %s", r.Status, r.Data)
	}
	// Phone + code, no password.
	r := e.call("POST", "/api/v1/farmer/code", "", map[string]string{"phone": "+254 712 345 678"})
	var code struct {
		Sent     bool
		DemoCode string
	}
	_ = json.Unmarshal(r.Data, &code)
	if r.Status != 202 || code.Sent || len(code.DemoCode) != 6 {
		t.Fatalf("code: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/farmer/session", "", map[string]string{"phone": "+254712345678", "code": "12345"}); r.Status != 401 {
		t.Fatalf("wrong code: %d", r.Status)
	}
	r = e.call("POST", "/api/v1/farmer/session", "", map[string]string{"phone": "+254712345678", "code": code.DemoCode})
	var sess sessionResp
	_ = json.Unmarshal(r.Data, &sess)
	if r.Status != 200 || !onboard.IsFarmerAccount(sess.Account) {
		t.Fatalf("session: %d %s", r.Status, r.Data)
	}
	tok := sess.Token
	// Password sessions cannot take farmer account names.
	if r := e.call("POST", "/api/v1/session", "", map[string]string{"account": sess.Account}); r.Status != 400 {
		t.Fatalf("farmer name on the password route: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/farmer/join", tok, map[string]string{"crop": "potatoes", "lat": "-0.2500", "lon": "35.7333"}); r.Status != 200 || !strings.Contains(string(r.Data), `"rung":1`) {
		t.Fatalf("join: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/farmer/join", tok, map[string]string{"crop": "gold", "lat": "1", "lon": "1"}); r.Status != 422 {
		t.Fatalf("bad crop: %d", r.Status)
	}
	if r := e.call("PATCH", "/api/v1/farmer/profile", tok, map[string]string{"name": "Amina Wanjiru"}); r.Status != 200 {
		t.Fatalf("profile: %d %s", r.Status, r.Error)
	}
	if r := e.call("POST", "/api/v1/farmer/chat", tok, map[string]string{"text": "20 t potatoes in March"}); r.Status != 200 || !strings.Contains(string(r.Data), `"rung":2`) {
		t.Fatalf("chat: %d %s", r.Status, r.Data)
	}
	if r := e.call("PUT", "/api/v1/farmer/supply", tok, map[string]any{"product": "onions", "harvestMonth": "2027-05", "kg": 3000, "storage": "ambient"}); r.Status != 200 {
		t.Fatalf("supply: %d %s", r.Status, r.Error)
	}
	// Not yet a verified seller: the lot is refused with the next step.
	lot := map[string]any{"product": "potato", "grade": "A", "kg": 9000,
		"location": map[string]any{"name": "Molo", "country": "KE", "point": map[string]any{"latE6": -250000, "lonE6": 35733300}},
		"storage":  "ambient", "harvestedOn": "2026-12-10"}
	if r := e.call("POST", "/api/v1/rescue/lots", tok, lot); r.Status != 403 || !strings.Contains(r.Error, "co-op") {
		t.Fatalf("unverified lot: %d %s", r.Status, r.Error)
	}
	// Organisations: only approved co-ops and institutions.
	coop, _, _ := signer.Issue("coop-molo", auth.RoleTrader)
	pending, _, _ := signer.Issue("coop-new", auth.RoleTrader)
	if r := e.call("GET", "/api/v1/org/farmers", pending, nil); r.Status != 403 || !strings.Contains(r.Error, "approved") {
		t.Fatalf("unapproved org: %d %s", r.Status, r.Error)
	}
	if r := e.call("GET", "/api/v1/org/farmers", tok, nil); r.Status != 403 {
		t.Fatalf("farmer as org: %d", r.Status)
	}
	r = e.call("GET", "/api/v1/org/invite", coop, nil)
	var inv onboard.Invite
	_ = json.Unmarshal(r.Data, &inv)
	if r.Status != 200 || inv.OrgName != "Molo Potato Growers" || !strings.HasPrefix(inv.Link, onboard.InviteBase) {
		t.Fatalf("org invite: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/farmer/invites/"+inv.Code, "", nil); r.Status != 200 || !strings.Contains(string(r.Data), "Molo Potato Growers") {
		t.Fatalf("invite info: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/farmer/invite", tok, map[string]string{"code": inv.Code}); r.Status != 200 {
		t.Fatalf("use invite: %d %s", r.Status, r.Error)
	}
	{
		r := e.call("GET", "/api/v1/farmer/orgs?country=ke", "", nil)
		if r.Status != 200 || !strings.Contains(string(r.Data), "Molo Potato Growers") || !strings.Contains(string(r.Data), `"joined":1`) || strings.Contains(string(r.Data), "coop-molo") {
			t.Fatalf("country orgs: %d %s", r.Status, r.Data)
		}
	}
	if r := e.call("GET", "/api/v1/farmer/orgs?country=Kenya", "", nil); r.Status != 422 {
		t.Fatalf("bad country: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/org/farmers/"+sess.Account+"/vouch", coop, map[string]bool{"vouch": true}); r.Status != 200 || !strings.Contains(string(r.Data), `"rung":3`) {
		t.Fatalf("vouch: %d %s", r.Status, r.Data)
	}
	if r := e.call("POST", "/api/v1/rescue/lots", tok, lot); r.Status != 201 {
		t.Fatalf("verified seller lot: %d %s", r.Status, r.Error)
	}
	r = e.call("POST", "/api/v1/org/farmers", coop, map[string]any{"farmers": []map[string]string{
		{"phone": "+254711000001", "name": "Juma", "crop": "viazi"}, {"phone": "nope"}}})
	if r.Status != 200 || !strings.Contains(string(r.Data), `"added":1`) || !strings.Contains(string(r.Data), `"invalid":1`) {
		t.Fatalf("enroll: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/org/farmers", coop, nil); r.Status != 200 || !strings.Contains(string(r.Data), "Juma") || strings.Contains(string(r.Data), "711000001") {
		t.Fatalf("members (masked phones): %d %s", r.Status, r.Data)
	}
	// Operator: invites for outreach organisations.
	admin, _, _ := signer.Issue("ops", auth.RoleAdmin)
	if r := e.call("POST", "/api/v1/admin/farmer-invites", coop, map[string]any{"organisations": []any{}}); r.Status != 403 {
		t.Fatalf("non-admin invites: %d", r.Status)
	}
	r = e.call("POST", "/api/v1/admin/farmer-invites", admin, map[string]any{"organisations": []map[string]string{{"orgName": "Uganda National Farmers Federation", "country": "UG", "ref": "outreach-42"}}})
	if r.Status != 200 || !strings.Contains(string(r.Data), "outreach-42") {
		t.Fatalf("create invites: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/admin/farmer-invites", admin, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"joined":1`) {
		t.Fatalf("list invites: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/farmer/supply-board", "", nil); r.Status != 200 || !strings.Contains(string(r.Data), `"minFarmers":3`) {
		t.Fatalf("board: %d %s", r.Status, r.Data)
	}
	if r := e.call("GET", "/api/v1/farmer/me", tok, nil); r.Status != 200 || !strings.Contains(string(r.Data), `"canSell":true`) {
		t.Fatalf("me: %d %s", r.Status, r.Data)
	}
}

func TestFarmerWebhooks(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	box := &outbox{}
	farmers := &onboard.Service{DB: db, Key: []byte(strings.Repeat("z", 32)), Sender: box}
	if err := farmers.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, t.TempDir())
	e.ts.Close()
	signer, _ := auth.NewSigner([]byte(strings.Repeat("k", 32)), time.Hour, nil)
	srv := &Server{Router: e.r, Signer: signer, Hub: e.hub, Farmers: farmers}
	e.ts = httptest.NewServer(srv.Handler())
	// Off until configured.
	if r := e.call("POST", "/api/v1/farmer/inbound/whatsapp", "", map[string]any{}); r.Status != 404 {
		t.Fatalf("whatsapp off: %d", r.Status)
	}
	if r := e.call("POST", "/api/v1/farmer/inbound/sms/x", "", map[string]any{}); r.Status != 404 {
		t.Fatalf("sms off: %d", r.Status)
	}
	srv.FarmerChannels = onboard.Config{WAToken: "t", WAPhoneID: "123", WAAppSecret: "app-secret", WAVerifyToken: "verify-me",
		ATUser: "sandbox", ATKey: "k", InboundSecret: "s3cret-path", WANumber: "+972 50 000 0000"}
	if l := srv.FarmerChannels.WhatsAppLink("JOIN abcd2345"); l != "https://wa.me/972500000000?text=JOIN+abcd2345" {
		t.Fatal(l)
	}
	e.ts.Close()
	e.ts = httptest.NewServer(srv.Handler())

	res, _ := http.Get(e.ts.URL + "/api/v1/farmer/inbound/whatsapp?hub.mode=subscribe&hub.verify_token=verify-me&hub.challenge=42")
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(b) != "42" {
		t.Fatalf("verify: %d %s", res.StatusCode, b)
	}
	if r := e.call("GET", "/api/v1/farmer/inbound/whatsapp?hub.mode=subscribe&hub.verify_token=nope&hub.challenge=42", "", nil); r.Status != 403 {
		t.Fatalf("bad verify token: %d", r.Status)
	}
	body := `{"entry":[{"changes":[{"value":{"messages":[{"id":"wamid.1","from":"254712345678","type":"text","text":{"body":"Habari, nina viazi"}},
		{"id":"wamid.2","from":"254712345678","type":"location","location":{"latitude":-1.29210123,"longitude":36.82190456}}]}}]}]}`
	post := func(sig string) int {
		req, _ := http.NewRequest("POST", e.ts.URL+"/api/v1/farmer/inbound/whatsapp", strings.NewReader(body))
		req.Header.Set("X-Hub-Signature-256", sig)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if st := post("sha256=00"); st != 401 {
		t.Fatalf("bad signature: %d", st)
	}
	m := hmac.New(sha256.New, []byte("app-secret"))
	m.Write([]byte(body))
	if st := post("sha256=" + hex.EncodeToString(m.Sum(nil))); st != 200 {
		t.Fatalf("signed: %d", st)
	}
	v, err := farmers.Me(context.Background(), farmers.AccountFor("+254712345678"))
	if err != nil || v.Ladder.Rung != 1 || v.Farmer.Lat != "-1.2921" || v.Farmer.Channel != "whatsapp" || v.Farmer.Lang != "sw" {
		t.Fatalf("%+v %v", v, err)
	}
	if len(box.msgs) != 2 || box.msgs[1].Channel != "whatsapp" || !strings.Contains(box.msgs[1].Text, "Karibu FarmExc") {
		t.Fatalf("%+v", box.msgs)
	}
	// SMS: Africa's Talking posts a form to the secret path.
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/v1/farmer/inbound/sms/s3cret-path", strings.NewReader("from=%2B254799000001&text=mahindi&id=at-1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err = http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatal(res.StatusCode, err)
	}
	res.Body.Close()
	if last := box.msgs[len(box.msgs)-1]; last.To != "+254799000001" || last.Channel != "sms" {
		t.Fatalf("%+v", last)
	}
	if r := e.call("POST", "/api/v1/farmer/inbound/sms/wrong", "", map[string]any{}); r.Status != 404 {
		t.Fatalf("wrong secret: %d", r.Status)
	}
}
