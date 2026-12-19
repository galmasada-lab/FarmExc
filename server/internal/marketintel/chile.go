package marketintel

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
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
	files, err := odepaFiles(b, since.Year())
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

// odepaFiles returns the CSV links of the yearly files from year on, oldest first, rewritten to
// the configured host.
func odepaFiles(b []byte, year int) ([]string, error) {
	var p struct {
		Success bool `json:"success"`
		Result  struct {
			Resources []struct {
				URL    string `json:"url"`
				Format string `json:"format"`
			} `json:"resources"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("ODEPA: %w", err)
	}
	type file struct {
		year int
		url  string
	}
	var fs []file
	for _, r := range p.Result.Resources {
		u := r.URL
		i := strings.LastIndex(u, "_")
		j := strings.LastIndex(u, ".csv")
		if i < 0 || j < i {
			continue
		}
		y, err := strconv.Atoi(u[i+1 : j])
		if err != nil || y < year {
			continue
		}
		if k := strings.Index(u, "/dataset/"); k >= 0 {
			u = u[k:] // keep the path only
		}
		fs = append(fs, file{y, u})
	}
	if len(fs) == 0 {
		return nil, fmt.Errorf("ODEPA: no yearly CSV since %d", year)
	}
	for i := 1; i < len(fs); i++ { // few files: insertion sort by year
		for k := i; k > 0 && fs[k].year < fs[k-1].year; k-- {
			fs[k], fs[k-1] = fs[k-1], fs[k]
		}
	}
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.url
	}
	return out, nil
}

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
	b = latin1(b)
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
	vi, qi := find("variedad"), find("calidad")
	from := since.UTC().Format("2006-01-02")
	var out []Obs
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
		out = append(out, Obs{Source: "cl-odepa", Country: "CL", Market: get(ci["market"]), Commodity: "other", Item: item,
			Stage: stage, Unit: strings.ToLower(get(ci["unit"])), Currency: "CLP", Freq: "D", Period: d, Value: v,
			FAO: faoOfES(get(ci["product"]))})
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
