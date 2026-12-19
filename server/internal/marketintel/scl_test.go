package marketintel

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

// Real rows from FAOSTAT's SUA_Crops_Livestock_E_All_Data_(Normalized).csv (release 2026-11-23),
// plus one row FarmExc drops (food supply) and one before 2014.
const faoSCL = `Area Code,Area Code (M49),Area,Item Code,Item Code (CPC),Item,Element Code,Element,Year Code,Year,Unit,Value,Flag,Note
"16","'050","Bangladesh","116","'01510","Potatoes","5016","Loss","2024","2024","t","803827.780000","I",""
"16","'050","Bangladesh","116","'01510","Potatoes","5016","Loss","2023","2023","t","789916.130000","I",""
"16","'050","Bangladesh","116","'01510","Potatoes","5016","Loss","2012","2012","t","617461.620000","I",""
"16","'050","Bangladesh","116","'01510","Potatoes","5023","Processed","2024","2024","t","107200.020000","E",""
"16","'050","Bangladesh","116","'01510","Potatoes","5910","Export quantity","2024","2024","t","9214.090000","X","Estimated data using trading partners database"
"16","'050","Bangladesh","116","'01510","Potatoes","5141","Food supply quantity (tonnes)","2024","2024","t","1.000000","I",""
"131","'458","Malaysia","116","'01510","Potatoes","5610","Import quantity","2024","2024","t","288252.750000","A",""
"38","'144","Sri Lanka","116","'01510","Potatoes","5610","Import quantity","2024","2024","t","180875.180000","A",""
"105","'376","Israel","116","'01510","Potatoes","5016","Loss","2024","2024","t","36487.130000","I",""
`

func TestParseSCL(t *testing.T) {
	var rows []faoRow
	if err := parseFAOCSV(strings.NewReader(faoSCL), "SCL", func(r faoRow) error { rows = append(rows, r); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 7 { // 2012 and food supply dropped
		t.Fatalf("%d rows: %+v", len(rows), rows)
	}
	if r := rows[0]; r.country != "BD" || r.measure != "loss" || r.value != 80382778 || r.flag != "I" {
		t.Errorf("first %+v", r)
	}
	if r := rows[4]; r.measure != "imports" || r.country != "MY" {
		t.Errorf("imports %+v", r)
	}
}

func TestFAOImporters(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := testService(t, db, "http://127.0.0.1:1", time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC))
	ctx := context.Background()
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.storeFAO(ctx, "SCL", "2026-11-23", func(emit func(faoRow) error) error { return parseFAOCSV(strings.NewReader(faoSCL), "SCL", emit) }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.storeFAO(ctx, "PP", "2026-10-09", func(emit func(faoRow) error) error {
		return emit(faoRow{item: 116, country: "MY", measure: "price", year: 2021, value: 50000})
	}); err != nil {
		t.Fatal(err)
	}
	ms, err := s.FAOImporters(ctx, 116, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 || ms[0].Country != "MY" || ms[0].Imports != 28825275 || ms[0].Year != 2024 || ms[1].Country != "LK" {
		t.Fatalf("%+v", ms)
	}
	if ms[0].Price == nil || *ms[0].Price != 50000 || ms[0].PriceYear != 2021 || ms[1].Price != nil {
		t.Errorf("prices %+v", ms)
	}
	ys, err := s.FAOItemCountry(ctx, 116, "BD")
	if err != nil {
		t.Fatal(err)
	}
	if len(ys) != 2 || ys[1].Loss == nil || *ys[1].Loss != 80382778 || *ys[1].Processed != 10720002 || *ys[1].Exports != 921409 {
		t.Fatalf("history %+v", ys)
	}
}
