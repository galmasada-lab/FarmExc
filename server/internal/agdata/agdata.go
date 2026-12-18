// Package agdata brings free outside agricultural data into FarmExc: weather forecasts and
// recent observations, weather risk signals for crops, field mapping from satellite imagery and
// the catalogue of open African-language data for the multilingual assistant.
//
// Sources (docs/agdata.md):
//   - MET Norway Locationforecast 2.0: 9-day global forecast. Free, no key, CC BY 4.0
//     (commercial use allowed with credit). Needs an identifying User-Agent; ≤20 requests/s;
//     answers are cached until their Expires time.
//   - NASA POWER: daily observed weather (last 30 days) and the long-term rainfall normal used
//     for the dry-season check. Free, no key, public NASA data.
//   - TomorrowNow GAP (Gates Foundation / FCDO / Google.org): forecasts for Africa. Free for
//     partners but needs an account token: OFF until FARMEXC_TOMORROWNOW_TOKEN is set.
//   - Google Agricultural Understanding (Earth AI land-use layer, ALU): field boundaries from
//     satellite imagery. Needs an allowlisted Google Cloud project and key: OFF until
//     FARMEXC_GOOGLE_ALU_KEY is set.
//   - Masakhane / WAXAL language datasets: a catalogue only (languages.go); nothing is fetched
//     at run time.
//
// Everything is OFF unless FARMEXC_OPEN_DATA=live (deploy/docker-compose.yml sets it). Tests
// use recorded fixtures in testdata/ and an httptest server; no test makes a network call.
//
// Privacy: a farmer's position is rounded to 2 decimals (about 1 km) before it leaves FarmExc.
// Numbers on the wire are integers (ARCHITECTURE.md D3): temperatures in tenths of a degree C,
// rain in tenths of a millimetre.
package agdata

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Config is read from the environment by FromEnv.
type Config struct {
	Live      bool   // FARMEXC_OPEN_DATA=live; without it nothing is fetched
	UserAgent string // FARMEXC_OPEN_DATA_USER_AGENT (MET Norway requires an identifying one)

	METURL  string // FARMEXC_METNO_URL, default https://api.met.no
	NASAURL string // FARMEXC_NASA_POWER_URL, default https://power.larc.nasa.gov

	TomorrowNowURL     string // FARMEXC_TOMORROWNOW_URL, default https://gap.tomorrownow.org/api/v1
	TomorrowNowToken   string // FARMEXC_TOMORROWNOW_TOKEN
	TomorrowNowProduct string // FARMEXC_TOMORROWNOW_PRODUCT, default nextgen_forecast
	TomorrowNowAttrs   string // FARMEXC_TOMORROWNOW_ATTRIBUTES

	ALUURL string // FARMEXC_GOOGLE_ALU_URL, default https://agriculturalunderstanding.googleapis.com
	ALUKey string // FARMEXC_GOOGLE_ALU_KEY
}

// FromEnv reads the configuration with get (os.Getenv in production).
func FromEnv(get func(string) string) Config {
	v := func(k, def string) string {
		if s := strings.TrimSpace(get(k)); s != "" {
			return s
		}
		return def
	}
	return Config{
		Live:               v("FARMEXC_OPEN_DATA", "") == "live",
		UserAgent:          v("FARMEXC_OPEN_DATA_USER_AGENT", "FarmExc/1.0 https://farmexc.com"),
		METURL:             strings.TrimRight(v("FARMEXC_METNO_URL", "https://api.met.no"), "/"),
		NASAURL:            strings.TrimRight(v("FARMEXC_NASA_POWER_URL", "https://power.larc.nasa.gov"), "/"),
		TomorrowNowURL:     strings.TrimRight(v("FARMEXC_TOMORROWNOW_URL", "https://gap.tomorrownow.org/api/v1"), "/"),
		TomorrowNowToken:   v("FARMEXC_TOMORROWNOW_TOKEN", ""),
		TomorrowNowProduct: v("FARMEXC_TOMORROWNOW_PRODUCT", "nextgen_forecast"),
		TomorrowNowAttrs:   v("FARMEXC_TOMORROWNOW_ATTRIBUTES", "max_temperature,min_temperature,total_rainfall"),
		ALUURL:             strings.TrimRight(v("FARMEXC_GOOGLE_ALU_URL", "https://agriculturalunderstanding.googleapis.com"), "/"),
		ALUKey:             v("FARMEXC_GOOGLE_ALU_KEY", ""),
	}
}

// ErrOff is returned when a source is not switched on.
var ErrOff = errors.New("agdata: source is off")

// Service answers weather and field questions from the sources that are on, with a cache.
type Service struct {
	cfg  Config
	hc   *http.Client
	now  func() time.Time
	sem  chan struct{} // bounds concurrent upstream calls
	mu   sync.Mutex
	memo map[string]cached
}

type cached struct {
	val     any
	err     error
	expires time.Time
}

// maxCache bounds the cache; when full, expired entries go, and if none expired, all go.
const maxCache = 4096

// New returns the service. hc and now may be nil.
func New(c Config, hc *http.Client, now func() time.Time) *Service {
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	if now == nil {
		now = time.Now
	}
	return &Service{cfg: c, hc: hc, now: now, sem: make(chan struct{}, 4), memo: map[string]cached{}}
}

// Live reports whether outside data is switched on.
func (s *Service) Live() bool { return s != nil && s.cfg.Live }

// memoize runs fetch once per key until the entry expires. Errors are remembered for a minute so
// a broken source is not hammered.
func (s *Service) memoize(ctx context.Context, key string, fetch func(context.Context) (any, time.Time, error)) (any, error) {
	now := s.now()
	s.mu.Lock()
	if e, ok := s.memo[key]; ok && now.Before(e.expires) {
		s.mu.Unlock()
		return e.val, e.err
	}
	s.mu.Unlock()
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	val, exp, err := fetch(ctx)
	<-s.sem
	if err != nil {
		exp = now.Add(time.Minute)
	}
	s.mu.Lock()
	if len(s.memo) >= maxCache {
		for k, e := range s.memo {
			if !now.Before(e.expires) {
				delete(s.memo, k)
			}
		}
		if len(s.memo) >= maxCache {
			s.memo = map[string]cached{}
		}
	}
	s.memo[key] = cached{val: val, err: err, expires: exp}
	s.mu.Unlock()
	return val, err
}

// Source describes one outside data source for GET /api/v1/agdata/sources.
type Source struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Provides    string `json:"provides"`
	On          bool   `json:"on"`
	Needs       string `json:"needs"` // what switching it on takes
	License     string `json:"license"`
	Attribution string `json:"attribution"`
	URL         string `json:"url"`
}

// Sources lists every source and whether it is on.
func (s *Service) Sources() []Source {
	live := s.Live()
	return []Source{
		{ID: "metno", Name: "MET Norway Locationforecast 2.0", Provides: "9-day weather forecast, worldwide",
			On: live, Needs: "nothing (free, no key)", License: "CC BY 4.0, commercial use allowed with credit",
			Attribution: attrMET, URL: "https://api.met.no/weatherapi/locationforecast/2.0/documentation"},
		{ID: "nasa-power", Name: "NASA POWER", Provides: "observed daily weather (last 30 days) and long-term rainfall normals, worldwide",
			On: live, Needs: "nothing (free, no key)", License: "NASA open data, no restrictions; credit requested",
			Attribution: attrNASA, URL: "https://power.larc.nasa.gov/docs/services/api/"},
		{ID: "tomorrownow", Name: "TomorrowNow Global Access Platform", Provides: "farm-level forecasts for Africa (Gates Foundation, FCDO, Google.org)",
			On: live && s.cfg.TomorrowNowToken != "", Needs: "a free partner account token from TomorrowNow (FARMEXC_TOMORROWNOW_TOKEN)",
			License: "per TomorrowNow partner terms", Attribution: attrTN, URL: "https://kartoza.github.io/tomorrownow_gap_documentation/"},
		{ID: "google-alu", Name: "Google Agricultural Understanding (Earth AI land-use layer)", Provides: "field boundaries and areas from satellite imagery (India, Indonesia, Malaysia, Vietnam; Kenya, Uganda, Ghana, Rwanda, Zambia, Nigeria in rollout)",
			On: live && s.cfg.ALUKey != "", Needs: "a Google Cloud project allowlisted by Google and an API key (FARMEXC_GOOGLE_ALU_KEY)",
			License: "per Google API terms", Attribution: attrALU, URL: "https://developers.google.com/agricultural-understanding"},
		{ID: "african-languages", Name: "Open African-language datasets (Masakhane, WAXAL)", Provides: fmt.Sprintf("speech and text data for %d African languages, for the multilingual assistant", len(Languages())),
			On: true, Needs: "nothing: a catalogue; datasets are downloaded when the assistant is trained", License: "per dataset (see /api/v1/agdata/languages)",
			Attribution: "Masakhane Research Foundation; Google Research WAXAL and partners", URL: "https://huggingface.co/masakhane"},
	}
}

const (
	attrMET  = "Weather forecast from MET Norway (api.met.no), CC BY 4.0"
	attrNASA = "Observed weather from the NASA Langley Research Center POWER Project"
	attrTN   = "Forecast from TomorrowNow Global Access Platform"
	attrALU  = "Field data from Google Agricultural Understanding"
)
