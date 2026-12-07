package logistics

import "sort"

// Pickup is one lot (or part of one) waiting at a farm or cold store.
type Pickup struct {
	ID    string
	Point Point
	Kg    int64
}

// Piece is the part of a pickup loaded on one load.
type Piece struct {
	ID string `json:"id"`
	Kg int64  `json:"kg"`
}

// Load is one truck or container: pieces in pick-up order.
type Load struct {
	Pieces []Piece `json:"pieces"`
	Kg     int64   `json:"kg"`
	Km     int64   `json:"pickup_km"` // road km between the stops, first stop to last
}

// Consolidate pools pickups bound for the same destination into full loads (blueprint §3 module
// 3; "dense lanes first; consolidation is the core cost lever"). Pickups are grouped into clusters
// whose stops lie within radiusKm road distance of the cluster's first stop; inside a cluster the
// stops are visited farthest-from-destination first, then nearest neighbour, so the truck moves
// towards the destination. Lots larger than a load are split across loads. Only the last load of
// a cluster can be partial.
func Consolidate(pickups []Pickup, dest Point, loadKg, radiusKm int64) []Load {
	ps := append([]Pickup(nil), pickups...)
	sort.SliceStable(ps, func(i, j int) bool {
		di, dj := RoadKm(ps[i].Point, dest), RoadKm(ps[j].Point, dest)
		if di != dj {
			return di > dj
		}
		return ps[i].ID < ps[j].ID
	})
	used := make([]bool, len(ps))
	var loads []Load
	for i := range ps {
		if used[i] {
			continue
		}
		// Build the cluster's route: start at the farthest unused pickup, then nearest neighbour.
		anchor := ps[i].Point
		route := []int{i}
		used[i] = true
		cur := anchor
		for {
			best, bestKm := -1, int64(-1)
			for j := range ps {
				if used[j] || RoadKm(anchor, ps[j].Point) > radiusKm {
					continue
				}
				if d := RoadKm(cur, ps[j].Point); best < 0 || d < bestKm || (d == bestKm && ps[j].ID < ps[best].ID) {
					best, bestKm = j, d
				}
			}
			if best < 0 {
				break
			}
			used[best] = true
			route = append(route, best)
			cur = ps[best].Point
		}
		// Fill loads along the route.
		var ld Load
		var last *Point
		for _, k := range route {
			left := ps[k].Kg
			for left > 0 {
				take := min(left, loadKg-ld.Kg)
				if last != nil && len(ld.Pieces) > 0 {
					ld.Km += RoadKm(*last, ps[k].Point)
				}
				ld.Pieces = append(ld.Pieces, Piece{ID: ps[k].ID, Kg: take})
				ld.Kg += take
				left -= take
				p := ps[k].Point
				last = &p
				if ld.Kg == loadKg {
					loads = append(loads, ld)
					ld = Load{}
				}
			}
		}
		if ld.Kg > 0 {
			loads = append(loads, ld)
		}
	}
	return loads
}
