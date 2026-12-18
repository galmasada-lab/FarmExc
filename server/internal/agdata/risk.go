package agdata

import "fmt"

// Signal is a weather risk for crops, read from the forecast and recent observations. The
// thresholds are general agronomic rules of thumb, not crop-specific advice.
type Signal struct {
	Kind     string `json:"kind"` // frost, heat, heavy_rain, dry_spell, drought
	Date     string `json:"date,omitempty"`
	Severity string `json:"severity"` // watch or warning
	Detail   string `json:"detail"`
}

const (
	frostDeciC     = 0   // minimum at or below 0 °C
	hardFrostDeciC = -30 // −3 °C
	heatDeciC      = 350 // maximum at or above 35 °C: heat stress at flowering for most crops
	extremeDeciC   = 400
	heavyRainDeci  = 500 // 50 mm in a day: flooding, waterlogging, harvest delays
	extremeRain    = 1000
	dryDays        = 7  // a forecast of at least this many days...
	dryDeci        = 20 // ...with less than 2 mm in total
	droughtPct     = 50 // last 30 days under half the normal
	minNormalDeci  = 200
)

// Signals reads the report and lists the risks, first per forecast day, then the season checks.
func Signals(r Report) []Signal {
	var out []Signal
	fc := r.Forecast
	if len(r.AfricaForecast) > 0 {
		fc = mergeForecast(r.Forecast, r.AfricaForecast)
	}
	var rain int64
	rainDays := 0
	for _, d := range fc {
		if d.TminDeciC != nil && *d.TminDeciC <= frostDeciC {
			sev := "watch"
			if *d.TminDeciC <= hardFrostDeciC {
				sev = "warning"
			}
			out = append(out, Signal{Kind: "frost", Date: d.Date, Severity: sev, Detail: fmt.Sprintf("minimum %s °C", deci(*d.TminDeciC))})
		}
		if d.TmaxDeciC != nil && *d.TmaxDeciC >= heatDeciC {
			sev := "watch"
			if *d.TmaxDeciC >= extremeDeciC {
				sev = "warning"
			}
			out = append(out, Signal{Kind: "heat", Date: d.Date, Severity: sev, Detail: fmt.Sprintf("maximum %s °C", deci(*d.TmaxDeciC))})
		}
		if d.RainDeciMM != nil {
			if *d.RainDeciMM >= heavyRainDeci {
				sev := "watch"
				if *d.RainDeciMM >= extremeRain {
					sev = "warning"
				}
				out = append(out, Signal{Kind: "heavy_rain", Date: d.Date, Severity: sev, Detail: fmt.Sprintf("%s mm of rain", deci(*d.RainDeciMM))})
			}
			rain += *d.RainDeciMM
			rainDays++
		}
	}
	if rainDays >= dryDays && rain < dryDeci {
		out = append(out, Signal{Kind: "dry_spell", Severity: "watch",
			Detail: fmt.Sprintf("%s mm of rain forecast over the next %d days", deci(rain), rainDays)})
	}
	if r.Rain30dDeciMM != nil && r.Normal30dDeciMM != nil && *r.Normal30dDeciMM >= minNormalDeci &&
		*r.Rain30dDeciMM*100 < *r.Normal30dDeciMM*droughtPct {
		pct := *r.Rain30dDeciMM * 100 / *r.Normal30dDeciMM
		sev := "watch"
		if pct < 25 {
			sev = "warning"
		}
		out = append(out, Signal{Kind: "drought", Severity: sev,
			Detail: fmt.Sprintf("%s mm of rain in the last 30 days, %d%% of the normal %s mm", deci(*r.Rain30dDeciMM), pct, deci(*r.Normal30dDeciMM))})
	}
	return out
}

// mergeForecast prefers the Africa-specific forecast where it has a value for the day.
func mergeForecast(global, africa []Day) []Day {
	idx := map[string]int{}
	out := append([]Day(nil), global...)
	for i, d := range out {
		idx[d.Date] = i
	}
	for _, a := range africa {
		i, ok := idx[a.Date]
		if !ok {
			out = append(out, a)
			continue
		}
		if a.TmaxDeciC != nil {
			out[i].TmaxDeciC = a.TmaxDeciC
		}
		if a.TminDeciC != nil {
			out[i].TminDeciC = a.TminDeciC
		}
		if a.RainDeciMM != nil {
			out[i].RainDeciMM = a.RainDeciMM
		}
	}
	return out
}

func deci(v int64) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%d", sign, v/10, v%10)
}
