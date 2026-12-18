package rescue

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/galmasada-lab/farmexc/server/internal/agdata"
)

func TestWeatherAlerts(t *testing.T) {
	s := openStore(t, bdNow) // 7 Dec 2026
	ctx := context.Background()
	cold, err := s.Submit(ctx, "farmer-a", bdInput("A", 20000, 3))
	if err != nil {
		t.Fatal(err)
	}
	in := bdInput("A", 10000, 25)
	in.Storage = Ambient
	shed, err := s.Submit(ctx, "farmer-b", in)
	if err != nil {
		t.Fatal(err)
	}
	signals := []agdata.Signal{
		{Kind: "heat", Date: "2026-12-08", Severity: "watch", Detail: "maximum 36.1 °C"},
		{Kind: "heavy_rain", Date: "2026-12-09", Severity: "warning", Detail: "104.0 mm of rain"},
		{Kind: "frost", Date: "2026-12-20", Severity: "watch", Detail: "minimum -1.0 °C"}, // beyond 3 days
		{Kind: "drought", Severity: "watch", Detail: "season"},                            // no date: not for a stored lot
	}
	var asked []agdata.Coord
	src := func(_ context.Context, c agdata.Coord) ([]agdata.Signal, error) {
		asked = append(asked, c)
		return signals, nil
	}
	n, err := s.WeatherAlerts(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	// Cold store: heavy rain only. Ambient shed: heat and heavy rain.
	if n != 3 {
		t.Fatalf("%d alerts, want 3", n)
	}
	if len(asked) != 2 || asked[0].LatE4 != bogura.Point.LatE6/100 {
		t.Fatalf("asked %+v", asked)
	}
	a, _ := s.Alerts(ctx, "farmer-a")
	if len(a) != 1 || a[0].Kind != AlertWeather || a[0].Ref != cold.ID || !strings.Contains(a[0].Text, "heavy rain on 2026-12-09") {
		t.Fatalf("farmer-a %+v", a)
	}
	b, _ := s.Alerts(ctx, "farmer-b")
	if len(b) != 2 || b[0].Ref != shed.ID || !strings.Contains(b[1].Text+b[0].Text, "cold storage") {
		t.Fatalf("farmer-b %+v", b)
	}
	// Next run with changed numbers: no repeat for the same risk and day.
	signals[0].Detail = "maximum 37.0 °C"
	if n, err := s.WeatherAlerts(ctx, src); err != nil || n != 0 {
		t.Fatalf("repeat %d %v", n, err)
	}
	// A failing source skips the lot, it does not stop the run.
	if n, err := s.WeatherAlerts(ctx, func(context.Context, agdata.Coord) ([]agdata.Signal, error) {
		return nil, errors.New("down")
	}); err != nil || n != 0 {
		t.Fatalf("failing source %d %v", n, err)
	}
	// A withdrawn lot is not checked.
	if _, err := s.Withdraw(ctx, "farmer-b", shed.ID); err != nil {
		t.Fatal(err)
	}
	asked = nil
	signals[0].Date = "2026-12-10"
	if n, err := s.WeatherAlerts(ctx, src); err != nil || n != 0 || len(asked) != 1 {
		t.Fatalf("after withdraw %d %v %d", n, err, len(asked))
	}
}
