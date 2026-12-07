package connect

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// DCSA standards used here (https://dcsa.org/standards):
//   - Commercial Schedules 1.0, GET {base}/point-to-point-routes
//   - Track & Trace 2.2, GET {base}/events
//
// Carriers that publish these APIs use the same shapes, so one client covers each. The recorded
// fixtures in testdata/ follow the published OpenAPI definitions; DEPLOYMENT.md Part C has the
// step to compare one live answer against them before FARMEXC_PARTNERS=live is set.

// Schedules is a DCSA Commercial Schedules client.
type Schedules struct {
	BaseURL string
	Key     string // sent as API-Key when set
	HTTP    *http.Client
}

// Sailing is one point-to-point solution.
type Sailing struct {
	Solution    int       `json:"solution"`
	From        string    `json:"from"` // UN/LOCODE
	To          string    `json:"to"`
	Departs     time.Time `json:"departs"`
	Arrives     time.Time `json:"arrives"`
	TransitDays int64     `json:"transitDays"`
	Legs        int       `json:"legs"` // 1 = direct
	Carrier     string    `json:"carrier,omitempty"`
	Vessel      string    `json:"vessel,omitempty"`
	Voyage      string    `json:"voyage,omitempty"`
}

type dcsaLocation struct {
	Location struct {
		UNLocationCode string `json:"UNLocationCode"`
	} `json:"location"`
	DateTime string `json:"dateTime"`
}

type dcsaRoute struct {
	PlaceOfReceipt  dcsaLocation `json:"placeOfReceipt"`
	PlaceOfDelivery dcsaLocation `json:"placeOfDelivery"`
	TransitTime     int64        `json:"transitTime"`
	SolutionNumber  int          `json:"solutionNumber"`
	Legs            []struct {
		SequenceNumber int `json:"sequenceNumber"`
		Transport      struct {
			ModeOfTransport string `json:"modeOfTransport"`
			Vessel          struct {
				Name string `json:"name"`
			} `json:"vessel"`
			ServicePartners []struct {
				CarrierCode               string `json:"carrierCode"`
				CarrierExportVoyageNumber string `json:"carrierExportVoyageNumber"`
			} `json:"servicePartners"`
		} `json:"transport"`
		Departure dcsaLocation `json:"departure"`
		Arrival   dcsaLocation `json:"arrival"`
	} `json:"legs"`
}

// PointToPoint lists sailings from one port to another departing on or after the date, soonest
// arrival first.
func (c *Schedules) PointToPoint(ctx context.Context, from, to string, departFrom time.Time) ([]Sailing, error) {
	q := url.Values{}
	q.Set("placeOfReceipt", from)
	q.Set("placeOfDelivery", to)
	q.Set("departureStartDate", departFrom.UTC().Format("2006-01-02"))
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(c.BaseURL, "/")+"/point-to-point-routes?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if c.Key != "" {
		req.Header.Set("API-Key", c.Key)
	}
	var routes []dcsaRoute
	if err := doJSON(ctx, c.HTTP, req, &routes); err != nil {
		return nil, err
	}
	out := make([]Sailing, 0, len(routes))
	for _, r := range routes {
		s := Sailing{Solution: r.SolutionNumber, From: r.PlaceOfReceipt.Location.UNLocationCode,
			To: r.PlaceOfDelivery.Location.UNLocationCode, TransitDays: r.TransitTime, Legs: len(r.Legs)}
		legs := r.Legs
		sort.SliceStable(legs, func(i, j int) bool { return legs[i].SequenceNumber < legs[j].SequenceNumber })
		if len(legs) > 0 {
			s.Departs = parseTime(legs[0].Departure.DateTime)
			s.Arrives = parseTime(legs[len(legs)-1].Arrival.DateTime)
			for _, l := range legs {
				if l.Transport.ModeOfTransport == "VESSEL" {
					s.Vessel = l.Transport.Vessel.Name
					if len(l.Transport.ServicePartners) > 0 {
						s.Carrier = l.Transport.ServicePartners[0].CarrierCode
						s.Voyage = l.Transport.ServicePartners[0].CarrierExportVoyageNumber
					}
					break
				}
			}
		}
		if s.Departs.IsZero() {
			s.Departs = parseTime(r.PlaceOfReceipt.DateTime)
		}
		if s.Arrives.IsZero() {
			s.Arrives = parseTime(r.PlaceOfDelivery.DateTime)
		}
		if s.TransitDays == 0 && !s.Departs.IsZero() && !s.Arrives.IsZero() {
			s.TransitDays = int64((s.Arrives.Sub(s.Departs) + 24*time.Hour - 1) / (24 * time.Hour))
		}
		if s.From == "" || s.To == "" || s.TransitDays <= 0 {
			continue // incomplete solution: not usable for a perishable clock
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Arrives.Equal(out[j].Arrives) {
			return out[i].Arrives.Before(out[j].Arrives)
		}
		return out[i].Legs < out[j].Legs
	})
	return out, nil
}

// NextSailing returns the first sailing that departs on or after now and arrives within
// maxDays, or false. The rescue engine uses it to check that a route's clock is real.
func NextSailing(ss []Sailing, now time.Time, maxDays int64) (Sailing, bool) {
	for _, s := range ss {
		if !s.Departs.Before(now) && s.Arrives.Sub(now) <= time.Duration(maxDays)*24*time.Hour {
			return s, true
		}
	}
	return Sailing{}, false
}

func parseTime(s string) time.Time {
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
