package connect

import (
	"sort"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Reading is one reefer-container telemetry reading, in tenths of a degree Celsius (D3).
type Reading struct {
	TS        time.Time `json:"ts"`
	Container string    `json:"container"`
	TenthsC   int64     `json:"tenthsC"`
}

// ReeferSummary is what a run of readings did to a load.
type ReeferSummary struct {
	Readings      int   `json:"readings"`
	Breaches      int   `json:"breaches"`
	BreachMinutes int64 `json:"breachMinutes"` // time spent outside the band, between readings
	MaxTenthsC    int64 `json:"maxTenthsC"`
	MinTenthsC    int64 `json:"minTenthsC"`
	LostDays      int64 `json:"lostDays"` // cold shelf life used up by the breaches (see LostDays)
}

// Ingest records readings on a shipment and summarises them. Readings for other containers are
// ignored. A breach interval runs from a reading outside [low, high] to the next reading (capped
// at maxGap so a telemetry outage is not counted as hours of breach). coldDays and ambientDays are
// the product's shelf life in cold and ambient storage (rescue.Product), used for LostDays.
func Ingest(s *logistics.Shipment, container string, rs []Reading, low, high int64, maxGap time.Duration, coldDays, ambientDays int64) ReeferSummary {
	var mine []Reading
	for _, r := range rs {
		if r.Container == container {
			mine = append(mine, r)
		}
	}
	sort.SliceStable(mine, func(i, j int) bool { return mine[i].TS.Before(mine[j].TS) })
	var sum ReeferSummary
	for i, r := range mine {
		s.RecordTemperature(r.TenthsC, low, high)
		if sum.Readings == 0 || r.TenthsC > sum.MaxTenthsC {
			sum.MaxTenthsC = r.TenthsC
		}
		if sum.Readings == 0 || r.TenthsC < sum.MinTenthsC {
			sum.MinTenthsC = r.TenthsC
		}
		sum.Readings++
		if r.TenthsC < low || r.TenthsC > high {
			sum.Breaches++
			if i+1 < len(mine) {
				gap := mine[i+1].TS.Sub(r.TS)
				if gap > maxGap {
					gap = maxGap
				}
				sum.BreachMinutes += int64(gap / time.Minute)
			}
		}
	}
	sum.LostDays = LostDays(sum.BreachMinutes, coldDays, ambientDays)
	return sum
}

// LostDays converts time out of the cold band into days of cold shelf life used up: an hour out
// of the band ages the produce at the ambient rate, so it uses coldDays/ambientDays hours of cold
// life instead of one. Rounded up (perishables: err towards less time left).
func LostDays(breachMinutes, coldDays, ambientDays int64) int64 {
	if breachMinutes <= 0 || ambientDays <= 0 || coldDays <= ambientDays {
		return 0
	}
	den := int64(24*60) * ambientDays
	return (breachMinutes*coldDays + den - 1) / den
}
