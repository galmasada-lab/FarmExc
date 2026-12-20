package marketintel

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"
)

const faoPA = `Area Code,Area Code (M49),Area,Item Code,Item Code (CPC),Item,Element Code,Element,Year Code,Year,Unit,Value,Flag
"4","'012","Algeria","221","'01371","Almonds, in shell","5530","Producer Price (LCU/tonne)","1966","1966","LCU","1150.000000","E"
"4","'012","Algeria","221","'01371","Almonds, in shell","5530","Producer Price (LCU/tonne)","1990","1990","LCU","9000.5","E"
"4","'012","Algeria","945","'21111.01","Meat of cattle (biological)","5530","Producer Price (LCU/tonne)","1970","1970","LCU","5000","E"
"4","'012","Algeria","221","'01371","Almonds, in shell","5530","Producer Price (LCU/tonne)","1965","1965","LCU","1000","E"
`

func TestParseFAOArchive(t *testing.T) {
	var rows []faoRow
	if err := parseFAOCSV(strings.NewReader(faoPA), "PA", func(r faoRow) error { rows = append(rows, r); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].year != 1966 || rows[0].value != 115000 || rows[0].measure != "price_lcu" || rows[0].country != "DZ" {
		t.Fatalf("archive rows %+v", rows)
	}
	if rows[2].item != 867 || rows[2].measure != "price_lcu_lw" {
		t.Fatalf("live weight row %+v", rows[2])
	}
}

const nassPricesJSON = `{"data":[
{"short_desc":"CORN, GRAIN - PRICE RECEIVED, MEASURED IN $ / BU","unit_desc":"$ / BU","year":1908,"reference_period_desc":"JAN","freq_desc":"MONTHLY","Value":"0.62"},
{"short_desc":"CORN, GRAIN - PRICE RECEIVED, MEASURED IN $ / BU","unit_desc":"$ / BU","year":2025,"reference_period_desc":"MARKETING YEAR","freq_desc":"ANNUAL","Value":"4.10"},
{"short_desc":"CORN, GRAIN - PRICE RECEIVED, MEASURED IN $ / BU","unit_desc":"$ / BU","year":2026,"reference_period_desc":"OCT","freq_desc":"MONTHLY","Value":"(D)"},
{"short_desc":"HOGS - PRICE RECEIVED, MEASURED IN $ / CWT","unit_desc":"$ / CWT","year":2026,"reference_period_desc":"OCT","freq_desc":"MONTHLY","Value":"1,064.5"},
{"short_desc":"CORN - INDEX FOR PRICE RECEIVED, 2011 = 100","unit_desc":"INDEX","year":2026,"reference_period_desc":"OCT","freq_desc":"MONTHLY","Value":"80"}]}`

func TestParseNASSPrices(t *testing.T) {
	obs, err := parseNASSPrices([]byte(nassPricesJSON))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 3 {
		t.Fatalf("%d obs %+v", len(obs), obs)
	}
	got := map[string]Obs{}
	for _, o := range obs {
		got[o.Item+"|"+o.Period] = o
	}
	c := got["Corn, Grain|1908-01-01"]
	if c.Value != 62 || c.Unit != "bu" || c.Currency != "USD" || c.Freq != "M" || c.Stage != "producer" {
		t.Errorf("corn 1908 %+v", c)
	}
	if y := got["Corn, Grain|2025-01-01"]; y.Freq != "Y" || y.Value != 410 {
		t.Errorf("corn year %+v", y)
	}
	if h := got["Hogs|2026-10-01"]; h.Value != 106450 || h.Unit != "cwt" {
		t.Errorf("hogs %+v", h)
	}
	if _, err := parseNASSPrices([]byte(`{"error":["bad request - invalid query"]}`)); err == nil {
		t.Error("error answer accepted")
	}
}

const statcanCSV = "\ufeff\"REF_DATE\",\"GEO\",\"DGUID\",\"Farm products\",\"UOM\",\"UOM_ID\",\"SCALAR_FACTOR\",\"SCALAR_ID\",\"VECTOR\",\"COORDINATE\",\"VALUE\",\"STATUS\",\"SYMBOL\",\"TERMINATED\",\"DECIMALS\"\n" +
	"\"1985-01\",\"Canada\",\"2016A000011124\",\"Wheat (except durum) [1121111]\",\"Dollars per metric tonne\",\"169\",\"units\",\"0\",\"v1\",\"1.1\",\"150.5\",\"\",\"\",\"\",\"2\"\n" +
	"\"2026-10\",\"Prince Edward Island\",\"2016A000211\",\"Wheat (except durum) [1121111]\",\"Dollars per metric tonne\",\"169\",\"units\",\"0\",\"v2\",\"2.1\",\"273.24\",\"\",\"\",\"\",\"2\"\n" +
	"\"2026-10\",\"Newfoundland and Labrador\",\"2016A000210\",\"Hogs [1151]\",\"Dollars per hundredweight\",\"\",\"units\",\"0\",\"v3\",\"3.1\",\"\",\"..\",\"\",\"\",\"2\"\n" +
	"\"2026-10\",\"Newfoundland and Labrador\",\"2016A000210\",\"Eggs in shell [11521]\",\"Dollars per dozen\",\"\",\"units\",\"0\",\"v4\",\"3.2\",\"2.63\",\"\",\"\",\"\",\"2\"\n"

func TestParseStatCan(t *testing.T) {
	obs, err := parseStatCan(strings.NewReader(statcanCSV), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 2 {
		t.Fatalf("%d obs %+v", len(obs), obs)
	}
	w := obs[0]
	if w.Item != "Wheat (except durum)" || w.Market != "Prince Edward Island" || w.Unit != "t" || w.Value != 27324 || w.Period != "2026-10-01" || w.Currency != "CAD" || w.Country != "CA" {
		t.Errorf("wheat %+v", w)
	}
	if obs[1].Unit != "dozen" || obs[1].Value != 263 {
		t.Errorf("eggs %+v", obs[1])
	}
	all, err := parseStatCan(strings.NewReader(statcanCSV), time.Date(1985, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(all) != 3 {
		t.Fatalf("from 1985: %d %v", len(all), err)
	}
	if _, err := parseStatCan(strings.NewReader("a,b\n1,2\n"), time.Time{}); err == nil {
		t.Error("wrong columns accepted")
	}
}

func statcanZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"32100077.csv": statcanCSV, "32100077_MetaData.csv": "x"} {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// odepaCSV follows the columns ODEPA's daily bulletin shows; the parser also accepts variants.
const odepaCSV = "Fecha,Mercado,Subsector,Producto,Variedad,Calidad,Unidad de comercialización,Origen,Volumen,Precio mínimo,Precio máximo,Precio promedio\n" +
	"2026-12-11,Mercado Lo Valledor,Hortalizas,Tomate,Larga vida,Primera,$/caja 18 kg,Región de Valparaíso,1200,9000,12000,10500\n" +
	"2026-12-11,Vega Central Mapocho,Frutas,Palta,Hass,Primera,$/kilo,Región de Valparaíso,300,2800,3200,\"3.050,5\"\n" +
	"2025-12-11,Mercado Lo Valledor,Hortalizas,Tomate,Larga vida,Primera,$/caja 18 kg,Región de Valparaíso,1200,9000,12000,9900\n"

func TestParseODEPA(t *testing.T) {
	obs, err := parseODEPA([]byte(odepaCSV), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 2 {
		t.Fatalf("%d obs %+v", len(obs), obs)
	}
	tom := obs[0]
	if tom.Item != "Tomate Larga vida" || tom.Market != "Mercado Lo Valledor" || tom.Value != 1050000 || tom.Unit != "$/caja 18 kg" || tom.FAO != 388 || tom.Stage != "wholesale primera" || tom.Currency != "CLP" {
		t.Errorf("tomato %+v", tom)
	}
	if obs[1].Value != 305050 || obs[1].FAO != 572 {
		t.Errorf("avocado %+v", obs[1])
	}
	// Semicolons and Latin-1, as older files come.
	latin := []byte("Fecha;Mercado;Producto;Unidad;Precio promedio\n11-12-2026;Femacal;Lim\xf3n;$/kilo;900\n")
	obs, err = parseODEPA(latin, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(obs) != 1 || obs[0].Item != "Limón" || obs[0].Period != "2026-12-11" || obs[0].FAO != 497 {
		t.Fatalf("latin-1 file %+v %v", obs, err)
	}
	if _, err := parseODEPA([]byte("a,b\n1,2\n"), time.Time{}); err == nil || !strings.Contains(err.Error(), "columns") {
		t.Errorf("unknown columns: %v", err)
	}
}

func TestODEPAFiles(t *testing.T) {
	b := []byte(`{"success":true,"result":{"resources":[
		{"format":"CSV","url":"https://datos.odepa.gob.cl/dataset/33f1/resource/a/download/precio_mayorista_fruta-hortaliza_2026.csv"},
		{"format":"CSV","url":"https://datos.odepa.gob.cl/dataset/33f1/resource/b/download/precio_mayorista_fruta-hortaliza_2024.csv"},
		{"format":"CSV","url":"https://datos.odepa.gob.cl/dataset/33f1/resource/c/download/precio_mayorista_fruta-hortaliza_2025.csv"}]}}`)
	fs, err := ckanYearFiles(b, 2025)
	if err != nil || len(fs) != 2 || fs[0] != "/dataset/33f1/resource/c/download/precio_mayorista_fruta-hortaliza_2025.csv" || !strings.HasSuffix(fs[1], "_2026.csv") {
		t.Fatalf("files %v %v", fs, err)
	}
	if _, err := ckanYearFiles(b, 2030); err == nil {
		t.Error("no file accepted")
	}
}

func TestWFPAll(t *testing.T) {
	c := FromEnv(func(string) string { return "" })
	if len(c.WFPCountries) < 85 {
		t.Fatalf("default WFP countries %d", len(c.WFPCountries))
	}
	c = FromEnv(func(k string) string { return map[string]string{"FARMEXC_WFP_COUNTRIES": "all"}[k] })
	if len(c.WFPCountries) != len(iso3to2) {
		t.Fatalf("all: %d", len(c.WFPCountries))
	}
}

// mercamadridCSV is the real layout: ISO-8859-1, semicolons, padded fields, decimal commas.
var mercamadridCSV = []byte("Fecha Desde; Fecha Hasta; C\xf3digo Variedad; Descripci\xf3n Variedad; Origen; Descripci\xf3n Origen; Kilos; Precio M\xe1s Frecuente; Precio M\xe1ximo; Precio M\xednimo\r\n" +
	"20260901; 20260930; HF 0101; TOMATE PERA                   ; 004; ALMERIA             ; 000030000; 2,00; 2,20; 1,80\r\n" +
	"20260901; 20260930; HF 0101; TOMATE PERA                   ; 030; MURCIA              ; 000010000; 1,60; 1,80; 1,40\r\n" +
	"20260901; 20260930; P6 9901; RESTO CONGELADOS CONG         ; 051; NACIONAL SIN ASIGNAR; 000204583; 0,01; 0,01; 0,01\r\n" +
	"20250101; 20250131; HF 0101; TOMATE PERA                   ; 004; ALMERIA             ; 000030000; 1,00; 1,20; 0,80\r\n")

func TestParseMercamadrid(t *testing.T) {
	obs, err := parseMercamadrid(mercamadridCSV, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 1 {
		t.Fatalf("%d obs %+v", len(obs), obs)
	}
	o := obs[0]
	if o.Item != "TOMATE PERA" || o.Value != 190 || o.Period != "2026-09-01" || o.FAO != 388 || o.Unit != "kg" || o.Currency != "EUR" || o.Freq != "M" {
		t.Errorf("kilo-weighted tomato %+v", o)
	}
}
