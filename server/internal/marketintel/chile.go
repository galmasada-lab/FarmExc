package marketintel

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ---- Chile: ODEPA wholesale fruit and vegetable prices (datos.odepa.gob.cl) ----------------
//
// ODEPA (Ministry of Agriculture) publishes the daily prices and volumes of Chile's main
// wholesale markets as one CSV per year on its CKAN portal, under Creative Commons Attribution.
// The column names are matched loosely (case, accents, spaces), because the yearly files are not
// documented; if a needed column is missing the sync fails naming the columns it found.

const odepaDataset = "precios-mayoristas-de-frutas-y-hortalizas"

func fetchODEPA(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	b, err := s.get(ctx, s.Cfg.ODEPAURL+"/api/3/action/package_show?id="+odepaDataset, nil, 4<<20)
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
		body, err := s.get(ctx, s.Cfg.ODEPAURL+f, nil, 400<<20)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		obs, err := parseODEPA(body, since)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		out = append(out, obs...)
	}
	return out, partial("ODEPA", out, problems, s)
}

// ckanYearFiles returns the links of a CKAN dataset's yearly CSV files (name ending in the year,
// "…_2026.csv" or "volpre2026.csv") from year on, oldest first, as paths on the portal's host.
func ckanYearFiles(b []byte, year int) ([]string, error) {
	var p struct {
		Success bool `json:"success"`
		Result  struct {
			Resources []struct {
				URL string `json:"url"`
			} `json:"resources"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("CKAN: %w", err)
	}
	byYear := map[int]string{}
	var years []int
	for _, r := range p.Result.Resources {
		m := yearCSV.FindStringSubmatch(r.URL)
		if m == nil {
			continue
		}
		y, _ := strconv.Atoi(m[1])
		if y < year {
			continue
		}
		u := r.URL
		if k := strings.Index(u, "/dataset/"); k >= 0 {
			u = u[k:] // keep the path only
		}
		if _, dup := byYear[y]; !dup {
			years = append(years, y)
		}
		byYear[y] = u
	}
	if len(years) == 0 {
		return nil, fmt.Errorf("CKAN: no yearly CSV since %d", year)
	}
	sort.Ints(years)
	out := make([]string, len(years))
	for i, y := range years {
		out[i] = byYear[y]
	}
	return out, nil
}

var yearCSV = regexp.MustCompile(`(?i)(?:^|[^0-9])((?:19|20)\d\d)\.csv$`)

var esFold = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ñ", "n", "Á", "a", "É", "e", "Í", "i", "Ó", "o", "Ú", "u", "Ñ", "n", " ", "_", "-", "_")

func esKey(s string) string {
	return esFold.Replace(strings.ToLower(strings.TrimSpace(strings.TrimPrefix(s, "\ufeff"))))
}

// latin1 turns ISO-8859-1 bytes into UTF-8 (older Chilean files are not UTF-8).
func latin1(b []byte) []byte {
	if utf8.Valid(b) {
		return b
	}
	var sb strings.Builder
	sb.Grow(len(b) + len(b)/8)
	for _, c := range b {
		sb.WriteRune(rune(c))
	}
	return []byte(sb.String())
}

// parseODEPA keeps one average wholesale price per market, product, variety, quality, unit and
// day, in Chilean pesos per commercial unit (box, kg, sack…).
func parseODEPA(b []byte, since time.Time) ([]Obs, error) {
	b = bytes.TrimPrefix(latin1(b), []byte("\ufeff"))
	line := b
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		line = b[:i]
	}
	r := csv.NewReader(bytes.NewReader(b))
	if bytes.Count(line, []byte(";")) > bytes.Count(line, []byte(",")) {
		r.Comma = ';'
	}
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("ODEPA CSV: %w", err)
	}
	col := map[string]int{}
	for i, h := range head {
		col[esKey(h)] = i
	}
	find := func(names ...string) int {
		for _, n := range names {
			if i, ok := col[n]; ok {
				return i
			}
		}
		return -1
	}
	ci := map[string]int{
		"date":    find("fecha", "fecha_inicio", "fecha_precio", "dia"),
		"market":  find("mercado", "nombre_mercado"),
		"product": find("producto", "nombre_producto"),
		"price":   find("precio_promedio", "precio_promedio_ponderado", "precio_ponderado", "precio_prom", "precio"),
		"unit":    find("unidad_de_comercializacion", "unidad_comercializacion", "unidad"),
	}
	for k, i := range ci {
		if i < 0 {
			return nil, fmt.Errorf("ODEPA CSV: no %s column (columns %v)", k, head)
		}
	}
	vi, qi := find("variedad_/_tipo", "variedad", "variedad/tipo", "tipo"), find("calidad")
	voli := find("volumen")
	from := since.UTC().Format("2006-01-02")
	// One market lists a product once per origin: keep the volume-weighted average.
	type key struct{ market, item, stage, unit, date string }
	type acc struct {
		sum, vol float64
		fao      int
	}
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
		get := func(i int) string {
			if i >= 0 && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		d, err := odepaDate(get(ci["date"]))
		if err != nil || d < from {
			continue
		}
		ps := get(ci["price"])
		if strings.Contains(ps, ",") { // Chilean style "12.500,5": dots group thousands
			ps = strings.ReplaceAll(strings.ReplaceAll(ps, ".", ""), ",", ".")
		}
		v, err := hundredths(ps)
		if err != nil || v <= 0 {
			continue
		}
		item := get(ci["product"])
		if x := get(vi); x != "" && !strings.EqualFold(x, "sin especificar") {
			item += " " + x
		}
		stage := "wholesale"
		if q := get(qi); q != "" {
			stage += " " + strings.ToLower(q)
		}
		w := 1.0
		if vs := strings.ReplaceAll(get(voli), ",", "."); vs != "" {
			if f, err := strconv.ParseFloat(vs, 64); err == nil && f > 0 {
				w = f
			}
		}
		k := key{get(ci["market"]), item, stage, strings.ToLower(get(ci["unit"])), d}
		a := agg[k]
		if a == nil {
			a = &acc{fao: faoOfES(get(ci["product"]))}
			agg[k] = a
			order = append(order, k)
		}
		a.sum += float64(v) * w
		a.vol += w
	}
	out := make([]Obs, 0, len(order))
	for _, k := range order {
		a := agg[k]
		out = append(out, Obs{Source: "cl-odepa", Country: "CL", Market: k.market, Commodity: "other", Item: k.item, Stage: k.stage,
			Unit: k.unit, Currency: "CLP", Freq: "D", Period: k.date, Value: int64(a.sum/a.vol + 0.5), FAO: a.fao})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("ODEPA CSV: no prices since %s", from)
	}
	return out, nil
}

// odepaDate reads 2026-12-11, 11-12-2026, 11/12/2026 or 2026-12-11T00:00:00.
func odepaDate(s string) (string, error) {
	if len(s) >= 10 && s[4] == '-' {
		return s[:10], nil
	}
	for _, f := range []string{"02-01-2006", "02/01/2006", "2/1/2006"} {
		if t, err := time.Parse(f, strings.Fields(s + " ")[0]); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("date %q", s)
}
