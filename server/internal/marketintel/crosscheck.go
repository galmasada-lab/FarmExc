package marketintel

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Cross-checking (owner's rule, 19 Dec 2026): every price source FarmExc adds is compared with
// the other sources that price the same product in the same country, and with the commercial
// aggregator agriculturalwholesaleprices.com when a key is set (FARMEXC_AWP_KEY). Prices are
// brought to one kilo in local currency; only the same trade stage is compared (wholesale with
// wholesale, retail with retail), because retail is normally well above wholesale. A pair whose
// medians differ by more than CheckSpread is reported, so a unit or parsing mistake in a new
// source shows up before anyone relies on it. The aggregator's prices are only read for this
// check and never shown or stored.

// CheckSpread is the largest ratio between two medians that still counts as agreeing.
const CheckSpread = 2.0

// CheckRow is one product in one country and stage, priced by two or more sources.
type CheckRow struct {
	Country  string             `json:"country"`
	FAO      int                `json:"fao"`
	Stage    string             `json:"stage"`
	Currency string             `json:"currency"`
	PerKg    map[string]float64 `json:"perKg"` // median local-currency price per kg, by source
	Spread   float64            `json:"spread"`
	OK       bool               `json:"ok"`
}

// CheckReport is the result of one cross-check.
type CheckReport struct {
	Since    string     `json:"since"`
	Compared int        `json:"compared"`
	Agree    int        `json:"agree"`
	Rows     []CheckRow `json:"rows"` // disagreements first
	External string     `json:"external,omitempty"`
}

// kgRe finds a weight in a unit: "kg", "t", "100 kg", "$/caja 18 kg", "cwt", "lb", "quintal".
var kgRe = regexp.MustCompile(`(?i)(?:^|[^a-z])(\d+(?:[.,]\d+)?)?\s*(kgs?|kilos?|kilogramm?e?s?|t|tonnes?|tons?|mt|cwt|lbs?|quintal|qq|catty|catties|g)\b`)

// kgOf returns how many kilos one unit holds, or false when the unit is not a weight.
func kgOf(unit string) (float64, bool) {
	u := strings.ToLower(strings.TrimSpace(unit))
	if u == "" {
		return 0, false
	}
	m := kgRe.FindStringSubmatch(u)
	if m == nil {
		return 0, false
	}
	n := 1.0
	if m[1] != "" {
		v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		if err != nil || v <= 0 {
			return 0, false
		}
		n = v
	}
	switch w := m[2]; {
	case strings.HasPrefix(w, "kg"), strings.HasPrefix(w, "kilo"):
		return n, true
	case w == "t", strings.HasPrefix(w, "tonne"), w == "mt", strings.HasPrefix(w, "ton"):
		return n * 1000, true
	case w == "cwt":
		return n * 45.359237, true
	case strings.HasPrefix(w, "lb"):
		return n * 0.45359237, true
	case w == "quintal", w == "qq":
		return n * 100, true
	case strings.HasPrefix(w, "catt"):
		// Hong Kong's catty (AFCD prices): 604.78982 g by the Weights and Measures Ordinance.
		return n * 0.60478982, true
	case w == "g":
		return n / 1000, true
	}
	return 0, false
}

// stageClass folds a publisher's stage into wholesale, retail or producer ("" when none fits).
func stageClass(stage string) string {
	s := strings.ToLower(stage)
	switch {
	case strings.Contains(s, "retail"):
		return "retail"
	case strings.Contains(s, "wholesale"), strings.Contains(s, "market"):
		return "wholesale"
	case strings.Contains(s, "producer"), strings.Contains(s, "farm"):
		return "producer"
	}
	return ""
}

type checkKey struct {
	country, stage, currency string
	fao                      int
}

// CrossCheck compares the sources' prices of the last days days; with external, also with the
// aggregator when FARMEXC_AWP_KEY is set.
func (s *Service) CrossCheck(ctx context.Context, days int, external bool) (*CheckReport, error) {
	since := s.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02")
	rows, err := s.DB.QueryContext(ctx, `SELECT source, country, fao, stage, unit, currency,
		percentile_cont(0.5) WITHIN GROUP (ORDER BY value)
		FROM ref_observations WHERE fao > 0 AND period >= $1::date AND freq IN ('D', 'W', 'M') AND value > 0
		GROUP BY source, country, fao, stage, unit, currency`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	by := map[checkKey]map[string][]float64{}
	for rows.Next() {
		var src, country, stage, unit, cur string
		var fao int
		var med float64
		if err := rows.Scan(&src, &country, &fao, &stage, &unit, &cur, &med); err != nil {
			return nil, err
		}
		kg, ok := kgOf(unit)
		st := stageClass(stage)
		if !ok || st == "" || cur == "" {
			continue
		}
		k := checkKey{country, st, strings.ToUpper(cur), fao}
		if by[k] == nil {
			by[k] = map[string][]float64{}
		}
		by[k][src] = append(by[k][src], med/100/kg)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rep := &CheckReport{Since: since}
	if external && s.Cfg.AWPKey != "" {
		ext, err := s.awpPrices(ctx, by)
		if err != nil {
			rep.External = "agriculturalwholesaleprices.com: " + err.Error()
		} else {
			rep.External = fmt.Sprintf("agriculturalwholesaleprices.com: %d prices matched", ext)
		}
	}
	rep.Rows = compare(by)
	for _, r := range rep.Rows {
		rep.Compared++
		if r.OK {
			rep.Agree++
		}
	}
	return rep, nil
}

// compare turns the medians into rows: products priced by at least two sources.
func compare(by map[checkKey]map[string][]float64) []CheckRow {
	var out []CheckRow
	for k, srcs := range by {
		if len(srcs) < 2 {
			continue
		}
		row := CheckRow{Country: k.country, FAO: k.fao, Stage: k.stage, Currency: k.currency, PerKg: map[string]float64{}}
		lo, hi := math.Inf(1), 0.0
		for src, vs := range srcs {
			sort.Float64s(vs)
			m := vs[len(vs)/2]
			row.PerKg[src] = math.Round(m*100) / 100
			lo, hi = math.Min(lo, m), math.Max(hi, m)
		}
		if lo <= 0 {
			continue
		}
		row.Spread = math.Round(hi/lo*100) / 100
		row.OK = row.Spread <= CheckSpread
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].OK != out[j].OK {
			return !out[i].OK
		}
		if out[i].Spread != out[j].Spread {
			return out[i].Spread > out[j].Spread
		}
		return fmt.Sprint(out[i].Country, out[i].FAO, out[i].Stage) < fmt.Sprint(out[j].Country, out[j].FAO, out[j].Stage)
	})
	return out
}

// awpPrices reads the aggregator's latest prices for every country FarmExc holds prices for
// (one call per country, at most awpMaxCalls: the free key allows 100 calls a day) and adds them
// to by under the source "agriculturalwholesaleprices.com". It returns how many were matched.
const awpMaxCalls = 40

func (s *Service) awpPrices(ctx context.Context, by map[checkKey]map[string][]float64) (int, error) {
	countries := map[string]bool{}
	for k := range by {
		countries[k.country] = true
	}
	list := make([]string, 0, len(countries))
	for c := range countries {
		list = append(list, c)
	}
	sort.Strings(list)
	if len(list) > awpMaxCalls {
		list = list[:awpMaxCalls]
	}
	hdr := map[string]string{"X-API-Key": s.Cfg.AWPKey, "Accept": "application/json"}
	n := 0
	var problems []string
	for _, c := range list {
		q := url.Values{}
		q.Set("country", c)
		q.Set("per_page", "100")
		b, err := s.get(ctx, s.Cfg.AWPURL+"/v1/prices/latest?"+q.Encode(), hdr, 8<<20)
		if err != nil {
			problems = append(problems, c+": "+err.Error())
			continue
		}
		ps, err := parseAWP(b)
		if err != nil {
			problems = append(problems, c+": "+err.Error())
			continue
		}
		for _, p := range ps {
			k := checkKey{p.country, p.stage, p.currency, p.fao}
			if by[k] == nil {
				continue // nothing of ours to compare with
			}
			by[k]["agriculturalwholesaleprices.com"] = append(by[k]["agriculturalwholesaleprices.com"], p.perKg)
			n++
		}
	}
	if n == 0 && len(problems) > 0 {
		return 0, fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return n, nil
}

type awpPrice struct {
	country, stage, currency string
	fao                      int
	perKg                    float64
}

// parseAWP reads a /v1/prices/latest answer: {"data":[{market:{country}, product, grade,
// price, currency, unit, type, kind}], "meta":{}}. Only weight units are kept.
func parseAWP(b []byte) ([]awpPrice, error) {
	var a struct {
		Data []struct {
			Market struct {
				Country string `json:"country"`
			} `json:"market"`
			Product  string  `json:"product"`
			Price    float64 `json:"price"`
			Currency string  `json:"currency"`
			Unit     string  `json:"unit"`
			Type     string  `json:"type"`
			Kind     string  `json:"kind"`
		} `json:"data"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("answer: %w", err)
	}
	if a.Error != nil {
		return nil, fmt.Errorf("%s: %s", a.Error.Code, a.Error.Message)
	}
	var out []awpPrice
	for _, d := range a.Data {
		if d.Kind == "min" || d.Kind == "max" || d.Price <= 0 {
			continue
		}
		kg, ok := kgOf(d.Unit)
		st := stageClass(d.Type)
		fao := faoOfAny(d.Product)
		if !ok || st == "" || fao == 0 || d.Market.Country == "" {
			continue
		}
		out = append(out, awpPrice{country: strings.ToUpper(d.Market.Country), stage: st, currency: strings.ToUpper(d.Currency), fao: fao, perKg: d.Price / kg})
	}
	return out, nil
}

// faoOfAny tries every name table FarmExc has (English, Spanish, Malay, Turkish, Chinese).
func faoOfAny(name string) int {
	for _, f := range []func(string) int{faoOfEN, faoOfES, faoOfMY, faoOfTR, faoOfTW} {
		if c := f(name); c > 0 {
			return c
		}
	}
	return 0
}

// logCheck runs a cross-check and logs every disagreement (the scheduled loop calls it after a
// round that synced something; the aggregator is asked at most once a day).
func (s *Service) logCheck(external bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	rep, err := s.CrossCheck(ctx, 60, external)
	if err != nil {
		s.Log.Warn("marketintel cross-check", "err", err)
		return
	}
	for _, r := range rep.Rows {
		if !r.OK {
			s.Log.Warn("marketintel cross-check disagreement", "country", r.Country, "fao", r.FAO, "stage", r.Stage, "spread", r.Spread, "perKg", r.PerKg)
		}
	}
	s.Log.Info("marketintel cross-check", "compared", rep.Compared, "agree", rep.Agree, "external", rep.External)
}
