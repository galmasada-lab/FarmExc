package marketintel

import (
	"context"
	"math"
	"sort"
	"strings"
)

// StagePrice is the median official price of one product in one country at one trade stage
// over recent days, brought to minor units of the local currency per kilo.
type StagePrice struct {
	Stage       string   `json:"stage"` // producer | wholesale | retail
	Currency    string   `json:"currency"`
	MinorPerKg  int64    `json:"minorPerKg"`
	Series      int      `json:"series"`  // how many series (markets) went into the median
	Newest      string   `json:"newest"`  // newest period used
	Sources     []string `json:"sources"` // publisher ids
	Attribution []string `json:"attribution"`
}

// minorScale is 10^digits for the few currencies without two minor digits (same table as fx).
func minorScale(cur string) float64 {
	switch strings.ToUpper(cur) {
	case "BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "UYI", "VND", "VUV", "XAF", "XOF", "XPF":
		return 1
	case "BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND":
		return 1000
	}
	return 100
}

// StagePrices returns, per trade stage, the median of every series' median official price of a
// product (FAO item code) in a country over the last days days, in the currency most series use.
// Series whose unit is not a weight are skipped.
func (s *Service) StagePrices(ctx context.Context, country string, fao, days int) ([]StagePrice, error) {
	since := s.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02")
	rows, err := s.DB.QueryContext(ctx, `SELECT source, stage, unit, currency, to_char(max(period), 'YYYY-MM-DD'),
		percentile_cont(0.5) WITHIN GROUP (ORDER BY value)
		FROM ref_observations WHERE country = $1 AND fao = $2 AND period >= $3::date AND value > 0 AND freq IN ('D', 'W', 'M')
		GROUP BY source, market, item, stage, unit, currency`, strings.ToUpper(country), fao, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type acc struct {
		perKg   map[string][]float64 // by currency
		newest  string
		sources map[string]bool
	}
	by := map[string]*acc{}
	for rows.Next() {
		var src, stage, unit, cur, newest string
		var med float64
		if err := rows.Scan(&src, &stage, &unit, &cur, &newest, &med); err != nil {
			return nil, err
		}
		kg, ok := kgOf(unit)
		st := stageClass(stage)
		if !ok || cur == "" {
			continue
		}
		if st == "" {
			st = "wholesale" // unlabeled market prices are wholesale in every publisher we hold
		}
		a := by[st]
		if a == nil {
			a = &acc{perKg: map[string][]float64{}, sources: map[string]bool{}}
			by[st] = a
		}
		cur = strings.ToUpper(cur)
		a.perKg[cur] = append(a.perKg[cur], med/100/kg)
		a.sources[src] = true
		if newest > a.newest {
			a.newest = newest
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []StagePrice{}
	for st, a := range by {
		best := ""
		for cur, vs := range a.perKg {
			if best == "" || len(vs) > len(a.perKg[best]) || (len(vs) == len(a.perKg[best]) && cur < best) {
				best = cur
			}
		}
		vs := a.perKg[best]
		sort.Float64s(vs)
		m := vs[len(vs)/2]
		if len(vs)%2 == 0 {
			m = (vs[len(vs)/2-1] + vs[len(vs)/2]) / 2
		}
		p := StagePrice{Stage: st, Currency: best, MinorPerKg: int64(math.Round(m * minorScale(best))), Series: len(vs), Newest: a.newest}
		for src := range a.sources {
			p.Sources = append(p.Sources, src)
		}
		sort.Strings(p.Sources)
		for _, src := range p.Sources {
			p.Attribution = append(p.Attribution, s.attribution(src))
		}
		out = append(out, p)
	}
	order := map[string]int{"producer": 0, "wholesale": 1, "retail": 2}
	sort.Slice(out, func(i, j int) bool { return order[out[i].Stage] < order[out[j].Stage] })
	return out, nil
}
