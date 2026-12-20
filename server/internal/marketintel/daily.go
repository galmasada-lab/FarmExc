package marketintel

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// National daily price feeds: official wholesale and retail prices that governments publish every
// market day, free and open for commercial reuse with credit. Research: docs/official-data-sources.md
// ("Daily national prices").

// days lists the dates from since to today (UTC), at most max of them, newest last.
func (s *Service) days(since time.Time, max int) []time.Time {
	today := s.Now().UTC().Truncate(24 * time.Hour)
	if earliest := today.AddDate(0, 0, -(max - 1)); since.Before(earliest) {
		since = earliest
	}
	var out []time.Time
	for d := since.UTC().Truncate(24 * time.Hour); !d.After(today); d = d.AddDate(0, 0, 1) {
		out = append(out, d)
	}
	return out
}

// ---- Taiwan: Ministry of Agriculture wholesale fruit and vegetable trades -------------------

// rocDate turns a Gregorian date into Taiwan's Minguo form, 2026-12-18 → "115.12.18".
func rocDate(t time.Time) string {
	return fmt.Sprintf("%d.%02d.%02d", t.Year()-1911, t.Month(), t.Day())
}

func fetchTW(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	var out []Obs
	var problems []string
	for _, d := range s.days(since, 60) {
		q := url.Values{}
		q.Set("StartDate", rocDate(d))
		q.Set("EndDate", rocDate(d))
		b, err := s.get(ctx, s.Cfg.TWURL+"/Service/OpenData/FromM/FarmTransData.aspx?"+q.Encode(), map[string]string{"Accept": "application/json"}, 32<<20)
		if err != nil {
			problems = append(problems, d.Format("2006-01-02")+": "+err.Error())
			continue
		}
		obs, err := parseTW(b)
		if err != nil {
			problems = append(problems, d.Format("2006-01-02")+": "+err.Error())
			continue
		}
		out = append(out, obs...)
	}
	return out, partial("Taiwan MOA", out, problems, s)
}

func parseTW(b []byte) ([]Obs, error) {
	var rows []struct {
		Date   string   `json:"交易日期"`
		Kind   string   `json:"種類代碼"`
		Name   *string  `json:"作物名稱"`
		Market string   `json:"市場名稱"`
		Avg    *float64 `json:"平均價"`
		Volume *float64 `json:"交易量"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("Taiwan trades: %w", err)
	}
	var out []Obs
	for _, r := range rows {
		if r.Name == nil || r.Avg == nil || *r.Avg <= 0 || (r.Kind != "N04" && r.Kind != "N05") { // N06 = flowers
			continue
		}
		name := strings.TrimSpace(*r.Name)
		if name == "" || strings.Contains(name, "休市") {
			continue
		}
		p := strings.Split(r.Date, ".")
		if len(p) != 3 {
			continue
		}
		y, err := strconv.Atoi(p[0])
		if err != nil {
			continue
		}
		t, err := time.Parse("2006-01-02", fmt.Sprintf("%d-%s-%s", y+1911, p[1], p[2]))
		if err != nil {
			continue
		}
		out = append(out, Obs{Source: "tw-moa", Country: "TW", Market: twMarket(r.Market), Commodity: "other", Item: name, Stage: "wholesale",
			Unit: "kg", Currency: "TWD", Freq: "D", Period: t.Format("2006-01-02"), Value: int64(*r.Avg*100 + 0.5), FAO: faoOfTW(name)})
	}
	return out, nil
}

// twMarkets: Taiwan's wholesale markets in English (the feed names them in Chinese).
var twMarkets = map[string]string{
	"台北一": "Taipei 1", "台北二": "Taipei 2", "台北市場": "Taipei", "三重區": "Sanchong", "板橋區": "Banqiao", "桃農": "Taoyuan",
	"台中市": "Taichung City", "台中市場": "Taichung", "豐原區": "Fengyuan", "東勢鎮": "Dongshi", "彰化市場": "Changhua",
	"溪湖鎮": "Xihu", "南投市": "Nantou", "嘉義市": "Chiayi", "台南市場": "Tainan", "高雄市場": "Kaohsiung", "高雄市": "Kaohsiung City",
	"鳳山區": "Fengshan", "屏東市": "Pingtung", "宜蘭市": "Yilan", "花蓮市": "Hualien", "台東市": "Taitung",
}

func twMarket(m string) string {
	if en, ok := twMarkets[strings.TrimSpace(m)]; ok {
		return en
	}
	return strings.TrimSpace(m)
}

// ---- Malaysia: PriceCatcher (KPDN, via data.gov.my) ----------------------------------------

// PriceCatcher holds every price that officers record in about 2,800 shops and markets each day.
// FarmExc keeps the national median and the median of each state per fresh product and day.
func fetchMY(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	b, err := s.get(ctx, s.Cfg.MYURL+"/lookup_item.csv", nil, 4<<20)
	if err != nil {
		return nil, err
	}
	items, err := parseMYItems(b)
	if err != nil {
		return nil, err
	}
	var states map[string]string
	if pb, err := s.get(ctx, s.Cfg.MYURL+"/lookup_premise.csv", nil, 16<<20); err == nil {
		states = parseMYPremises(pb)
	} else {
		s.Log.Warn("marketintel PriceCatcher premises", "err", err) // national medians still come
	}
	now := s.Now().UTC()
	months := []time.Time{time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)}
	if since.Before(months[0]) {
		months = append([]time.Time{months[0].AddDate(0, -1, 0)}, months...)
	}
	var out []Obs
	var problems []string
	for _, m := range months {
		body, err := s.get(ctx, fmt.Sprintf("%s/pricecatcher_%s.csv", s.Cfg.MYURL, m.Format("2006-01")), nil, 400<<20)
		if err != nil {
			problems = append(problems, m.Format("2006-01")+": "+err.Error())
			continue
		}
		obs, err := parseMY(bytes.NewReader(body), items, states, since)
		if err != nil {
			problems = append(problems, m.Format("2006-01")+": "+err.Error())
			continue
		}
		out = append(out, obs...)
	}
	return out, partial("PriceCatcher", out, problems, s)
}

type myItem struct {
	name, unit string
	fao        int
}

// parseMYItems keeps the fresh and dry staple items that have a product page.
func parseMYItems(b []byte) (map[string]myItem, error) {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("PriceCatcher items: %w", err)
	}
	col := index(head)
	out := map[string]myItem{}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("PriceCatcher items: %w", err)
		}
		get := func(k string) string {
			if i, ok := col[k]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		g := get("item_group")
		if g != "BARANGAN SEGAR" && g != "BARANGAN KERING" && get("item_category") != "BERAS" {
			continue
		}
		name := get("item")
		if code := faoOfMY(name); code > 0 {
			unit := strings.ToLower(get("unit"))
			if len(unit) > 1 && unit[0] == '1' && unit[1] >= 'a' && unit[1] <= 'z' {
				unit = unit[1:] // "1kg" → "kg"
			}
			out[get("item_code")] = myItem{name: name, unit: unit, fao: code}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("PriceCatcher items: no fresh products found (columns %v)", head)
	}
	return out, nil
}

// parseMYPremises maps premise_code to its state ("W.P. Kuala Lumpur", "Johor"…).
func parseMYPremises(b []byte) map[string]string {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return nil
	}
	col := index(head)
	pi, ok1 := col["premise_code"]
	si, ok2 := col["state"]
	if !ok1 || !ok2 {
		return nil
	}
	out := map[string]string{}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(rec) <= max(pi, si) {
			continue
		}
		if st := strings.TrimSpace(rec[si]); st != "" {
			out[strings.TrimSpace(rec[pi])] = st
		}
	}
	return out
}

// parseMY reads one month of PriceCatcher (date, premise_code, item_code, price) and returns the
// national median, and with states the median of each state, per item and day from since on.
func parseMY(rd io.Reader, items map[string]myItem, states map[string]string, since time.Time) ([]Obs, error) {
	r := csv.NewReader(rd)
	r.ReuseRecord = true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("PriceCatcher: %w", err)
	}
	col := index(head)
	di, ok1 := col["date"]
	ii, ok2 := col["item_code"]
	pi, ok3 := col["price"]
	mi, hasPremise := col["premise_code"]
	if !ok1 || !ok2 || !ok3 {
		return nil, fmt.Errorf("PriceCatcher: unexpected columns %v", head)
	}
	from := since.UTC().Format("2006-01-02")
	type key struct{ date, item, area string }
	prices := map[key][]int64{}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		if len(rec) <= max(di, ii, pi) {
			continue
		}
		d := rec[di]
		if d < from {
			continue
		}
		if _, ok := items[rec[ii]]; !ok {
			continue
		}
		v, err := hundredths(rec[pi])
		if err != nil || v <= 0 {
			continue
		}
		k := key{d, rec[ii], ""}
		prices[k] = append(prices[k], v)
		if hasPremise && mi < len(rec) {
			if st := states[rec[mi]]; st != "" {
				k.area = st
				prices[k] = append(prices[k], v)
			}
		}
	}
	out := make([]Obs, 0, len(prices))
	for k, vs := range prices {
		if len(vs) < 3 { // too few shops for a median that means anything
			continue
		}
		it := items[k.item]
		market := "National median"
		if k.area != "" {
			market = k.area
		}
		out = append(out, Obs{Source: "my-pricecatcher", Country: "MY", Market: market, Commodity: "other", Item: it.name,
			Stage: "retail", Unit: it.unit, Currency: "MYR", Freq: "D", Period: k.date, Value: median(vs), FAO: it.fao})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Period+out[i].Item+out[i].Market < out[j].Period+out[j].Item+out[j].Market
	})
	return out, nil
}

func median(v []int64) int64 {
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2]) / 2
}

func index(head []string) map[string]int {
	m := map[string]int{}
	for i, h := range head {
		m[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	return m
}

// ---- Hong Kong: AFCD wholesale prices of major fresh food -----------------------------------

func fetchHK(ctx context.Context, s *Service, _ time.Time) ([]Obs, error) {
	b, err := s.get(ctx, s.Cfg.HKURL, nil, 8<<20)
	if err != nil {
		return nil, err
	}
	return parseHK(b)
}

var hkUnit = regexp.MustCompile(`/\s*([A-Za-z]+)`)

// parseHK reads the bilingual CSV: the last ten days of average wholesale prices, one row per
// food and day ("Last Revision Date"); "(Yesterday)" prices belong to the day before.
func parseHK(b []byte) ([]Obs, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\ufeff"))))
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("AFCD prices: %w", err)
	}
	col := index(head)
	need := []string{"food type", "price (this morning)", "unit", "intake date", "source of supply (if appropriate)", "last revision date"}
	for _, k := range need {
		if _, ok := col[k]; !ok {
			return nil, fmt.Errorf("AFCD prices: column %q missing (columns %v)", k, head)
		}
	}
	var out []Obs
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		get := func(k string) string {
			if i := col[k]; i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		v, err := hundredths(get("price (this morning)"))
		if err != nil || v <= 0 {
			continue
		}
		t, err := time.Parse("2/1/2006", get("last revision date"))
		if err != nil {
			continue
		}
		switch strings.ToLower(get("intake date")) {
		case "(yesterday)":
			t = t.AddDate(0, 0, -1)
		case "(last week)":
			continue // a weekly figure repeated each day
		}
		item := get("food type")
		if src := get("source of supply (if appropriate)"); src != "" && src != "-" {
			item += ", " + src
		}
		unit := "unit"
		if m := hkUnit.FindStringSubmatch(get("unit")); m != nil {
			unit = strings.ToLower(m[1])
		}
		out = append(out, Obs{Source: "hk-afcd", Country: "HK", Commodity: classify(item), Item: item, Stage: "wholesale",
			Unit: unit, Currency: "HKD", Freq: "D", Period: t.Format("2006-01-02"), Value: v, FAO: faoOfEN(get("food type"))})
	}
	return out, nil
}

// ---- Turkey: Izmir Metropolitan Municipality wholesale fruit and vegetable market -----------

func fetchIzmir(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	var out []Obs
	var problems []string
	for _, d := range s.days(since, 45) {
		b, err := s.get(ctx, s.Cfg.IzmirURL+"/api/ibb/halfiyatlari/sebzemeyve/"+d.Format("2006-01-02"), map[string]string{"Accept": "application/json"}, 4<<20)
		if err != nil {
			problems = append(problems, d.Format("2006-01-02")+": "+err.Error())
			continue
		}
		obs, err := parseIzmir(b)
		if err != nil {
			problems = append(problems, d.Format("2006-01-02")+": "+err.Error())
			continue
		}
		out = append(out, obs...)
	}
	return out, partial("Izmir", out, problems, s)
}

func parseIzmir(b []byte) ([]Obs, error) {
	if len(bytes.TrimSpace(b)) == 0 || string(bytes.TrimSpace(b)) == "null" {
		return nil, nil // no bulletin that day (Sunday, holiday)
	}
	var doc struct {
		Date  string `json:"BultenTarihi"`
		Items []struct {
			Name string   `json:"MalAdi"`
			Unit string   `json:"Birim"`
			Avg  *float64 `json:"OrtalamaUcret"`
			Min  *float64 `json:"AsgariUcret"`
			Max  *float64 `json:"AzamiUcret"`
			Type string   `json:"MalTipAdi"`
		} `json:"HalFiyatListesi"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("Izmir prices: %w", err)
	}
	if len(doc.Date) < 10 {
		return nil, nil
	}
	t, err := time.Parse("2006-01-02", doc.Date[:10])
	if err != nil {
		return nil, fmt.Errorf("Izmir prices: date %q", doc.Date)
	}
	var out []Obs
	for _, it := range doc.Items {
		f := 0.0
		switch {
		case it.Avg != nil && *it.Avg > 0:
			f = *it.Avg
		case it.Min != nil && it.Max != nil:
			f = (*it.Min + *it.Max) / 2
		}
		name := strings.Join(strings.Fields(it.Name), " ")
		if f <= 0 || name == "" {
			continue
		}
		unit := strings.ToLower(trFold.Replace(strings.TrimSpace(it.Unit)))
		switch unit {
		case "":
			unit = "kg"
		case "adet":
			unit = "piece"
		case "bag":
			unit = "bunch"
		}
		out = append(out, Obs{Source: "tr-izmir", Country: "TR", Market: "Izmir", Commodity: "other", Item: name, Stage: "wholesale",
			Unit: unit, Currency: "TRY", Freq: "D", Period: t.Format("2006-01-02"), Value: int64(f*100 + 0.5), FAO: faoOfTR(name)})
	}
	return out, nil
}

// ---- United Kingdom: DEFRA wholesale fruit and vegetable prices (weekly) --------------------

var ukCSV = regexp.MustCompile(`https?://[^"\s]+/fruitvegprices-[0-9]+\.csv`)

func fetchUK(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	page, err := s.get(ctx, s.Cfg.UKPage, map[string]string{"Accept": "application/json"}, 4<<20)
	if err != nil {
		return nil, err
	}
	link := ukCSV.Find(page)
	if link == nil {
		return nil, fmt.Errorf("DEFRA prices: no CSV link on the page")
	}
	b, err := s.get(ctx, string(link), nil, 32<<20)
	if err != nil {
		return nil, err
	}
	return parseUK(b, since)
}

// parseUK reads category,item,variety,date,price,unit; flowers and plants are left out.
func parseUK(b []byte, since time.Time) ([]Obs, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\ufeff"))))
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("DEFRA prices: %w", err)
	}
	col := index(head)
	for _, k := range []string{"category", "item", "variety", "date", "price", "unit"} {
		if _, ok := col[k]; !ok {
			return nil, fmt.Errorf("DEFRA prices: column %q missing (columns %v)", k, head)
		}
	}
	from := since.UTC().Format("2006-01-02")
	var out []Obs
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(rec) < len(head) {
			continue
		}
		cat := rec[col["category"]]
		if cat != "fruit" && cat != "vegetable" {
			continue
		}
		d := rec[col["date"]]
		if d < from {
			continue
		}
		v, err := hundredths(rec[col["price"]])
		if err != nil || v <= 0 {
			continue
		}
		item := strings.ReplaceAll(rec[col["item"]], "_", " ")
		name := item
		if vr := strings.ReplaceAll(rec[col["variety"]], "_", " "); vr != "" {
			name += ", " + vr
		}
		code := faoOfEN(item)
		switch item { // DEFRA's "beans" and "peas" are fresh green ones
		case "beans":
			code = 414
		case "peas":
			code = 417
		}
		out = append(out, Obs{Source: "uk-defra", Country: "GB", Market: "UK wholesale markets", Commodity: classify(item), Item: name,
			Stage: "wholesale", Unit: rec[col["unit"]], Currency: "GBP", Freq: "W", Period: d, Value: v, FAO: code})
	}
	return out, nil
}

// ---- European Commission: livestock, dairy, oilseeds, rice and olive oil -------------------

// euSectors are the weekly price endpoints beside cereals; each names its product differently.
var euSectors = []struct{ path, prefix string }{
	{"beef/prices", "Beef"}, {"pigmeat/prices", "Pig carcass class"}, {"poultry/prices", "Chicken"}, {"poultry/egg/prices", "Eggs"},
	{"dairy/prices", ""}, {"oilseeds/prices", ""}, {"rice/prices", "Rice"}, {"oliveOil/prices", ""},
}

func fetchEUSectors(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	if earliest := time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC); since.Before(earliest) {
		since = earliest
	}
	var out []Obs
	var problems []string
	// One member state per request: all 27 at once is over 90 MB for beef and times out for dairy.
	for _, sec := range euSectors {
		for _, ms := range s.Cfg.EUStates {
			q := url.Values{}
			q.Set("memberStateCodes", ms)
			q.Set("beginDate", since.Format("02/01/2006"))
			b, err := s.get(ctx, s.Cfg.EUURL+"/api/"+sec.path+"?"+q.Encode(), map[string]string{"Accept": "application/json"}, 64<<20)
			if err != nil {
				problems = append(problems, sec.path+" "+ms+": "+err.Error())
				continue
			}
			obs, err := parseEUSector(b, sec.prefix)
			if err != nil {
				problems = append(problems, sec.path+" "+ms+": "+err.Error())
				continue
			}
			out = append(out, obs...)
		}
	}
	return out, partial("EU sectors", out, problems, s)
}

func parseEUSector(b []byte, prefix string) ([]Obs, error) {
	var rows []map[string]any
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("EU prices: %w", err)
	}
	str := func(m map[string]any, k string) string {
		switch v := m[k].(type) {
		case string:
			return strings.TrimSpace(v)
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
		return ""
	}
	var out []Obs
	for _, r := range rows {
		ms := str(r, "memberStateCode")
		if ms == "" {
			continue
		}
		price := str(r, "price")
		v, err := hundredths(price)
		if err != nil || v <= 0 {
			continue
		}
		p, err := dmy(str(r, "beginDate"))
		if err != nil {
			continue
		}
		var parts []string
		if prefix != "" {
			parts = append(parts, prefix)
		}
		for _, k := range []string{"product", "productName", "category", "pigClass", "farmingMethod", "type", "variety", "productType"} {
			if x := str(r, k); x != "" && x != "Average" {
				parts = append(parts, x)
			}
		}
		item := strings.Join(parts, ", ")
		if item == "" {
			continue
		}
		cur := ""
		if strings.Contains(price, "€") || strings.Contains(str(r, "unit"), "€") {
			cur = "EUR"
		}
		stage := str(r, "marketStage")
		if stage == "" {
			stage = str(r, "stage")
		}
		if stage == "" {
			stage = str(r, "priceType")
		}
		out = append(out, Obs{Source: "eu-agrifood", Country: ms, Market: str(r, "market"), Commodity: classify(item), Item: item,
			Stage: stage, Unit: euUnit(str(r, "unit")), Currency: cur, Freq: "W", Period: p, Value: v, FAO: faoOfEN(item)})
	}
	return out, nil
}

// euUnit: "€/100Kg", "100 KG", "national currency/100kg" → "100kg"; "Tonne", "national currency/ton" → "t".
func euUnit(u string) string {
	l := strings.ToLower(strings.ReplaceAll(u, " ", ""))
	switch {
	case strings.Contains(l, "100kg"):
		return "100kg"
	case strings.Contains(l, "ton"):
		return "t"
	case strings.Contains(l, "kg"):
		return "kg"
	case l == "":
		return "unit"
	}
	return l
}

// partial: some days or files failing is normal (holidays, a late file); fail only when nothing came.
func partial(name string, out []Obs, problems []string, s *Service) error {
	if len(problems) == 0 {
		return nil
	}
	if len(out) == 0 {
		if len(problems) > 3 {
			problems = append(problems[:3], fmt.Sprintf("and %d more", len(problems)-3))
		}
		return fmt.Errorf("%s: %s", name, strings.Join(problems, "; "))
	}
	s.Log.Warn("marketintel "+name, "problems", len(problems))
	return nil
}
