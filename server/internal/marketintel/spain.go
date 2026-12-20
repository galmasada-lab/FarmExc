package marketintel

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// ---- Spain: Mercamadrid volumes and prices (datos.madrid.es, CC BY 4.0) ---------------------
//
// Madrid City Council publishes Mercamadrid's monthly traded kilos and the most frequent, highest
// and lowest price per product and origin, in euros per kilo, one CSV per year (ISO-8859-1,
// semicolons, decimal commas), refreshed every quarter. FarmExc keeps the kilo-weighted most
// frequent price per product and month over all origins.

const mercamadridDataset = "300357-0-mercamadrid-volumen-precio"

func fetchMercamadrid(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	b, err := s.get(ctx, s.Cfg.MadridURL+"/api/3/action/package_show?id="+mercamadridDataset, nil, 4<<20)
	if err != nil {
		return nil, err
	}
	files, err := ckanYearFiles(b, since.Year())
	if err != nil {
		return nil, err
	}
	var out []Obs
	var problems []string
	for _, f := range files {
		body, err := s.get(ctx, s.Cfg.MadridURL+f, nil, 100<<20)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		obs, err := parseMercamadrid(body, since)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		out = append(out, obs...)
	}
	return out, partial("Mercamadrid", out, problems, s)
}

func parseMercamadrid(b []byte, since time.Time) ([]Obs, error) {
	b = bytes.TrimPrefix(latin1(b), []byte("\ufeff"))
	r := csv.NewReader(bytes.NewReader(b))
	r.Comma = ';'
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("Mercamadrid CSV: %w", err)
	}
	col := map[string]int{}
	for i, h := range head {
		col[esKey(h)] = i
	}
	need := []string{"fecha_desde", "descripcion_variedad", "kilos", "precio_mas_frecuente"}
	for _, n := range need {
		if _, ok := col[n]; !ok {
			return nil, fmt.Errorf("Mercamadrid CSV: no %q column (columns %v)", n, head)
		}
	}
	from := since.UTC().Format("2006-01")
	type key struct{ item, month string }
	type acc struct{ sum, kg float64 }
	agg := map[key]*acc{}
	var order []key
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
		d := get("fecha_desde") // 20260101
		if len(d) != 8 {
			continue
		}
		month := d[:4] + "-" + d[4:6]
		if month < from {
			continue
		}
		price, err := strconv.ParseFloat(strings.ReplaceAll(get("precio_mas_frecuente"), ",", "."), 64)
		if err != nil || price <= 0.01 { // 0,01 marks "no price" rows (frozen remainders)
			continue
		}
		kg, err := strconv.ParseFloat(strings.TrimLeft(get("kilos"), "0"), 64)
		if err != nil || kg <= 0 {
			kg = 1
		}
		k := key{get("descripcion_variedad"), month}
		if k.item == "" {
			continue
		}
		a := agg[k]
		if a == nil {
			a = &acc{}
			agg[k] = a
			order = append(order, k)
		}
		a.sum += price * kg
		a.kg += kg
	}
	out := make([]Obs, 0, len(order))
	for _, k := range order {
		a := agg[k]
		out = append(out, Obs{Source: "es-mercamadrid", Country: "ES", Market: "Mercamadrid", Commodity: "other", Item: k.item,
			Stage: "wholesale", Unit: "kg", Currency: "EUR", Freq: "M", Period: k.month + "-01", Value: int64(a.sum/a.kg*100 + 0.5), FAO: faoOfES(k.item)})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("Mercamadrid CSV: no prices since %s", from)
	}
	return out, nil
}
