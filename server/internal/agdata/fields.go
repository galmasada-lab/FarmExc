package agdata

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// Fields is the body of GET /api/v1/agdata/fields: what satellite mapping (Google Agricultural
// Understanding, the Earth AI land-use layer) sees in the ~1 km square around a position. It feeds
// supply estimates: cultivated area near a farmer or a region.
type Fields struct {
	Position struct {
		Lat string `json:"lat"`
		Lon string `json:"lon"`
	} `json:"position"`
	Available   bool         `json:"available"`
	Note        string       `json:"note,omitempty"`
	DataVersion string       `json:"dataVersion,omitempty"`
	FieldCount  int64        `json:"fieldCount"`
	FieldAreaM2 int64        `json:"fieldAreaM2"`
	ByType      []FieldClass `json:"byType"`
	Crops       []CropArea   `json:"crops"` // when the layer carries crop predictions
	CapturedAt  string       `json:"capturedAt,omitempty"`
	Attribution []string     `json:"attribution"`
}

// FieldClass is the count and area of one land-use type (field, trees, farm_pond, ...).
type FieldClass struct {
	Type   string `json:"type"`
	Count  int64  `json:"count"`
	AreaM2 int64  `json:"areaM2"`
}

// CropArea is the area whose most likely crop is Crop.
type CropArea struct {
	Crop   string `json:"crop"`
	Fields int64  `json:"fields"`
	AreaM2 int64  `json:"areaM2"`
}

// minConfidence drops polygons the model is unsure of (class_confidence below 0.5).
const minConfidence = 0.5

// Fields returns the field mapping around c. Without the Google key it answers Available=false
// with a note on how to switch it on (not an error: the page shows the note).
func (s *Service) Fields(ctx context.Context, c Coord) (Fields, error) {
	var f Fields
	c = c.Rounded()
	f.Position.Lat, f.Position.Lon = c.Lat(), c.Lon()
	if !s.Live() || s.cfg.ALUKey == "" {
		f.Note = "Field mapping is not switched on yet: it needs a Google Cloud project allowlisted for the Agricultural Understanding API."
		return f, nil
	}
	v, err := s.memoize(ctx, "alu:"+c.key(), func(ctx context.Context) (any, time.Time, error) {
		return s.aluLookup(ctx, c)
	})
	if err != nil {
		return f, err
	}
	got := v.(Fields)
	got.Position = f.Position
	return got, nil
}

func (s *Service) aluLookup(ctx context.Context, c Coord) (any, time.Time, error) {
	body := map[string]any{"locationSpecifier": map[string]any{"coordinates": map[string]any{
		"latitude": json.Number(c.Lat()), "longitude": json.Number(c.Lon())}}}
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, s.cfg.ALUURL+"/v1:lookupLandscape", bytes.NewReader(b))
	if err != nil {
		return nil, time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", s.cfg.ALUKey)
	var resp struct {
		Landscape struct {
			DataVersion json.RawMessage `json:"dataVersion"`
			GeoJSON     string          `json:"geojson"`
		} `json:"landscape"`
	}
	if _, err := s.do(ctx, req, &resp); err != nil {
		return nil, time.Time{}, err
	}
	f, err := summarizeLandscape(resp.Landscape.GeoJSON)
	if err != nil {
		return nil, time.Time{}, err
	}
	f.DataVersion = versionString(resp.Landscape.DataVersion)
	// Field maps change with new imagery, a few times a year.
	return f, s.now().Add(7 * 24 * time.Hour), nil
}

func versionString(raw json.RawMessage) string {
	var v struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &v) == nil && v.Version != "" {
		return v.Version
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	return ""
}

type aluFeature struct {
	Properties struct {
		Type       string      `json:"alu_type"`
		Area       json.Number `json:"area_sq_m"`
		Confidence json.Number `json:"class_confidence"`
		Captured   json.Number `json:"capture_timestamp_sec"`
		Monitoring []struct {
			Crop1 string      `json:"crop_1"`
			Conf1 json.Number `json:"conf_1"`
		} `json:"monitoring_prediction"`
	} `json:"properties"`
}

func summarizeLandscape(geo string) (Fields, error) {
	var f Fields
	f.Available = true
	f.Attribution = []string{attrALU}
	if geo == "" {
		f.Note = "No mapped fields here yet."
		return f, nil
	}
	var fc struct {
		Features []aluFeature `json:"features"`
	}
	d := json.NewDecoder(bytes.NewReader([]byte(geo)))
	d.UseNumber()
	if err := d.Decode(&fc); err != nil {
		return f, fmt.Errorf("%w: geojson: %v", ErrBadResponse, err)
	}
	types := map[string]*FieldClass{}
	crops := map[string]*CropArea{}
	var latest int64
	for _, ft := range fc.Features {
		p := ft.Properties
		if conf, err := strconv.ParseFloat(string(p.Confidence), 64); err == nil && conf < minConfidence {
			continue
		}
		area := int64(0)
		if a, err := strconv.ParseFloat(string(p.Area), 64); err == nil && a > 0 && !math.IsInf(a, 0) {
			area = int64(math.Round(a))
		}
		t := p.Type
		if t == "" {
			t = "unknown"
		}
		fcl := types[t]
		if fcl == nil {
			fcl = &FieldClass{Type: t}
			types[t] = fcl
		}
		fcl.Count++
		fcl.AreaM2 += area
		if t == "field" {
			f.FieldCount++
			f.FieldAreaM2 += area
			if len(p.Monitoring) > 0 && p.Monitoring[0].Crop1 != "" {
				m := p.Monitoring[len(p.Monitoring)-1] // latest season
				ca := crops[m.Crop1]
				if ca == nil {
					ca = &CropArea{Crop: m.Crop1}
					crops[m.Crop1] = ca
				}
				ca.Fields++
				ca.AreaM2 += area
			}
		}
		if ts, err := strconv.ParseInt(string(p.Captured), 10, 64); err == nil && ts > latest {
			latest = ts
		}
	}
	for _, v := range types {
		f.ByType = append(f.ByType, *v)
	}
	sort.Slice(f.ByType, func(i, j int) bool { return f.ByType[i].AreaM2 > f.ByType[j].AreaM2 })
	for _, v := range crops {
		f.Crops = append(f.Crops, *v)
	}
	sort.Slice(f.Crops, func(i, j int) bool { return f.Crops[i].AreaM2 > f.Crops[j].AreaM2 })
	if latest > 0 {
		f.CapturedAt = time.Unix(latest, 0).UTC().Format("2006-01-02")
	}
	return f, nil
}
