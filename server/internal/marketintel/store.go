package marketintel

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// backfillFrom is how far back the first sync of a source reaches; later syncs look back a
// short window so late revisions are picked up.
var backfillFrom = time.Date(1960, 1, 1, 0, 0, 0, 0, time.UTC)

func lookback(src string) time.Duration {
	switch src {
	case "eu-agrifood", "eu-agrifood-sectors", "agmarknet", "usda-nass", "usda-mmn", "uk-defra", "cl-odepa":
		return 70 * 24 * time.Hour
	case "tw-moa", "tr-izmir", "my-pricecatcher", "hk-afcd", "kr-kamis":
		return 7 * 24 * time.Hour
	case "usda-psd", "usda-nass-prices", "ca-statcan", "es-mercamadrid":
		return 2 * 366 * 24 * time.Hour
	default:
		return 400 * 24 * time.Hour
	}
}

// since is where a sync of src starts: the full history the first time, a window after that.
func (s *Service) since(ctx context.Context, src string) time.Time {
	var ok int64
	_ = s.DB.QueryRowContext(ctx, `SELECT ok_ms FROM ref_sync WHERE source = $1`, src).Scan(&ok)
	if ok == 0 {
		switch src {
		case "tw-moa", "tr-izmir":
			return s.Now().UTC().AddDate(0, 0, -45) // one request per day: start with six weeks
		case "my-pricecatcher":
			return s.Now().UTC().AddDate(0, -1, 0)
		case "kr-kamis":
			return s.Now().UTC().AddDate(0, 0, -30) // ten requests per day
		case "eu-agrifood", "eu-agrifood-sectors":
			return time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC) // the API answers in one go; keep it sane
		case "usda-nass", "usda-psd":
			return time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		case "usda-nass-prices":
			return time.Date(1908, 1, 1, 0, 0, 0, 0, time.UTC)
		case "ca-statcan":
			return time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC) // the table starts in 1980
		case "es-mercamadrid":
			return time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC)
		case "cl-odepa":
			return s.Now().UTC().AddDate(-2, 0, 0) // two yearly files; older years on request
		}
		return backfillFrom
	}
	return s.Now().UTC().Add(-lookback(src))
}

// Sync fetches one source and stores what came. It returns the number of rows written.
func (s *Service) Sync(ctx context.Context, src Source) (int, error) {
	if !src.On {
		return 0, ErrOff
	}
	now := s.Now()
	var n int
	var err error
	if src.load != nil {
		n, err = src.load(ctx, s)
	} else {
		obs, ferr := src.fetch(ctx, s, s.since(ctx, src.ID))
		var serr error
		n, serr = s.store(ctx, obs, now)
		err = errors.Join(ferr, serr)
	}
	problem := ""
	if err != nil {
		problem = short(err)
	}
	okms := int64(0)
	if err == nil {
		okms = now.UnixMilli()
	}
	if _, e := s.DB.ExecContext(ctx, `INSERT INTO ref_sync (source, ok_ms, tried_ms, rows, problem) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (source) DO UPDATE SET ok_ms = GREATEST(ref_sync.ok_ms, EXCLUDED.ok_ms), tried_ms = EXCLUDED.tried_ms,
		rows = EXCLUDED.rows, problem = EXCLUDED.problem`, src.ID, okms, now.UnixMilli(), n, problem); e != nil {
		err = errors.Join(err, e)
	}
	return n, err
}

// store upserts observations in batches. Duplicates within one fetch: the last one wins.
func (s *Service) store(ctx context.Context, obs []Obs, now time.Time) (int, error) {
	type key struct{ src, c, m, i, st, u, p string }
	seen := make(map[key]int, len(obs))
	uniq := obs[:0:0]
	for _, o := range obs {
		if o.FAO == 0 && o.Item != "" && pricesOnly(o.Source) {
			o.FAO = faoOfEN(o.Item)
		}
		o = withFAO(o)
		if o.Commodity == "" || o.Item == "" || o.Period == "" || o.Unit == "" {
			continue
		}
		k := key{o.Source, o.Country, o.Market, o.Item, o.Stage, o.Unit, o.Period}
		if i, ok := seen[k]; ok {
			uniq[i] = o
			continue
		}
		seen[k] = len(uniq)
		uniq = append(uniq, o)
	}
	const batch = 500
	n := 0
	for start := 0; start < len(uniq); start += batch {
		end := min(start+batch, len(uniq))
		var sb strings.Builder
		args := make([]any, 0, (end-start)*13)
		sb.WriteString(`INSERT INTO ref_observations (source, country, market, commodity, item, stage, unit, currency, freq, period, value, fetched_ms, fao) VALUES `)
		for i, o := range uniq[start:end] {
			if i > 0 {
				sb.WriteString(",")
			}
			b := len(args)
			fmt.Fprintf(&sb, "($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d::date,$%d,$%d,$%d)", b+1, b+2, b+3, b+4, b+5, b+6, b+7, b+8, b+9, b+10, b+11, b+12, b+13)
			args = append(args, o.Source, o.Country, o.Market, o.Commodity, o.Item, o.Stage, o.Unit, o.Currency, o.Freq, o.Period, o.Value, now.UnixMilli(), o.FAO)
		}
		sb.WriteString(` ON CONFLICT (source, country, market, item, stage, unit, period) DO UPDATE SET value = EXCLUDED.value,
			commodity = EXCLUDED.commodity, currency = EXCLUDED.currency, fetched_ms = EXCLUDED.fetched_ms, fao = EXCLUDED.fao
			WHERE ref_observations.value <> EXCLUDED.value OR ref_observations.commodity <> EXCLUDED.commodity OR ref_observations.fao <> EXCLUDED.fao`)
		if _, err := s.DB.ExecContext(ctx, sb.String(), args...); err != nil {
			return n, fmt.Errorf("store observations: %w", err)
		}
		n += end - start
	}
	return n, nil
}

// pricesOnly: sources whose items are prices, so their English names may be joined with a
// product page (indices, crop condition and supply figures are not).
func pricesOnly(src string) bool {
	switch src {
	case "fao-ffpi", "usda-psd", "usda-nass", "faostat-qcl", "faostat-pp":
		return false
	}
	return true
}

// SyncAll runs every source that is on, one after the other. Used by `farmexcd marketintel-sync`.
func (s *Service) SyncAll(ctx context.Context, only string) map[string]error {
	out := map[string]error{}
	for _, src := range s.Sources() {
		if only != "" && src.ID != only {
			continue
		}
		if !src.On {
			continue
		}
		n, err := s.Sync(ctx, src)
		out[src.ID] = err
		s.Log.Info("marketintel sync", "source", src.ID, "rows", n, "err", err)
	}
	return out
}

// Run syncs each source when it is due, checking every 30 minutes, until stop closes. The first
// check runs two minutes after start, so a restart does not delay the engine.
func (s *Service) Run(stop <-chan struct{}) {
	if !s.Live() {
		return
	}
	t := time.NewTimer(2 * time.Minute)
	defer t.Stop()
	var lastExternal time.Time
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		synced := false
		for _, src := range s.Sources() {
			if !src.On || !s.due(src) {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			n, err := s.Sync(ctx, src)
			cancel()
			synced = synced || (err == nil && n > 0)
			if err != nil {
				s.Log.Warn("marketintel sync", "source", src.ID, "rows", n, "err", err)
			} else {
				s.Log.Info("marketintel sync", "source", src.ID, "rows", n)
			}
			select {
			case <-stop:
				return
			default:
			}
		}
		if synced {
			ext := s.Now().Sub(lastExternal) >= 24*time.Hour
			s.logCheck(ext)
			if ext {
				lastExternal = s.Now()
			}
		}
		t.Reset(30 * time.Minute)
	}
}

// due: never synced, or the last good sync is older than the source's interval; after a failure
// it waits an hour before trying again.
func (s *Service) due(src Source) bool {
	var ok, tried int64
	err := s.DB.QueryRow(`SELECT ok_ms, tried_ms FROM ref_sync WHERE source = $1`, src.ID).Scan(&ok, &tried)
	if errors.Is(err, sql.ErrNoRows) {
		return true
	}
	if err != nil {
		return false
	}
	now := s.Now().UnixMilli()
	if tried > ok && now-tried < time.Hour.Milliseconds() {
		return false
	}
	return now-ok >= src.Every.Milliseconds()
}

func short(err error) string {
	s := strings.ReplaceAll(err.Error(), "\n", "; ")
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
