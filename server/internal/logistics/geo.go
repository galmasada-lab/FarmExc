// Package logistics is FarmExc's freight layer for the No Harvest Wasted engine
// (ARCHITECTURE.md D11, docs/research/logistics-engine-blueprint.md). FarmExc orchestrates
// partners: it never owns trucks and never takes freight-price risk. Version 0 prices routes from
// rate tables seeded with public figures (every quote is marked as an estimate), behind the
// RateSource interface that live carrier and forwarder connectors plug into later.
//
// Money is integer US cents and quantities are integer kilograms (ARCHITECTURE.md D3, D8).
// Geography is the only place floating point is used: great-circle distance is computed in
// float64 and rounded to whole kilometres before it touches any money.
package logistics

import "math"

// Point is a location in integer micro-degrees (1e-6°).
type Point struct {
	LatE6 int64 `json:"lat_e6"`
	LonE6 int64 `json:"lon_e6"`
}

// Location is a pick-up or delivery place.
type Location struct {
	Name    string `json:"name"`
	Point   Point  `json:"point"`
	Country string `json:"country"`           // ISO 3166-1 alpha-2
	Port    string `json:"port,omitempty"`    // nearest seaport, UN/LOCODE (e.g. BDCGP)
	Airport string `json:"airport,omitempty"` // nearest cargo airport, IATA code
}

// DistanceKm is the great-circle distance between two points, rounded to whole km.
func DistanceKm(a, b Point) int64 {
	const r = 6371.0
	la1, lo1 := float64(a.LatE6)/1e6*math.Pi/180, float64(a.LonE6)/1e6*math.Pi/180
	la2, lo2 := float64(b.LatE6)/1e6*math.Pi/180, float64(b.LonE6)/1e6*math.Pi/180
	dla, dlo := la2-la1, lo2-lo1
	h := math.Sin(dla/2)*math.Sin(dla/2) + math.Cos(la1)*math.Cos(la2)*math.Sin(dlo/2)*math.Sin(dlo/2)
	return int64(math.Round(2 * r * math.Asin(math.Min(1, math.Sqrt(h)))))
}

// RoadKm estimates road distance from the great-circle distance (detour factor 1.3).
func RoadKm(a, b Point) int64 { return DistanceKm(a, b) * 13 / 10 }

// ceilDiv returns ⌈a/b⌉ for a ≥ 0, b > 0.
func ceilDiv(a, b int64) int64 {
	if a <= 0 {
		return 0
	}
	return (a + b - 1) / b
}
