package agdata

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

type fake struct {
	mu    sync.Mutex
	hits  map[string]int
	query map[string]string
	hdr   map[string]http.Header
	fail  map[string]int
}

func newFake(t *testing.T) (*fake, *httptest.Server) {
	f := &fake{hits: map[string]int{}, query: map[string]string{}, hdr: map[string]http.Header{}, fail: map[string]int{}}
	files := map[string]string{
		"/weatherapi/locationforecast/2.0/compact": "metno.json",
		"/api/temporal/daily/point":                "power_daily.json",
		"/api/temporal/climatology/point":          "power_clim.json",
		"/gap/measurement/":                        "tomorrownow.json",
		"/v1:lookupLandscape":                      "alu.json",
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.hits[r.URL.Path]++
		f.query[r.URL.Path] = r.URL.RawQuery
		f.hdr[r.URL.Path] = r.Header.Clone()
		code := f.fail[r.URL.Path]
		f.mu.Unlock()
		if code != 0 {
			http.Error(w, "nope", code)
			return
		}
		name, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Errorf("fixture: %v", err)
		}
		w.Header().Set("Expires", now.Add(2*time.Hour).Format(http.TimeFormat))
		_, _ = w.Write(b)
	}))
	t.Cleanup(ts.Close)
	return f, ts
}

func cfg(ts *httptest.Server, extra map[string]string) Config {
	env := map[string]string{
		"FARMEXC_OPEN_DATA": "live", "FARMEXC_METNO_URL": ts.URL, "FARMEXC_NASA_POWER_URL": ts.URL,
		"FARMEXC_TOMORROWNOW_URL": ts.URL + "/gap", "FARMEXC_GOOGLE_ALU_URL": ts.URL,
	}
	for k, v := range extra {
		env[k] = v
	}
	return FromEnv(func(k string) string { return env[k] })
}

func at() time.Time { return now }

func find(days []Day, date string) *Day {
	for i := range days {
		if days[i].Date == date {
			return &days[i]
		}
	}
	return nil
}

func val(p *int64) int64 {
	if p == nil {
		return -99999
	}
	return *p
}

func TestOffByDefault(t *testing.T) {
	s := New(FromEnv(func(string) string { return "" }), nil, at)
	if _, err := s.Weather(context.Background(), Coord{}); !errors.Is(err, ErrOff) {
		t.Fatalf("want ErrOff, got %v", err)
	}
	f, err := s.Fields(context.Background(), Coord{})
	if err != nil || f.Available || f.Note == "" {
		t.Fatalf("fields off: %+v %v", f, err)
	}
	for _, src := range s.Sources() {
		if src.On && src.ID != "african-languages" {
			t.Fatalf("%s on without FARMEXC_OPEN_DATA=live", src.ID)
		}
	}
}

func TestWeather(t *testing.T) {
	f, ts := newFake(t)
	s := New(cfg(ts, nil), ts.Client(), at)
	c, err := ParseCoord("-1.2921", "36.8219")
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Weather(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	// Privacy: only the ~1 km position leaves FarmExc.
	if q := f.query["/weatherapi/locationforecast/2.0/compact"]; q != "lat=-1.29&lon=36.82" {
		t.Fatalf("MET query %q", q)
	}
	if ua := f.hdr["/weatherapi/locationforecast/2.0/compact"].Get("User-Agent"); !strings.Contains(ua, "farmexc.com") {
		t.Fatalf("MET Norway needs an identifying User-Agent, got %q", ua)
	}
	if r.Position.Lat != "-1.29" || r.Position.Lon != "36.82" {
		t.Fatalf("position %+v", r.Position)
	}
	// Local days (UTC+2 at 36.8°E). Hourly rain counted once, not again from next_6_hours.
	d18, d19, d23 := find(r.Forecast, "2026-12-18"), find(r.Forecast, "2026-12-19"), find(r.Forecast, "2026-12-23")
	if d18 == nil || val(d18.TmaxDeciC) != 334 || val(d18.TminDeciC) != 124 || val(d18.RainDeciMM) != 220 {
		t.Fatalf("Dec 18 %+v", d18)
	}
	if d19 == nil || val(d19.TmaxDeciC) != 354 || val(d19.RainDeciMM) != 80 {
		t.Fatalf("Dec 19 %+v", d19)
	}
	if d23 == nil || val(d23.TminDeciC) != -15 {
		t.Fatalf("Dec 23 %+v", d23)
	}
	if len(r.Forecast) != 8 {
		t.Fatalf("%d forecast days", len(r.Forecast))
	}
	// NASA POWER: 30 days, the fill value is skipped; normal from monthly climatology.
	if len(r.Recent) != 30 || r.Recent[0].RainDeciMM != nil || val(r.Recent[1].TmaxDeciC) != 263 {
		t.Fatalf("recent %d %+v", len(r.Recent), r.Recent[:2])
	}
	if val(r.Rain30dDeciMM) != 145 || val(r.Normal30dDeciMM) != 1000 {
		t.Fatalf("rain %d normal %d", val(r.Rain30dDeciMM), val(r.Normal30dDeciMM))
	}
	if q := f.query["/api/temporal/daily/point"]; !strings.Contains(q, "start=20261117") || !strings.Contains(q, "end=20261216") {
		t.Fatalf("POWER query %q", q)
	}
	kinds := map[string]Signal{}
	for _, sg := range r.Signals {
		kinds[sg.Kind+sg.Date] = sg
	}
	if sg, ok := kinds["heat2026-12-19"]; !ok || sg.Severity != "watch" {
		t.Fatalf("heat signal missing: %+v", r.Signals)
	}
	if _, ok := kinds["frost2026-12-23"]; !ok {
		t.Fatalf("frost signal missing: %+v", r.Signals)
	}
	if sg, ok := kinds["drought"]; !ok || sg.Severity != "warning" || !strings.Contains(sg.Detail, "14%") {
		t.Fatalf("drought signal: %+v", r.Signals)
	}
	if len(r.AfricaForecast) != 0 || len(r.Attribution) != 2 {
		t.Fatalf("no TomorrowNow without a token: %+v %v", r.AfricaForecast, r.Attribution)
	}
	// Cached until Expires: no second upstream call.
	if _, err := s.Weather(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if f.hits["/weatherapi/locationforecast/2.0/compact"] != 1 || f.hits["/api/temporal/daily/point"] != 1 {
		t.Fatalf("cache missed: %v", f.hits)
	}
}

func TestWeatherTomorrowNowAndPartialFailure(t *testing.T) {
	f, ts := newFake(t)
	f.fail["/weatherapi/locationforecast/2.0/compact"] = 503
	s := New(cfg(ts, map[string]string{"FARMEXC_TOMORROWNOW_TOKEN": "tok"}), ts.Client(), at)
	r, err := s.Weather(context.Background(), Coord{-12900, 368200})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.hdr["/gap/measurement/"].Get("Authorization"); got != "Token tok" {
		t.Fatalf("auth %q", got)
	}
	if q := f.query["/gap/measurement/"]; !strings.Contains(q, "product=nextgen_forecast") || !strings.Contains(q, "output_type=json") {
		t.Fatalf("GAP query %q", q)
	}
	if len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "503") || r.Forecast != nil {
		t.Fatalf("problems %v", r.Problems)
	}
	if len(r.AfricaForecast) != 2 || val(r.AfricaForecast[1].RainDeciMM) != 625 || val(r.AfricaForecast[0].TmaxDeciC) != 362 {
		t.Fatalf("africa %+v", r.AfricaForecast)
	}
	found := map[string]bool{}
	for _, sg := range r.Signals {
		found[sg.Kind+sg.Date] = true
	}
	if !found["heat2026-12-18"] || !found["heavy_rain2026-12-19"] {
		t.Fatalf("signals %+v", r.Signals)
	}
	// Outside Africa TomorrowNow is not asked.
	if _, err := s.Weather(context.Background(), Coord{520000, 134000}); err != nil {
		t.Fatal(err)
	}
	if f.hits["/gap/measurement/"] != 1 {
		t.Fatalf("GAP asked outside Africa: %v", f.hits)
	}
}

func TestAllSourcesFail(t *testing.T) {
	f, ts := newFake(t)
	f.fail["/weatherapi/locationforecast/2.0/compact"] = 500
	f.fail["/api/temporal/daily/point"] = 500
	s := New(cfg(ts, nil), ts.Client(), at)
	if _, err := s.Weather(context.Background(), Coord{}); err == nil {
		t.Fatal("want an error when no source answers")
	}
}

func TestFields(t *testing.T) {
	f, ts := newFake(t)
	s := New(cfg(ts, map[string]string{"FARMEXC_GOOGLE_ALU_KEY": "k"}), ts.Client(), at)
	got, err := s.Fields(context.Background(), Coord{186240, 730760})
	if err != nil {
		t.Fatal(err)
	}
	if f.hdr["/v1:lookupLandscape"].Get("X-Goog-Api-Key") != "k" {
		t.Fatal("key header missing")
	}
	if !got.Available || got.FieldCount != 2 || got.FieldAreaM2 != 15000 || got.DataVersion != "1" || got.CapturedAt != "2023-10-15" {
		t.Fatalf("%+v", got)
	}
	if len(got.Crops) != 1 || got.Crops[0].Crop != "rice" || got.Crops[0].AreaM2 != 10000 {
		t.Fatalf("crops %+v", got.Crops)
	}
	if len(got.ByType) != 3 || got.ByType[0].Type != "field" {
		t.Fatalf("types %+v", got.ByType)
	}
	if got.Position.Lat != "18.62" || got.Position.Lon != "73.08" {
		t.Fatalf("position %+v", got.Position)
	}
}

func TestParseCoord(t *testing.T) {
	ok := map[[2]string]Coord{{"-1.2921", "36.8219"}: {-12921, 368219}, {"90", "-180"}: {900000, -1800000}, {"+0.5", "0"}: {5000, 0}}
	for in, want := range ok {
		if got, err := ParseCoord(in[0], in[1]); err != nil || got != want {
			t.Errorf("%v: %v %v", in, got, err)
		}
	}
	for _, in := range [][2]string{{"91", "0"}, {"0", "180.1"}, {"1.23456", "0"}, {"abc", "0"}, {"", "0"}, {"1e3", "0"}} {
		if _, err := ParseCoord(in[0], in[1]); err == nil {
			t.Errorf("%v accepted", in)
		}
	}
	if r := (Coord{-12951, 368249}).Rounded(); r != (Coord{-13000, 368200}) {
		t.Errorf("rounded %v", r)
	}
}

func TestLanguages(t *testing.T) {
	ls := Languages()
	if len(ls) < 39 {
		t.Fatalf("%d languages", len(ls))
	}
	by := map[string]Language{}
	for _, l := range ls {
		by[l.Code] = l
	}
	if l := by["swa"]; !l.Speech || !l.Text || !l.CommercialOK {
		t.Fatalf("swahili %+v", l)
	}
	if l := by["zul"]; l.Speech || !l.Text || l.CommercialOK {
		t.Fatalf("zulu is text-only, non-commercial data: %+v", l)
	}
}

func TestDryAndHeavyRainSignals(t *testing.T) {
	var r Report
	for i := 1; i <= 8; i++ {
		r.Forecast = append(r.Forecast, Day{Date: "2026-12-1" + string(rune('0'+i)), RainDeciMM: ptr(1)})
	}
	r.Forecast[2].RainDeciMM = ptr(1200)
	sg := Signals(r)
	if len(sg) != 1 || sg[0].Kind != "heavy_rain" || sg[0].Severity != "warning" {
		t.Fatalf("%+v", sg)
	}
	r.Forecast[2].RainDeciMM = ptr(1)
	sg = Signals(r)
	if len(sg) != 1 || sg[0].Kind != "dry_spell" {
		t.Fatalf("%+v", sg)
	}
}

func TestPrintCheck(t *testing.T) {
	_, ts := newFake(t)
	var b strings.Builder
	if !PrintCheck(context.Background(), &b, New(cfg(ts, map[string]string{"FARMEXC_GOOGLE_ALU_KEY": "k"}), ts.Client(), at)) {
		t.Fatalf("check failed:\n%s", b.String())
	}
	if !strings.Contains(b.String(), "MET Norway forecast: 8 days") || !strings.Contains(b.String(), "2 fields") {
		t.Fatalf("%s", b.String())
	}
}
