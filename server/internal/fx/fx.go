// Package fx keeps daily exchange rates so every price can be shown in the reader's own currency
// (farmers think in shillings per 90 kg bag, not dollars per tonne). Rates are integers: units of
// the currency per one US dollar, times one million (micro-units), so conversion needs no floats
// (ARCHITECTURE.md D3).
//
// Sources, both free and without keys: the European Central Bank's daily euro reference rates
// (official, about 30 currencies) and, for every other currency, the open access endpoint of
// ExchangeRate-API (open.er-api.com, daily, attribution required). An ECB rate wins where both
// have one. Rates are fetched only when FARMEXC_OPEN_DATA=live, like the other public data.
package fx

import (
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Micro is the scale of a rate: 1 USD = PerUSD[c] / Micro units of c.
const Micro = 1_000_000

// Attribution lines shown wherever converted prices appear.
const (
	ECBAttribution = "Euro foreign exchange reference rates, European Central Bank"
	ERAttribution  = "Rates By Exchange Rate API (https://www.exchangerate-api.com)"
)

// Rate is one currency's rate.
type Rate struct {
	Currency string `json:"currency"`
	Day      string `json:"day"`    // YYYY-MM-DD the publisher dated it
	PerUSD   int64  `json:"perUsd"` // units per USD × 1,000,000
	Source   string `json:"source"` // ecb | erapi | fixed
	Digits   int    `json:"digits"` // ISO 4217 minor-unit digits
}

// Rates is the newest rate per currency.
type Rates struct {
	Rates        map[string]Rate   `json:"rates"`
	Countries    map[string]string `json:"countries"` // ISO alpha-2 → currency
	Attributions []string          `json:"attributions"`
	Updated      string            `json:"updated,omitempty"` // newest day of any rate
}

// ErrUnknown is returned when a currency has no rate.
var ErrUnknown = errors.New("fx: no rate for currency")

// Config says where rates come from.
type Config struct {
	Live      bool
	UserAgent string
	ECBURL    string
	ERURL     string
}

// FromEnv reads FARMEXC_OPEN_DATA (live switches fetching on) and the two source URLs.
func FromEnv(get func(string) string) Config {
	v := func(k, def string) string {
		if s := strings.TrimSpace(get(k)); s != "" {
			return s
		}
		return def
	}
	return Config{
		Live:      v("FARMEXC_OPEN_DATA", "") == "live",
		UserAgent: v("FARMEXC_OPEN_DATA_USER_AGENT", "FarmExc/1.0 https://farmexc.com"),
		ECBURL:    v("FARMEXC_FX_ECB_URL", "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-daily.xml"),
		ERURL:     v("FARMEXC_FX_ERAPI_URL", "https://open.er-api.com/v6/latest/USD"),
	}
}

// Service fetches, stores and serves rates. With DB nil it keeps rates in memory (tests).
type Service struct {
	Cfg Config
	DB  *sql.DB
	HC  *http.Client
	Now func() time.Time
	Log *slog.Logger

	mu  sync.Mutex
	mem map[string]Rate
}

// New returns the service; hc, now and log may be nil.
func New(c Config, db *sql.DB, hc *http.Client, now func() time.Time, log *slog.Logger) *Service {
	if hc == nil {
		hc = &http.Client{Timeout: time.Minute}
	}
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{Cfg: c, DB: db, HC: hc, Now: now, Log: log}
}

const schema = `
CREATE TABLE IF NOT EXISTS fx_rates (
	currency      text   NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
	day           date   NOT NULL,
	per_usd_micro bigint NOT NULL CHECK (per_usd_micro > 0),
	source        text   NOT NULL,
	fetched_at    timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (currency, day)
);`

// Init creates the table.
func (s *Service) Init(ctx context.Context) error {
	if s.DB == nil {
		return nil
	}
	if _, err := s.DB.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("fx schema: %w", err)
	}
	return nil
}

// Latest returns the newest rate of every currency. USD is always present.
func (s *Service) Latest(ctx context.Context) (Rates, error) {
	out := Rates{Rates: map[string]Rate{}, Countries: Countries()}
	if s.DB == nil {
		s.mu.Lock()
		for k, v := range s.mem {
			out.Rates[k] = v
		}
		s.mu.Unlock()
	} else {
		rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT ON (currency) currency, to_char(day, 'YYYY-MM-DD'), per_usd_micro, source
			FROM fx_rates ORDER BY currency, day DESC`)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		for rows.Next() {
			var r Rate
			if err := rows.Scan(&r.Currency, &r.Day, &r.PerUSD, &r.Source); err != nil {
				return out, err
			}
			r.Digits = MinorDigits(r.Currency)
			out.Rates[r.Currency] = r
		}
		if err := rows.Err(); err != nil {
			return out, err
		}
	}
	usd := out.Rates["USD"]
	usd.Currency, usd.PerUSD, usd.Digits = "USD", Micro, 2
	if usd.Source == "" {
		usd.Source, usd.Day = "fixed", s.Now().UTC().Format("2006-01-02")
	}
	out.Rates["USD"] = usd
	srcs := map[string]bool{}
	for _, r := range out.Rates {
		srcs[r.Source] = true
		if r.Day > out.Updated && r.Source != "fixed" {
			out.Updated = r.Day
		}
	}
	if srcs["ecb"] {
		out.Attributions = append(out.Attributions, ECBAttribution)
	}
	if srcs["erapi"] {
		out.Attributions = append(out.Attributions, ERAttribution)
	}
	return out, nil
}

// Convert turns amount (minor units of from) into minor units of to, rounding half away from
// zero. Integer arithmetic only.
func (r Rates) Convert(amount int64, from, to string) (int64, error) {
	from, to = strings.ToUpper(from), strings.ToUpper(to)
	if from == to {
		return amount, nil
	}
	rf, ok := r.Rates[from]
	if !ok || rf.PerUSD <= 0 {
		return 0, fmt.Errorf("%w %s", ErrUnknown, from)
	}
	rt, ok := r.Rates[to]
	if !ok || rt.PerUSD <= 0 {
		return 0, fmt.Errorf("%w %s", ErrUnknown, to)
	}
	return ConvertWith(amount, MinorDigits(from), rf.PerUSD, MinorDigits(to), rt.PerUSD), nil
}

// ConvertWith converts amount minor units of a currency with fromDigits and fromPerUSD into one
// with toDigits and toPerUSD.
func ConvertWith(amount int64, fromDigits int, fromPerUSD int64, toDigits int, toPerUSD int64) int64 {
	num := new(big.Int).Mul(big.NewInt(amount), big.NewInt(toPerUSD))
	num.Mul(num, pow10(toDigits))
	den := new(big.Int).Mul(big.NewInt(fromPerUSD), pow10(fromDigits))
	return divRound(num, den)
}

func pow10(n int) *big.Int { return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil) }

func divRound(num, den *big.Int) int64 {
	neg := num.Sign()*den.Sign() < 0
	n, d := new(big.Int).Abs(num), new(big.Int).Abs(den)
	q, m := new(big.Int).QuoRem(n, d, new(big.Int))
	if m.Mul(m, big.NewInt(2)).Cmp(d) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if neg {
		q.Neg(q)
	}
	return q.Int64()
}

// parseMicro reads a positive decimal ("129.53", "1.0812") as an integer × 1,000,000.
func parseMicro(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("bad rate %q", s)
	}
	if strings.ContainsAny(s, "eE") { // exponent form: let big.Rat read it exactly
		r, ok := new(big.Rat).SetString(s)
		if !ok || r.Sign() <= 0 {
			return 0, fmt.Errorf("bad rate %q", s)
		}
		r.Mul(r, new(big.Rat).SetInt64(Micro))
		v := divRound(r.Num(), r.Denom())
		if v <= 0 {
			return 0, fmt.Errorf("rate %q too small", s)
		}
		return v, nil
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	for len(frac) < 7 {
		frac += "0"
	}
	r, ok := new(big.Int).SetString(whole+frac[:7], 10)
	if !ok {
		return 0, fmt.Errorf("bad rate %q", s)
	}
	v := divRound(r, big.NewInt(10))
	if v <= 0 {
		return 0, fmt.Errorf("rate %q too small", s)
	}
	return v, nil
}

func (s *Service) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.Cfg.UserAgent)
	resp, err := s.HC.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return b, nil
}

// ParseECB reads the ECB daily XML into rates per USD.
func ParseECB(b []byte) ([]Rate, error) {
	var doc struct {
		Cube struct {
			Cube []struct {
				Time  string `xml:"time,attr"`
				Rates []struct {
					Currency string `xml:"currency,attr"`
					Rate     string `xml:"rate,attr"`
				} `xml:"Cube"`
			} `xml:"Cube"`
		} `xml:"Cube"`
	}
	if err := xml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("ecb: %w", err)
	}
	if len(doc.Cube.Cube) == 0 {
		return nil, errors.New("ecb: no rates")
	}
	day := doc.Cube.Cube[0]
	perEUR := map[string]int64{"EUR": Micro}
	for _, r := range day.Rates {
		v, err := parseMicro(r.Rate)
		if err != nil {
			return nil, fmt.Errorf("ecb %s: %w", r.Currency, err)
		}
		perEUR[strings.ToUpper(r.Currency)] = v
	}
	usd, ok := perEUR["USD"]
	if !ok {
		return nil, errors.New("ecb: no USD rate")
	}
	var out []Rate
	for c, v := range perEUR {
		if c == "USD" {
			continue
		}
		// units of c per USD = (c per EUR) / (USD per EUR)
		per := divRound(new(big.Int).Mul(big.NewInt(v), big.NewInt(Micro)), big.NewInt(usd))
		out = append(out, Rate{Currency: c, Day: day.Time, PerUSD: per, Source: "ecb", Digits: MinorDigits(c)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Currency < out[j].Currency })
	return out, nil
}

// ParseERAPI reads open.er-api.com's latest/USD answer.
func ParseERAPI(b []byte) ([]Rate, error) {
	var doc struct {
		Result   string                 `json:"result"`
		Base     string                 `json:"base_code"`
		UnixTime int64                  `json:"time_last_update_unix"`
		Rates    map[string]json.Number `json:"rates"`
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	if err := d.Decode(&doc); err != nil {
		return nil, fmt.Errorf("erapi: %w", err)
	}
	if doc.Result != "success" || doc.Base != "USD" {
		return nil, fmt.Errorf("erapi: result %q base %q", doc.Result, doc.Base)
	}
	day := time.Unix(doc.UnixTime, 0).UTC().Format("2006-01-02")
	var out []Rate
	for c, n := range doc.Rates {
		c = strings.ToUpper(c)
		if len(c) != 3 || c == "USD" {
			continue
		}
		v, err := parseMicro(n.String())
		if err != nil {
			continue // a currency with a broken rate is skipped, the rest stand
		}
		out = append(out, Rate{Currency: c, Day: day, PerUSD: v, Source: "erapi", Digits: MinorDigits(c)})
	}
	if len(out) == 0 {
		return nil, errors.New("erapi: no rates")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Currency < out[j].Currency })
	return out, nil
}

// Sync fetches both sources and stores the rates; ECB wins where both have a currency. It
// fails only when both sources fail.
func (s *Service) Sync(ctx context.Context) (int, error) {
	var errs []string
	merged := map[string]Rate{}
	if b, err := s.get(ctx, s.Cfg.ERURL); err != nil {
		errs = append(errs, "erapi: "+err.Error())
	} else if rs, err := ParseERAPI(b); err != nil {
		errs = append(errs, err.Error())
	} else {
		for _, r := range rs {
			merged[r.Currency] = r
		}
	}
	if b, err := s.get(ctx, s.Cfg.ECBURL); err != nil {
		errs = append(errs, "ecb: "+err.Error())
	} else if rs, err := ParseECB(b); err != nil {
		errs = append(errs, err.Error())
	} else {
		for _, r := range rs {
			merged[r.Currency] = r
		}
	}
	if len(merged) == 0 {
		return 0, fmt.Errorf("fx: %s", strings.Join(errs, "; "))
	}
	if err := s.Put(ctx, merged); err != nil {
		return 0, err
	}
	if len(errs) > 0 {
		s.Log.Warn("fx sync partly failed", "err", strings.Join(errs, "; "))
	}
	return len(merged), nil
}

// Put stores rates (used by Sync and by tests).
func (s *Service) Put(ctx context.Context, rs map[string]Rate) error {
	if s.DB == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.mem == nil {
			s.mem = map[string]Rate{}
		}
		for k, v := range rs {
			v.Digits = MinorDigits(k)
			s.mem[k] = v
		}
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range rs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO fx_rates (currency, day, per_usd_micro, source) VALUES ($1, $2::date, $3, $4)
			ON CONFLICT (currency, day) DO UPDATE SET per_usd_micro = EXCLUDED.per_usd_micro, source = EXCLUDED.source, fetched_at = now()`,
			r.Currency, r.Day, r.PerUSD, r.Source); err != nil {
			return fmt.Errorf("fx store %s: %w", r.Currency, err)
		}
	}
	return tx.Commit()
}

// Run syncs once shortly after start and then every six hours (both sources publish daily).
func (s *Service) Run(stop <-chan struct{}) {
	if !s.Cfg.Live {
		return
	}
	t := time.NewTimer(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		n, err := s.Sync(ctx)
		cancel()
		if err != nil {
			s.Log.Warn("fx sync", "err", err)
			t.Reset(time.Hour)
			continue
		}
		s.Log.Info("fx sync", "currencies", n)
		t.Reset(6 * time.Hour)
	}
}
