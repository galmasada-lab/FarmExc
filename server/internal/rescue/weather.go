package rescue

import (
	"context"
	"fmt"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/agdata"
	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Weather alerts (package agdata): a farmer with an open lot hears, in-app, when frost, heat or
// heavy rain is forecast where the lot is stored in the next few days, so the lot can be sold or
// moved before the weather costs it. Free sources only; outside channels stay off (Notifier).

// AlertWeather is a weather risk near the seller's open lot.
const AlertWeather = "weather"

// WeatherSignals gives the risk signals at a position (agdata.Service.Weather in production).
type WeatherSignals func(ctx context.Context, c agdata.Coord) ([]agdata.Signal, error)

// weatherHorizon is how far ahead a forecast risk is worth an alert.
const weatherHorizon = 3 * 24 * time.Hour

// weatherAdvice is what each risk means for produce already harvested.
func weatherAdvice(kind string, storage Storage) (string, bool) {
	switch {
	case kind == "heavy_rain":
		return "roads and loading may be delayed and wet produce spoils faster; consider moving the sale forward", true
	case storage == Cold:
		return "", false // cold-stored produce is shielded from frost and heat
	case kind == "heat":
		return "produce stored without cooling loses shelf life fast in heat; consider selling sooner or moving it to cold storage", true
	case kind == "frost":
		return "frost can damage produce stored outside or in unheated sheds; cover or move it, or sell sooner", true
	}
	return "", false
}

func coordOf(p logistics.Point) agdata.Coord {
	return agdata.Coord{LatE4: p.LatE6 / 100, LonE4: p.LonE6 / 100}
}

// WeatherAlerts checks every open lot against the forecast and alerts its owner once per risk
// and day. It returns the number of new alerts. A lot whose weather cannot be read is skipped.
func (s *Service) WeatherAlerts(ctx context.Context, signals WeatherSignals) (int, error) {
	lots, err := s.lots(ctx, `status = 'open'`)
	if err != nil {
		return 0, err
	}
	now := s.now().UTC()
	last := now.Add(weatherHorizon).Format("2006-01-02")
	today := now.Format("2006-01-02")
	n := 0
	for _, l := range lots {
		if l.Kg <= 0 {
			continue
		}
		sg, err := signals(ctx, coordOf(l.Location.Point))
		if err != nil {
			continue
		}
		for _, g := range sg {
			if g.Date == "" || g.Date < today || g.Date > last {
				continue
			}
			advice, ok := weatherAdvice(g.Kind, l.Storage)
			if !ok {
				continue
			}
			place := l.Location.Name
			if place == "" {
				place = l.Location.Country
			}
			text := fmt.Sprintf("Weather %s for your %s lot at %s: %s on %s (%s). %s.",
				g.Severity, l.Product, place, kindName(g.Kind), g.Date, g.Detail, advice)
			// Once per lot, risk and day, even when the forecast numbers change between runs.
			added, err := s.alertOnce(ctx, l.Owner, l.ID, fmt.Sprintf(": %s on %s (", kindName(g.Kind), g.Date), text)
			if err != nil {
				return n, err
			}
			if added {
				n++
			}
		}
	}
	return n, nil
}

func kindName(k string) string {
	switch k {
	case "heavy_rain":
		return "heavy rain"
	}
	return k
}

// alertOnce adds the weather alert unless one containing key was already sent for the lot.
func (s *Service) alertOnce(ctx context.Context, account, ref, key, text string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var dup bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM rescue_alerts WHERE account = $1 AND kind = $2 AND ref = $3 AND strpos(text, $4) > 0)`,
		account, AlertWeather, ref, key).Scan(&dup); err != nil {
		return false, err
	}
	if dup {
		return false, nil
	}
	if err := s.alert(ctx, tx, account, AlertWeather, ref, text); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
