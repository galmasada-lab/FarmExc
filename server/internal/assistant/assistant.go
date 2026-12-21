// Package assistant is the farmer's question-answering assistant: a language model (Claude, via
// the Anthropic API) that answers free questions ("is now a good time to sell my maize?", "will
// it rain this week?") only from the data FarmExc already collects: official prices (package
// marketintel) and weather and crop-risk signals (package agdata). It reads that data through
// tools, so every number it quotes comes from our own tables, with the source named.
//
// It is off until an API key is set (FARMEXC_ANTHROPIC_KEY). Every answer is logged with its
// tokens and cost (table assistant_usage), and two caps keep spending bounded: a daily budget for
// the whole platform (FARMEXC_ASSISTANT_DAILY_USD) and a daily number of questions per farmer
// (FARMEXC_ASSISTANT_PER_FARMER). When a cap is reached, or the API fails, the caller falls back
// to the rule-based replies, so the farmer always gets an answer.
package assistant

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/galmasada-lab/farmexc/server/internal/agdata"
	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

// Errors the caller handles by falling back to the rule-based reply.
var (
	ErrOff        = errors.New("assistant: off (no API key)")
	ErrBudget     = errors.New("assistant: daily budget reached")
	ErrFarmerCap  = errors.New("assistant: farmer's daily question limit reached")
	ErrNoAnswer   = errors.New("assistant: no answer")
	ErrBadRequest = errors.New("assistant: empty question")
)

// DefaultModel answers when FARMEXC_ASSISTANT_MODEL is not set.
const DefaultModel = "claude-opus-5-5"

// Config is read from the environment.
type Config struct {
	Key          string // FARMEXC_ANTHROPIC_KEY; empty = off
	Model        string // FARMEXC_ASSISTANT_MODEL
	DailyNanoUSD int64  // FARMEXC_ASSISTANT_DAILY_USD (default 5), in billionths of a dollar
	PerFarmerDay int    // FARMEXC_ASSISTANT_PER_FARMER (default 20)
	BaseURL      string // FARMEXC_ANTHROPIC_BASE_URL, tests only
}

// FromEnv reads the configuration.
func FromEnv(get func(string) string) Config {
	c := Config{
		Key:          strings.TrimSpace(get("FARMEXC_ANTHROPIC_KEY")),
		Model:        strings.TrimSpace(get("FARMEXC_ASSISTANT_MODEL")),
		DailyNanoUSD: 5_000_000_000,
		PerFarmerDay: 20,
		BaseURL:      strings.TrimSpace(get("FARMEXC_ANTHROPIC_BASE_URL")),
	}
	if c.Model == "" {
		c.Model = DefaultModel
	}
	if v := strings.TrimSpace(get("FARMEXC_ASSISTANT_DAILY_USD")); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 {
			c.DailyNanoUSD = int64(f * 1e9)
		}
	}
	if v := strings.TrimSpace(get("FARMEXC_ASSISTANT_PER_FARMER")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			c.PerFarmerDay = n
		}
	}
	return c
}

// Prices is the official market data (package marketintel).
type Prices interface {
	Latest(ctx context.Context, f marketintel.Filter, limit int) ([]marketintel.Series, error)
	Commodities(ctx context.Context) ([]marketintel.Commodity, error)
}

// Weather is the forecast and crop-risk source (package agdata).
type Weather interface {
	Weather(ctx context.Context, c agdata.Coord) (agdata.Report, error)
}

// Service answers questions.
type Service struct {
	DB      *sql.DB
	Cfg     Config
	Prices  Prices  // optional
	Weather Weather // optional
	Now     func() time.Time
	Log     *slog.Logger

	client anthropic.Client
}

// New builds the service. Call Init before use.
func New(cfg Config, db *sql.DB, prices Prices, weather Weather, now func() time.Time, log *slog.Logger) *Service {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	s := &Service{DB: db, Cfg: cfg, Prices: prices, Weather: weather, Now: now, Log: log}
	if cfg.Key != "" {
		opts := []option.RequestOption{option.WithAPIKey(cfg.Key), option.WithRequestTimeout(45 * time.Second), option.WithMaxRetries(1)}
		if cfg.BaseURL != "" {
			opts = append(opts, option.WithBaseURL(cfg.BaseURL))
		}
		s.client = anthropic.NewClient(opts...)
	}
	return s
}

// Enabled reports whether a key is set.
func (s *Service) Enabled() bool { return s != nil && s.Cfg.Key != "" }

const schema = `
CREATE TABLE IF NOT EXISTS assistant_usage (
	id            bigserial PRIMARY KEY,
	at_ms         bigint NOT NULL,
	day           date   NOT NULL,
	account       text   NOT NULL,
	channel       text   NOT NULL DEFAULT '',
	model         text   NOT NULL,
	calls         int    NOT NULL DEFAULT 0,
	input_tokens  bigint NOT NULL DEFAULT 0,
	output_tokens bigint NOT NULL DEFAULT 0,
	cache_read    bigint NOT NULL DEFAULT 0,
	cache_write   bigint NOT NULL DEFAULT 0,
	cost_nusd     bigint NOT NULL DEFAULT 0,
	outcome       text   NOT NULL
);
CREATE INDEX IF NOT EXISTS assistant_usage_day ON assistant_usage (day, account);
`

// Init creates the usage table.
func (s *Service) Init(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, schema)
	return err
}
