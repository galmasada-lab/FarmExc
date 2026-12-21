package assistant

import "context"

// price is a model's list price in thousandths of a dollar per million tokens, so that
// tokens x price = cost in billionths of a dollar (nano-USD).
type price struct{ in, out, cacheRead, cacheWrite int64 }

// prices are Anthropic's first-party list prices (checked 21 Dec 2026). Cache writes are the
// 5-minute rate (1.25 x input); cache reads 0.1 x input (0.05 x on Opus 5.5 and Sonnet 5.5).
// An unknown model is charged at the most expensive known rate, so the budget errs on the safe side.
var prices = map[string]price{
	"claude-haiku-5-5":  {in: 100, out: 500, cacheRead: 10, cacheWrite: 125},
	"claude-sonnet-5-5": {in: 2_000, out: 10_000, cacheRead: 100, cacheWrite: 2_500},
	"claude-opus-5-5":   {in: 4_000, out: 20_000, cacheRead: 200, cacheWrite: 5_000},
}

var unknownPrice = price{in: 10_000, out: 50_000, cacheRead: 1_000, cacheWrite: 12_500}

func priceOf(model string) price {
	if p, ok := prices[model]; ok {
		return p
	}
	return unknownPrice
}

// Usage is the token count of one answer (all its API calls together).
type Usage struct {
	Calls        int   `json:"calls"`
	InputTokens  int64 `json:"inputTokens"`
	OutputTokens int64 `json:"outputTokens"`
	CacheRead    int64 `json:"cacheRead"`
	CacheWrite   int64 `json:"cacheWrite"`
}

// CostNanoUSD is what the usage costs on model, in billionths of a dollar.
func (u Usage) CostNanoUSD(model string) int64 {
	p := priceOf(model)
	return u.InputTokens*p.in + u.OutputTokens*p.out + u.CacheRead*p.cacheRead + u.CacheWrite*p.cacheWrite
}

func (s *Service) day() string { return s.Now().UTC().Format("2006-01-02") }

// spentToday is the platform's spend today (UTC), in nano-USD.
func (s *Service) spentToday(ctx context.Context) (int64, error) {
	var n int64
	err := s.DB.QueryRowContext(ctx, `SELECT coalesce(sum(cost_nusd), 0) FROM assistant_usage WHERE day = $1::date`, s.day()).Scan(&n)
	return n, err
}

// askedToday is how many questions the account had answered today (refusals by cap not counted).
func (s *Service) askedToday(ctx context.Context, account string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM assistant_usage WHERE day = $1::date AND account = $2 AND calls > 0`,
		s.day(), account).Scan(&n)
	return n, err
}

func (s *Service) record(ctx context.Context, account, channel string, u Usage, outcome string) {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO assistant_usage (at_ms, day, account, channel, model, calls, input_tokens,
		output_tokens, cache_read, cache_write, cost_nusd, outcome) VALUES ($1, $2::date, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		s.Now().UnixMilli(), s.day(), account, channel, s.Cfg.Model, u.Calls, u.InputTokens, u.OutputTokens, u.CacheRead,
		u.CacheWrite, u.CostNanoUSD(s.Cfg.Model), outcome)
	if err != nil {
		s.Log.Warn("assistant: usage not logged", "err", err)
	}
}

// DayReport is one day of usage, for the operator.
type DayReport struct {
	Day       string  `json:"day"`
	Questions int     `json:"questions"`
	Answered  int     `json:"answered"`
	Farmers   int     `json:"farmers"`
	Calls     int     `json:"calls"`
	InTokens  int64   `json:"inputTokens"`
	OutTokens int64   `json:"outputTokens"`
	CostUSD   float64 `json:"costUsd"`
}

// Report is the assistant's status and the last days of usage.
type Report struct {
	Enabled     bool        `json:"enabled"`
	Model       string      `json:"model"`
	DailyCapUSD float64     `json:"dailyCapUsd"`
	PerFarmer   int         `json:"perFarmerPerDay"`
	SpentToday  float64     `json:"spentTodayUsd"`
	Days        []DayReport `json:"days"`
}

// Usage reports the last n days.
func (s *Service) Usage(ctx context.Context, n int) (Report, error) {
	if n <= 0 || n > 366 {
		n = 30
	}
	r := Report{Enabled: s.Enabled(), Model: s.Cfg.Model, DailyCapUSD: float64(s.Cfg.DailyNanoUSD) / 1e9, PerFarmer: s.Cfg.PerFarmerDay, Days: []DayReport{}}
	spent, err := s.spentToday(ctx)
	if err != nil {
		return r, err
	}
	r.SpentToday = float64(spent) / 1e9
	from := s.Now().UTC().AddDate(0, 0, -n+1).Format("2006-01-02")
	rows, err := s.DB.QueryContext(ctx, `SELECT to_char(day, 'YYYY-MM-DD'), count(*), count(*) FILTER (WHERE outcome = 'answered'),
		count(DISTINCT account), coalesce(sum(calls), 0), coalesce(sum(input_tokens + cache_read + cache_write), 0),
		coalesce(sum(output_tokens), 0), coalesce(sum(cost_nusd), 0)
		FROM assistant_usage WHERE day >= $1::date GROUP BY day ORDER BY day DESC`, from)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var d DayReport
		var cost int64
		if err := rows.Scan(&d.Day, &d.Questions, &d.Answered, &d.Farmers, &d.Calls, &d.InTokens, &d.OutTokens, &cost); err != nil {
			return r, err
		}
		d.CostUSD = float64(cost) / 1e9
		r.Days = append(r.Days, d)
	}
	return r, rows.Err()
}
