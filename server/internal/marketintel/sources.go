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
	"strings"
	"time"
)

// Source is one official publisher FarmExc reads.
type Source struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Provides    string        `json:"provides"`
	On          bool          `json:"on"`
	Needs       string        `json:"needs"`
	License     string        `json:"license"`
	Attribution string        `json:"attribution"`
	URL         string        `json:"url"`
	Every       time.Duration `json:"-"`
	fetch       func(ctx context.Context, s *Service, since time.Time) ([]Obs, error)
	// load, when set, replaces fetch: the source keeps its own table (FAOSTAT) and returns the
	// number of rows written.
	load func(ctx context.Context, s *Service) (int, error)
}

// Sources lists every source and whether it is on.
func (s *Service) Sources() []Source {
	live := s.Live()
	c := s.Cfg
	return []Source{
		{ID: "eu-agrifood", Name: "European Commission Agri-food Data Portal", Provides: "weekly cereal prices at EU ports and markets, per member state",
			On: live, Needs: "nothing (free, no key)", License: "EU Commission reuse policy (Decision 2011/833/EU): commercial reuse allowed with credit",
			Attribution: "Source: European Commission, Agri-food Data Portal", URL: "https://agridata.ec.europa.eu",
			Every: 24 * time.Hour, fetch: fetchEU},
		{ID: "wfp", Name: "WFP market prices (VAM, via HDX)", Provides: "monthly local market prices of staple foods in food-insecure countries, since 1990",
			On: live, Needs: "nothing (free, no key)", License: "CC BY-IGO: commercial use allowed with credit",
			Attribution: "Source: World Food Programme (WFP) VAM, via HDX", URL: "https://data.humdata.org/organization/wfp",
			Every: 7 * 24 * time.Hour, fetch: fetchWFP},
		{ID: "fao-ffpi", Name: "FAO Food Price Index", Provides: "monthly world food, cereals, oils, dairy, meat and sugar price indices since 1990 (2014-2016 = 100)",
			On: live, Needs: "nothing (free, no key)", License: "FAO statistical database terms (CC BY 4.0 based): credit, no endorsement",
			Attribution: "Source: FAO. 2026. FAO Food Price Index. Rome", URL: "https://www.fao.org/worldfoodsituation/foodpricesindex/en/",
			Every: 24 * time.Hour, fetch: fetchFAO},
		{ID: "worldbank-pink", Name: "World Bank Commodity Price Data (Pink Sheet)", Provides: "monthly world prices for grains, oilseeds, sugar, coffee, cocoa, meat and fertilizers since 1960",
			On: live, Needs: "nothing (free, no key)", License: "CC BY 4.0",
			Attribution: "Source: World Bank Commodity Price Data (The Pink Sheet)", URL: "https://www.worldbank.org/en/research/commodity-markets",
			Every: 7 * 24 * time.Hour, fetch: fetchPink},
		{ID: "usda-nass", Name: "USDA NASS Quick Stats", Provides: "weekly US crop condition (share of the crop rated good or excellent)",
			On: live && c.NASSKey != "", Needs: "a free key from quickstats.nass.usda.gov/api (FARMEXC_USDA_NASS_KEY)", License: "US public domain",
			Attribution: "Source: USDA National Agricultural Statistics Service", URL: "https://quickstats.nass.usda.gov",
			Every: 24 * time.Hour, fetch: fetchNASS},
		{ID: "usda-psd", Name: "USDA FAS Production, Supply and Distribution", Provides: "world and country production, trade and ending stocks, updated each WASDE",
			On: live && c.FASKey != "", Needs: "a free api.data.gov key (FARMEXC_USDA_FAS_KEY)", License: "US public domain",
			Attribution: "Source: USDA Foreign Agricultural Service, PSD Online", URL: "https://apps.fas.usda.gov/psdonline",
			Every: 24 * time.Hour, fetch: fetchPSD},
		{ID: "agmarknet", Name: "India Agmarknet (data.gov.in)", Provides: "daily wholesale prices from about 3,000 Indian mandis, 300+ commodities",
			On: live && c.INKey != "", Needs: "a free data.gov.in key (FARMEXC_DATA_GOV_IN_KEY)", License: "Government Open Data License – India: commercial use allowed with credit",
			Attribution: "Source: Agmarknet, Ministry of Agriculture and Farmers Welfare, via data.gov.in", URL: "https://data.gov.in",
			Every: 6 * time.Hour, fetch: fetchAgmarknet},
		{ID: "usda-mmn", Name: "USDA AMS My Market News", Provides: "daily US cash prices: grain and export bids, cattle and beef, terminal-market vegetables",
			On: live && c.MMNKey != "", Needs: "a free My Market News account API key (FARMEXC_USDA_MMN_KEY)", License: "US public domain",
			Attribution: "Source: USDA Agricultural Marketing Service, Market News", URL: "https://mymarketnews.ams.usda.gov",
			Every: 12 * time.Hour, fetch: fetchMMN},
		{ID: "kr-kamis", Name: "KAMIS, Korea Agro-Fisheries & Food Trade Corporation", Provides: "daily national wholesale and retail prices of about 150 farm products in South Korea",
			On: live && c.KAMISKey != "" && c.KAMISID != "", Needs: "a free KAMIS Open API key and member id (FARMEXC_KAMIS_KEY, FARMEXC_KAMIS_ID)", License: "Korean public data (Public Data Act, art. 3): free reuse including commercial, with credit",
			Attribution: "Source: KAMIS, Korea Agro-Fisheries & Food Trade Corporation (aT)", URL: "https://www.kamis.or.kr",
			Every: 12 * time.Hour, fetch: fetchKAMIS},
		{ID: "eu-agrifood-sectors", Name: "European Commission Agri-food Data Portal (livestock, dairy, oilseeds, rice, olive oil)", Provides: "weekly beef, pig, chicken, egg, dairy, oilseed, rice and olive oil prices in all 27 member states",
			On: live, Needs: "nothing (free, no key)", License: "EU Commission reuse policy (Decision 2011/833/EU): commercial reuse allowed with credit",
			Attribution: "Source: European Commission, Agri-food Data Portal", URL: "https://agridata.ec.europa.eu",
			Every: 24 * time.Hour, fetch: fetchEUSectors},
		{ID: "tw-moa", Name: "Taiwan Ministry of Agriculture: wholesale fruit and vegetable trades", Provides: "daily average wholesale prices of about 300 fruits and vegetables in 22 Taiwanese wholesale markets",
			On: live, Needs: "nothing (free, no key)", License: "Open Government Data License, version 1.0 (Taiwan): commercial use allowed with credit",
			Attribution: "Source: Ministry of Agriculture, Taiwan (data.moa.gov.tw)", URL: "https://data.moa.gov.tw",
			Every: 12 * time.Hour, fetch: fetchTW},
		{ID: "my-pricecatcher", Name: "Malaysia PriceCatcher (KPDN, data.gov.my)", Provides: "daily retail prices of fresh food from about 2,800 shops and markets, national median per product",
			On: live, Needs: "nothing (free, no key)", License: "CC BY 4.0",
			Attribution: "Source: PriceCatcher, Ministry of Domestic Trade and Cost of Living (KPDN), via data.gov.my", URL: "https://open.dosm.gov.my/data-catalogue/pricecatcher",
			Every: 24 * time.Hour, fetch: fetchMY},
		{ID: "hk-afcd", Name: "Hong Kong AFCD wholesale prices of major fresh food", Provides: "daily average wholesale prices of live pigs, cattle, chickens, eggs, vegetables and fish in Hong Kong",
			On: live, Needs: "nothing (free, no key)", License: "DATA.GOV.HK terms: free reuse, commercial use allowed with credit",
			Attribution: "Source: Agriculture, Fisheries and Conservation Department, HKSAR Government (DATA.GOV.HK)", URL: "https://data.gov.hk/en-data/dataset/hk-afcd-afcdlist-wholesale-prices",
			Every: 12 * time.Hour, fetch: fetchHK},
		{ID: "tr-izmir", Name: "Izmir wholesale fruit and vegetable market (Izmir Metropolitan Municipality)", Provides: "daily minimum, maximum and average wholesale prices of about 150 fruits and vegetables in Izmir, Turkey",
			On: live, Needs: "nothing (free, no key)", License: "Izmir Metropolitan Municipality Open Data Licence (CC BY 4.0 based): commercial use allowed with credit",
			Attribution: "Source: Izmir Metropolitan Municipality open data (acikveri.bizizmir.com)", URL: "https://acikveri.bizizmir.com/dataset/sebze-ve-meyve-hal-fiyatlari",
			Every: 12 * time.Hour, fetch: fetchIzmir},
		{ID: "uk-defra", Name: "DEFRA wholesale fruit and vegetable prices", Provides: "weekly average wholesale prices of home-grown fruit and vegetables in UK markets, since 2017",
			On: live, Needs: "nothing (free, no key)", License: "Open Government Licence v3.0: commercial use allowed with credit",
			Attribution: "Source: Department for Environment, Food & Rural Affairs (DEFRA). Contains public sector information licensed under the Open Government Licence v3.0", URL: "https://www.gov.uk/government/statistical-data-sets/wholesale-fruit-and-vegetable-prices-weekly-average",
			Every: 24 * time.Hour, fetch: fetchUK},
		{ID: "usda-nass-prices", Name: "USDA NASS Quick Stats: prices received", Provides: "monthly and yearly US prices farmers receive for grains, oilseeds, hay, potatoes, fruit, livestock, milk and eggs, since 1908",
			On: live && c.NASSKey != "", Needs: "a free key from quickstats.nass.usda.gov/api (FARMEXC_USDA_NASS_KEY)", License: "US public domain",
			Attribution: "Source: USDA National Agricultural Statistics Service, Agricultural Prices", URL: "https://quickstats.nass.usda.gov",
			Every: 24 * time.Hour, fetch: fetchNASSPrices},
		{ID: "ca-statcan", Name: "Statistics Canada: farm product prices (table 32-10-0077-01)", Provides: "monthly prices farmers receive for crops and livestock in every Canadian province, since 1980",
			On: live, Needs: "nothing (free, no key)", License: "Statistics Canada Open Licence: commercial use allowed with credit",
			Attribution: "Source: Statistics Canada. Table 32-10-0077-01 Farm product prices, crops and livestock", URL: "https://www150.statcan.gc.ca/t1/tbl1/en/tv.action?pid=3210007701",
			Every: 7 * 24 * time.Hour, fetch: fetchStatCan},
		{ID: "cl-odepa", Name: "ODEPA Chile: wholesale fruit and vegetable prices", Provides: "daily prices of fruit and vegetables in Chile's main wholesale markets (Lo Valledor, Vega Central and others), since 1994",
			On: live, Needs: "nothing (free, no key)", License: "Creative Commons Attribution (datos.odepa.gob.cl): commercial use allowed with credit",
			Attribution: "Source: ODEPA, Ministry of Agriculture of Chile (datos.odepa.gob.cl)", URL: "https://datos.odepa.gob.cl/dataset/precios-mayoristas-de-frutas-y-hortalizas",
			Every: 12 * time.Hour, fetch: fetchODEPA},
		{ID: "es-mercamadrid", Name: "Mercamadrid volumes and prices (Madrid City Council open data)", Provides: "monthly most frequent wholesale price per kilo of every fruit, vegetable, meat and fish product traded at Mercamadrid, since 2019",
			On: live, Needs: "nothing (free, no key)", License: "CC BY 4.0",
			Attribution: "Source: Ayuntamiento de Madrid, Mercamadrid (datos.madrid.es)", URL: "https://datos.madrid.es/dataset/300357-0-mercamadrid-volumen-precio",
			Every: 7 * 24 * time.Hour, fetch: fetchMercamadrid},
		{ID: "faostat-pa", Name: "FAOSTAT Producer Prices archive", Provides: "yearly prices farmers received in local currency per tonne, about 200 products in every country, 1966-1990",
			On: live, Needs: "nothing (free, no key)", License: "CC BY 4.0",
			Attribution: "Source: FAO. FAOSTAT, Producer Prices (archive). Rome", URL: "https://www.fao.org/faostat/en/#data/PA",
			Every: 30 * 24 * time.Hour, fetch: fetchNothing, load: faoLoader("PA")},
		{ID: "faostat-qcl", Name: "FAOSTAT Production: Crops and livestock products", Provides: "yearly production, harvested area, yield and animal numbers for about 300 farm products in every country, since 2000",
			On: live, Needs: "nothing (free, no key)", License: "CC BY 4.0",
			Attribution: "Source: FAO. FAOSTAT, Production: Crops and livestock products. Rome", URL: "https://www.fao.org/faostat/en/#data/QCL",
			Every: 7 * 24 * time.Hour, fetch: fetchNothing, load: faoLoader("QCL")},
		{ID: "faostat-pp", Name: "FAOSTAT Producer Prices", Provides: "yearly prices farmers receive for about 200 products in every country, US dollars per tonne, since 2000",
			On: live, Needs: "nothing (free, no key)", License: "CC BY 4.0",
			Attribution: "Source: FAO. FAOSTAT, Producer Prices. Rome", URL: "https://www.fao.org/faostat/en/#data/PP",
			Every: 7 * 24 * time.Hour, fetch: fetchNothing, load: faoLoader("PP")},
		{ID: "faostat-scl", Name: "FAOSTAT Supply Utilization Accounts", Provides: "yearly loss (harvest to retail), imports, exports, processing and feed use of every farm product in every country, tonnes, since 2014 (No Harvest Wasted history and demand markets)",
			On: live, Needs: "nothing (free, no key)", License: "CC BY 4.0",
			Attribution: "Source: FAO. FAOSTAT, Supply Utilization Accounts. Rome", URL: "https://www.fao.org/faostat/en/#data/SCL",
			Every: 7 * 24 * time.Hour, fetch: fetchNothing, load: faoLoader("SCL")},
	}
}

// ---- European Commission Agri-food Data Portal -------------------------------------------

func fetchEU(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	q := url.Values{}
	q.Set("memberStateCodes", strings.Join(s.Cfg.EUStates, ","))
	q.Set("beginDate", since.Format("02/01/2006"))
	b, err := s.get(ctx, s.Cfg.EUURL+"/api/cereal/prices?"+q.Encode(), map[string]string{"Accept": "application/json"}, 64<<20)
	if err != nil {
		return nil, err
	}
	return parseEU(b)
}

func parseEU(b []byte) ([]Obs, error) {
	var rows []struct {
		MemberStateCode string `json:"memberStateCode"`
		BeginDate       string `json:"beginDate"`
		Price           string `json:"price"`
		Unit            string `json:"unit"`
		ProductName     string `json:"productName"`
		MarketName      string `json:"marketName"`
		StageName       string `json:"stageName"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("EU prices: %w", err)
	}
	var out []Obs
	for _, r := range rows {
		v, err := hundredths(r.Price)
		if err != nil {
			continue
		}
		p, err := dmy(r.BeginDate)
		if err != nil {
			continue
		}
		cur := "EUR"
		if !strings.Contains(r.Price, "€") {
			cur = ""
		}
		unit := strings.ToLower(r.Unit)
		if unit == "tonnes" {
			unit = "t"
		}
		out = append(out, Obs{Source: "eu-agrifood", Country: r.MemberStateCode, Market: r.MarketName, Commodity: classify(r.ProductName),
			Item: r.ProductName, Stage: r.StageName, Unit: unit, Currency: cur, Freq: "W", Period: p, Value: v})
	}
	return out, nil
}

// ---- WFP market prices via HDX ------------------------------------------------------------

func fetchWFP(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	var out []Obs
	var problems []string
	for _, iso3 := range s.Cfg.WFPCountries {
		q := url.Values{}
		q.Set("fq", "groups:"+strings.ToLower(iso3)+" AND name:wfp-food-prices-for-*")
		q.Set("rows", "1")
		b, err := s.get(ctx, s.Cfg.HDXURL+"/api/3/action/package_search?"+q.Encode(), nil, 4<<20)
		if err != nil {
			problems = append(problems, iso3+": "+err.Error())
			continue
		}
		u, err := hdxCSV(b)
		if err != nil {
			problems = append(problems, iso3+": "+err.Error())
			continue
		}
		csvb, err := s.get(ctx, u, nil, 128<<20)
		if err != nil {
			problems = append(problems, iso3+": "+err.Error())
			continue
		}
		obs, err := parseWFP(csvb, iso2Of(iso3), since)
		if err != nil {
			problems = append(problems, iso3+": "+err.Error())
			continue
		}
		out = append(out, obs...)
	}
	if len(out) == 0 && len(problems) > 0 {
		return nil, fmt.Errorf("WFP: %s", strings.Join(problems, "; "))
	}
	if len(problems) > 0 {
		s.Log.Warn("marketintel wfp", "problems", strings.Join(problems, "; "))
	}
	return out, nil
}

// hdxCSV finds the food-price CSV in an HDX package_search answer.
func hdxCSV(b []byte) (string, error) {
	var p struct {
		Success bool `json:"success"`
		Result  struct {
			Results []struct {
				Resources []struct {
					URL    string `json:"url"`
					Format string `json:"format"`
				} `json:"resources"`
			} `json:"results"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return "", fmt.Errorf("HDX: %w", err)
	}
	for _, pk := range p.Result.Results {
		for _, r := range pk.Resources {
			if strings.EqualFold(r.Format, "csv") && strings.Contains(r.URL, "wfp_food_prices_") {
				return r.URL, nil
			}
		}
	}
	return "", fmt.Errorf("HDX: no WFP food price dataset")
}

func parseWFP(b []byte, iso2 string, since time.Time) ([]Obs, error) {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("WFP CSV: %w", err)
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))] = i
	}
	for _, k := range []string{"date", "market", "commodity", "unit", "pricetype", "currency", "price"} {
		if _, ok := col[k]; !ok {
			return nil, fmt.Errorf("WFP CSV: no %q column", k)
		}
	}
	cut := since.Format("2006-01-02")
	var out []Obs
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("WFP CSV: %w", err)
		}
		get := func(k string) string {
			if i := col[k]; i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		d := get("date")
		if strings.HasPrefix(d, "#") || len(d) < 10 || d < cut {
			continue // HXL tag row, or older than wanted
		}
		p, err := monthStart(d)
		if err != nil {
			continue
		}
		v, err := hundredths(get("price"))
		if err != nil {
			continue
		}
		out = append(out, Obs{Source: "wfp", Country: iso2, Market: get("market"), Commodity: classify(get("commodity")), Item: get("commodity"),
			Stage: strings.ToLower(get("pricetype")), Unit: get("unit"), Currency: get("currency"), Freq: "M", Period: p, Value: v})
	}
	return out, nil
}

// ---- FAO Food Price Index -----------------------------------------------------------------

func fetchFAO(ctx context.Context, s *Service, _ time.Time) ([]Obs, error) {
	b, err := s.get(ctx, s.Cfg.FAOURL, nil, 4<<20)
	if err != nil {
		return nil, err
	}
	return parseFAO(b)
}

func parseFAO(b []byte) ([]Obs, error) {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	var head []string
	var out []Obs
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("FAO CSV: %w", err)
		}
		if len(rec) == 0 {
			continue
		}
		if strings.TrimSpace(rec[0]) == "Date" {
			head = rec
			continue
		}
		if head == nil {
			continue
		}
		p, err := monthStart(rec[0])
		if err != nil {
			continue
		}
		for i := 1; i < len(rec) && i < len(head); i++ {
			name := strings.TrimSpace(head[i])
			if name == "" {
				continue
			}
			v, err := hundredths(rec[i])
			if err != nil {
				continue
			}
			item := name
			if name != "Food Price Index" {
				item = "FAO " + name + " Price Index"
			}
			out = append(out, Obs{Source: "fao-ffpi", Country: "WLD", Commodity: classify(strings.Replace(item, "FAO ", "", 1)), Item: item,
				Stage: "index", Unit: "2014-2016=100", Freq: "M", Period: p, Value: v})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("FAO CSV: no rows")
	}
	return out, nil
}

// ---- World Bank Pink Sheet ----------------------------------------------------------------

var pinkLink = regexp.MustCompile(`https?://[^"'\s<>]*CMO-Historical-Data-Monthly\.xlsx`)

func fetchPink(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	page, err := s.get(ctx, s.Cfg.WBPage, nil, 8<<20)
	if err != nil {
		return nil, err
	}
	link := pinkLink.Find(page)
	if link == nil {
		return nil, fmt.Errorf("World Bank: monthly prices file not linked from the commodity page")
	}
	b, err := s.get(ctx, string(link), nil, 32<<20)
	if err != nil {
		return nil, err
	}
	return parsePink(b, since)
}

var pinkPeriod = regexp.MustCompile(`^\d{4}M\d{2}$`)

func parsePink(b []byte, since time.Time) ([]Obs, error) {
	rows, err := xlsxSheet(b, "Monthly Prices")
	if err != nil {
		return nil, fmt.Errorf("World Bank: %w", err)
	}
	first := -1
	for i, r := range rows {
		if len(r) > 0 && pinkPeriod.MatchString(strings.TrimSpace(r[0])) {
			first = i
			break
		}
	}
	if first < 2 {
		return nil, fmt.Errorf("World Bank: no monthly rows")
	}
	names, units := rows[first-2], rows[first-1]
	cut := since.Format("2006-01-02")
	var out []Obs
	for _, r := range rows[first:] {
		if len(r) == 0 || !pinkPeriod.MatchString(strings.TrimSpace(r[0])) {
			continue
		}
		p, err := monthStart(r[0])
		if err != nil || p < cut {
			continue
		}
		for i := 1; i < len(r) && i < len(names); i++ {
			name := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(names[i]), "*"))
			id := classify(name)
			if name == "" || id == "other" {
				continue // energy and metals: not FarmExc products
			}
			v, err := hundredths(r[i])
			if err != nil {
				continue
			}
			unit := ""
			if i < len(units) {
				unit = strings.Trim(strings.TrimSpace(units[i]), "()")
			}
			cur := ""
			if strings.HasPrefix(unit, "$") {
				cur, unit = "USD", strings.TrimPrefix(unit, "$/")
			}
			out = append(out, Obs{Source: "worldbank-pink", Country: "WLD", Commodity: id, Item: name, Stage: "world",
				Unit: unit, Currency: cur, Freq: "M", Period: p, Value: v})
		}
	}
	return out, nil
}
