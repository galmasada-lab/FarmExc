package connect

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// Maersk reads spot ocean offers from the Maersk Product Offers API
// (GET {base}/offers/v2/offers/brand/{scac}/departuredate/{date}). Access is by onboarding with
// Maersk, which issues a Consumer Key (sent as Consumer-Key); when a secret is issued too, an
// OAuth2 client-credentials token is sent as well. It only reads prices: booking stays simulated
// (D1). Spot prices are kept in memory for CacheFor and never stored.
type Maersk struct {
	BaseURL  string
	TokenURL string
	ClientID string // the Consumer Key
	Secret   string // optional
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
			Total    total  `json:"total"`
			Currency string `json:"currency"`
		} `json:"price"`
		RouteSchedulesWithPrices []struct {
			RouteScheduleFull struct {
				TransitTime amount `json:"transitTime"` // minutes (published example "37980")
			} `json:"routeScheduleFull"`
		} `json:"routeSchedulesWithPrices"`
	} `json:"offers"`
}

// total is price.total: a bare number (published example) or {amount, currency}.
type total struct {
	Amount   amount
	Currency string
}

func (t *total) UnmarshalJSON(b []byte) error {
	var obj struct {
		Amount   amount `json:"amount"`
		Currency string `json:"currency"`
	}
	if len(b) > 0 && b[0] == '{' {
		if err := json.Unmarshal(b, &obj); err != nil {
			return err
		}
		t.Amount, t.Currency = obj.Amount, obj.Currency
		return nil
	}
	return json.Unmarshal(b, &t.Amount)
}

// transitDays reads a transit time in minutes, rounded up to whole days.
func transitDays(a amount) int64 {
	c, err := cents(string(a))
	if err != nil || c <= 0 {
		return 0
	}
	mins := (c + 99) / 100
	return (mins + 24*60 - 1) / (24 * 60)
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

	var tok string
	if m.Secret != "" {
		var err error
		if tok, err = m.accessToken(ctx); err != nil {
			return nil, err
		}
	}
	brand := m.Brand
	if brand == "" {
		brand = "MAEU"
	}
	equip := "40DRY"
	if reefer {
		equip = "40REEF"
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
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	req.Header.Set("Consumer-Key", m.ClientID)
	var raw maerskOffers
	if err := doJSON(ctx, m.HTTP, req, &raw); err != nil {
		return nil, err
	}
	var lane logistics.Lane
	found := false
	for _, o := range raw.Offers {
		cur := o.Price.Total.Currency
		if cur == "" {
			cur = o.Price.Currency
		}
		if cur != "USD" {
			continue // other or unstated currencies are skipped, never converted with a guessed rate
		}
		c, err := cents(string(o.Price.Total.Amount))
		if err != nil || c <= 0 {
			continue
		}
		var days int64
		for _, r := range o.RouteSchedulesWithPrices {
			if d := transitDays(r.RouteScheduleFull.TransitTime); d > 0 && (days == 0 || d < days) {
				days = d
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
