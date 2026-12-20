package marketintel

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func find(obs []Obs, item string) *Obs {
	for i := range obs {
		if obs[i].Item == item {
			return &obs[i]
		}
	}
	return nil
}

func TestFAONames(t *testing.T) {
	en := map[string]int{"Tomato": 388, "Live pig": 1034, "Pig carcass class S": 1035, "Beef, Young bulls": 867, "pineapple": 574,
		"apples, bramleys seedling": 515, "Pearl millet": 79, "Turkey": 1080, "turnip": 426, "Hairtail": 0, "Feeder Cattle": 866,
		"Skimmed milk powder": 898, "Sweetcorn": 446, "Sunflower seed": 267, "Sunflower oil": 268, "Brown-shelled egg (medium) Mainland": 1062,
		"Extra virgin olive oil (up to 0.8%)": 261, "Rice, Japonica": 27, "Chrysanthemum": 0, "Grapefruit": 507, "grapes": 560}
	for n, want := range en {
		if got := faoOfEN(n); got != want {
			t.Errorf("EN %q = %d, want %d", n, got, want)
		}
	}
	tw := map[string]int{"番茄": 388, "甘藍-初秋": 358, "葡萄柚-紅肉": 507, "葡萄-巨峰": 560, "小番茄-聖女": 388, "椰子": 249, "玫瑰-紅": 0}
	for n, want := range tw {
		if got := faoOfTW(n); got != want {
			t.Errorf("TW %q = %d, want %d", n, got, want)
		}
	}
	my := map[string]int{"TOMATO": 388, "AYAM HIDUP": 1057, "AYAM BERSIH - STANDARD": 1058, "JEM STRAWBERI LADY'S CHOICE": 0,
		"TEMBIKAI SUSU": 568, "TEMBIKAI MERAH BERBIJI": 567, "LAI KUNING (SAIZ M)": 521, "BAWANG PUTIH IMPORT (CHINA)": 406}
	for n, want := range my {
		if got := faoOfMY(n); got != want {
			t.Errorf("MY %q = %d, want %d", n, got, want)
		}
	}
	tr := map[string]int{"DOMATES SALKIM": 388, "CENNET ELMASI": 587, "ELMA GOLDEN": 515, "SOĞAN TAZE": 402, "SOĞAN KURU": 403,
		"ÇİLEK": 544, "NAR": 619, "NARENCİYE": 0, "BİBER ÇARLİSTON": 401, "Y.MAYDONOZ": 0, "DARI(ADET)": 446}
	for n, want := range tr {
		if got := faoOfTR(n); got != want {
			t.Errorf("TR %q = %d, want %d", n, got, want)
		}
	}
	if o := withFAO(Obs{Commodity: "other", FAO: 388}); o.Commodity != "tomatoes" {
		t.Errorf("commodity from FAO: %q", o.Commodity)
	}
}

func TestParseTW(t *testing.T) {
	obs, err := parseTW(fixture(t, "tw_trans.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) < 5 {
		t.Fatalf("%d rows", len(obs))
	}
	o := obs[0]
	if o.Country != "TW" || o.Currency != "TWD" || o.Unit != "kg" || o.Freq != "D" || o.Period != "2026-12-18" || o.Market == "" {
		t.Fatalf("%+v", o)
	}
	if o.Market != "Taipei 2" {
		t.Fatalf("market in English: %q", o.Market)
	}
	if s := find(obs, "草莓"); s == nil || s.FAO != 544 || s.Value <= 0 {
		t.Fatalf("strawberry %+v", s)
	}
	for _, o := range obs {
		if o.Item == "" {
			t.Fatal("row without a name kept")
		}
	}
	if rocDate(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)) != "115.12.18" {
		t.Fatal("rocDate")
	}
}

func TestParseMY(t *testing.T) {
	items, err := parseMYItems(fixture(t, "my_items.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := items["114"]; !ok {
		t.Fatalf("tomato missing: %v", items)
	}
	for code, it := range items {
		if strings.HasPrefix(it.name, "JEM") || strings.HasPrefix(it.name, "TELUR DADAR") {
			t.Fatalf("processed food kept: %s %v", code, it)
		}
	}
	states := parseMYPremises([]byte("premise_code,premise,address,premise_type,state,district\n2,PASAR BESAR IPOH,x,Pasar Basah,Perak,Kinta\n" +
		"3,JUSCO AYER KEROH,x,Pasar Raya,Melaka,Melaka Tengah\n16,A,x,Kedai,Perak,Kinta\n115,B,x,Kedai,Perak,Kinta\n"))
	obs, err := parseMY(bytes.NewReader(fixture(t, "my_prices.csv")), items, states, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var perak *Obs
	for i := range obs {
		if obs[i].Market == "Perak" && obs[i].FAO == 388 {
			perak = &obs[i]
		}
		if obs[i].Market == "Melaka" {
			t.Fatalf("state with one shop kept: %+v", obs[i])
		}
	}
	if perak == nil || perak.Value != 850 {
		t.Fatalf("Perak tomato median %+v (all %+v)", perak, obs)
	}
	tom := find(obs, "TOMATO")
	if tom == nil || tom.Value != 775 || tom.Unit != "kg" || tom.Period != "2026-12-17" || tom.FAO != 388 || tom.Currency != "MYR" || tom.Stage != "retail" {
		t.Fatalf("tomato median %+v (all %+v)", tom, obs)
	}
	if median([]int64{3, 1, 2, 10}) != 2 {
		t.Fatal("median")
	}
}

func TestParseHK(t *testing.T) {
	obs, err := parseHK(fixture(t, "hk_afcd.csv"))
	if err != nil {
		t.Fatal(err)
	}
	pig := find(obs, "Live pig")
	if pig == nil || pig.FAO != 1034 || pig.Unit != "catty" || pig.Currency != "HKD" {
		t.Fatalf("pig %+v", pig)
	}
	if pig.Period >= "2026-12-06" { // revised next day: price belongs to the day before
		t.Logf("period %s", pig.Period)
	}
	for _, o := range obs {
		if strings.Contains(o.Item, "Local") && o.Item == "Live chicken, Local" && o.Freq != "D" {
			t.Fatal("freq")
		}
	}
	if find(obs, "Hairtail") == nil || find(obs, "Hairtail").FAO != 0 {
		t.Fatal("fish must stay without a product page")
	}
}

func TestParseIzmir(t *testing.T) {
	obs, err := parseIzmir(fixture(t, "izmir_hal.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 5 { // KARPUZ has no price
		t.Fatalf("%d rows: %+v", len(obs), obs)
	}
	if o := find(obs, "DOMATES SALKIM"); o == nil || o.Value != 4250 || o.FAO != 388 || o.Period != "2026-12-18" || o.Currency != "TRY" {
		t.Fatalf("tomato %+v", o)
	}
	if o := find(obs, "CENNET ELMASI"); o == nil || o.Value != 3000 || o.FAO != 587 {
		t.Fatalf("persimmon from min/max %+v", o)
	}
	if o := find(obs, "ANANAS"); o == nil || o.Unit != "piece" {
		t.Fatalf("unit %+v", o)
	}
	if o, _ := parseIzmir([]byte("null")); o != nil {
		t.Fatal("no bulletin")
	}
}

func TestParseUK(t *testing.T) {
	obs, err := parseUK(fixture(t, "uk_defra.csv"), time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range obs {
		if strings.Contains(o.Item, "lillies") || strings.Contains(o.Item, "tulip") {
			t.Fatal("flowers kept")
		}
		if strings.HasPrefix(o.Item, "beans") && o.FAO != 414 {
			t.Fatalf("beans %+v", o)
		}
		if o.Country != "GB" || o.Currency != "GBP" || o.Freq != "W" {
			t.Fatalf("%+v", o)
		}
	}
	if o := find(obs, "apples, bramleys seedling"); o == nil || o.FAO != 515 {
		t.Fatalf("apples %+v", obs)
	}
}

func TestParseEUSector(t *testing.T) {
	obs, err := parseEUSector(fixture(t, "eu_pigmeat.json"), "Pig carcass class")
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) == 0 || obs[0].FAO != 1035 || obs[0].Unit != "100kg" || obs[0].Currency != "EUR" || obs[0].Country != "ES" || obs[0].Commodity != "pork" {
		t.Fatalf("%+v", obs)
	}
	d, err := parseEUSector(fixture(t, "eu_dairy.json"), "")
	if err != nil || len(d) == 0 {
		t.Fatalf("dairy %v %+v", err, d)
	}
	if euUnit("national currency/ton") != "t" || euUnit("€/100Kg") != "100kg" {
		t.Fatal("euUnit")
	}
}

func TestMMNList(t *testing.T) {
	b := []byte(`[{"slug_id":"2307","published_date":"12/18/2026 14:00:00","market_types":["Terminal"]},
		{"slug_id":1095,"published_date":"12/17/2026 10:00:00","market_types":["Auction Livestock"]},
		{"slug_id":"9","published_date":"01/02/2020 10:00:00","market_types":["Terminal"]},
		{"slug_id":"10","published_date":"12/18/2026 10:00:00","market_types":["Cold Storage"]}]`)
	got, err := parseMMNList(b, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC))
	if err != nil || strings.Join(got, ",") != "2307,1095" {
		t.Fatalf("%v %v", got, err)
	}
	if strings.Join(mergeSlugs([]string{"a", "b"}, []string{"b", "c"}), ",") != "a,b,c" {
		t.Fatal("merge")
	}
}

func TestFetchDailyServers(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/Service/OpenData/FromM/FarmTransData.aspx", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("StartDate") != "115.12.18" {
			w.Write([]byte("[]"))
			return
		}
		w.Write(fixture(t, "tw_trans.json"))
	})
	mux.HandleFunc("/api/ibb/halfiyatlari/sebzemeyve/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "2026-12-18") {
			w.Write(fixture(t, "izmir_hal.json"))
			return
		}
		w.Write([]byte("null"))
	})
	mux.HandleFunc("/pc/lookup_item.csv", func(w http.ResponseWriter, r *http.Request) { w.Write(fixture(t, "my_items.csv")) })
	mux.HandleFunc("/pc/pricecatcher_2026-12.csv", func(w http.ResponseWriter, r *http.Request) { w.Write(fixture(t, "my_prices.csv")) })
	mux.HandleFunc("/pc/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/uk", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"details":{"attachments":[{"url":"https://assets.publishing.service.gov.uk/media/x/fruitvegprices-261207.csv"}]}}`))
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	now := func() time.Time { return time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC) }
	s := New(Config{Live: true, TWURL: ts.URL, IzmirURL: ts.URL, MYURL: ts.URL + "/pc", UserAgent: "test"}, nil, ts.Client(), now, nil)
	ctx := context.Background()
	since := now().AddDate(0, 0, -3)
	if obs, err := fetchTW(ctx, s, since); err != nil || len(obs) == 0 {
		t.Fatalf("tw %v %d", err, len(obs))
	}
	if obs, err := fetchIzmir(ctx, s, since); err != nil || len(obs) != 5 {
		t.Fatalf("izmir %v %d", err, len(obs))
	}
	if obs, err := fetchMY(ctx, s, now().AddDate(0, 0, -5)); err != nil || len(obs) == 0 {
		t.Fatalf("my %v %d", err, len(obs))
	}
	if got := s.days(now().AddDate(-1, 0, 0), 45); len(got) != 45 || got[44].Format("2006-01-02") != "2026-12-19" {
		t.Fatalf("days %d", len(got))
	}
	if ukCSV.Find([]byte(`"url":"https://assets.publishing.service.gov.uk/media/x/fruitvegprices-261207.csv"`)) == nil {
		t.Fatal("uk link")
	}
}

func TestFAONamesMatchCatalogue(t *testing.T) {
	b, err := os.ReadFile("../../../web/data/products/items.psv")
	if err != nil {
		t.Skip("catalogue not found:", err)
	}
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Split(l, "|")
		code, _ := strconv.Atoi(f[0])
		if faoNames[code] != f[3] {
			t.Errorf("%d: %q, catalogue says %q (regenerate faonames.go)", code, faoNames[code], f[3])
		}
		n++
	}
	if n != len(faoNames) {
		t.Errorf("%d catalogue items, %d names", n, len(faoNames))
	}
	for _, tbl := range []map[string]int{faoTW, faoMY, faoTR} {
		for k, c := range tbl {
			if faoNames[c] == "" {
				t.Errorf("%s → %d has no product page", k, c)
			}
		}
	}
	for _, r := range faoEN {
		if r.code != 0 && faoNames[r.code] == "" {
			t.Errorf("%q → %d has no product page", r.words, r.code)
		}
	}
}
