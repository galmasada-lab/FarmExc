package marketintel

import (
	"context"
	"fmt"
	"strings"
)

// Point is one observation in a history.
type Point struct {
	Period string `json:"period"`
	Value  int64  `json:"value"`
}

// Series is one official series with its latest values, for the reference-price tables.
type Series struct {
	Source      string `json:"source"`
	Country     string `json:"country"`
	Market      string `json:"market,omitempty"`
	Commodity   string `json:"commodity"`
	Item        string `json:"item"`
	Stage       string `json:"stage,omitempty"`
	Unit        string `json:"unit"`
	Currency    string `json:"currency,omitempty"`
	Freq        string `json:"freq"`
	Latest      Point  `json:"latest"`
	Previous    *Point `json:"previous,omitempty"`
	Since       string `json:"since"`
	Points      int    `json:"points"`
	Attribution string `json:"attribution"`
	FAO         int    `json:"fao,omitempty"`
	Name        string `json:"name,omitempty"` // English product name when FAO is set; Item stays the publisher's own
	// Level is the trade level the price belongs to (producer | wholesale | retail; "" when the
	// publisher's stage says nothing), so research compares like with like.
	Level string `json:"level,omitempty"`
	// KgPerUnit is how many kilograms the publisher's unit holds (0 when it is not a weight,
	// such as "head" or "dozen"), so prices can be brought to one kilo for comparison.
	KgPerUnit float64 `json:"kgPerUnit,omitempty"`
}

// Commodity is one commodity with official data, for the picker.
type Commodity struct {
	ID      string `json:"id"`
	Series  int    `json:"series"`
	Latest  string `json:"latest"`
	Sources int    `json:"sources"`
}

// SyncStatus says how the last sync of a source went.
type SyncStatus struct {
	Source  string `json:"source"`
	OKMs    int64  `json:"okMs"`
	TriedMs int64  `json:"triedMs"`
	Rows    int64  `json:"rows"`
	Problem string `json:"problem,omitempty"`
}

func (s *Service) attribution(src string) string {
	for _, x := range s.Sources() {
		if x.ID == src {
			return x.Attribution
		}
	}
	return ""
}

// Commodities lists the commodities that have official data.
func (s *Service) Commodities(ctx context.Context) ([]Commodity, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT commodity, count(DISTINCT (source, country, market, item, stage, unit)),
		to_char(max(period), 'YYYY-MM-DD'), count(DISTINCT source) FROM ref_observations WHERE commodity <> 'other'
		GROUP BY commodity ORDER BY commodity`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Commodity{}
	for rows.Next() {
		var c Commodity
		if err := rows.Scan(&c.ID, &c.Series, &c.Latest, &c.Sources); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CountryCover says what official data FarmExc holds for one country (WLD = world figures).
type CountryCover struct {
	Country string   `json:"country"`
	Series  int      `json:"series"`
	Sources []string `json:"sources"`
	Latest  string   `json:"latest"`
}

// Countries lists every country with official data, the most series first.
func (s *Service) Countries(ctx context.Context) ([]CountryCover, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT country, count(DISTINCT (source, market, item, stage, unit)),
		string_agg(DISTINCT source, ',' ORDER BY source), to_char(max(period), 'YYYY-MM-DD')
		FROM ref_observations WHERE (commodity <> 'other' OR fao > 0) GROUP BY country ORDER BY 2 DESC, country`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CountryCover{}
	for rows.Next() {
		var c CountryCover
		var src string
		if err := rows.Scan(&c.Country, &c.Series, &src, &c.Latest); err != nil {
			return nil, err
		}
		c.Sources = strings.Split(src, ",")
		out = append(out, c)
	}
	return out, rows.Err()
}

// Filter picks series. Latest needs a commodity, a source or a country; History needs the full
// series key.
type Filter struct {
	Commodity, Source, Country, Market, Item, Stage, Unit string
	FAO                                                   int // FAOSTAT item code of a product page
	Freq                                                  string
}

// Latest returns up to limit series of a commodity, a source or a country (the country pages and
// the food index ask for every commodity at once) with their newest and previous values, newest
// first, series that stopped more than two years ago left out. Items no rule knows ("other") are
// left out unless a commodity is named.
func (s *Service) Latest(ctx context.Context, f Filter, limit int) ([]Series, error) {
	if f.Commodity == "" && f.Source == "" && f.Country == "" && f.FAO == 0 {
		return nil, fmt.Errorf("commodity, product, source or country required")
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	cut := s.Now().UTC().AddDate(-2, 0, 0).Format("2006-01-02")
	where := []string{"period >= $1::date"}
	args := []any{cut}
	add := func(col, v string) {
		if v != "" {
			args = append(args, v)
			where = append(where, fmt.Sprintf("%s = $%d", col, len(args)))
		}
	}
	if f.Commodity == "" && f.FAO == 0 {
		where = append(where, "(commodity <> 'other' OR fao > 0)")
	}
	if f.FAO > 0 {
		args = append(args, f.FAO)
		where = append(where, fmt.Sprintf("fao = $%d", len(args)))
	}
	add("freq", f.Freq)
	add("commodity", f.Commodity)
	add("source", f.Source)
	add("country", strings.ToUpper(f.Country))
	args = append(args, limit)
	q := `WITH r AS (
		SELECT source, country, market, commodity, item, stage, unit, currency, freq, period, value, fao,
		       row_number() OVER (PARTITION BY source, country, market, item, stage, unit ORDER BY period DESC) AS rn
		FROM ref_observations WHERE ` + strings.Join(where, " AND ") + `)
	SELECT a.source, a.country, a.market, a.commodity, a.item, a.stage, a.unit, a.currency, a.freq,
	       to_char(a.period, 'YYYY-MM-DD'), a.value, to_char(b.period, 'YYYY-MM-DD'), b.value, a.fao
	FROM r a LEFT JOIN r b ON b.rn = 2 AND (b.source, b.country, b.market, b.item, b.stage, b.unit) = (a.source, a.country, a.market, a.item, a.stage, a.unit)
	WHERE a.rn = 1 ORDER BY a.period DESC, a.source, a.country, a.market, a.item LIMIT $` + fmt.Sprint(len(args))
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Series{}
	for rows.Next() {
		var x Series
		var pp *string
		var pv *int64
		if err := rows.Scan(&x.Source, &x.Country, &x.Market, &x.Commodity, &x.Item, &x.Stage, &x.Unit, &x.Currency, &x.Freq, &x.Latest.Period, &x.Latest.Value, &pp, &pv, &x.FAO); err != nil {
			return nil, err
		}
		if pp != nil && pv != nil {
			x.Previous = &Point{Period: *pp, Value: *pv}
		}
		x.Attribution = s.attribution(x.Source)
		x.Name = faoNames[x.FAO]
		x.Level = stageClass(x.Stage)
		if kg, ok := kgOf(x.Unit); ok {
			x.KgPerUnit = kg
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Full-history counts in one more query (cheap with the commodity index).
	for i := range out {
		x := &out[i]
		_ = s.DB.QueryRowContext(ctx, `SELECT to_char(min(period), 'YYYY-MM-DD'), count(*) FROM ref_observations
			WHERE source = $1 AND country = $2 AND market = $3 AND item = $4 AND stage = $5 AND unit = $6`,
			x.Source, x.Country, x.Market, x.Item, x.Stage, x.Unit).Scan(&x.Since, &x.Points)
	}
	return out, nil
}

// History returns one series, oldest first, at most limit points (the newest ones).
func (s *Service) History(ctx context.Context, f Filter, limit int) ([]Point, error) {
	if f.Source == "" || f.Country == "" || f.Item == "" || f.Unit == "" {
		return nil, fmt.Errorf("source, country, item and unit required")
	}
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT period, value FROM (
		SELECT to_char(period, 'YYYY-MM-DD') AS period, value FROM ref_observations
		WHERE source = $1 AND country = $2 AND market = $3 AND item = $4 AND stage = $5 AND unit = $6
		ORDER BY ref_observations.period DESC LIMIT $7) t ORDER BY period`,
		f.Source, strings.ToUpper(f.Country), f.Market, f.Item, f.Stage, f.Unit, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.Period, &p.Value); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Status lists the last sync of every source.
func (s *Service) Status(ctx context.Context) ([]SyncStatus, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT source, ok_ms, tried_ms, rows, problem FROM ref_sync ORDER BY source`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SyncStatus{}
	for rows.Next() {
		var x SyncStatus
		if err := rows.Scan(&x.Source, &x.OKMs, &x.TriedMs, &x.Rows, &x.Problem); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Daily says which countries and products have daily official prices (freq D, newest in the last
// 14 days): the coverage line on the official-prices page and the "how many" report.
type Daily struct {
	Countries []DailyCountry `json:"countries"`
	Products  int            `json:"products"` // distinct FAOSTAT products with a daily price somewhere
	Series    int            `json:"series"`
}

// DailyCountry is one country with daily prices.
type DailyCountry struct {
	Country  string   `json:"country"`
	Products int      `json:"products"`
	Series   int      `json:"series"`
	Latest   string   `json:"latest"`
	Sources  []string `json:"sources"`
}

// DailyCoverage counts the daily official prices FarmExc holds.
func (s *Service) DailyCoverage(ctx context.Context) (Daily, error) {
	cut := s.Now().UTC().AddDate(0, 0, -14).Format("2006-01-02")
	out := Daily{Countries: []DailyCountry{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT country, count(DISTINCT fao) FILTER (WHERE fao > 0),
		count(DISTINCT (source, market, item, stage, unit)), to_char(max(period), 'YYYY-MM-DD'), string_agg(DISTINCT source, ',' ORDER BY source)
		FROM ref_observations WHERE freq = 'D' AND period >= $1::date GROUP BY country ORDER BY 2 DESC, country`, cut)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var c DailyCountry
		var src string
		if err := rows.Scan(&c.Country, &c.Products, &c.Series, &c.Latest, &src); err != nil {
			return out, err
		}
		c.Sources = strings.Split(src, ",")
		out.Countries = append(out.Countries, c)
		out.Series += c.Series
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	err = s.DB.QueryRowContext(ctx, `SELECT count(DISTINCT fao) FROM ref_observations WHERE freq = 'D' AND period >= $1::date AND fao > 0`, cut).Scan(&out.Products)
	return out, err
}
