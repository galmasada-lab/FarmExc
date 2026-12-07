package logistics

import (
	"context"
	"errors"
	"sort"
	"strings"
)

// Mode is a transport mode.
type Mode string

// Transport modes (blueprint §3 module 2).
const (
	Truck      Mode = "truck"
	Rail       Mode = "rail"
	Barge      Mode = "barge"
	Ocean      Mode = "ocean"       // container line, dry/ventilated or reefer container
	ReeferShip Mode = "reefer_ship" // specialised reefer vessel (fast, direct)
	Air        Mode = "air"
)

// Request asks for routes for one shipment.
type Request struct {
	From, To Location
	Kg       int64
	Reefer   bool   // temperature control needed
	Product  string // for corridor rules
}

// Leg is one stage of a route.
type Leg struct {
	Mode         Mode   `json:"mode"`
	From         string `json:"from"`
	To           string `json:"to"`
	Km           int64  `json:"km,omitempty"`
	Days         int64  `json:"days"`
	CentsPerLoad int64  `json:"centsPerLoad"` // scaled to the quote's load size
}

// Quote is one priced route. Costs are per full load of LoadKg; partial loads pay a full load
// (that is what consolidation is for). CentsLow/CentsHigh bound the estimate; CentsPerLoad is the
// figure the engine values with (the midpoint for table estimates, the firm price for live quotes).
type Quote struct {
	Route        string `json:"route"` // e.g. "truck+ocean+truck"
	Mode         Mode   `json:"mode"`  // main-haul mode
	Legs         []Leg  `json:"legs"`
	LoadKg       int64  `json:"loadKg"`
	CentsPerLoad int64  `json:"centsPerLoad"`
	CentsLow     int64  `json:"centsLow"`
	CentsHigh    int64  `json:"centsHigh"`
	Days         int64  `json:"days"`
	Reefer       bool   `json:"reefer"`
	Estimate     bool   `json:"estimate"` // true: from rate tables, not a live partner quote
	Source       string `json:"source"`
}

// Loads is the number of loads needed for kg.
func (q Quote) Loads(kg int64) int64 { return ceilDiv(kg, q.LoadKg) }

// Cost is the freight for kg, paying whole loads.
func (q Quote) Cost(kg int64) int64 { return q.Loads(kg) * q.CentsPerLoad }

// CentsPerTonneFull is the cost per tonne when loads are full.
func (q Quote) CentsPerTonneFull() int64 { return q.CentsPerLoad * 1000 / q.LoadKg }

// Direct reports whether the route has a single main-haul leg (no transshipment).
func (q Quote) Direct() bool {
	n := 0
	for _, l := range q.Legs {
		if l.Mode != Truck || q.Mode == Truck {
			n++
		}
	}
	return n <= 1
}

// RateSource returns priced routes. Live partner connectors (Maersk, WebCargo, …) implement it
// and are combined with the tables through Multi.
type RateSource interface {
	Quotes(ctx context.Context, r Request) ([]Quote, error)
}

// Multi asks every source and merges the results; a failing source is skipped as long as one
// source answers (a live connector being down must never stop a rescue).
type Multi []RateSource

// Quotes implements RateSource.
func (m Multi) Quotes(ctx context.Context, r Request) ([]Quote, error) {
	var out []Quote
	var errs []error
	ok := false
	for _, s := range m {
		q, err := s.Quotes(ctx, r)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ok = true
		out = append(out, q...)
	}
	if !ok && len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

// RoadRate prices trucking by distance.
type RoadRate struct {
	LoadKg                  int64
	FixedCents              int64 // per load
	CentsPerKm              int64 // per load-km
	KmPerDay                int64
	ReeferSurchargePermille int64
	Source                  string
}

// Lane is a port-to-port (or airport-to-airport, rail-head to rail-head) rate.
type Lane struct {
	Mode        Mode
	From, To    string // UN/LOCODE for ports and rail-heads, IATA for airports
	LoadKg      int64
	CentsLow    int64 // per load
	CentsHigh   int64
	TransitDays int64
	Reefer      bool // reefer equipment (else dry/ventilated)
	Source      string
	Live        bool // a partner's live quote (connectors), not a rate-table estimate
}

// Node is a port, airport or rail-head with its location and handling charges per load.
type Node struct {
	Code        string
	Point       Point
	Country     string
	OriginCents int64 // per load of the lanes using it: handling, documents, certificates on departure
	DestCents   int64 // per load of the lanes using it: clearance and handling on arrival
}

// Tables is the v0 rate engine: rate tables seeded with cited public figures, all estimates.
type Tables struct {
	Road      RoadRate
	Lanes     []Lane
	Nodes     map[string]Node
	Corridors *Corridors // land borders; nil means domestic trucking only
	// Live partner lanes (logistics/connect). Asked for each port pair the tables know plus the
	// request's own ports; a failing partner is skipped and the tables still answer.
	Live []LaneSource
}

// LaneSource is a partner that quotes the main-haul leg between two nodes (ports or airports).
type LaneSource interface {
	Lanes(ctx context.Context, mode Mode, from, to string, reefer bool) ([]Lane, error)
}

// lanes returns the table lanes plus any live partner lanes for the request.
func (t *Tables) lanes(ctx context.Context, r Request) []Lane {
	if len(t.Live) == 0 {
		return t.Lanes
	}
	type pair struct {
		m        Mode
		from, to string
	}
	var pairs []pair
	seen := map[pair]bool{}
	addPair := func(p pair) {
		if p.from != "" && p.to != "" && !seen[p] {
			seen[p] = true
			pairs = append(pairs, p)
		}
	}
	for _, ln := range t.Lanes {
		if ln.Mode == Ocean || ln.Mode == Air {
			addPair(pair{ln.Mode, ln.From, ln.To})
		}
	}
	addPair(pair{Ocean, r.From.Port, r.To.Port})
	addPair(pair{Air, r.From.Airport, r.To.Airport})
	out := append([]Lane(nil), t.Lanes...)
	for _, p := range pairs {
		for _, src := range t.Live {
			ls, err := src.Lanes(ctx, p.m, p.from, p.to, r.Reefer)
			if err != nil {
				continue
			}
			for _, ln := range ls {
				if ln.LoadKg > 0 && ln.CentsLow <= ln.CentsHigh {
					ln.Live = true
					out = append(out, ln)
				}
			}
		}
	}
	return out
}

// Quotes implements RateSource.
func (t *Tables) Quotes(ctx context.Context, r Request) ([]Quote, error) {
	if r.Kg <= 0 {
		return nil, errors.New("logistics: quantity must be positive")
	}
	var out []Quote
	if r.From.Country == r.To.Country || (t.Corridors != nil && t.Corridors.Rule(r.From.Country, r.To.Country, r.Product).LandBorder) {
		leg := t.roadLeg(r.From.Name, r.To.Name, r.From.Point, r.To.Point, r.Reefer, t.Road.LoadKg)
		out = append(out, Quote{Route: "truck", Mode: Truck, Legs: []Leg{leg}, LoadKg: t.Road.LoadKg,
			CentsPerLoad: leg.CentsPerLoad, CentsLow: leg.CentsPerLoad, CentsHigh: leg.CentsPerLoad,
			Days: leg.Days, Reefer: r.Reefer, Estimate: true, Source: t.Road.Source})
	}
	for _, ln := range t.lanes(ctx, r) {
		if r.Reefer && !ln.Reefer {
			continue
		}
		from, okf := t.Nodes[ln.From]
		to, okt := t.Nodes[ln.To]
		if !okf || !okt || !t.serves(ln.Mode, r.From, from) || !t.serves(ln.Mode, r.To, to) {
			continue
		}
		pre := t.roadLeg(r.From.Name, ln.From, r.From.Point, from.Point, r.Reefer, ln.LoadKg)
		post := t.roadLeg(ln.To, r.To.Name, to.Point, r.To.Point, r.Reefer, ln.LoadKg)
		mid := (ln.CentsLow + ln.CentsHigh) / 2
		main := Leg{Mode: ln.Mode, From: ln.From, To: ln.To, Days: ln.TransitDays, CentsPerLoad: mid}
		fixed := pre.CentsPerLoad + post.CentsPerLoad + from.OriginCents + to.DestCents
		q := Quote{Route: "truck+" + string(ln.Mode) + "+truck", Mode: ln.Mode, Legs: []Leg{pre, main, post},
			LoadKg: ln.LoadKg, CentsPerLoad: fixed + mid, CentsLow: fixed + ln.CentsLow, CentsHigh: fixed + ln.CentsHigh,
			Days: pre.Days + ln.TransitDays + post.Days + 2, Reefer: ln.Reefer, Estimate: !ln.Live,
			Source: strings.TrimSpace(ln.Source + "; " + t.Road.Source)}
		out = append(out, q)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].CentsPerTonneFull() < out[j].CentsPerTonneFull()
	})
	return out, nil
}

// serves reports whether a node can be used for a place: same country, and for sea/air nodes the
// place names it (or is within 600 km by road of it when it names none).
func (t *Tables) serves(m Mode, place Location, n Node) bool {
	if place.Country != n.Country {
		return false
	}
	switch {
	case m == Air && place.Airport != "":
		return place.Airport == n.Code
	case m != Air && place.Port != "":
		return place.Port == n.Code
	}
	return RoadKm(place.Point, n.Point) <= 600
}

func (t *Tables) roadLeg(from, to string, a, b Point, reefer bool, loadKg int64) Leg {
	km := RoadKm(a, b)
	if km == 0 {
		return Leg{Mode: Truck, From: from, To: to}
	}
	c := t.Road.FixedCents + km*t.Road.CentsPerKm
	if reefer {
		c += c * t.Road.ReeferSurchargePermille / 1000
	}
	c = c * loadKg / t.Road.LoadKg
	days := ceilDiv(km, t.Road.KmPerDay)
	return Leg{Mode: Truck, From: from, To: to, Km: km, Days: days, CentsPerLoad: c}
}

// Feasible keeps the routes that arrive with at least minDaysLeft of remainingDays still on the
// clock, fastest first among equal cost (perishables: speed and direct routes win ties).
func Feasible(qs []Quote, remainingDays, minDaysLeft int64) []Quote {
	var out []Quote
	for _, q := range qs {
		if remainingDays-q.Days >= minDaysLeft {
			out = append(out, q)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ci, cj := out[i].CentsPerTonneFull(), out[j].CentsPerTonneFull()
		if ci != cj {
			return ci < cj
		}
		if out[i].Days != out[j].Days {
			return out[i].Days < out[j].Days
		}
		return out[i].Direct() && !out[j].Direct()
	})
	return out
}
