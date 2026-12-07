package connect

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Maersk reads spot ocean offers from the Maersk Product Offers API (developer.maersk.com) with
// an OAuth2 client-credentials token. It only reads prices: booking stays simulated (D1). Spot
// prices are kept in memory for CacheFor and never stored (the API terms treat them as
// session-only).
type Maersk struct {
	BaseURL  string
	TokenURL string
	ClientID string // also sent as the Consumer-Key header
	Secret   string
	Brand    string // carrier brand SCAC, default MAEU
	HTTP     *http.Client
	Now      func() time.Time
	CacheFor time.Duration // default 15 minutes

	mu      sync.Mutex
	token   string
	expires time.Time
	cache   map[string]cached
}

type cached struct {
	at    time.Time
	lanes []logistics.Lane
}

// FortyFootKg is the cargo the connector prices per 40-foot container (matches the rate tables'
// 26 t load).
const FortyFootKg = 26000

func (m *Maersk) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Maersk) accessToken(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.token != "" && m.now().Before(m.expires) {
		return m.token, nil
	}
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", m.ClientID)
	form.Set("client_secret", m.Secret)
	req, err := http.NewRequest(http.MethodPost, m.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Consumer-Key", m.ClientID)
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := doJSON(ctx, m.HTTP, req, &tok); err != nil {
		return "", err
	}
	if tok.AccessToken == "" {
		return "", fmt.Errorf("%w: no access_token", ErrBadResponse)
	}
	life := time.Duration(tok.ExpiresIn) * time.Second
	if life <= time.Minute {
		life = 5 * time.Minute
	}
	m.token, m.expires = tok.AccessToken, m.now().Add(life-time.Minute)
	return m.token, nil
}

type maerskOffers struct {
	Offers []struct {
		OfferID string `json:"offerId"`
		Price   struct {
			Total struct {
				Amount   amount `json:"amount"`
				Currency string `json:"currency"`
			} `json:"total"`
		} `json:"price"`
		RouteSchedulesWithPrices []struct {
			RouteScheduleFull struct {
				TransitTime amount `json:"transitTime"` // days
			} `json:"routeScheduleFull"`
		} `json:"routeSchedulesWithPrices"`
	} `json:"offers"`
}

// Lanes implements logistics.LaneSource for ocean port pairs.
func (m *Maersk) Lanes(ctx context.Context, mode logistics.Mode, from, to string, reefer bool) ([]logistics.Lane, error) {
	if mode != logistics.Ocean || from == "" || to == "" {
		return nil, nil
	}
	key := fmt.Sprintf("%s>%s>%t", from, to, reefer)
	ttl := m.CacheFor
	if ttl == 0 {
		ttl = 15 * time.Minute
	}
	m.mu.Lock()
	if c, ok := m.cache[key]; ok && m.now().Sub(c.at) < ttl {
		m.mu.Unlock()
		return c.lanes, nil
	}
	m.mu.Unlock()

	tok, err := m.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	brand := m.Brand
	if brand == "" {
		brand = "MAEU"
	}
	equip := "40DRY"
	if reefer {
		equip = "40REF"
	}
	q := url.Values{}
	q.Set("containers", fmt.Sprintf("1x%sx%d", equip, FortyFootKg/1000))
	q.Set("originUnLocCode", from)
	q.Set("destinationUnLocCode", to)
	u := fmt.Sprintf("%s/offers/v2/offers/brand/%s/departuredate/%s?%s", strings.TrimRight(m.BaseURL, "/"),
		url.PathEscape(brand), m.now().UTC().Format("2006-01-02"), q.Encode())
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Consumer-Key", m.ClientID)
	var raw maerskOffers
	if err := doJSON(ctx, m.HTTP, req, &raw); err != nil {
		return nil, err
	}
	var lane logistics.Lane
	found := false
	for _, o := range raw.Offers {
		if o.Price.Total.Currency != "USD" {
			continue // other currencies are skipped rather than converted with a guessed rate
		}
		c, err := cents(string(o.Price.Total.Amount))
		if err != nil || c <= 0 {
			continue
		}
		var days int64
		for _, r := range o.RouteSchedulesWithPrices {
			d, err := cents(string(r.RouteScheduleFull.TransitTime))
			if err == nil && d > 0 && (days == 0 || d/100 < days) {
				days = d / 100
			}
		}
		if days <= 0 {
			continue
		}
		if !found {
			lane = logistics.Lane{Mode: logistics.Ocean, From: from, To: to, LoadKg: FortyFootKg, CentsLow: c,
				CentsHigh: c, TransitDays: days, Reefer: reefer, Source: "Maersk spot offer (live)"}
			found = true
			continue
		}
		lane.CentsLow = min(lane.CentsLow, c)
		lane.CentsHigh = max(lane.CentsHigh, c)
		lane.TransitDays = min(lane.TransitDays, days)
	}
	var out []logistics.Lane
	if found {
		out = []logistics.Lane{lane}
	}
	m.mu.Lock()
	if m.cache == nil {
		m.cache = map[string]cached{}
	}
	m.cache[key] = cached{at: m.now(), lanes: out}
	m.mu.Unlock()
	return out, nil
}
