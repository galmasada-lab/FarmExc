package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/agdata"
)

type fakeAg struct{ got agdata.Coord }

func (f *fakeAg) Weather(_ context.Context, c agdata.Coord) (agdata.Report, error) {
	f.got = c
	if c.LatE4 == 0 {
		return agdata.Report{}, agdata.ErrOff
	}
	return agdata.Report{Signals: []agdata.Signal{{Kind: "frost", Severity: "watch"}}}, nil
}

func (f *fakeAg) Fields(_ context.Context, c agdata.Coord) (agdata.Fields, error) {
	return agdata.Fields{Available: true, FieldCount: 3}, nil
}

func (f *fakeAg) Sources() []agdata.Source { return []agdata.Source{{ID: "metno", On: true}} }

func TestAgDataRoutes(t *testing.T) {
	ag := &fakeAg{}
	ts := httptest.NewServer((&Server{AgData: ag}).Handler())
	defer ts.Close()
	get := func(path string, want int) map[string]any {
		t.Helper()
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s: %d, want %d", path, resp.StatusCode, want)
		}
		var env map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&env)
		if env["mode"] != "simulation" {
			t.Fatalf("%s: envelope %v", path, env)
		}
		return env
	}
	env := get("/api/v1/agdata/weather?lat=-1.2921&lon=36.8219", 200)
	if ag.got != (agdata.Coord{LatE4: -12921, LonE4: 368219}) {
		t.Fatalf("coord %+v", ag.got)
	}
	if sg := env["data"].(map[string]any)["signals"].([]any); len(sg) != 1 {
		t.Fatalf("signals %v", sg)
	}
	get("/api/v1/agdata/weather?lat=0&lon=1", 503)
	get("/api/v1/agdata/weather?lat=95&lon=1", 400)
	get("/api/v1/agdata/weather?lat=1.234567&lon=1", 400)
	get("/api/v1/agdata/fields?lat=18.62&lon=73.08", 200)
	get("/api/v1/agdata/sources", 200)
	langs := get("/api/v1/agdata/languages", 200)["data"].(map[string]any)
	if n := len(langs["languages"].([]any)); n < 39 {
		t.Fatalf("%d languages", n)
	}
	// Not configured: 503, but the language catalogue is static and always served.
	ts2 := httptest.NewServer((&Server{}).Handler())
	defer ts2.Close()
	resp, _ := http.Get(ts2.URL + "/api/v1/agdata/weather?lat=1&lon=1")
	resp.Body.Close()
	if resp.StatusCode != 503 {
		t.Fatalf("unconfigured weather %d", resp.StatusCode)
	}
}
