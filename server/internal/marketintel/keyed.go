package marketintel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---- USDA NASS Quick Stats: weekly crop condition -----------------------------------------

// nassCrops are the national condition series; each call returns the five ratings per week.
var nassCrops = []string{"CORN", "SOYBEANS", "WHEAT", "COTTON", "SORGHUM", "RICE", "BARLEY", "PEANUTS"}

func fetchNASS(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	if s.Cfg.NASSKey == "" {
		return nil, ErrOff
	}
	var out []Obs
	var problems []string
	for _, crop := range nassCrops {
		q := url.Values{}
		q.Set("key", s.Cfg.NASSKey)
		q.Set("source_desc", "SURVEY")
		q.Set("statisticcat_desc", "CONDITION")
		q.Set("agg_level_desc", "NATIONAL")
		q.Set("commodity_desc", crop)
		q.Set("year__GE", strconv.Itoa(since.Year()))
		q.Set("format", "JSON")
		b, err := s.get(ctx, s.Cfg.NASSURL+"/api/api_GET/?"+q.Encode(), nil, 32<<20)
		if err != nil {
			problems = append(problems, crop+": "+err.Error())
			continue
		}
		obs, err := parseNASS(b)
		if err != nil {
			problems = append(problems, crop+": "+err.Error())
			continue
		}
		out = append(out, obs...)
	}
	if len(out) == 0 && len(problems) > 0 {
		return nil, fmt.Errorf("NASS: %s", strings.Join(problems, "; "))
	}
	return out, nil
}

// parseNASS sums the "good" and "excellent" ratings into one weekly share per crop.
func parseNASS(b []byte) ([]Obs, error) {
	var a struct {
		Data []struct {
			Commodity  string `json:"commodity_desc"`
			Class      string `json:"class_desc"`
			Unit       string `json:"unit_desc"`
			WeekEnding string `json:"week_ending"`
			Value      string `json:"Value"`
			Freq       string `json:"freq_desc"`
		} `json:"data"`
		Error []string `json:"error"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("NASS: %w", err)
	}
	if len(a.Error) > 0 && len(a.Data) == 0 {
		return nil, fmt.Errorf("NASS: %s", strings.Join(a.Error, "; "))
	}
	type key struct{ item, week string }
	sum := map[key]int64{}
	for _, d := range a.Data {
		u := strings.ToUpper(d.Unit)
		if d.WeekEnding == "" || (u != "PCT GOOD" && u != "PCT EXCELLENT") {
			continue
		}
		v, err := hundredths(d.Value)
		if err != nil {
			continue
		}
		item := strings.Title(strings.ToLower(d.Commodity)) //nolint:staticcheck // ASCII names
		if c := strings.ToLower(d.Class); c != "" && c != "all classes" {
			item = strings.Title(c) + " " + strings.ToLower(item) //nolint:staticcheck
		}
		sum[key{item, d.WeekEnding}] += v
	}
	out := make([]Obs, 0, len(sum))
	for k, v := range sum {
		out = append(out, Obs{Source: "usda-nass", Country: "US", Commodity: classify(k.item), Item: k.item, Stage: "condition good+excellent",
			Unit: "%", Freq: "W", Period: k.week, Value: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Item+out[i].Period < out[j].Item+out[j].Period })
	return out, nil
}

// ---- USDA FAS PSD: world supply and demand ------------------------------------------------

var psdCommodities = map[string]string{
	"0440000": "Corn", "0410000": "Wheat", "0422110": "Rice, milled", "2222000": "Soybeans", "0430000": "Barley",
	"0459200": "Sorghum", "0612000": "Sugar, centrifugal", "0711100": "Coffee, green", "2631000": "Cotton", "4243000": "Oil, palm",
}

var psdAttributes = map[int]string{28: "production", 57: "imports", 88: "exports", 125: "domestic consumption", 176: "ending stocks"}

var psdUnits = map[int]string{2: "1000 60kg bags", 4: "1000 ha", 7: "1000 480lb bales", 8: "1000 t"}

func fetchPSD(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	if s.Cfg.FASKey == "" {
		return nil, ErrOff
	}
	var out []Obs
	var problems []string
	codes := make([]string, 0, len(psdCommodities))
	for c := range psdCommodities {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for y := since.Year(); y <= s.Now().Year()+1; y++ {
		for _, code := range codes {
			u := fmt.Sprintf("%s/api/psd/commodity/%s/world/year/%d", s.Cfg.FASURL, code, y)
			b, err := s.get(ctx, u, map[string]string{"X-Api-Key": s.Cfg.FASKey, "Accept": "application/json"}, 8<<20)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s %d: %v", code, y, err))
				continue
			}
			obs, err := parsePSD(b, psdCommodities[code])
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s %d: %v", code, y, err))
				continue
			}
			out = append(out, obs...)
		}
	}
	if len(out) == 0 && len(problems) > 0 {
		return nil, fmt.Errorf("PSD: %s", strings.Join(problems[:min(3, len(problems))], "; "))
	}
	return out, nil
}

func parsePSD(b []byte, item string) ([]Obs, error) {
	var rows []struct {
		MarketYear  string  `json:"marketYear"`
		AttributeID int     `json:"attributeId"`
		UnitID      int     `json:"unitId"`
		Value       float64 `json:"value"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("PSD: %w", err)
	}
	var out []Obs
	for _, r := range rows {
		attr, ok := psdAttributes[r.AttributeID]
		if !ok || len(r.MarketYear) != 4 {
			continue
		}
		unit := psdUnits[r.UnitID]
		if unit == "" {
			unit = "unit " + strconv.Itoa(r.UnitID)
		}
		v, err := hundredths(strconv.FormatFloat(r.Value, 'f', 2, 64))
		if err != nil {
			continue
		}
		out = append(out, Obs{Source: "usda-psd", Country: "WLD", Commodity: classify(item), Item: item, Stage: attr,
			Unit: unit, Freq: "Y", Period: r.MarketYear + "-01-01", Value: v})
	}
	return out, nil
}

// ---- India Agmarknet via data.gov.in ------------------------------------------------------

const agmarknetResource = "9ef84268-d588-465a-a308-a864a43d0070"

func fetchAgmarknet(ctx context.Context, s *Service, _ time.Time) ([]Obs, error) {
	if s.Cfg.INKey == "" {
		return nil, ErrOff
	}
	var out []Obs
	const page = 1000
	for off := 0; off < 60*page; off += page {
		q := url.Values{}
		q.Set("api-key", s.Cfg.INKey)
		q.Set("format", "json")
		q.Set("limit", strconv.Itoa(page))
		q.Set("offset", strconv.Itoa(off))
		b, err := s.get(ctx, s.Cfg.INURL+"/resource/"+agmarknetResource+"?"+q.Encode(), nil, 16<<20)
		if err != nil {
			if len(out) > 0 {
				return out, nil // keep what came; the next run fills the rest
			}
			return nil, err
		}
		obs, total, err := parseAgmarknet(b)
		if err != nil {
			return nil, err
		}
		out = append(out, obs...)
		if off+page >= total || len(obs) == 0 {
			break
		}
	}
	return out, nil
}

func parseAgmarknet(b []byte) ([]Obs, int, error) {
	var a struct {
		Total   int    `json:"total"`
		Message string `json:"message"`
		Records []struct {
			State       string          `json:"state"`
			District    string          `json:"district"`
			Market      string          `json:"market"`
			Commodity   string          `json:"commodity"`
			Variety     string          `json:"variety"`
			ArrivalDate string          `json:"arrival_date"`
			ModalPrice  json.RawMessage `json:"modal_price"`
		} `json:"records"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, 0, fmt.Errorf("data.gov.in: %w", err)
	}
	var out []Obs
	for _, r := range a.Records {
		p, err := dmy(r.ArrivalDate)
		if err != nil {
			continue
		}
		v, err := hundredths(strings.Trim(string(r.ModalPrice), `"`))
		if err != nil || v <= 0 {
			continue
		}
		item := r.Commodity
		if r.Variety != "" && !strings.EqualFold(r.Variety, r.Commodity) && !strings.EqualFold(r.Variety, "other") {
			item += " (" + r.Variety + ")"
		}
		out = append(out, Obs{Source: "agmarknet", Country: "IN", Market: r.Market + ", " + r.State, Commodity: classify(r.Commodity),
			Item: item, Stage: "wholesale modal", Unit: "quintal", Currency: "INR", Freq: "D", Period: p, Value: v})
	}
	return out, a.Total, nil
}
