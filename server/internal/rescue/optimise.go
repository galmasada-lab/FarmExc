package rescue

import (
	"context"
	"sort"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Assignment is part (or all) of a lot sent to one destination. A lot split across destinations
// (premium buyer for part, processor for the rest) has several assignments.
type Assignment struct {
	LotID        string `json:"lot_id"`
	DestID       string `json:"dest_id"`
	Kind         Kind   `json:"kind"`
	Kg           int64  `json:"kg"`
	Option       Option `json:"option"`
	FreightCents int64  `json:"freight_cents"` // this assignment's share of its loads' real freight
	NetCents     int64  `json:"net_cents"`     // what the farmer nets for these kg after real freight
}

// LoadPlan is one consolidated truck or container.
type LoadPlan struct {
	DestID       string          `json:"dest_id"`
	Quote        logistics.Quote `json:"quote"`
	Load         logistics.Load  `json:"load"`
	FreightCents int64           `json:"freight_cents"`
}

// Plan is the optimiser's answer for a set of lots. In simulation every plan is simulated.
type Plan struct {
	Assignments []Assignment           `json:"assignments"`
	Loads       []LoadPlan             `json:"loads"`
	Rejections  map[string][]Rejection `json:"rejections"`
	Options     map[string][]Option    `json:"options"` // per lot, best first
	TotalKg     int64                  `json:"total_kg"`
	NetCents    int64                  `json:"net_cents"`
	KgByKind    map[Kind]int64         `json:"kg_by_kind"`
	Simulated   bool                   `json:"simulated"`
}

// OptimiseOptions tunes the optimiser.
type OptimiseOptions struct {
	UnitKg       int64 // flow unit; default 1,000 kg
	PoolRadiusKm int64 // lots within this road distance share loads; default 80 km
	Rounds       int   // consolidation re-pricing rounds; default 3
}

// Optimise assigns many lots to many destinations at once (§3 layer 3): it maximises the
// farmers' total net value subject to destination capacity, the shelf-life clock and specs,
// with a guaranteed local feed/compost fallback for every lot so a feasible plan always exists.
//
// Consolidation: options are first priced at full-load freight. Lots bound for the same
// destination by the same route are then pooled into loads (logistics.Consolidate); where the
// real freight of a group is higher (part-empty loads), the difference is charged to that
// group per tonne and the assignment is solved again. The best plan of the rounds is returned,
// with every assignment's net value on real freight.
func Optimise(ctx context.Context, env Env, lots []Lot, dests []Destination, o OptimiseOptions) (*Plan, error) {
	if o.UnitKg <= 0 {
		o.UnitKg = 1000
	}
	if o.PoolRadiusKm <= 0 {
		o.PoolRadiusKm = 80
	}
	if o.Rounds <= 0 {
		o.Rounds = 3
	}
	plan := &Plan{Rejections: map[string][]Rejection{}, Options: map[string][]Option{}, Simulated: true}
	for _, l := range lots {
		opts, rej, err := Evaluate(ctx, env, l, dests)
		if err != nil {
			return nil, err
		}
		plan.Options[l.ID] = opts
		if len(rej) > 0 {
			plan.Rejections[l.ID] = rej
		}
	}
	capKg := map[string]int64{}
	for _, d := range dests {
		capKg[d.ID] = d.CapacityKg
	}
	penalty := map[string]int64{} // group → extra cents per tonne
	var best *Plan
	for round := 0; round < o.Rounds; round++ {
		as := solve(lots, plan.Options, capKg, penalty, o.UnitKg)
		p := settle(as, lots, env, o)
		p.Rejections, p.Options, p.Simulated = plan.Rejections, plan.Options, true
		if best == nil || p.NetCents > best.NetCents {
			best = p
		}
		changed := false
		for g, extra := range groupExtra(p) {
			if extra > penalty[g] {
				penalty[g], changed = extra, true
			}
		}
		if !changed {
			break
		}
	}
	return best, nil
}

func groupKey(destID, route string) string { return destID + "|" + route }

// solve runs min-cost flow and returns assignments (kg per lot × option).
func solve(lots []Lot, opts map[string][]Option, capKg map[string]int64, penalty map[string]int64, unit int64) []Assignment {
	destIdx := map[string]int{}
	var destIDs []string
	for _, l := range lots {
		for _, op := range opts[l.ID] {
			if _, ok := destIdx[op.DestID]; !ok {
				destIdx[op.DestID] = len(destIDs)
				destIDs = append(destIDs, op.DestID)
			}
		}
	}
	L, D := len(lots), len(destIDs)
	src, sink := 0, 1+L+D
	m := newMCF(sink + 1)
	var total int64
	for _, l := range lots {
		total += l.Kg / unit
	}
	for i, l := range lots {
		m.add(src, 1+i, l.Kg/unit, 0)
	}
	type ref struct {
		lot, edge int
		op        Option
	}
	var refs []ref
	for i, l := range lots {
		for _, op := range opts[l.ID] {
			net := op.NetCentsPerT - penalty[groupKey(op.DestID, op.Quote.Route)]
			e := m.add(1+i, 1+L+destIdx[op.DestID], l.Kg/unit, -net*unit/1000)
			refs = append(refs, ref{lot: i, edge: e, op: op})
		}
	}
	for j, id := range destIDs {
		c := total
		if k := capKg[id]; k > 0 {
			c = k / unit
		}
		m.add(1+L+j, sink, c, 0)
	}
	m.run(src, sink, total)

	used := map[string]int64{}
	var as []Assignment
	for _, r := range refs {
		if f := m.flowOn(1+r.lot, r.edge); f > 0 {
			as = append(as, Assignment{LotID: lots[r.lot].ID, DestID: r.op.DestID, Kind: r.op.Kind, Kg: f * unit, Option: r.op})
			used[r.op.DestID] += f * unit
		}
	}
	// Remainders below one unit go to the lot's best option with room left (fallback always has).
	for _, l := range lots {
		rem := l.Kg % unit
		if rem == 0 {
			continue
		}
		for _, op := range opts[l.ID] {
			if k := capKg[op.DestID]; k > 0 && k-used[op.DestID] < rem {
				continue
			}
			if op.NetCentsPerT < 0 && !op.Fallback {
				continue
			}
			used[op.DestID] += rem
			merged := false
			for i := range as {
				if as[i].LotID == l.ID && as[i].DestID == op.DestID {
					as[i].Kg += rem
					merged = true
				}
			}
			if !merged {
				as = append(as, Assignment{LotID: l.ID, DestID: op.DestID, Kind: op.Kind, Kg: rem, Option: op})
			}
			break
		}
	}
	sort.SliceStable(as, func(i, j int) bool {
		if as[i].LotID != as[j].LotID {
			return as[i].LotID < as[j].LotID
		}
		return as[i].Option.NetCentsPerT > as[j].Option.NetCentsPerT
	})
	return as
}

// settle consolidates loads and computes real freight and net per assignment.
func settle(as []Assignment, lots []Lot, env Env, o OptimiseOptions) *Plan {
	p := &Plan{Assignments: as, KgByKind: map[Kind]int64{}}
	lotByID := map[string]Lot{}
	for _, l := range lots {
		lotByID[l.ID] = l
	}
	groups := map[string][]int{}
	var keys []string
	for i, a := range as {
		if a.Option.Fallback {
			continue
		}
		k := groupKey(a.DestID, a.Option.Quote.Route)
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], i)
	}
	sort.Strings(keys)
	for _, k := range keys {
		idx := groups[k]
		q := as[idx[0]].Option.Quote
		fee := (as[idx[0]].Option.FreightCentsPerT - q.CentsPerTonneFull()) * q.LoadKg / 1000 // corridor fee per load
		var pick []logistics.Pickup
		byPickup := map[string]int{}
		for _, i := range idx {
			l := lotByID[as[i].LotID]
			pick = append(pick, logistics.Pickup{ID: as[i].LotID, Point: l.Location.Point, Kg: as[i].Kg})
			byPickup[as[i].LotID] = i
		}
		loads := logistics.Consolidate(pick, as[idx[0]].Option.DestPoint, q.LoadKg, o.PoolRadiusKm)
		for _, ld := range loads {
			cost := q.CentsPerLoad + fee
			p.Loads = append(p.Loads, LoadPlan{DestID: as[idx[0]].DestID, Quote: q, Load: ld, FreightCents: cost})
			for _, pc := range ld.Pieces {
				as[byPickup[pc.ID]].FreightCents += cost * pc.Kg / ld.Kg
			}
		}
	}
	for i := range as {
		a := &as[i]
		op := a.Option
		gross := (op.NetCentsPerT + op.FreightCentsPerT) * a.Kg / 1000
		a.NetCents = gross - a.FreightCents
		p.TotalKg += a.Kg
		p.NetCents += a.NetCents
		p.KgByKind[a.Kind] += a.Kg
	}
	return p
}

// groupExtra returns, per destination × route group, how much more than the full-load rate the
// group's real freight cost per tonne.
func groupExtra(p *Plan) map[string]int64 {
	kg, extra := map[string]int64{}, map[string]int64{}
	for _, a := range p.Assignments {
		if a.Option.Fallback {
			continue
		}
		k := groupKey(a.DestID, a.Option.Quote.Route)
		kg[k] += a.Kg
		extra[k] += a.FreightCents - a.Option.FreightCentsPerT*a.Kg/1000
	}
	out := map[string]int64{}
	for k, e := range extra {
		if e > 0 && kg[k] > 0 {
			out[k] = e * 1000 / kg[k]
		}
	}
	return out
}
