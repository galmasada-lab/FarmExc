// Package marketintel brings official agricultural market data into FarmExc and keeps it: world
// reference prices, local market prices, crop condition and world supply. Everything fetched is
// stored in ref_observations, so FarmExc builds its own history even from sources that only
// publish the current day. Research and licences: docs/official-data-sources.md.
//
// Sources that need no key (on with FARMEXC_OPEN_DATA=live):
//   - European Commission Agri-food Data Portal: weekly cereal prices per member state and port.
//   - WFP VAM market prices via HDX: monthly local prices in food-insecure countries (CC BY-IGO).
//   - FAO Food Price Index: monthly world index since 1990 (FAO terms, CC BY 4.0 based).
//   - World Bank Pink Sheet: monthly world commodity prices since 1960 (CC BY 4.0).
//   - FAOSTAT production and producer prices: yearly, every country, about 300 products
//     (CC BY 4.0), kept in ref_fao (faostat.go) for the product pages.
//
// Sources that need a free key (owner signs up; keys via `sudo farmexc-set-keys`):
//   - USDA NASS Quick Stats (FARMEXC_USDA_NASS_KEY): weekly US crop condition.
//   - USDA FAS PSD (FARMEXC_USDA_FAS_KEY, an api.data.gov key): world production and stocks.
//   - India Agmarknet via data.gov.in (FARMEXC_DATA_GOV_IN_KEY): daily mandi prices.
//   - USDA AMS My Market News (FARMEXC_USDA_MMN_KEY): daily US cash grain, cattle and produce prices.
//   - KAMIS, South Korea (FARMEXC_KAMIS_KEY + FARMEXC_KAMIS_ID): daily wholesale and retail prices.
//
// Values are integers in hundredths of the unit (ARCHITECTURE.md D3). Tests use recorded
// fixtures in testdata/ and an httptest server; no test makes a network call.
package marketintel

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	neturl "net/url"
	"strings"
	"time"
)

//go:embed schema.sql
var schema string

// Config is read from the environment by FromEnv.
type Config struct {
	Live      bool   // FARMEXC_OPEN_DATA=live
	UserAgent string // FARMEXC_OPEN_DATA_USER_AGENT

	EUURL      string // FARMEXC_EU_AGRIFOOD_URL, default https://api.tech.ec.europa.eu/agrifood
	HDXURL     string // FARMEXC_HDX_URL, default https://data.humdata.org
	FAOURL     string // FARMEXC_FAO_FFPI_URL, the FAO Food Price Index CSV
	WBPage     string // FARMEXC_WB_COMMODITY_PAGE, the page that links the Pink Sheet file
	NASSURL    string // FARMEXC_USDA_NASS_URL, default https://quickstats.nass.usda.gov
	FASURL     string // FARMEXC_USDA_FAS_URL, default https://api.fas.usda.gov
	INURL      string // FARMEXC_DATA_GOV_IN_URL, default https://api.data.gov.in
	MMNURL     string // FARMEXC_USDA_MMN_URL, default https://marsapi.ams.usda.gov
	FAOSTATURL string // FARMEXC_FAOSTAT_URL, the FAOSTAT bulk download folder
	TWURL      string // FARMEXC_TW_MOA_URL, Taiwan Ministry of Agriculture open data
	MYURL      string // FARMEXC_MY_PRICECATCHER_URL, Malaysia PriceCatcher files
	HKURL      string // FARMEXC_HK_AFCD_URL, Hong Kong AFCD wholesale prices CSV
	IzmirURL   string // FARMEXC_IZMIR_URL, Izmir open API
	UKPage     string // FARMEXC_UK_DEFRA_URL, GOV.UK content API of the DEFRA price page
	KAMISURL   string // FARMEXC_KAMIS_URL, default https://www.kamis.or.kr
	StatCanURL string // FARMEXC_STATCAN_URL, default https://www150.statcan.gc.ca
	ODEPAURL   string // FARMEXC_ODEPA_URL, default https://datos.odepa.gob.cl
	MadridURL  string // FARMEXC_MADRID_URL, default https://datos.madrid.es (Mercamadrid)
	AWPURL     string // FARMEXC_AWP_URL, default https://api.agriculturalwholesaleprices.com (cross-check only)

	NASSKey  string // FARMEXC_USDA_NASS_KEY
	FASKey   string // FARMEXC_USDA_FAS_KEY
	INKey    string // FARMEXC_DATA_GOV_IN_KEY
	MMNKey   string // FARMEXC_USDA_MMN_KEY (My Market News profile API key)
	KAMISKey string // FARMEXC_KAMIS_KEY (KAMIS Open API p_cert_key)
	KAMISID  string // FARMEXC_KAMIS_ID (the KAMIS member id the key was issued to, p_cert_id)
	AWPKey   string // FARMEXC_AWP_KEY, a free agriculturalwholesaleprices.com key, used only to cross-check

	MMNReports []string // FARMEXC_USDA_MMN_REPORTS, report slug ids

	EUStates     []string // FARMEXC_EU_STATES, member states for EU prices
	WFPCountries []string // FARMEXC_WFP_COUNTRIES, ISO3 codes for WFP prices
}

// Default lists: every EU member state, and every country WFP publishes market prices for.
var (
	defaultEU = []string{"AT", "BE", "BG", "CY", "CZ", "DE", "DK", "EE", "ES", "FI", "FR", "GR", "HR", "HU", "IE", "IT", "LT", "LU",
		"LV", "MT", "NL", "PL", "PT", "RO", "SE", "SI", "SK"} // all 27 member states
	defaultWFP = allWFP()
)

// FromEnv reads the configuration with get (os.Getenv in production).
func FromEnv(get func(string) string) Config {
	v := func(k, def string) string {
		if s := strings.TrimSpace(get(k)); s != "" {
			return s
		}
		return def
	}
	list := func(k string, def []string) []string {
		s := v(k, "")
		if s == "" {
			return def
		}
		var out []string
		for _, p := range strings.Split(s, ",") {
			if p = strings.ToUpper(strings.TrimSpace(p)); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	trim := func(s string) string { return strings.TrimRight(s, "/") }
	return Config{
		Live:         v("FARMEXC_OPEN_DATA", "") == "live",
		UserAgent:    v("FARMEXC_OPEN_DATA_USER_AGENT", "FarmExc/1.0 https://farmexc.com"),
		EUURL:        trim(v("FARMEXC_EU_AGRIFOOD_URL", "https://api.tech.ec.europa.eu/agrifood")),
		HDXURL:       trim(v("FARMEXC_HDX_URL", "https://data.humdata.org")),
		FAOURL:       v("FARMEXC_FAO_FFPI_URL", "https://www.fao.org/media/docs/worldfoodsituationlibraries/wfs-library/food_price_indices_data.csv"),
		WBPage:       v("FARMEXC_WB_COMMODITY_PAGE", "https://www.worldbank.org/en/research/commodity-markets"),
		NASSURL:      trim(v("FARMEXC_USDA_NASS_URL", "https://quickstats.nass.usda.gov")),
		FASURL:       trim(v("FARMEXC_USDA_FAS_URL", "https://api.fas.usda.gov")),
		INURL:        trim(v("FARMEXC_DATA_GOV_IN_URL", "https://api.data.gov.in")),
		MMNURL:       trim(v("FARMEXC_USDA_MMN_URL", "https://marsapi.ams.usda.gov")),
		FAOSTATURL:   trim(v("FARMEXC_FAOSTAT_URL", "https://bulks-faostat.fao.org/production")),
		TWURL:        trim(v("FARMEXC_TW_MOA_URL", "https://data.moa.gov.tw")),
		MYURL:        trim(v("FARMEXC_MY_PRICECATCHER_URL", "https://storage.data.gov.my/pricecatcher")),
		HKURL:        v("FARMEXC_HK_AFCD_URL", "https://www.afcd.gov.hk/english/agriculture/agr_fresh/files/Wholesale_Prices.csv"),
		IzmirURL:     trim(v("FARMEXC_IZMIR_URL", "https://openapi.izmir.bel.tr")),
		UKPage:       v("FARMEXC_UK_DEFRA_URL", "https://www.gov.uk/api/content/government/statistical-data-sets/wholesale-fruit-and-vegetable-prices-weekly-average"),
		KAMISURL:     trim(v("FARMEXC_KAMIS_URL", "https://www.kamis.or.kr")),
		StatCanURL:   trim(v("FARMEXC_STATCAN_URL", "https://www150.statcan.gc.ca")),
		ODEPAURL:     trim(v("FARMEXC_ODEPA_URL", "https://datos.odepa.gob.cl")),
		MadridURL:    trim(v("FARMEXC_MADRID_URL", "https://datos.madrid.es")),
		AWPURL:       trim(v("FARMEXC_AWP_URL", "https://api.agriculturalwholesaleprices.com")),
		AWPKey:       v("FARMEXC_AWP_KEY", ""),
		MMNKey:       v("FARMEXC_USDA_MMN_KEY", ""),
		KAMISKey:     v("FARMEXC_KAMIS_KEY", ""),
		KAMISID:      v("FARMEXC_KAMIS_ID", ""),
		MMNReports:   list("FARMEXC_USDA_MMN_REPORTS", nil),
		NASSKey:      v("FARMEXC_USDA_NASS_KEY", ""),
		FASKey:       v("FARMEXC_USDA_FAS_KEY", ""),
		INKey:        v("FARMEXC_DATA_GOV_IN_KEY", ""),
		EUStates:     list("FARMEXC_EU_STATES", defaultEU),
		WFPCountries: wfpList(list("FARMEXC_WFP_COUNTRIES", defaultWFP)),
	}
}

// Obs is one observation of one official series.
type Obs struct {
	Source    string `json:"source"`
	Country   string `json:"country"`
	Market    string `json:"market,omitempty"`
	Commodity string `json:"commodity"`
	Item      string `json:"item"`
	Stage     string `json:"stage,omitempty"`
	Unit      string `json:"unit"`
	Currency  string `json:"currency,omitempty"`
	Freq      string `json:"freq"`
	Period    string `json:"period"`        // YYYY-MM-DD (first day of the month for monthly data)
	Value     int64  `json:"value"`         // hundredths of the unit
	FAO       int    `json:"fao,omitempty"` // FAOSTAT item code of the product page, 0 when none
}

// ErrOff is returned when a source is not switched on.
var ErrOff = errors.New("marketintel: source is off")

// Service fetches, stores and serves official market data.
type Service struct {
	Cfg Config
	DB  *sql.DB
	HC  *http.Client
	Now func() time.Time
	Log *slog.Logger
}

// New returns the service; hc, now and log may be nil.
func New(c Config, db *sql.DB, hc *http.Client, now func() time.Time, log *slog.Logger) *Service {
	if hc == nil {
		hc = &http.Client{Timeout: 2 * time.Minute}
	}
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{Cfg: c, DB: db, HC: hc, Now: now, Log: log}
}

// Live reports whether outside data is switched on.
func (s *Service) Live() bool { return s != nil && s.Cfg.Live }

// Init creates the tables.
func (s *Service) Init(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("marketintel schema: %w", err)
	}
	return nil
}

// get fetches url with the identifying User-Agent and returns the body (at most max bytes).
func (s *Service) get(ctx context.Context, url string, hdr map[string]string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.Cfg.UserAgent)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := s.HC.Do(req)
	if err != nil {
		var ue *neturl.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL may carry a key: never log it
		}
		return nil, fmt.Errorf("%s: %w", hostOf(url), err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, hostOf(url))
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("answer from %s is larger than %d bytes", hostOf(url), max)
	}
	return b, nil
}

func hostOf(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	if i := strings.IndexAny(u, "/?"); i >= 0 {
		return u[:i]
	}
	return u
}
