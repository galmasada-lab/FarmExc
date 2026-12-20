package marketintel

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// ---- Statistics Canada: farm product prices (table 32-10-0077-01) --------------------------
//
// Monthly prices farmers receive for crops and livestock, per province and for Canada, since
// 1985. The Web Data Service names the current zip of the whole table; inside it the CSV has
// REF_DATE (YYYY-MM), GEO, "Farm products", UOM ("Dollars per metric tonne") and VALUE.

const statcanTable = "32100077"

func fetchStatCan(ctx context.Context, s *Service, since time.Time) ([]Obs, error) {
	b, err := s.get(ctx, s.Cfg.StatCanURL+"/t1/wds/rest/getFullTableDownloadCSV/"+statcanTable+"/en", nil, 1<<20)
	if err != nil {
		return nil, err
	}
	var w struct {
		Status string `json:"status"`
		Object string `json:"object"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return nil, fmt.Errorf("StatCan: %w", err)
	}
	if !strings.EqualFold(w.Status, "SUCCESS") || w.Object == "" {
		return nil, fmt.Errorf("StatCan: no download link (status %q)", w.Status)
	}
	// Only the file name: the download goes to the configured host.
	file := w.Object[strings.LastIndex(w.Object, "/")+1:]
	z, err := s.get(ctx, s.Cfg.StatCanURL+"/n1/tbl/csv/"+file, nil, 200<<20)
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(z), int64(len(z)))
	if err != nil {
		return nil, fmt.Errorf("StatCan zip: %w", err)
	}
	for _, f := range zr.File {
		if f.Name != statcanTable+".csv" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("StatCan zip: %w", err)
		}
		defer rc.Close()
		return parseStatCan(rc, since)
	}
	return nil, fmt.Errorf("StatCan zip: no %s.csv", statcanTable)
}

// parseStatCan keeps every province and the Canada figure (GEO) from since on.
func parseStatCan(rd io.Reader, since time.Time) ([]Obs, error) {
	br := bufio.NewReader(rd)
	if b, err := br.Peek(3); err == nil && string(b) == "\ufeff" {
		br.Discard(3) //nolint:errcheck // just peeked
	}
	r := csv.NewReader(br)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("StatCan CSV: %w", err)
	}
	col := index(head)
	for _, k := range []string{"ref_date", "geo", "farm products", "uom", "value"} {
		if _, ok := col[k]; !ok {
			return nil, fmt.Errorf("StatCan CSV: no %q column (columns %v)", k, head)
		}
	}
	from := since.UTC().Format("2006-01")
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
		d := get("ref_date")
		if len(d) < 7 || d[:7] < from {
			continue
		}
		v, err := hundredths(get("value"))
		if err != nil || v <= 0 {
			continue
		}
		item := get("farm products")
		if i := strings.LastIndex(item, " ["); i > 0 {
			item = item[:i] // "Wheat (except durum) [1121111]" → "Wheat (except durum)"
		}
		unit := strings.ToLower(strings.TrimPrefix(get("uom"), "Dollars per "))
		unit = strings.ReplaceAll(unit, "metric tonne", "t")
		out = append(out, Obs{Source: "ca-statcan", Country: "CA", Market: get("geo"), Commodity: classify(item), Item: item,
			Stage: "producer", Unit: unit, Currency: "CAD", Freq: "M", Period: d[:7] + "-01", Value: v})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("StatCan CSV: no prices since %s", from)
	}
	return out, nil
}
