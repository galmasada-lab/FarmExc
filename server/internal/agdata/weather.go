package agdata

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Day is one day of weather. Temperatures are tenths of a degree C, rain tenths of a mm; a nil
// field means the source has no value for that day.
type Day struct {
	Date       string `json:"date"` // YYYY-MM-DD, local day (approximated from the longitude)
	TmaxDeciC  *int64 `json:"tmaxDeciC"`
	TminDeciC  *int64 `json:"tminDeciC"`
	RainDeciMM *int64 `json:"rainDeciMm"`
}

// Report is the body of GET /api/v1/agdata/weather.
type Report struct {
	Lat, Lon string `json:"-"`
	Position struct {
		Lat string `json:"lat"`
		Lon string `json:"lon"`
	} `json:"position"` // rounded to about 1 km
	Forecast        []Day    `json:"forecast"`        // MET Norway, up to 9 days
	AfricaForecast  []Day    `json:"africaForecast"`  // TomorrowNow, when on and in Africa
	Recent          []Day    `json:"recent"`          // NASA POWER, last 30 days with data
	Rain30dDeciMM   *int64   `json:"rain30dDeciMm"`   // observed rain, last 30 days
	Normal30dDeciMM *int64   `json:"normal30dDeciMm"` // long-term normal for the same days
	Signals         []Signal `json:"signals"`
	Attribution     []string `json:"attribution"`
	Problems        []string `json:"problems,omitempty"` // sources that failed this time
}

// Weather gathers the forecast, recent observations and risk signals for one position.
// A failing source is reported in Problems; ErrOff when outside data is off.
func (s *Service) Weather(ctx context.Context, c Coord) (Report, error) {
	var r Report
	if !s.Live() {
		return r, ErrOff
	}
	c = c.Rounded()
	r.Position.Lat, r.Position.Lon = c.Lat(), c.Lon()
	now := s.now().UTC()
	if v, err := s.memoize(ctx, "met:"+c.key(), func(ctx context.Context) (any, time.Time, error) {
		return s.metForecast(ctx, c, now)
	}); err != nil {
		r.Problems = append(r.Problems, "forecast (MET Norway): "+short(err))
	} else {
		r.Forecast = v.([]Day)
		r.Attribution = append(r.Attribution, attrMET)
	}
	if v, err := s.memoize(ctx, "nasa:"+c.key()+":"+now.Format("20060102"), func(ctx context.Context) (any, time.Time, error) {
		return s.nasaRecent(ctx, c, now)
	}); err != nil {
		r.Problems = append(r.Problems, "recent weather (NASA POWER): "+short(err))
	} else {
		rec := v.(recent)
		r.Recent, r.Rain30dDeciMM, r.Normal30dDeciMM = rec.Days, rec.Rain, rec.Normal
		r.Attribution = append(r.Attribution, attrNASA)
	}
	if s.cfg.TomorrowNowToken != "" && InAfrica(c) {
		if v, err := s.memoize(ctx, "tn:"+c.key()+":"+now.Format("2006010215"), func(ctx context.Context) (any, time.Time, error) {
			return s.tomorrowNow(ctx, c, now)
		}); err != nil {
			r.Problems = append(r.Problems, "Africa forecast (TomorrowNow): "+short(err))
		} else {
			r.AfricaForecast = v.([]Day)
			r.Attribution = append(r.Attribution, attrTN)
		}
	}
	if r.Forecast == nil && r.Recent == nil && r.AfricaForecast == nil {
		return r, errors.New("agdata: no weather source answered: " + strings.Join(r.Problems, "; "))
	}
	r.Signals = Signals(r)
	return r, nil
}

// InAfrica is a rough bounding box for the African continent (TomorrowNow coverage).
func InAfrica(c Coord) bool {
	return c.LatE4 >= -350000 && c.LatE4 <= 380000 && c.LonE4 >= -180000 && c.LonE4 <= 520000
}

func short(err error) string {
	s := err.Error()
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

// HTTPError is a source answering with a non-2xx status.
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("source answered %d: %s", e.Status, e.Body) }

// ErrBadResponse is an answer that cannot be read.
var ErrBadResponse = errors.New("agdata: unreadable response")

const maxBody = 8 << 20

// get fetches JSON into out (numbers kept as json.Number) and returns the response headers.
func (s *Service) do(ctx context.Context, req *http.Request, out any) (http.Header, error) {
	req = req.WithContext(ctx)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", s.cfg.UserAgent)
	resp, err := s.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b := strings.TrimSpace(string(body))
		if len(b) > 200 {
			b = b[:200]
		}
		return nil, &HTTPError{Status: resp.StatusCode, Body: b}
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	if err := d.Decode(out); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadResponse, err)
	}
	return resp.Header, nil
}

// localOffset approximates the local time zone from the longitude (15° an hour), so a forecast
// day is the farmer's day, not the UTC day.
func localOffset(c Coord) time.Duration {
	h := c.LonE4 / 150000
	if r := c.LonE4 % 150000; r >= 75000 {
		h++
	} else if r <= -75000 {
		h--
	}
	return time.Duration(h) * time.Hour
}

// ---- MET Norway ---------------------------------------------------------------------------

type metResponse struct {
	Properties struct {
		Timeseries []struct {
			Time time.Time `json:"time"`
			Data struct {
				Instant struct {
					Details struct {
						AirTemperature json.Number `json:"air_temperature"`
					} `json:"details"`
				} `json:"instant"`
				Next1 *struct {
					Details struct {
						Precip json.Number `json:"precipitation_amount"`
					} `json:"details"`
				} `json:"next_1_hours"`
				Next6 *struct {
					Details struct {
						Precip json.Number `json:"precipitation_amount"`
					} `json:"details"`
				} `json:"next_6_hours"`
			} `json:"data"`
		} `json:"timeseries"`
	} `json:"properties"`
}

func (s *Service) metForecast(ctx context.Context, c Coord, now time.Time) (any, time.Time, error) {
	q := url.Values{"lat": {c.Lat()}, "lon": {c.Lon()}}
	req, err := http.NewRequest(http.MethodGet, s.cfg.METURL+"/weatherapi/locationforecast/2.0/compact?"+q.Encode(), nil)
	if err != nil {
		return nil, time.Time{}, err
	}
	var m metResponse
	h, err := s.do(ctx, req, &m)
	if err != nil {
		return nil, time.Time{}, err
	}
	// MET Norway's terms: do not ask again before Expires. Keep at least 30 minutes, at most 6 h.
	exp := now.Add(time.Hour)
	if t, err := http.ParseTime(h.Get("Expires")); err == nil {
		exp = t
	}
	if exp.Before(now.Add(30 * time.Minute)) {
		exp = now.Add(30 * time.Minute)
	} else if exp.After(now.Add(6 * time.Hour)) {
		exp = now.Add(6 * time.Hour)
	}
	return metDays(m, localOffset(c)), exp, nil
}

// metDays folds the hourly (then 6-hourly) series into local days. Rain is counted once: an
// hourly amount where the series is hourly, a 6-hour amount where it is not, never both for the
// same hours.
func metDays(m metResponse, off time.Duration) []Day {
	type acc struct {
		tmax, tmin, rain int64
		hasT, hasR       bool
	}
	days := map[string]*acc{}
	var order []string
	var covered time.Time
	for _, ts := range m.Properties.Timeseries {
		d := ts.Time.Add(off).Format("2006-01-02")
		a := days[d]
		if a == nil {
			a = &acc{}
			days[d] = a
			order = append(order, d)
		}
		if t, ok := tenths(ts.Data.Instant.Details.AirTemperature); ok {
			if !a.hasT || t > a.tmax {
				a.tmax = t
			}
			if !a.hasT || t < a.tmin {
				a.tmin = t
			}
			a.hasT = true
		}
		if ts.Time.Before(covered) {
			continue
		}
		if ts.Data.Next1 != nil {
			if p, ok := tenths(ts.Data.Next1.Details.Precip); ok {
				a.rain += p
				a.hasR = true
				covered = ts.Time.Add(time.Hour)
			}
		} else if ts.Data.Next6 != nil {
			if p, ok := tenths(ts.Data.Next6.Details.Precip); ok {
				a.rain += p
				a.hasR = true
				covered = ts.Time.Add(6 * time.Hour)
			}
		}
	}
	out := make([]Day, 0, len(order))
	for _, d := range order {
		a := days[d]
		day := Day{Date: d}
		if a.hasT {
			day.TmaxDeciC, day.TminDeciC = ptr(a.tmax), ptr(a.tmin)
		}
		if a.hasR {
			day.RainDeciMM = ptr(a.rain)
		}
		out = append(out, day)
	}
	return out
}

// ---- NASA POWER ---------------------------------------------------------------------------

type recent struct {
	Days   []Day
	Rain   *int64 // sum over the days with data
	Normal *int64 // long-term normal for the same calendar days
}

type powerResponse struct {
	Properties struct {
		Parameter map[string]map[string]json.Number `json:"parameter"`
	} `json:"properties"`
}

// nasaRecent reads the last 30 days (POWER lags a few days) and the monthly rainfall normals.
func (s *Service) nasaRecent(ctx context.Context, c Coord, now time.Time) (any, time.Time, error) {
	end := now.AddDate(0, 0, -2)
	start := end.AddDate(0, 0, -29)
	q := url.Values{"parameters": {"T2M_MAX,T2M_MIN,PRECTOTCORR"}, "community": {"AG"}, "latitude": {c.Lat()},
		"longitude": {c.Lon()}, "start": {start.Format("20060102")}, "end": {end.Format("20060102")}, "format": {"JSON"}}
	req, err := http.NewRequest(http.MethodGet, s.cfg.NASAURL+"/api/temporal/daily/point?"+q.Encode(), nil)
	if err != nil {
		return nil, time.Time{}, err
	}
	var daily powerResponse
	if _, err := s.do(ctx, req, &daily); err != nil {
		return nil, time.Time{}, err
	}
	p := daily.Properties.Parameter
	var dates []string
	for k := range p["PRECTOTCORR"] {
		dates = append(dates, k)
	}
	for k := range p["T2M_MAX"] {
		if _, ok := p["PRECTOTCORR"][k]; !ok {
			dates = append(dates, k)
		}
	}
	sort.Strings(dates)
	rec := recent{}
	var rain int64
	var rainDays []time.Time
	for _, k := range dates {
		t, err := time.Parse("20060102", k)
		if err != nil {
			continue
		}
		d := Day{Date: t.Format("2006-01-02")}
		if v, ok := tenths(p["T2M_MAX"][k]); ok {
			d.TmaxDeciC = ptr(v)
		}
		if v, ok := tenths(p["T2M_MIN"][k]); ok {
			d.TminDeciC = ptr(v)
		}
		if v, ok := tenths(p["PRECTOTCORR"][k]); ok {
			d.RainDeciMM = ptr(v)
			rain += v
			rainDays = append(rainDays, t)
		}
		if d.TmaxDeciC != nil || d.TminDeciC != nil || d.RainDeciMM != nil {
			rec.Days = append(rec.Days, d)
		}
	}
	if len(rainDays) > 0 {
		rec.Rain = ptr(rain)
		// Climatology: mean mm/day for each month; the normal is the sum over the same days.
		cq := url.Values{"parameters": {"PRECTOTCORR"}, "community": {"AG"}, "latitude": {c.Lat()},
			"longitude": {c.Lon()}, "format": {"JSON"}}
		creq, err := http.NewRequest(http.MethodGet, s.cfg.NASAURL+"/api/temporal/climatology/point?"+cq.Encode(), nil)
		if err != nil {
			return nil, time.Time{}, err
		}
		var clim powerResponse
		if _, err := s.do(ctx, creq, &clim); err == nil {
			months := clim.Properties.Parameter["PRECTOTCORR"]
			var normal int64
			ok := true
			for _, t := range rainDays {
				v, has := tenths(months[strings.ToUpper(t.Month().String()[:3])])
				if !has {
					ok = false
					break
				}
				normal += v
			}
			if ok {
				rec.Normal = ptr(normal)
			}
		}
	}
	// Observations change once a day.
	return rec, now.Add(12 * time.Hour), nil
}

// ---- TomorrowNow GAP ----------------------------------------------------------------------

// tomorrowNow reads a point forecast from the GAP measurement API. The JSON answer lists rows
// with a "datetime" and a "values" object; the reader looks for those rows anywhere in the
// answer so it does not depend on the wrapper around them.
func (s *Service) tomorrowNow(ctx context.Context, c Coord, now time.Time) (any, time.Time, error) {
	q := url.Values{"lat": {c.Lat()}, "lon": {c.Lon()}, "attributes": {s.cfg.TomorrowNowAttrs},
		"start_date": {now.Format("2006-01-02")}, "end_date": {now.AddDate(0, 0, 13).Format("2006-01-02")},
		"product": {s.cfg.TomorrowNowProduct}, "output_type": {"json"}}
	req, err := http.NewRequest(http.MethodGet, s.cfg.TomorrowNowURL+"/measurement/?"+q.Encode(), nil)
	if err != nil {
		return nil, time.Time{}, err
	}
	req.Header.Set("Authorization", "Token "+s.cfg.TomorrowNowToken)
	var raw any
	if _, err := s.do(ctx, req, &raw); err != nil {
		return nil, time.Time{}, err
	}
	days := tnDays(raw)
	if len(days) == 0 {
		return nil, time.Time{}, fmt.Errorf("%w: no datetime/values rows", ErrBadResponse)
	}
	return days, now.Add(3 * time.Hour), nil
}

func tnDays(raw any) []Day {
	byDate := map[string]*Day{}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			dt, okDT := x["datetime"].(string)
			vals, okV := x["values"].(map[string]any)
			if okDT && okV && len(dt) >= 10 {
				date := dt[:10]
				d := byDate[date]
				if d == nil {
					d = &Day{Date: date}
					byDate[date] = d
				}
				for k, v := range vals {
					n, ok := v.(json.Number)
					if !ok {
						continue
					}
					t, ok := tenths(n)
					if !ok {
						continue
					}
					switch lk := strings.ToLower(k); {
					case strings.Contains(lk, "max") && strings.Contains(lk, "temp"):
						d.TmaxDeciC = ptr(t)
					case strings.Contains(lk, "min") && strings.Contains(lk, "temp"):
						d.TminDeciC = ptr(t)
					case strings.Contains(lk, "rain") || strings.Contains(lk, "precip"):
						d.RainDeciMM = ptr(t)
					}
				}
				return
			}
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(raw)
	out := make([]Day, 0, len(byDate))
	for _, d := range byDate {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}

// SignalsAt returns only the risk signals at c (rescue weather alerts).
func (s *Service) SignalsAt(ctx context.Context, c Coord) ([]Signal, error) {
	r, err := s.Weather(ctx, c)
	if err != nil {
		return nil, err
	}
	return r.Signals, nil
}
