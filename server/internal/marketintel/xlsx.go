package marketintel

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

// xlsxSheet reads one worksheet of an .xlsx file into rows of cell text. Only what the World
// Bank Pink Sheet needs: shared strings, inline strings and numbers; no formulas or styles.
func xlsxSheet(b []byte, name string) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, fmt.Errorf("xlsx: %w", err)
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	read := func(n string) ([]byte, error) {
		f, ok := files[n]
		if !ok {
			return nil, fmt.Errorf("xlsx: %s missing", n)
		}
		if f.UncompressedSize64 > 256<<20 {
			return nil, fmt.Errorf("xlsx: %s too large", n)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, 256<<20))
	}

	wb, err := read("xl/workbook.xml")
	if err != nil {
		return nil, err
	}
	var w struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal(wb, &w); err != nil {
		return nil, fmt.Errorf("xlsx workbook: %w", err)
	}
	rid := ""
	for _, s := range w.Sheets {
		if strings.EqualFold(strings.TrimSpace(s.Name), name) {
			rid = s.RID
		}
	}
	if rid == "" {
		return nil, fmt.Errorf("xlsx: no sheet %q", name)
	}
	relsb, err := read("xl/_rels/workbook.xml.rels")
	if err != nil {
		return nil, err
	}
	var rels struct {
		Rel []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := xml.Unmarshal(relsb, &rels); err != nil {
		return nil, fmt.Errorf("xlsx rels: %w", err)
	}
	target := ""
	for _, r := range rels.Rel {
		if r.ID == rid {
			target = r.Target
		}
	}
	if target == "" {
		return nil, fmt.Errorf("xlsx: sheet %q has no part", name)
	}
	if strings.HasPrefix(target, "/") {
		target = strings.TrimPrefix(target, "/")
	} else {
		target = path.Join("xl", target)
	}

	var shared []string
	if _, ok := files["xl/sharedStrings.xml"]; ok {
		sb, err := read("xl/sharedStrings.xml")
		if err != nil {
			return nil, err
		}
		var sst struct {
			SI []struct {
				T string `xml:"t"`
				R []struct {
					T string `xml:"t"`
				} `xml:"r"`
			} `xml:"si"`
		}
		if err := xml.Unmarshal(sb, &sst); err != nil {
			return nil, fmt.Errorf("xlsx strings: %w", err)
		}
		for _, si := range sst.SI {
			t := si.T
			for _, r := range si.R {
				t += r.T
			}
			shared = append(shared, t)
		}
	}

	sheet, err := read(target)
	if err != nil {
		return nil, err
	}
	var ws struct {
		Rows []struct {
			R     int `xml:"r,attr"`
			Cells []struct {
				Ref string `xml:"r,attr"`
				T   string `xml:"t,attr"`
				V   string `xml:"v"`
				IS  struct {
					T string `xml:"t"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(sheet, &ws); err != nil {
		return nil, fmt.Errorf("xlsx sheet: %w", err)
	}
	var out [][]string
	for _, r := range ws.Rows {
		for r.R > len(out)+1 { // keep row numbers: empty rows stay empty
			out = append(out, nil)
		}
		var row []string
		for i, c := range r.Cells {
			col := colIndex(c.Ref)
			if col < 0 {
				col = i
			}
			if col > 4096 {
				continue
			}
			for len(row) < col {
				row = append(row, "")
			}
			v := c.V
			switch c.T {
			case "s":
				if n, err := strconv.Atoi(v); err == nil && n >= 0 && n < len(shared) {
					v = shared[n]
				}
			case "inlineStr":
				v = c.IS.T
			}
			row = append(row, v)
		}
		out = append(out, row)
	}
	return out, nil
}

// colIndex turns "AB12" into 27 (zero-based column); -1 when there is no column.
func colIndex(ref string) int {
	n := 0
	i := 0
	for ; i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z'; i++ {
		n = n*26 + int(ref[i]-'A'+1)
	}
	if i == 0 {
		return -1
	}
	return n - 1
}
