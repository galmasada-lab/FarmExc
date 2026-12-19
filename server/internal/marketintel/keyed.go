package marketintel

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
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

// ---- USDA AMS My Market News (MARS API) ---------------------------------------------------

// mmnReports are daily US cash prices: grain bids, export bids, cattle and beef, terminal-market
// vegetables. Override with FARMEXC_USDA_MMN_REPORTS (comma-separated slug ids).
var mmnReports = []string{"2850", "3192", "3147", "3223", "2870", "2307"}

func fetchMMN(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	if s.Cfg.MMNKey == "" {
		return nil, ErrOff
	}
	slugs := s.Cfg.MMNReports
	if len(slugs) == 0 || (len(slugs) == 1 && slugs[0] == "ALL") {
		// Every daily market report USDA publishes (terminal and shipping-point fruit and
		// vegetables, livestock auctions, grain bids, in every state), plus the defaults.
		slugs = mmnReports
		if found, err := s.mmnDaily(ctx); err != nil {
			s.Log.Warn("marketintel mmn report list", "err", err)
		} else {
			slugs = mergeSlugs(slugs, found)
		}
	}
	earliest := s.Now().UTC().AddDate(-1, 0, 0) // the API answers per day; a year is plenty for the first run
	if len(slugs) > 20 {
		earliest = s.Now().UTC().AddDate(0, 0, -60) // hundreds of reports: two months to start
	}
	if since.Before(earliest) {
		since = earliest
	}
	span := since.Format("01/02/2006") + ":" + s.Now().UTC().Format("01/02/2006")
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(s.Cfg.MMNKey+":"))
	var out []Obs
	var problems []string
	for _, slug := range slugs {
		u := fmt.Sprintf("%s/services/v1.2/reports/%s?q=report_begin_date=%s", s.Cfg.MMNURL, url.PathEscape(slug), span)
		b, err := s.get(ctx, u, map[string]string{"Authorization": auth, "Accept": "application/json"}, 64<<20)
		if err != nil {
			problems = append(problems, slug+": "+err.Error())
			continue
		}
		obs, err := parseMMN(b, slug)
		if err != nil {
			problems = append(problems, slug+": "+err.Error())
			continue
		}
		out = append(out, obs...)
	}
	if len(problems) > 0 && len(out) == 0 {
		return nil, fmt.Errorf("My Market News: %s", strings.Join(problems, "; "))
	}
	if len(problems) > 0 {
		s.Log.Warn("marketintel mmn", "problems", strings.Join(problems, "; "))
	}
	return out, nil
}

// mmnMarketTypes are the market types of daily cash-price reports.
var mmnMarketTypes = []string{"terminal", "shipping point", "auction", "grain", "point of sale", "direct", "retail", "f.o.b", "fob", "national"}

// mmnDaily lists the reports published in the last ten days whose market type is a cash market.
func (s *Service) mmnDaily(ctx context.Context) ([]string, error) {
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(s.Cfg.MMNKey+":"))
	b, err := s.get(ctx, s.Cfg.MMNURL+"/services/v1.2/reports", map[string]string{"Authorization": auth, "Accept": "application/json"}, 32<<20)
	if err != nil {
		return nil, err
	}
	return parseMMNList(b, s.Now().UTC().AddDate(0, 0, -10))
}

// parseMMNList reads the MARS report list (slug_id, published_date, market_types).
func parseMMNList(b []byte, after time.Time) ([]string, error) {
	var rows []map[string]any
	if err := json.Unmarshal(b, &rows); err != nil {
		var wrapped struct {
			Results []map[string]any `json:"results"`
		}
		if err2 := json.Unmarshal(b, &wrapped); err2 != nil || wrapped.Results == nil {
			return nil, fmt.Errorf("report list unreadable")
		}
		rows = wrapped.Results
	}
	var out []string
	for _, r := range rows {
		var slug string
		switch v := r["slug_id"].(type) {
		case string:
			slug = v
		case float64:
			slug = strconv.FormatFloat(v, 'f', 0, 64)
		}
		pub, _ := r["published_date"].(string)
		if slug == "" || len(pub) < 10 {
			continue
		}
		t, err := time.Parse("01/02/2006", pub[:10])
		if err != nil || t.Before(after) {
			continue
		}
		var types []string
		switch v := r["market_types"].(type) {
		case []any:
			for _, x := range v {
				if s, ok := x.(string); ok {
					types = append(types, strings.ToLower(s))
				}
			}
		case string:
			types = append(types, strings.ToLower(v))
		}
		ok := false
		for _, mt := range types {
			for _, w := range mmnMarketTypes {
				if strings.Contains(mt, w) {
					ok = true
				}
			}
		}
		if ok {
			out = append(out, slug)
		}
	}
	if len(out) > 400 {
		out = out[:400]
	}
	return out, nil
}

func mergeSlugs(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string{}, a...), b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// parseMMN reads one MARS report. Reports differ in their columns, so the common names are
// tried in order; a report with rows but no recognisable price is an error that names the
// columns it has, so the slug list can be fixed.
func parseMMN(b []byte, slug string) ([]Obs, error) {
	var rows []map[string]any
	var wrapped struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.Unmarshal(b, &wrapped); err == nil && wrapped.Results != nil {
		rows = wrapped.Results
	} else if err := json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("unreadable answer")
	}
	str := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			switch v := m[k].(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			case float64:
				return strconv.FormatFloat(v, 'f', -1, 64)
			}
		}
		return ""
	}
	var out []Obs
	for _, r := range rows {
		d := str(r, "report_begin_date", "report_date", "published_date")
		if len(d) > 10 {
			d = d[:10]
		}
		t, err := time.Parse("01/02/2006", d)
		if err != nil {
			continue
		}
		commodity := str(r, "commodity", "commodity_desc", "Commodity")
		if commodity == "" {
			continue
		}
		var v int64
		if p := str(r, "avg_price", "wtd_avg_price", "weighted_avg_price", "price_avg", "avg_price_wtd", "price", "mostly_avg"); p != "" {
			v, err = hundredths(p)
		} else {
			lo, e1 := hundredths(str(r, "low_price", "price_low", "price_min", "mostly_low", "low_price_min"))
			hi, e2 := hundredths(str(r, "high_price", "price_high", "price_max", "mostly_high", "high_price_max"))
			v, err = (lo+hi)/2, errors.Join(e1, e2)
		}
		if err != nil || v == 0 {
			continue
		}
		item := commodity
		for _, k := range []string{"class", "variety", "grade", "quality", "package"} {
			if x := str(r, k); x != "" && x != "N/A" {
				item += ", " + x
			}
		}
		market := str(r, "market_location_name", "location", "city_name", "office_name", "market_location_city")
		if st := str(r, "market_location_state", "state"); st != "" && !strings.Contains(market, st) {
			market = strings.TrimPrefix(market+", "+st, ", ")
		}
		unit := str(r, "price_unit", "price Unit", "unit", "sale_unit", "price_unit_desc")
		if unit == "" {
			unit = "unit"
		}
		out = append(out, Obs{Source: "usda-mmn", Country: "US", Market: market, Commodity: classify(commodity), Item: item,
			Stage: "report " + slug, Unit: unit, Currency: "USD", Freq: "D", Period: t.Format("2006-01-02"), Value: v})
	}
	if len(rows) > 0 && len(out) == 0 {
		var cols []string
		for k := range rows[0] {
			cols = append(cols, k)
		}
		sort.Strings(cols)
		return nil, fmt.Errorf("%d rows but no price column found (columns: %s)", len(rows), strings.Join(cols, ", "))
	}
	return out, nil
}

// ---- USDA NASS Quick Stats: prices received by farmers, since 1908 -------------------------

// nassPriceCrops are the national "PRICE RECEIVED" series read; each answer stays well under
// Quick Stats' 50,000-row limit.
var nassPriceCrops = []string{"CORN", "SOYBEANS", "WHEAT", "BARLEY", "OATS", "SORGHUM", "RICE", "COTTON", "PEANUTS", "HAY",
	"POTATOES", "APPLES", "ORANGES", "HOGS", "CATTLE", "CALVES", "SHEEP", "MILK", "EGGS", "CHICKENS", "TURKEYS", "SUNFLOWER", "CANOLA"}

var nassMonths = map[string]string{"JAN": "01", "FEB": "02", "MAR": "03", "APR": "04", "MAY": "05", "JUN": "06",
	"JUL": "07", "AUG": "08", "SEP": "09", "OCT": "10", "NOV": "11", "DEC": "12"}

func fetchNASSPrices(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	if s.Cfg.NASSKey == "" {
		return nil, ErrOff
	}
	var out []Obs
	var problems []string
	for _, crop := range nassPriceCrops {
		q := url.Values{}
		q.Set("key", s.Cfg.NASSKey)
		q.Set("source_desc", "SURVEY")
		q.Set("statisticcat_desc", "PRICE RECEIVED")
		q.Set("agg_level_desc", "NATIONAL")
		q.Set("commodity_desc", crop)
		q.Set("year__GE", strconv.Itoa(since.Year()))
		q.Set("format", "JSON")
		b, err := s.get(ctx, s.Cfg.NASSURL+"/api/api_GET/?"+q.Encode(), nil, 64<<20)
		if err != nil {
			problems = append(problems, crop+": "+err.Error())
			continue
		}
		obs, err := parseNASSPrices(b)
		if err != nil {
			problems = append(problems, crop+": "+err.Error())
			continue
		}
		out = append(out, obs...)
	}
	return out, partial("NASS prices", out, problems, s)
}

// parseNASSPrices keeps monthly and marketing-year national prices received, in US dollars per
// the unit NASS gives ("$ / BU" → bu). Withheld values such as "(D)" are skipped.
func parseNASSPrices(b []byte) ([]Obs, error) {
	var a struct {
		Data []struct {
			Short  string `json:"short_desc"`
			Unit   string `json:"unit_desc"`
			Year   int    `json:"year"`
			Period string `json:"reference_period_desc"`
			Freq   string `json:"freq_desc"`
			Value  string `json:"Value"`
		} `json:"data"`
		Error []string `json:"error"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("NASS prices: %w", err)
	}
	if len(a.Error) > 0 && len(a.Data) == 0 {
		return nil, fmt.Errorf("NASS prices: %s", strings.Join(a.Error, "; "))
	}
	var out []Obs
	for _, d := range a.Data {
		u := strings.ToUpper(strings.TrimSpace(d.Unit))
		if !strings.HasPrefix(u, "$ / ") || d.Year < 1800 {
			continue // index numbers ("INDEX FOR PRICE RECEIVED") and percentages are not prices
		}
		item := d.Short
		if i := strings.Index(item, " - PRICE RECEIVED"); i > 0 {
			item = item[:i]
		}
		item = strings.Title(strings.ToLower(item)) //nolint:staticcheck // ASCII names
		v, err := hundredths(strings.ReplaceAll(d.Value, ",", ""))
		if err != nil || v <= 0 {
			continue
		}
		freq, period := "", ""
		switch {
		case strings.EqualFold(d.Freq, "MONTHLY"):
			m, ok := nassMonths[strings.ToUpper(strings.TrimSpace(d.Period))]
			if !ok {
				continue
			}
			freq, period = "M", fmt.Sprintf("%04d-%s-01", d.Year, m)
		case strings.EqualFold(d.Freq, "ANNUAL") && (strings.EqualFold(d.Period, "YEAR") || strings.EqualFold(d.Period, "MARKETING YEAR")):
			freq, period = "Y", fmt.Sprintf("%04d-01-01", d.Year)
		default:
			continue
		}
		out = append(out, Obs{Source: "usda-nass-prices", Country: "US", Market: "United States", Commodity: classify(item), Item: item,
			Stage: "producer", Unit: strings.ToLower(strings.TrimSpace(u[4:])), Currency: "USD", Freq: freq, Period: period, Value: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Item+out[i].Period < out[j].Item+out[j].Period })
	return out, nil
}
