package connect

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

var t0 = time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// partner is a recorded-fixture stand-in for every partner API; it fails the test on any request
// it does not expect.
func partner(t *testing.T, calls *int64) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(calls, 1)
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/p2p/point-to-point-routes":
			if q.Get("placeOfReceipt") != "BDCGP" || q.Get("placeOfDelivery") != "MYPKG" || q.Get("departureStartDate") != "2026-12-09" || r.Header.Get("API-Key") != "k1" {
				http.Error(w, "bad query "+r.URL.RawQuery, 400)
				return
			}
			w.Write(fixture(t, "dcsa_p2p.json"))
		case r.URL.Path == "/tnt/events":
			if r.Header.Get("Consumer-Key") != "ck" {
				http.Error(w, "unauthorised", 401)
				return
			}
			if q.Get("equipmentReference") != "SIMU1234567" {
				http.Error(w, "[]", 404)
				return
			}
			w.Write(fixture(t, "dcsa_events.json"))
		case r.URL.Path == "/token":
			if r.Method != http.MethodPost || r.Header.Get("Consumer-Key") != "cid" {
				http.Error(w, "bad token call", 401)
				return
			}
			_ = r.ParseForm()
			if r.PostForm.Get("grant_type") != "client_credentials" || r.PostForm.Get("client_secret") != "sec" {
				http.Error(w, "bad form", 401)
				return
			}
			w.Write(fixture(t, "maersk_token.json"))
		case strings.HasPrefix(r.URL.Path, "/maersk/offers/v2/offers/brand/MAEU/departuredate/2026-12-09"):
			auth := r.Header.Get("Authorization")
			if r.Header.Get("Consumer-Key") != "cid" || (auth != "" && auth != "Bearer sim-token-1") || q.Get("originUnLocCode") != "BDCGP" || q.Get("destinationUnLocCode") != "MYPKG" {
				http.Error(w, "unauthorised", 401)
				return
			}
			if q.Get("containers") != "1x40DRYx26" && q.Get("containers") != "1x40REEFx26" {
				http.Error(w, "bad containers "+q.Get("containers"), 400)
				return
			}
			w.Write(fixture(t, "maersk_offers.json"))
		case strings.HasPrefix(r.URL.Path, "/t49/") && r.Header.Get("Authorization") != "Token tk":
			http.Error(w, `{"errors":[{"status":"401"}]}`, 401)
		case r.URL.Path == "/t49/containers":
			if q.Get("filter[number]") != "SIMU1234567" {
				w.Write([]byte(`{"data":[]}`))
				return
			}
			w.Write(fixture(t, "t49_containers.json"))
		case r.URL.Path == "/t49/containers/6f1c1b7e-0000-4000-8000-000000000001/transport_events":
			w.Write(fixture(t, "tracking_events.json"))
		default:
			t.Errorf("unexpected partner call %s %s", r.Method, r.URL)
			http.Error(w, "not found", 404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func liveSet(t *testing.T, calls *int64) Set {
	srv := partner(t, calls)
	env := map[string]string{
		"FARMEXC_PARTNERS":             "live",
		"FARMEXC_DCSA_SCHEDULES_URL":   srv.URL + "/p2p",
		"FARMEXC_DCSA_SCHEDULES_KEY":   "k1",
		"FARMEXC_DCSA_TNT_URL":         srv.URL + "/tnt/",
		"FARMEXC_DCSA_TNT_KEY":         "ck",
		"FARMEXC_DCSA_TNT_KEY_HEADER":  "Consumer-Key",
		"FARMEXC_MAERSK_CLIENT_ID":     "cid",
		"FARMEXC_MAERSK_CLIENT_SECRET": "sec",
		"FARMEXC_MAERSK_API_URL":       srv.URL + "/maersk",
		"FARMEXC_MAERSK_TOKEN_URL":     srv.URL + "/token",
		"FARMEXC_TRACKING_URL":         srv.URL + "/t49",
		"FARMEXC_TRACKING_KEY":         "tk",
	}
	return Build(FromEnv(func(k string) string { return env[k] }), srv.Client(), func() time.Time { return t0 })
}

func TestOffByDefault(t *testing.T) {
	c := FromEnv(func(string) string { return "" })
	if c.Live || c.MaerskAPIURL != "https://api.maersk.com" || c.TrackingURL != "https://api.terminal49.com/v2" {
		t.Fatalf("defaults: %+v", c)
	}
	s := Build(c, nil, time.Now)
	if s.Schedules != nil || s.TnT != nil || s.Maersk != nil || s.Tracking != nil || len(s.Lanes()) != 0 || len(s.Trackers()) != 0 {
		t.Fatalf("connectors on without FARMEXC_PARTNERS=live: %+v", s)
	}
	// Keys alone do not turn anything on.
	keys := map[string]string{"FARMEXC_MAERSK_CLIENT_ID": "x", "FARMEXC_MAERSK_CLIENT_SECRET": "y", "FARMEXC_DCSA_TNT_URL": "http://x"}
	s = Build(FromEnv(func(k string) string { return keys[k] }), nil, time.Now)
	if s.Maersk != nil || s.TnT != nil {
		t.Fatal("keys without FARMEXC_PARTNERS=live must stay off")
	}
	// Live with only some keys: only those connectors.
	keys["FARMEXC_PARTNERS"] = "live"
	s = Build(FromEnv(func(k string) string { return keys[k] }), nil, time.Now)
	if s.Maersk == nil || s.TnT == nil || s.Schedules != nil || s.Tracking != nil {
		t.Fatalf("partial live set: %+v", s)
	}
	// The Maersk consumer key alone is enough (the secret is optional).
	delete(keys, "FARMEXC_MAERSK_CLIENT_SECRET")
	if s = Build(FromEnv(func(k string) string { return keys[k] }), nil, time.Now); s.Maersk == nil {
		t.Fatal("Maersk with a consumer key only")
	}
}

func TestSchedules(t *testing.T) {
	var calls int64
	s := liveSet(t, &calls)
	ss, err := s.Schedules.PointToPoint(context.Background(), "BDCGP", "MYPKG", t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) != 2 {
		t.Fatalf("want 2 usable sailings (incomplete one dropped), got %+v", ss)
	}
	d := ss[0]
	if d.Solution != 1 || d.Legs != 1 || d.TransitDays != 11 || d.Vessel != "SIM DIRECT" || d.Voyage != "701E" || d.Carrier != "SIMC" {
		t.Fatalf("direct sailing first: %+v", d)
	}
	tr := ss[1]
	if tr.Legs != 2 || tr.Vessel != "SIM FEEDER" || !tr.Departs.Equal(time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("legs must be read in sequence order: %+v", tr)
	}
	if got, ok := NextSailing(ss, t0, 14); !ok || got.Solution != 1 {
		t.Fatalf("NextSailing 14 d: %+v %v", got, ok)
	}
	if _, ok := NextSailing(ss, t0, 10); ok {
		t.Fatal("no sailing arrives within 10 days")
	}
	if _, ok := NextSailing(ss, t0.Add(5*24*time.Hour), 30); ok {
		t.Fatal("sailings already gone")
	}
}

func TestTrackAndApply(t *testing.T) {
	var calls int64
	s := liveSet(t, &calls)
	ctx := context.Background()
	for _, tr := range s.Trackers() {
		es, err := tr.Events(ctx, "SIMU1234567")
		if err != nil {
			t.Fatal(err)
		}
		sh := logistics.Book("s1", "esc1", "sim", logistics.Quote{}, logistics.Load{}, t0)
		if n := Apply(sh, "BDCGP", "MYPKG", es); n != 2 || sh.State != logistics.Arrived {
			t.Fatalf("%T: changes %d state %s events %+v", tr, n, sh.State, es)
		}
		if !sh.Events[1].TS.Equal(time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)) {
			t.Fatalf("%T: goods in transit at gate-in: %+v", tr, sh.Events)
		}
		if n := Apply(sh, "BDCGP", "MYPKG", es); n != 0 {
			t.Fatalf("%T: Apply again must change nothing, got %d", tr, n)
		}
		for _, e := range es {
			if e.Kind == "ARRI" && e.Actual {
				t.Fatal("estimated ARRI must not be actual")
			}
		}
	}
	// FirstAnswer falls through to the tracking provider when DCSA does not know the container.
	if _, err := FirstAnswer(ctx, s.Trackers()[:1], "UNKNOWN0000"); err == nil {
		t.Fatal("unknown container must fail")
	}
	if _, err := s.Tracking.Events(ctx, "UNKNOWN0000"); !errors.Is(err, ErrUnknownContainer) {
		t.Fatalf("terminal49 unknown container: %v", err)
	}
	bad := &Tracking{BaseURL: s.Tracking.BaseURL, Key: "wrong", HTTP: s.Tracking.HTTP}
	var he *HTTPError
	if _, err := bad.Events(ctx, "SIMU1234567"); !errors.As(err, &he) || he.Status != 401 {
		t.Fatalf("terminal49 bad key: %v", err)
	}
	es, err := FirstAnswer(ctx, []Tracker{Mock{}, s.Tracking}, "SIMU1234567")
	if err != nil || len(es) != 4 || es[0].ID != "t1" {
		t.Fatalf("fallthrough: %+v %v", es, err)
	}
	if _, err := FirstAnswer(ctx, nil, "x"); err == nil {
		t.Fatal("no trackers must fail")
	}
}

func TestApplyArrivalWithoutDeparture(t *testing.T) {
	sh := logistics.Book("s2", "", "sim", logistics.Quote{}, logistics.Load{}, t0)
	m := Mock{"C1": {
		{ID: "x", TS: t0.Add(48 * time.Hour), Kind: "DISC", Location: "OTHER", Actual: true},
		{ID: "y", TS: t0.Add(72 * time.Hour), Kind: "DISC", Location: "MYPKG", Actual: true},
	}}
	es, _ := m.Events(context.Background(), "C1")
	if n := Apply(sh, "BDCGP", "MYPKG", es); n != 2 || sh.State != logistics.Arrived || !strings.HasPrefix(sh.Events[1].Note, "inferred") {
		t.Fatalf("%d %+v", n, sh)
	}
	// Cancelled shipments never move.
	c := logistics.Book("s3", "", "sim", logistics.Quote{}, logistics.Load{}, t0)
	_ = c.Advance(logistics.Cancelled, "", t0)
	if Apply(c, "BDCGP", "MYPKG", es) != 0 || c.State != logistics.Cancelled {
		t.Fatal("cancelled shipment moved")
	}
}

func TestMaerskLanes(t *testing.T) {
	var calls int64
	s := liveSet(t, &calls)
	ctx := context.Background()
	ls, err := s.Maersk.Lanes(ctx, logistics.Ocean, "BDCGP", "MYPKG", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 1 {
		t.Fatalf("lanes: %+v", ls)
	}
	l := ls[0]
	// EUR offer skipped (no guessed FX), offer without a schedule skipped.
	if l.CentsLow != 245050 || l.CentsHigh != 289000 || l.TransitDays != 11 || l.LoadKg != FortyFootKg || l.Reefer {
		t.Fatalf("lane: %+v", l)
	}
	before := atomic.LoadInt64(&calls)
	if _, err := s.Maersk.Lanes(ctx, logistics.Ocean, "BDCGP", "MYPKG", false); err != nil || atomic.LoadInt64(&calls) != before {
		t.Fatalf("second ask must come from the cache (calls %d → %d)", before, calls)
	}
	if rl, err := s.Maersk.Lanes(ctx, logistics.Ocean, "BDCGP", "MYPKG", true); err != nil || len(rl) != 1 || !rl[0].Reefer {
		t.Fatalf("reefer: %+v %v", rl, err)
	}
	if atomic.LoadInt64(&calls) != before+1 {
		t.Fatal("token must be reused while valid")
	}
	// Consumer key only: no token call, Consumer-Key header alone.
	ck := &Maersk{BaseURL: s.Maersk.BaseURL, ClientID: "cid", HTTP: s.Maersk.HTTP, Now: s.Maersk.Now}
	before = atomic.LoadInt64(&calls)
	if ls, err := ck.Lanes(ctx, logistics.Ocean, "BDCGP", "MYPKG", false); err != nil || len(ls) != 1 || atomic.LoadInt64(&calls) != before+1 {
		t.Fatalf("consumer key only: %+v %v", ls, err)
	}
	if ls, err := s.Maersk.Lanes(ctx, logistics.Air, "DAC", "KUL", false); err != nil || ls != nil {
		t.Fatal("Maersk answers ocean only")
	}
	// Bad credentials surface as an HTTP error, which Tables.Live skips.
	bad := &Maersk{BaseURL: s.Maersk.BaseURL, TokenURL: s.Maersk.TokenURL, ClientID: "cid", Secret: "wrong",
		HTTP: s.Maersk.HTTP, Now: s.Maersk.Now}
	if _, err := bad.Lanes(ctx, logistics.Ocean, "BDCGP", "MYPKG", false); err == nil {
		t.Fatal("bad secret must fail")
	} else {
		var he *HTTPError
		if !errors.As(err, &he) || he.Status != 401 {
			t.Fatalf("want 401, got %v", err)
		}
	}
}

// The live lanes flow into the rate tables: the Bangladesh potato route gets a live, non-estimate
// ocean quote next to the table estimates, and a failing partner changes nothing.
func TestTablesUseLiveLanes(t *testing.T) {
	var calls int64
	s := liveSet(t, &calls)
	ctx := context.Background()
	base := logistics.DefaultTables()
	req := logistics.Request{
		From: logistics.Location{Name: "Munshiganj", Point: logistics.Point{LatE6: 23542000, LonE6: 90530000}, Country: "BD"},
		To:   logistics.Location{Name: "Kuala Lumpur", Point: logistics.Point{LatE6: 3139000, LonE6: 101687000}, Country: "MY", Port: "MYPKG"},
		Kg:   26000, Product: "potato",
	}
	plain, err := base.Quotes(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	live := *base
	live.Live = append(s.Lanes(), failing{})
	got, err := live.Quotes(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(plain)+1 {
		t.Fatalf("want one extra live quote: %d vs %d", len(got), len(plain))
	}
	var lq *logistics.Quote
	for i := range got {
		if !got[i].Estimate {
			lq = &got[i]
		}
	}
	if lq == nil || lq.Mode != logistics.Ocean || !strings.Contains(lq.Source, "Maersk") || lq.Legs[1].CentsPerLoad != (245050+289000)/2 {
		t.Fatalf("live quote: %+v", lq)
	}
	// Only failing partners: identical to the tables alone.
	live.Live = []logistics.LaneSource{failing{}}
	got, _ = live.Quotes(ctx, req)
	if len(got) != len(plain) {
		t.Fatal("a failing partner must not change the quotes")
	}
}

type failing struct{}

func (failing) Lanes(context.Context, logistics.Mode, string, string, bool) ([]logistics.Lane, error) {
	return nil, errors.New("partner down")
}

func TestAirTable(t *testing.T) {
	at := AirTable{{From: "DAC", To: "KUL", CentsPerKg: 180, CentsPerKgH: 260, LoadKg: 1000, TransitDays: 2, Reefer: true},
		{From: "DAC", To: "KUL", CentsPerKg: 120, CentsPerKgH: 150, LoadKg: 1000, TransitDays: 2}}
	ls, _ := at.Lanes(context.Background(), logistics.Air, "DAC", "KUL", true)
	if len(ls) != 1 || ls[0].CentsLow != 180000 || ls[0].CentsHigh != 260000 {
		t.Fatalf("reefer air: %+v", ls)
	}
	ls, _ = at.Lanes(context.Background(), logistics.Air, "DAC", "KUL", false)
	if len(ls) != 2 {
		t.Fatalf("dry air: %+v", ls)
	}
	if ls, _ := at.Lanes(context.Background(), logistics.Ocean, "DAC", "KUL", false); ls != nil {
		t.Fatal("air table answers air only")
	}
}

func TestReefer(t *testing.T) {
	sh := logistics.Book("s4", "", "sim", logistics.Quote{}, logistics.Load{}, t0)
	h := time.Hour
	rs := []Reading{
		{TS: t0, Container: "C1", TenthsC: 70},
		{TS: t0.Add(1 * h), Container: "C1", TenthsC: 95}, // breach, 2 h until next
		{TS: t0.Add(3 * h), Container: "C1", TenthsC: 80},
		{TS: t0.Add(4 * h), Container: "C2", TenthsC: 300}, // other container
		{TS: t0.Add(5 * h), Container: "C1", TenthsC: 40},  // breach, gap capped at 6 h
		{TS: t0.Add(30 * h), Container: "C1", TenthsC: 70},
		{TS: t0.Add(31 * h), Container: "C1", TenthsC: 200}, // last reading: no interval
	}
	sum := Ingest(sh, "C1", rs, 60, 90, 6*h, 300, 35)
	if sum.Readings != 6 || sum.Breaches != 3 || sum.BreachMinutes != 8*60 || sum.MaxTenthsC != 200 || sum.MinTenthsC != 40 {
		t.Fatalf("summary: %+v", sum)
	}
	if !sh.InspectionFlag() || sh.TempBreaches != 3 {
		t.Fatal("breaches must flag the arrival inspection")
	}
	// 8 h at ambient ageing of a 300/35-day potato = 8/24 × 300/35 ≈ 2.86 → 3 days.
	if sum.LostDays != 3 {
		t.Fatalf("lost days %d", sum.LostDays)
	}
	for _, c := range []struct{ m, cold, amb, want int64 }{{0, 300, 35, 0}, {60, 300, 35, 1}, {1440, 300, 35, 9}, {1440, 10, 10, 0}, {1440, 30, 0, 0}} {
		if got := LostDays(c.m, c.cold, c.amb); got != c.want {
			t.Errorf("LostDays(%d,%d,%d) = %d, want %d", c.m, c.cold, c.amb, got, c.want)
		}
	}
}

func TestCents(t *testing.T) {
	for in, want := range map[string]int64{"0": 0, "12": 1200, "12.3": 1230, "12.34": 1234, "12.345": 1235, "12.344": 1234, "-1.5": -150, ".5": 50} {
		if got, err := cents(in); err != nil || got != want {
			t.Errorf("cents(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"1e3", "abc", "1.2x", "99999999999999999999"} {
		if _, err := cents(bad); err == nil {
			t.Errorf("cents(%q) must fail", bad)
		}
	}
}

func TestBadResponses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Write([]byte(`{"token_type":"Bearer"}`))
			return
		}
		if r.URL.Path == "/containers" {
			w.Write([]byte(`{"data":[{"id":"x"}]}`))
			return
		}
		w.Write([]byte(`{not json`))
	}))
	defer srv.Close()
	ctx := context.Background()
	if _, err := (&Schedules{BaseURL: srv.URL, HTTP: srv.Client()}).PointToPoint(ctx, "A", "B", t0); !errors.Is(err, ErrBadResponse) {
		t.Fatalf("schedules: %v", err)
	}
	if _, err := (&TnT{BaseURL: srv.URL, HTTP: srv.Client()}).Events(ctx, "C"); !errors.Is(err, ErrBadResponse) {
		t.Fatalf("tnt: %v", err)
	}
	if _, err := (&Tracking{BaseURL: srv.URL, Key: "k", HTTP: srv.Client()}).Events(ctx, "C"); !errors.Is(err, ErrBadResponse) {
		t.Fatalf("tracking: %v", err)
	}
	m := &Maersk{BaseURL: srv.URL, TokenURL: srv.URL + "/token", ClientID: "c", Secret: "s", HTTP: srv.Client()}
	if _, err := m.Lanes(ctx, logistics.Ocean, "A", "B", false); !errors.Is(err, ErrBadResponse) {
		t.Fatalf("maersk without token: %v", err)
	}
	m.Secret = ""
	if _, err := m.Lanes(ctx, logistics.Ocean, "A", "B", false); !errors.Is(err, ErrBadResponse) {
		t.Fatalf("maersk bad offers: %v", err)
	}
}

func TestCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/p2p/point-to-point-routes":
			w.Write([]byte(`[]`))
		case r.URL.Path == "/tnt/events":
			http.Error(w, `{"message":"not found"}`, 404)
		case strings.HasPrefix(r.URL.Path, "/maersk/"):
			http.Error(w, `{"message":"bad key"}`, 401)
		case r.URL.Path == "/t49/containers":
			w.Write([]byte(`{"data":[]}`))
		default:
			http.Error(w, "?", 500)
		}
	}))
	defer srv.Close()
	env := map[string]string{"FARMEXC_PARTNERS": "live", "FARMEXC_DCSA_SCHEDULES_URL": srv.URL + "/p2p",
		"FARMEXC_DCSA_TNT_URL": srv.URL + "/tnt", "FARMEXC_MAERSK_CLIENT_ID": "x", "FARMEXC_MAERSK_API_URL": srv.URL + "/maersk",
		"FARMEXC_TRACKING_URL": srv.URL + "/t49", "FARMEXC_TRACKING_KEY": "k"}
	s := Build(FromEnv(func(k string) string { return env[k] }), srv.Client(), func() time.Time { return t0 })
	rs := s.Check(context.Background(), t0)
	if len(rs) != 4 {
		t.Fatalf("%+v", rs)
	}
	want := map[string]bool{"DCSA schedules": true, "DCSA track & trace": true, "Maersk spot offers": false, "Terminal49 tracking": true}
	for _, r := range rs {
		if want[r.Name] != r.OK {
			t.Errorf("%s: %+v", r.Name, r)
		}
	}
	var b strings.Builder
	if PrintChecks(&b, rs) || !strings.Contains(b.String(), "FAILED Maersk spot offers") {
		t.Fatalf("print: %s", b.String())
	}
	b.Reset()
	if PrintChecks(&b, rs[:1]) != true || PrintChecks(&b, nil) {
		t.Fatal("PrintChecks result")
	}
}
