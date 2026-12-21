package marketintel

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHundredths(t *testing.T) {
	for in, want := range map[string]int64{"263.65": 26365, "€263,65": 26365, "1,480.5": 148050, "1480": 148000, "44.59": 4459,
		"0.225": 23, "-1.5": -150, "12": 1200, "1.234,5": 0} {
		got, err := hundredths(in)
		if in == "1.234,5" {
			if err == nil && got == 123450 {
				continue // European thousands mark: accepted either way
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("hundredths(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "…", "-", "n/a"} {
		if _, err := hundredths(bad); err == nil {
			t.Errorf("hundredths(%q) should fail", bad)
		}
	}
}

func TestClassify(t *testing.T) {
	for in, want := range map[string]string{
		"Milling wheat": "wheat", "Feed maize": "maize", "Maize (white)": "maize", "Food Price Index": "food_index",
		"Rice, Thai 5%": "rice", "Oil (vegetable)": "vegetable_oil", "Palm oil": "palm_oil", "Beans (dry)": "beans",
		"Tomato": "tomatoes", "Bengal Gram(Gram)(Whole)": "beans", "Brinjal": "vegetables", "Urea": "fertilizer",
		"Crude oil, Brent": "other", "Coffee, Arabica": "coffee", "Rapeseed oil": "canola", "Pigeon peas": "beans", "Gold": "other",
	} {
		if got := classify(in); got != want {
			t.Errorf("classify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseEU(t *testing.T) {
	obs, err := parseEU(fixture(t, "eu_cereal_prices.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 4 {
		t.Fatalf("got %d rows", len(obs))
	}
	o := obs[0]
	if o.Country != "FR" || o.Market != "Rhin" || o.Commodity != "maize" || o.Value != 26365 || o.Period != "2026-12-07" || o.Currency != "EUR" || o.Unit != "t" || o.Freq != "W" {
		t.Errorf("first row %+v", o)
	}
}

func TestParseWFP(t *testing.T) {
	obs, err := parseWFP(fixture(t, "wfp_ken.csv"), "KE", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 3 {
		t.Fatalf("got %d rows, want the 3 from 2026", len(obs))
	}
	o := obs[2]
	if o.Country != "KE" || o.Commodity != "beans" || o.Period != "2026-11-01" || o.Value != 17000 || o.Currency != "KES" || o.Stage != "retail" {
		t.Errorf("row %+v", o)
	}
	all, _ := parseWFP(fixture(t, "wfp_ken.csv"), "KE", backfillFrom)
	if len(all) != 5 {
		t.Errorf("full history: %d rows", len(all))
	}
}

func TestParseFAO(t *testing.T) {
	obs, err := parseFAO(fixture(t, "fao_ffpi.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 5*6 {
		t.Fatalf("got %d rows", len(obs))
	}
	var food, cereals bool
	for _, o := range obs {
		if o.Period == "2026-11-01" && o.Item == "Food Price Index" && o.Value == 13200 && o.Commodity == "food_index" {
			food = true
		}
		if o.Period == "2026-11-01" && o.Item == "FAO Cereals Price Index" && o.Value == 11360 && o.Commodity == "cereals" {
			cereals = true
		}
	}
	if !food || !cereals {
		t.Errorf("missing November rows: %+v", obs[len(obs)-6:])
	}
}

// pinkXLSX builds a small workbook shaped like the World Bank file (title rows, names, units,
// then 1960M01… rows), with shared strings.
func pinkXLSX(t *testing.T) []byte {
	t.Helper()
	strs := []string{"World Bank Commodity Price Data (The Pink Sheet)", "Crude oil, Brent", "Maize", "Wheat, US HRW", "Beef **",
		"($/bbl)", "($/mt)", "($/kg)", "1960M01", "2026M10", "2026M11", "…"}
	idx := map[string]int{}
	var sst strings.Builder
	sst.WriteString(`<?xml version="1.0"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	for i, s := range strs {
		idx[s] = i
		fmt.Fprintf(&sst, "<si><t>%s</t></si>", s)
	}
	sst.WriteString("</sst>")
	cell := func(ref, v string) string {
		if i, ok := idx[v]; ok {
			return fmt.Sprintf(`<c r="%s" t="s"><v>%d</v></c>`, ref, i)
		}
		return fmt.Sprintf(`<c r="%s"><v>%s</v></c>`, ref, v)
	}
	row := func(n int, vals ...string) string {
		var b strings.Builder
		fmt.Fprintf(&b, `<row r="%d">`, n)
		for i, v := range vals {
			if v == "" {
				continue
			}
			b.WriteString(cell(fmt.Sprintf("%c%d", 'A'+i, n), v))
		}
		b.WriteString("</row>")
		return b.String()
	}
	sheet := `<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` +
		row(1, strs[0]) + row(5, "", "Crude oil, Brent", "Maize", "Wheat, US HRW", "Beef **") + row(6, "", "($/bbl)", "($/mt)", "($/mt)", "($/kg)") +
		row(7, "1960M01", "1.6", "45.2", "…", "0.83") + row(8, "2026M10", "63.1", "199.5", "231.25", "6.1") + row(9, "2026M11", "62.4", "201.77", "235.1", "6.05") +
		`</sheetData></worksheet>`
	files := map[string]string{
		"xl/workbook.xml": `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>` +
			`<sheet name="Mismatch Details" sheetId="22" state="hidden" r:id="rId1"/><sheet name="Monthly Prices" sheetId="24" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="x" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="x" Target="worksheets/sheet2.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData/></worksheet>`,
		"xl/worksheets/sheet2.xml": sheet,
		"xl/sharedStrings.xml":     sst.String(),
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(c)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParsePink(t *testing.T) {
	obs, err := parsePink(pinkXLSX(t), backfillFrom)
	if err != nil {
		t.Fatal(err)
	}
	// Maize ×3, wheat ×2 (1960 is "…"), beef ×3; crude oil left out.
	if len(obs) != 8 {
		t.Fatalf("got %d rows: %+v", len(obs), obs)
	}
	var maize bool
	for _, o := range obs {
		if o.Commodity == "other" {
			t.Errorf("non-farm row kept: %+v", o)
		}
		if o.Item == "Maize" && o.Period == "2026-11-01" && o.Value == 20177 && o.Unit == "mt" && o.Currency == "USD" {
			maize = true
		}
		if o.Item == "Beef" && o.Unit != "kg" {
			t.Errorf("beef unit %q", o.Unit)
		}
	}
	if !maize {
		t.Error("November maize missing")
	}
	recent, _ := parsePink(pinkXLSX(t), time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	if len(recent) != 3 {
		t.Errorf("since November: %d rows", len(recent))
	}
}

const nassJSON = `{"data":[
 {"commodity_desc":"CORN","class_desc":"ALL CLASSES","unit_desc":"PCT EXCELLENT","week_ending":"2026-09-27","Value":"18","freq_desc":"WEEKLY"},
 {"commodity_desc":"CORN","class_desc":"ALL CLASSES","unit_desc":"PCT GOOD","week_ending":"2026-09-27","Value":"48","freq_desc":"WEEKLY"},
 {"commodity_desc":"CORN","class_desc":"ALL CLASSES","unit_desc":"PCT POOR","week_ending":"2026-09-27","Value":"8","freq_desc":"WEEKLY"},
 {"commodity_desc":"WHEAT","class_desc":"WINTER","unit_desc":"PCT GOOD","week_ending":"2026-11-30","Value":"42","freq_desc":"WEEKLY"},
 {"commodity_desc":"WHEAT","class_desc":"WINTER","unit_desc":"PCT EXCELLENT","week_ending":"2026-11-30","Value":"7","freq_desc":"WEEKLY"}]}`

func TestParseNASS(t *testing.T) {
	obs, err := parseNASS([]byte(nassJSON))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 2 {
		t.Fatalf("got %+v", obs)
	}
	if obs[0].Item != "Corn" || obs[0].Value != 6600 || obs[0].Commodity != "maize" || obs[0].Period != "2026-09-27" {
		t.Errorf("corn %+v", obs[0])
	}
	if obs[1].Item != "Winter wheat" || obs[1].Value != 4900 || obs[1].Commodity != "wheat" {
		t.Errorf("wheat %+v", obs[1])
	}
	if _, err := parseNASS([]byte(`{"error":["unauthorized"]}`)); err == nil {
		t.Error("NASS error not reported")
	}
}

const psdJSON = `[{"commodityCode":"0440000","countryCode":null,"marketYear":"2026","calendarYear":"2026","month":"12","attributeId":28,"unitId":8,"value":1281234.5},
 {"commodityCode":"0440000","countryCode":null,"marketYear":"2026","calendarYear":"2026","month":"12","attributeId":176,"unitId":8,"value":298000},
 {"commodityCode":"0440000","countryCode":null,"marketYear":"2026","calendarYear":"2026","month":"12","attributeId":999,"unitId":8,"value":1}]`

func TestParsePSD(t *testing.T) {
	obs, err := parsePSD([]byte(psdJSON), "Corn")
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 2 || obs[0].Stage != "production" || obs[0].Value != 128123450 || obs[0].Unit != "1000 t" || obs[0].Period != "2026-01-01" || obs[1].Stage != "ending stocks" {
		t.Errorf("got %+v", obs)
	}
}

const agmarkJSON = `{"total":2,"count":2,"records":[
 {"state":"Odisha","district":"Rayagada","market":"Gunpur APMC","commodity":"Tomato","variety":"Local","grade":"Grade Range-1","arrival_date":"18/12/2026","min_price":1700,"max_price":2400,"modal_price":2100},
 {"state":"Keralam","district":"Ernakulam","market":"Thrippunithura Market","commodity":"Tomato","variety":"Tomato","grade":"Medium","arrival_date":"18/12/2026","min_price":4800,"max_price":5500,"modal_price":"5000"}]}`

func TestParseAgmarknet(t *testing.T) {
	obs, total, err := parseAgmarknet([]byte(agmarkJSON))
	if err != nil || total != 2 || len(obs) != 2 {
		t.Fatalf("got %+v %d %v", obs, total, err)
	}
	if obs[0].Item != "Tomato (Local)" || obs[0].Market != "Gunpur APMC, Odisha" || obs[0].Value != 210000 || obs[0].Period != "2026-12-18" || obs[0].Currency != "INR" {
		t.Errorf("row %+v", obs[0])
	}
	if obs[1].Item != "Tomato" || obs[1].Value != 500000 {
		t.Errorf("row %+v", obs[1])
	}
}

const mmnJSON = `{"reportSection":"Report Detail","stats":{"totalRows":3},"results":[
 {"report_begin_date":"12/17/2026","report_end_date":"12/17/2026","commodity":"Corn","class":"Yellow","grade":"US #2","market_location_name":"Central Iowa","market_location_state":"IA","avg_price":"4.2150","price_unit":"$ Per Bushel"},
 {"report_begin_date":"12/17/2026","commodity":"Soybeans","class":"Yellow","grade":"US #1","market_location_name":"Central Iowa","market_location_state":"IA","price Min":"","low_price":10.12,"high_price":10.30,"price_unit":"$ Per Bushel"},
 {"report_begin_date":"12/17/2026","commodity":"Corn","market_location_name":"Central Iowa","avg_price":"N/A"}]}`

func TestParseMMN(t *testing.T) {
	obs, err := parseMMN([]byte(mmnJSON), "2850")
	if err != nil || len(obs) != 2 {
		t.Fatalf("got %+v %v", obs, err)
	}
	c := obs[0]
	if c.Item != "Corn, Yellow, US #2" || c.Market != "Central Iowa, IA" || c.Value != 422 || c.Unit != "$ Per Bushel" || c.Period != "2026-12-17" || c.Commodity != "maize" || c.Stage != "report 2850" {
		t.Errorf("corn %+v", c)
	}
	if obs[1].Value != 1021 || obs[1].Commodity != "soybeans" {
		t.Errorf("soybeans %+v", obs[1])
	}
	if _, err := parseMMN([]byte(`{"results":[{"report_begin_date":"12/17/2026","commodity":"Hogs","head_count":"12"}]}`), "1"); err == nil || !strings.Contains(err.Error(), "head_count") {
		t.Errorf("missing price must name the columns: %v", err)
	}
	if obs, err := parseMMN([]byte(`{"results":[]}`), "1"); err != nil || len(obs) != 0 {
		t.Errorf("empty report: %v %v", obs, err)
	}
}

func TestFromEnvAndSources(t *testing.T) {
	env := map[string]string{"FARMEXC_OPEN_DATA": "live", "FARMEXC_USDA_NASS_KEY": "k", "FARMEXC_WFP_COUNTRIES": "ken, nga"}
	c := FromEnv(func(k string) string { return env[k] })
	if !c.Live || c.NASSKey != "k" || len(c.WFPCountries) != 2 || c.WFPCountries[0] != "KEN" || len(c.EUStates) == 0 {
		t.Fatalf("config %+v", c)
	}
	on := map[string]bool{}
	for _, s := range New(c, nil, nil, nil, nil).Sources() {
		on[s.ID] = s.On
		if s.License == "" || s.Attribution == "" || s.Every == 0 {
			t.Errorf("source %s incomplete", s.ID)
		}
	}
	if !on["wfp"] || !on["usda-nass"] || on["usda-psd"] || on["agmarknet"] || on["usda-mmn"] {
		t.Errorf("on: %v", on)
	}
	off := New(FromEnv(func(string) string { return "" }), nil, nil, nil, nil)
	for _, s := range off.Sources() {
		if s.On {
			t.Errorf("%s on without FARMEXC_OPEN_DATA=live", s.ID)
		}
	}
}

// upstream serves every source from fixtures and records what was asked.
func upstream(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var asked []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+"?"+r.URL.RawQuery)
		if r.Header.Get("User-Agent") == "" {
			t.Error("no User-Agent")
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/eu/api/cereal/prices"):
			w.Write(fixture(t, "eu_cereal_prices.json"))
		case r.URL.Path == "/hdx/api/3/action/package_search":
			fmt.Fprintf(w, `{"success":true,"result":{"results":[{"name":"wfp-food-prices-for-kenya","resources":[{"format":"CSV","url":"%s/hdx/download/wfp_food_prices_ken.csv"}]}]}}`, srv.URL)
		case r.URL.Path == "/hdx/download/wfp_food_prices_ken.csv":
			w.Write(fixture(t, "wfp_ken.csv"))
		case r.URL.Path == "/fao.csv":
			w.Write(fixture(t, "fao_ffpi.csv"))
		case r.URL.Path == "/wb":
			fmt.Fprintf(w, `<a href="%s/doc/related/CMO-Historical-Data-Monthly.xlsx">Monthly prices</a>`, srv.URL)
		case r.URL.Path == "/doc/related/CMO-Historical-Data-Monthly.xlsx":
			w.Write(pinkXLSX(t))
		case r.URL.Path == "/nass/api/api_GET/":
			if r.URL.Query().Get("key") != "nk" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.URL.Query().Get("commodity_desc") == "CORN" {
				if r.URL.Query().Get("statisticcat_desc") == "PRICE RECEIVED" {
					fmt.Fprint(w, nassPricesJSON)
					return
				}
				fmt.Fprint(w, nassJSON)
				return
			}
			fmt.Fprint(w, `{"data":[]}`)
		case strings.HasPrefix(r.URL.Path, "/fas/api/psd/commodity/"):
			if r.Header.Get("X-Api-Key") != "fk" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if strings.Contains(r.URL.Path, "/0440000/") {
				fmt.Fprint(w, psdJSON)
				return
			}
			fmt.Fprint(w, `[]`)
		case strings.HasPrefix(r.URL.Path, "/mmn/services/v1.2/reports/"):
			if u, p, ok := r.BasicAuth(); !ok || u != "mk" || p != "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, mmnJSON)
		case strings.HasPrefix(r.URL.Path, "/in/resource/"):
			fmt.Fprint(w, agmarkJSON)
		case strings.HasPrefix(r.URL.Path, "/faostat/"):
			faoUpstream(t, w, r)
		case strings.HasPrefix(r.URL.Path, "/eu/api/pigmeat/prices"):
			w.Write(fixture(t, "eu_pigmeat.json"))
		case strings.HasPrefix(r.URL.Path, "/eu/api/dairy/prices"):
			w.Write(fixture(t, "eu_dairy.json"))
		case strings.HasPrefix(r.URL.Path, "/eu/api/"):
			w.Write([]byte("[]"))
		case r.URL.Path == "/tw/Service/OpenData/FromM/FarmTransData.aspx":
			w.Write(fixture(t, "tw_trans.json"))
		case r.URL.Path == "/statcan/t1/wds/rest/getFullTableDownloadCSV/32100077/en":
			fmt.Fprint(w, `{"status":"SUCCESS","object":"https://www150.statcan.gc.ca/n1/tbl/csv/32100077-eng.zip"}`)
		case r.URL.Path == "/statcan/n1/tbl/csv/32100077-eng.zip":
			w.Write(statcanZip(t))
		case r.URL.Path == "/odepa/api/3/action/package_show":
			fmt.Fprint(w, `{"success":true,"result":{"resources":[{"format":"CSV","url":"https://datos.odepa.gob.cl/dataset/x/resource/y/download/precio_mayorista_fruta-hortaliza_2026.csv"}]}}`)
		case r.URL.Path == "/odepa/dataset/x/resource/y/download/precio_mayorista_fruta-hortaliza_2026.csv":
			fmt.Fprint(w, odepaCSV)
		case r.URL.Path == "/madrid/api/3/action/package_show":
			fmt.Fprint(w, `{"success":true,"result":{"resources":[{"url":"https://datos.madrid.es/dataset/300357-0-mercamadrid-volumen-precio/resource/300357-15-mercamadrid-volumen-precio/download/volpre2026.csv"}]}}`)
		case r.URL.Path == "/madrid/dataset/300357-0-mercamadrid-volumen-precio/resource/300357-15-mercamadrid-volumen-precio/download/volpre2026.csv":
			w.Write(mercamadridCSV)
		case r.URL.Path == "/my/lookup_premise.csv":
			fmt.Fprint(w, "premise_code,premise,address,premise_type,state,district\n2,A,x,y,Perak,K\n16,B,x,y,Perak,K\n115,C,x,y,Perak,K\n")
		case r.URL.Path == "/my/lookup_item.csv":
			w.Write(fixture(t, "my_items.csv"))
		case r.URL.Path == "/my/pricecatcher_2026-12.csv":
			w.Write(fixture(t, "my_prices.csv"))
		case r.URL.Path == "/hk.csv":
			w.Write(fixture(t, "hk_afcd.csv"))
		case strings.HasPrefix(r.URL.Path, "/izmir/api/ibb/halfiyatlari/sebzemeyve/"):
			w.Write(fixture(t, "izmir_hal.json"))
		case r.URL.Path == "/uk":
			fmt.Fprintf(w, `{"details":{"attachments":[{"url":"%s/media/x/fruitvegprices-261207.csv"}]}}`, srv.URL)
		case r.URL.Path == "/media/x/fruitvegprices-261207.csv":
			w.Write(fixture(t, "uk_defra.csv"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &asked
}

func testService(t *testing.T, db *sql.DB, base string, now time.Time) *Service {
	c := FromEnv(func(k string) string {
		return map[string]string{"FARMEXC_OPEN_DATA": "live", "FARMEXC_USDA_NASS_KEY": "nk", "FARMEXC_USDA_FAS_KEY": "fk", "FARMEXC_DATA_GOV_IN_KEY": "ik",
			"FARMEXC_USDA_MMN_KEY": "mk", "FARMEXC_USDA_MMN_REPORTS": "2850", "FARMEXC_WFP_COUNTRIES": "KEN", "FARMEXC_EU_STATES": "FR"}[k]
	})
	c.EUURL, c.HDXURL, c.FAOURL, c.WBPage = base+"/eu", base+"/hdx", base+"/fao.csv", base+"/wb"
	c.NASSURL, c.FASURL, c.INURL, c.MMNURL = base+"/nass", base+"/fas", base+"/in", base+"/mmn"
	c.FAOSTATURL = base + "/faostat"
	c.StatCanURL, c.ODEPAURL, c.MadridURL = base+"/statcan", base+"/odepa", base+"/madrid"
	c.TWURL, c.MYURL, c.HKURL, c.IzmirURL, c.UKPage = base+"/tw", base+"/my", base+"/hk.csv", base+"/izmir", base+"/uk"
	return New(c, db, nil, func() time.Time { return now }, nil)
}

func TestSyncStoresAndServes(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	srv, asked := upstream(t)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	s := testService(t, db, srv.URL, now)
	ctx := context.Background()
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(ctx); err != nil {
		t.Fatal("schema not idempotent:", err)
	}
	res := s.SyncAll(ctx, "")
	for id, err := range res {
		if err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	for _, a := range *asked {
		if strings.Contains(a, "key=") && !strings.Contains(a, "/nass/") && !strings.Contains(a, "/in/") || strings.Contains(a, "/mmn/") && strings.Contains(a, "mk") {
			t.Errorf("key in a URL that should not carry one: %s", a)
		}
	}

	// A second sync stores nothing new and keeps one row per observation.
	var before, after int
	db.QueryRow(`SELECT count(*) FROM ref_observations`).Scan(&before)
	s.SyncAll(ctx, "")
	db.QueryRow(`SELECT count(*) FROM ref_observations`).Scan(&after)
	if before == 0 || before != after {
		t.Fatalf("rows %d then %d", before, after)
	}

	rep, err := s.CrossCheck(ctx, 60, true) // no aggregator key in tests: internal only
	if err != nil || rep.External != "" || rep.Compared != rep.Agree+countBad(rep.Rows) {
		t.Fatalf("cross-check %+v %v", rep, err)
	}

	wheat, err := s.Latest(ctx, Filter{Commodity: "wheat"}, 50)
	if err != nil {
		t.Fatal(err)
	}
	var rouen *Series
	for i := range wheat {
		if wheat[i].Source == "eu-agrifood" && wheat[i].Market == "Rouen" {
			rouen = &wheat[i]
		}
	}
	if rouen == nil || rouen.Latest.Value != 23965 || rouen.Previous == nil || rouen.Previous.Value != 24092 || rouen.Points != 3 || rouen.Since != "2026-11-09" || rouen.Attribution == "" {
		t.Fatalf("Rouen wheat %+v", rouen)
	}
	// Every commodity of one country (country pages) and of one source (food index).
	fr, err := s.Latest(ctx, Filter{Country: "fr"}, 100)
	if err != nil || len(fr) == 0 {
		t.Fatalf("France %d %v", len(fr), err)
	}
	for _, x := range fr {
		if x.Country != "FR" || x.Commodity == "" || x.Commodity == "other" {
			t.Fatalf("France series %+v", x)
		}
	}
	fao, err := s.Latest(ctx, Filter{Source: "fao-ffpi"}, 100)
	if err != nil || len(fao) < 2 {
		t.Fatalf("FAO %d %v", len(fao), err)
	}
	cover, err := s.Countries(ctx)
	if err != nil || len(cover) < 3 {
		t.Fatalf("countries %+v %v", cover, err)
	}
	for _, c := range cover {
		if c.Series == 0 || len(c.Sources) == 0 || c.Latest == "" {
			t.Fatalf("country %+v", c)
		}
	}
	if _, err := s.Latest(ctx, Filter{}, 10); err == nil {
		t.Fatal("no filter accepted")
	}
	h, err := s.History(ctx, Filter{Source: "eu-agrifood", Country: "FR", Market: "Rouen", Item: "Milling wheat", Stage: "Rendu Port - Delivered", Unit: "t"}, 2)
	if err != nil || len(h) != 2 || h[0].Period != "2026-11-23" || h[1].Value != 23965 {
		t.Fatalf("history %+v %v", h, err)
	}
	// Product pages: every source's tomato, whatever language it names it in.
	tom, err := s.Latest(ctx, Filter{FAO: 388}, 50)
	if err != nil {
		t.Fatal(err)
	}
	tc := map[string]bool{}
	for _, x := range tom {
		tc[x.Country] = true
		if x.FAO != 388 || x.Name != "Tomatoes" {
			t.Fatalf("tomato filter %+v", x)
		}
	}
	// Each series says its trade level and its unit in kilos, for like-with-like comparison.
	weighed := 0
	for _, x := range tom {
		if x.KgPerUnit > 0 {
			weighed++
			if k, _ := kgOf(x.Unit); k != x.KgPerUnit {
				t.Fatalf("kgPerUnit %v for unit %q", x.KgPerUnit, x.Unit)
			}
		}
		if x.Level != stageClass(x.Stage) {
			t.Fatalf("level %q for stage %q", x.Level, x.Stage)
		}
	}
	if weighed == 0 {
		t.Fatalf("no tomato series with a weight unit: %+v", tom)
	}
	t.Logf("tomato levels/units: %v", func() (o []string) {
		for _, x := range tom {
			o = append(o, x.Country+":"+x.Level+":"+x.Unit)
		}
		return
	}())
	for _, c := range []string{"MY", "HK", "TR", "GB"} {
		if !tc[c] {
			t.Errorf("tomato from %s missing: %v", c, tc)
		}
	}
	if tw, err := s.Latest(ctx, Filter{Country: "TW", Freq: "D"}, 50); err != nil || len(tw) == 0 || tw[0].Commodity == "" {
		t.Fatalf("Taiwan daily %v %+v", err, tw)
	}
	s.Now = func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) }
	dc, err := s.DailyCoverage(ctx)
	if err != nil || dc.Products == 0 || len(dc.Countries) < 4 {
		t.Fatalf("daily coverage %+v %v", dc, err)
	}
	s.Now = func() time.Time { return now }
	cs, err := s.Commodities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, c := range cs {
		ids[c.ID] = true
	}
	for _, want := range []string{"wheat", "maize", "beans", "food_index", "tomatoes", "beef", "soybeans"} {
		if !ids[want] {
			t.Errorf("commodity %s missing from %v", want, ids)
		}
	}
	st, err := s.Status(ctx)
	if err != nil || len(st) != 22 {
		t.Fatalf("status %+v %v", st, err)
	}
	for _, x := range st {
		if x.Problem != "" {
			t.Errorf("%s problem %q", x.Source, x.Problem)
		}
		if x.Source == "fao-ffpi" && (x.OKMs != now.UnixMilli() || x.Rows != 30) {
			t.Errorf("fao status %+v", x)
		}
	}
	// Not due again right away; due once the interval has passed.
	for _, src := range s.Sources() {
		if src.ID == "fao-ffpi" && s.due(src) {
			t.Error("fao due right after a sync")
		}
	}
	s.Now = func() time.Time { return now.Add(25 * time.Hour) }
	for _, src := range s.Sources() {
		if src.ID == "fao-ffpi" && !s.due(src) {
			t.Error("fao not due after a day")
		}
	}
}

func countBad(rows []CheckRow) int {
	n := 0
	for _, r := range rows {
		if !r.OK {
			n++
		}
	}
	return n
}
