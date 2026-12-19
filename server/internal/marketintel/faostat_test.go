package marketintel

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

// Rows in the shape of FAOSTAT's normalized bulk CSVs (values from the real files' layout,
// figures made up for the test only).
const faoQCL = `Area Code,Area Code (M49),Area,Item Code,Item Code (CPC),Item,Element Code,Element,Year Code,Year,Unit,Value,Flag,Note
"2","'004","Afghanistan","15","'0111","Wheat","5510","Production","1999","1999","t","100.000000","A",
"2","'004","Afghanistan","15","'0111","Wheat","5510","Production","2023","2023","t","4000.500000","A",
"2","'004","Afghanistan","15","'0111","Wheat","5510","Production","2024","2024","t","5000.000000","E",
"2","'004","Afghanistan","15","'0111","Wheat","5312","Area harvested","2024","2024","ha","2000.000000","A",
"2","'004","Afghanistan","15","'0111","Wheat","5412","Yield","2024","2024","kg/ha","2500.000000","A",
"100","'356","India","15","'0111","Wheat","5510","Production","2024","2024","t","110000.000000","A",
"100","'356","India","15","'0111","Wheat","5510","Production","2023","2023","t","105000.000000","A",
"41","'156","China, mainland","15","'0111","Wheat","5510","Production","2024","2024","t","140000.000000","A",
"351","'159","China","15","'0111","Wheat","5510","Production","2024","2024","t","140100.000000","A",
"228","'810","USSR","15","'0111","Wheat","5510","Production","2024","2024","t","1.000000","A",
"5000","'001","World","15","'0111","Wheat","5510","Production","2024","2024","t","800000.000000","A",
"5100","'002","Africa","15","'0111","Wheat","5510","Production","2024","2024","t","30000.000000","A",
"100","'356","India","1057","'02151","Chickens","5112","Stocks","2024","2024","1000 An","850.000000","A",
"100","'356","India","1057","'02151","Chickens","5320","Producing Animals/Slaughtered","2024","2024","1000 An","5.000000","A",
`

const faoPP = `Area Code,Area Code (M49),Area,Item Code,Item Code (CPC),Item,Element Code,Element,Year Code,Year,Months Code,Months,Unit,Value,Flag
"100","'356","India","15","'0111","Wheat","5532","Producer Price (USD/tonne)","2023","2023","7021","Annual value","USD","270.4","A"
"100","'356","India","15","'0111","Wheat","5532","Producer Price (USD/tonne)","2022","2022","7021","Annual value","USD","260","A"
"100","'356","India","15","'0111","Wheat","5530","Producer Price (LCU/tonne)","2023","2023","7021","Annual value","LCU","22000","A"
"100","'356","India","945","'21111.01","Meat of cattle with the bone; fresh or chilled (biological)","5532","Producer Price (USD/tonne)","2023","2023","7021","Annual value","USD","1500","A"
`

func faoZipOf(t *testing.T, name, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range map[string]string{name + "_AreaCodes.csv": "Area Code,M49 Code,Area\n", name + "_All_Data_(Normalized).csv": body} {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(c))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var faoUpdated = "2025-12-31T00:00:00"

func faoUpstream(t *testing.T, w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/faostat/datasets_E.json":
		w.Write([]byte(`{"Datasets":{"Dataset":[
			{"DatasetCode":"QCL","FileLocation":"https://bulks-faostat.fao.org/production/Production_Crops_Livestock_E_All_Data_(Normalized).zip","DateUpdate":"` + faoUpdated + `"},
			{"DatasetCode":"PP","FileLocation":"https://bulks-faostat.fao.org/production/Prices_E_All_Data_(Normalized).zip","DateUpdate":"2026-10-09T00:00:00"},
			{"DatasetCode":"PA","FileLocation":"https://bulks-faostat.fao.org/production/PricesArchive_E_All_Data_(Normalized).zip","DateUpdate":"2025-11-18T00:00:00"},
			{"DatasetCode":"SCL","FileLocation":"https://bulks-faostat.fao.org/production/SUA_Crops_Livestock_E_All_Data_(Normalized).zip","DateUpdate":"2026-11-23T00:00:00"}]}}`))
	case "/faostat/Production_Crops_Livestock_E_All_Data_(Normalized).zip":
		w.Write(faoZipOf(t, "Production_Crops_Livestock_E", faoQCL))
	case "/faostat/Prices_E_All_Data_(Normalized).zip":
		w.Write(faoZipOf(t, "Prices_E", faoPP))
	case "/faostat/PricesArchive_E_All_Data_(Normalized).zip":
		w.Write(faoZipOf(t, "PricesArchive_E", faoPA))
	case "/faostat/SUA_Crops_Livestock_E_All_Data_(Normalized).zip":
		w.Write(faoZipOf(t, "SUA_Crops_Livestock_E", faoSCL))
	default:
		http.NotFound(w, r)
	}
}

func TestParseFAOSTAT(t *testing.T) {
	var rows, pp []faoRow
	if err := parseFAOCSV(strings.NewReader(faoQCL), "QCL", func(r faoRow) error { rows = append(rows, r); return nil }); err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, r := range rows {
		got[r.country+"|"+r.measure+"|"+string(rune('0'+r.year%10))] = r.value
	}
	if len(rows) != 9 {
		t.Fatalf("%d rows: %+v", len(rows), rows)
	}
	if got["AF|production|4"] != 500000 || got["AF|production|3"] != 400050 || got["CN|production|4"] != 14000000 || got["WLD|production|4"] != 80000000 {
		t.Errorf("values %v", got)
	}
	if got["IN|stocks|4"] != 85000000 { // 850 thousand head, in hundredths
		t.Errorf("stocks %v", got["IN|stocks|4"])
	}
	if err := parseFAOCSV(strings.NewReader(faoPP), "PP", func(r faoRow) error { pp = append(pp, r); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(pp) != 3 || pp[0].value != 27040 || pp[2].item != 867 || pp[2].measure != "price_lw" {
		t.Errorf("pp %+v", pp)
	}
	if f, u, err := faoCatalogue([]byte(`{"Datasets":{"Dataset":[{"DatasetCode":"QCL","FileLocation":"https://x/a/../evil","DateUpdate":"d"}]}}`), "QCL"); err == nil {
		t.Errorf("non-zip file accepted: %s %s", f, u)
	}
}

func TestFAOLoadAndRead(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	srv, asked := upstream(t)
	s := testService(t, db, srv.URL, time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC))
	ctx := context.Background()
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"faostat-qcl", "faostat-pp"} {
		if err := s.SyncAll(ctx, id)[id]; err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	// Unchanged catalogue: no second download.
	n := len(*asked)
	if err := s.SyncAll(ctx, "faostat-qcl")["faostat-qcl"]; err != nil {
		t.Fatal(err)
	}
	if len(*asked) != n+1 {
		t.Errorf("downloaded again: %v", (*asked)[n:])
	}

	p, err := s.FAOItem(ctx, 15)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.World) != 1 || *p.World[0].Production != 80000000 {
		t.Errorf("world %+v", p.World)
	}
	if len(p.Producers) != 3 || p.Producers[0].Country != "CN" || p.Producers[1].Country != "IN" || p.Producers[2].Country != "AF" {
		t.Fatalf("producers %+v", p.Producers)
	}
	af := p.Producers[2]
	if af.Latest.Year != 2024 || *af.Latest.Area != 200000 || *af.Latest.Yield != 250000 || af.Prev == nil || *af.Prev.Production != 400050 {
		t.Errorf("AF %+v prev %+v", af.Latest, af.Prev)
	}
	if len(p.Prices) != 1 || p.Prices[0].Country != "IN" || *p.Prices[0].Latest.Price != 27040 || *p.Prices[0].Prev.Price != 26000 || p.Prices[0].Latest.Production != nil {
		t.Errorf("prices %+v", p.Prices)
	}
	if p.Updated["QCL"] != faoUpdated || p.Attribution == "" {
		t.Errorf("meta %+v", p)
	}
	if _, err := s.FAOItem(ctx, 9999); err != ErrNoFAO {
		t.Errorf("unknown item: %v", err)
	}
	beef, err := s.FAOItem(ctx, 867)
	if err != nil || len(beef.Prices) != 1 || *beef.Prices[0].Latest.PriceLW != 150000 {
		t.Errorf("beef %+v %v", beef, err)
	}

	hist, err := s.FAOItemCountry(ctx, 15, "in")
	if err != nil || len(hist) != 3 || hist[0].Year != 2022 || *hist[0].Price != 26000 || *hist[2].Production != 11000000 {
		t.Errorf("history %+v %v", hist, err)
	}
	items, err := s.FAOCountryItems(ctx, "IN")
	if err != nil || len(items) != 2 {
		t.Fatalf("country items %+v %v", items, err)
	}
	if items[0].Item != 15 || items[0].Rank != 2 || items[0].World == nil || *items[0].World != 80000000 || items[1].Item != 1057 || items[1].Measure != "stocks" || items[1].Rank != 1 {
		t.Errorf("country items %+v", items)
	}

	// A new FAO release replaces the dataset's rows.
	faoUpdated = "2026-12-31T00:00:00"
	defer func() { faoUpdated = "2025-12-31T00:00:00" }()
	if err := s.SyncAll(ctx, "faostat-qcl")["faostat-qcl"]; err != nil {
		t.Fatal(err)
	}
	var rows int
	db.QueryRow(`SELECT count(*) FROM ref_fao WHERE dataset = 'QCL'`).Scan(&rows)
	if rows != 9 {
		t.Errorf("rows after reload %d", rows)
	}
}
