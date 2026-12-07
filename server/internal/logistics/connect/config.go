// Package connect holds the logistics partner connectors: DCSA Commercial Schedules and Track &
// Trace, the Maersk spot-offer API, an air-rate source, container tracking and reefer telemetry.
//
// Every connector is OFF by default. A connector runs only when FARMEXC_PARTNERS=live and its own
// keys are set (DEPLOYMENT.md Part C). Connectors only read (quotes, schedules, events): nothing
// is ever booked with a real carrier while the exchange runs in simulation (ARCHITECTURE.md D1).
// The tests run against recorded fixtures in testdata/ and an httptest server; no test makes a
// network call or needs a key.
package connect

import (
	"net/http"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Config is read from the environment by FromEnv.
type Config struct {
	Live bool // FARMEXC_PARTNERS=live; without it nothing below is used

	SchedulesURL string // FARMEXC_DCSA_SCHEDULES_URL, a carrier's DCSA Commercial Schedules base URL
	SchedulesKey string // FARMEXC_DCSA_SCHEDULES_KEY
	SchedulesHdr string // FARMEXC_DCSA_SCHEDULES_KEY_HEADER, header the key goes in (default API-Key)
	TnTURL       string // FARMEXC_DCSA_TNT_URL, a carrier's DCSA Track & Trace base URL
	TnTKey       string // FARMEXC_DCSA_TNT_KEY
	TnTHdr       string // FARMEXC_DCSA_TNT_KEY_HEADER (Maersk: Consumer-Key)

	MaerskClientID string // FARMEXC_MAERSK_CLIENT_ID, the Consumer Key of the spot-offers app
	MaerskSecret   string // FARMEXC_MAERSK_CLIENT_SECRET, optional: with it a Bearer token is sent too
	MaerskAPIURL   string // FARMEXC_MAERSK_API_URL, default https://api.maersk.com
	MaerskTokenURL string // FARMEXC_MAERSK_TOKEN_URL, default https://api.maersk.com/customer-identity/oauth/v2/access_token

	TrackingURL string // FARMEXC_TRACKING_URL, Terminal49 API, default https://api.terminal49.com/v2
	TrackingKey string // FARMEXC_TRACKING_KEY
}

// FromEnv reads the configuration with get (os.Getenv in production).
func FromEnv(get func(string) string) Config {
	v := func(k string) string { return strings.TrimSpace(get(k)) }
	c := Config{
		Live:           v("FARMEXC_PARTNERS") == "live",
		SchedulesURL:   v("FARMEXC_DCSA_SCHEDULES_URL"),
		SchedulesKey:   v("FARMEXC_DCSA_SCHEDULES_KEY"),
		SchedulesHdr:   v("FARMEXC_DCSA_SCHEDULES_KEY_HEADER"),
		TnTURL:         v("FARMEXC_DCSA_TNT_URL"),
		TnTKey:         v("FARMEXC_DCSA_TNT_KEY"),
		TnTHdr:         v("FARMEXC_DCSA_TNT_KEY_HEADER"),
		MaerskClientID: v("FARMEXC_MAERSK_CLIENT_ID"),
		MaerskSecret:   v("FARMEXC_MAERSK_CLIENT_SECRET"),
		MaerskAPIURL:   v("FARMEXC_MAERSK_API_URL"),
		MaerskTokenURL: v("FARMEXC_MAERSK_TOKEN_URL"),
		TrackingURL:    v("FARMEXC_TRACKING_URL"),
		TrackingKey:    v("FARMEXC_TRACKING_KEY"),
	}
	if c.MaerskAPIURL == "" {
		c.MaerskAPIURL = "https://api.maersk.com"
	}
	if c.MaerskTokenURL == "" {
		c.MaerskTokenURL = "https://api.maersk.com/customer-identity/oauth/v2/access_token"
	}
	if c.TrackingURL == "" {
		c.TrackingURL = "https://api.terminal49.com/v2"
	}
	return c
}

// Set is the connectors that the configuration turns on. Nil fields are off.
type Set struct {
	Schedules *Schedules
	TnT       *TnT
	Maersk    *Maersk
	Tracking  *Tracking
}

// Build returns the connectors that are on. With Live false it returns an empty Set.
func Build(c Config, hc *http.Client, now func() time.Time) Set {
	var s Set
	if !c.Live {
		return s
	}
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	if c.SchedulesURL != "" {
		s.Schedules = &Schedules{BaseURL: c.SchedulesURL, Key: c.SchedulesKey, KeyHeader: c.SchedulesHdr, HTTP: hc}
	}
	if c.TnTURL != "" {
		s.TnT = &TnT{BaseURL: c.TnTURL, Key: c.TnTKey, KeyHeader: c.TnTHdr, HTTP: hc}
	}
	if c.MaerskClientID != "" {
		s.Maersk = &Maersk{BaseURL: c.MaerskAPIURL, TokenURL: c.MaerskTokenURL, ClientID: c.MaerskClientID,
			Secret: c.MaerskSecret, HTTP: hc, Now: now}
	}
	if c.TrackingKey != "" {
		s.Tracking = &Tracking{BaseURL: c.TrackingURL, Key: c.TrackingKey, HTTP: hc}
	}
	return s
}

// Lanes returns the live lane sources in the set, for logistics.Tables.Live.
func (s Set) Lanes() []logistics.LaneSource {
	var out []logistics.LaneSource
	if s.Maersk != nil {
		out = append(out, s.Maersk)
	}
	return out
}

// Trackers returns the event sources in the set, DCSA first.
func (s Set) Trackers() []Tracker {
	var out []Tracker
	if s.TnT != nil {
		out = append(out, s.TnT)
	}
	if s.Tracking != nil {
		out = append(out, s.Tracking)
	}
	return out
}
