package sanctions

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Official sources. All three are free and need no account.
var (
	UNURL   = "https://scsanctions.un.org/resources/xml/en/consolidated.xml"
	EUURL   = "https://webgate.ec.europa.eu/fsd/fsf/public/files/xmlFullSanctionsList_1_1/content?token=dG9rZW4tMjAxNw"
	OFACURL = "https://sanctionslistservice.ofac.treas.gov/api/PublicationPreview/exports/"
)

// minEntries guards against a truncated or wrong download replacing a good list.
var minEntries = map[string]int{UN: 300, EU: 1000, OFAC: 3000}

// Lists are the screened lists, in display order.
var Lists = []string{UN, EU, OFAC}

// Screening results and review states.
const (
	Clear         = "clear"
	PossibleMatch = "possible_match"
	NotScreened   = "not_screened" // no list loaded yet; the jurisdiction check still ran

	ReviewNone          = "none"
	ReviewPending       = "pending"
	ReviewFalsePositive = "false_positive"
	ReviewConfirmed     = "confirmed"
)

// Errors the API maps to 4xx.
var (
	ErrNotFound = errors.New("screening not found")
	ErrState    = errors.New("the screening is not waiting for review")
	ErrInvalid  = errors.New("invalid sanctions request")
)

// Config says whether the lists are downloaded (FARMEXC_SANCTIONS=live) and how often.
type Config struct {
	Live  bool
	Every time.Duration
}

// FromEnv reads FARMEXC_SANCTIONS ("live" or "off", default off) and FARMEXC_SANCTIONS_EVERY
// (default 24h, at least 1h).
func FromEnv(get func(string) string) (Config, error) {
	c := Config{Every: 24 * time.Hour}
	switch v := get("FARMEXC_SANCTIONS"); v {
	case "", "off":
	case "live":
		c.Live = true
	default:
		return c, fmt.Errorf("FARMEXC_SANCTIONS=%q: must be live or off", v)
	}
	if v := get("FARMEXC_SANCTIONS_EVERY"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Hour {
			return c, errors.New("FARMEXC_SANCTIONS_EVERY must be a duration of at least 1h")
		}
		c.Every = d
	}
	return c, nil
}

// ListStatus describes one loaded list.
type ListStatus struct {
	List      string `json:"list"`
	Source    string `json:"source"`
	FetchedMs int64  `json:"fetchedMs"`
	SHA256    string `json:"sha256"`
	Entries   int    `json:"entries"`
	LastError string `json:"lastError,omitempty"`
	ErrorMs   int64  `json:"errorMs,omitempty"`
}

// Screening is one recorded screening of an account.
type Screening struct {
	ID         int64    `json:"id"`
	Account    string   `json:"account"`
	TSMs       int64    `json:"tsMs"`
	Names      []string `json:"names"`
	Country    string   `json:"country"`
	Lists      string   `json:"lists"` // which list versions were used, e.g. "un:1734770000000 eu:… ofac:…"
	Hits       []Hit    `json:"hits"`
	Result     string   `json:"result"`
	Review     string   `json:"review"`
	ReviewedBy string   `json:"reviewedBy,omitempty"`
	ReviewedMs int64    `json:"reviewedMs,omitempty"`
	Note       string   `json:"note,omitempty"`
}

// Service screens accounts and keeps the lists and the screening records.
type Service struct {
	DB     *sql.DB
	Config Config
	Client *http.Client
	Now    func() time.Time
	Log    *slog.Logger

	mu     sync.RWMutex
	idx    *Index
	status map[string]ListStatus
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func (s *Service) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 3 * time.Minute}
}

// Load reads the stored lists and builds the index.
func (s *Service) Load(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT list, source, fetched_ms, sha256, entries, data FROM sanctions_lists`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var all []Entry
	st := map[string]ListStatus{}
	for rows.Next() {
		var ls ListStatus
		var blob []byte
		if err := rows.Scan(&ls.List, &ls.Source, &ls.FetchedMs, &ls.SHA256, &ls.Entries, &blob); err != nil {
			return err
		}
		es, err := unpack(blob)
		if err != nil {
			return fmt.Errorf("sanctions list %s: %w", ls.List, err)
		}
		all = append(all, es...)
		st[ls.List] = ls
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.status { // keep the last download errors
		if cur, ok := st[k]; ok {
			cur.LastError, cur.ErrorMs = v.LastError, v.ErrorMs
			st[k] = cur
		} else if v.LastError != "" {
			st[k] = ListStatus{List: k, LastError: v.LastError, ErrorMs: v.ErrorMs}
		}
	}
	s.idx, s.status = NewIndex(all), st
	return nil
}

func pack(es []Entry) ([]byte, error) {
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	if err := json.NewEncoder(zw).Encode(es); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func unpack(blob []byte) ([]Entry, error) {
	zr, err := gzip.NewReader(bytes.NewReader(blob))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var es []Entry
	err = json.NewDecoder(io.LimitReader(zr, 512<<20)).Decode(&es)
	return es, err
}

// Store replaces a list with entries parsed from the publisher's file (raw is the downloaded
// bytes, for the fingerprint) and rebuilds the index.
func (s *Service) Store(ctx context.Context, list, source string, raw []byte, entries []Entry) error {
	if !slices.Contains(Lists, list) {
		return fmt.Errorf("%w: unknown list %q", ErrInvalid, list)
	}
	if len(entries) < minEntries[list] {
		return fmt.Errorf("%w: the %s list has only %d entries (expected at least %d); keeping the previous one", ErrInvalid, list, len(entries), minEntries[list])
	}
	blob, err := pack(entries)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO sanctions_lists (list, source, fetched_ms, sha256, entries, data)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (list) DO UPDATE SET source = excluded.source, fetched_ms = excluded.fetched_ms,
		sha256 = excluded.sha256, entries = excluded.entries, data = excluded.data`,
		list, source, s.now().UnixMilli(), hex.EncodeToString(sum[:]), len(entries), blob); err != nil {
		return err
	}
	s.mu.Lock()
	if s.status == nil {
		s.status = map[string]ListStatus{}
	}
	ls := s.status[list]
	ls.LastError, ls.ErrorMs = "", 0
	s.status[list] = ls
	s.mu.Unlock()
	return s.Load(ctx)
}

const maxDownload = 128 << 20

func (s *Service) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "FarmExc-sanctions-screening/1.0")
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxDownload {
		return nil, fmt.Errorf("GET %s: larger than %d MB", url, maxDownload>>20)
	}
	return b, nil
}

// fetch downloads and parses one list.
func (s *Service) fetch(ctx context.Context, list string) (string, []byte, []Entry, error) {
	switch list {
	case UN:
		b, err := s.get(ctx, UNURL)
		if err != nil {
			return UNURL, nil, nil, err
		}
		es, err := ParseUN(bytes.NewReader(b))
		return UNURL, b, es, err
	case EU:
		b, err := s.get(ctx, EUURL)
		if err != nil {
			return EUURL, nil, nil, err
		}
		es, err := ParseEU(bytes.NewReader(b))
		return EUURL, b, es, err
	default:
		sdn, err := s.get(ctx, OFACURL+"SDN.CSV")
		if err != nil {
			return OFACURL, nil, nil, err
		}
		alt, err := s.get(ctx, OFACURL+"ALT.CSV")
		if err != nil {
			return OFACURL, nil, nil, err
		}
		add, err := s.get(ctx, OFACURL+"ADD.CSV")
		if err != nil {
			return OFACURL, nil, nil, err
		}
		es, err := ParseOFAC(bytes.NewReader(sdn), bytes.NewReader(alt), bytes.NewReader(add))
		raw := append(append(append([]byte{}, sdn...), alt...), add...)
		return OFACURL, raw, es, err
	}
}

// Refresh downloads every list, stores the ones that parse, then screens every submitted and
// approved profile again. It returns the per-list errors (a failed list keeps its last copy).
func (s *Service) Refresh(ctx context.Context) map[string]error {
	errs := map[string]error{}
	for _, l := range Lists {
		src, raw, es, err := s.fetch(ctx, l)
		if err == nil {
			err = s.Store(ctx, l, src, raw, es)
		}
		if err != nil {
			errs[l] = err
			s.mu.Lock()
			if s.status == nil {
				s.status = map[string]ListStatus{}
			}
			ls := s.status[l]
			ls.List, ls.LastError, ls.ErrorMs = l, err.Error(), s.now().UnixMilli()
			s.status[l] = ls
			s.mu.Unlock()
			s.log().Warn("sanctions list update failed", "list", l, "err", err)
			continue
		}
		s.log().Info("sanctions list updated", "list", l, "entries", len(es))
	}
	if n, err := s.Rescreen(ctx); err != nil {
		s.log().Error("sanctions rescreen", "err", err)
	} else {
		s.log().Info("sanctions rescreen", "changed", n)
	}
	return errs
}

// Run loads the stored lists, then (when live) refreshes them now and every Config.Every until
// stop is closed.
func (s *Service) Run(stop <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { <-stop; cancel() }()
	if err := s.Load(ctx); err != nil {
		s.log().Error("sanctions load", "err", err)
	}
	if !s.Config.Live {
		return
	}
	every := s.Config.Every
	if every <= 0 {
		every = 24 * time.Hour
	}
	for {
		s.Refresh(ctx)
		select {
		case <-stop:
			return
		case <-time.After(every):
		}
	}
}

// Status lists the loaded lists in display order (an unloaded list has no FetchedMs).
func (s *Service) Status() []ListStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ListStatus, 0, len(Lists))
	for _, l := range Lists {
		ls := s.status[l]
		ls.List = l
		out = append(out, ls)
	}
	return out
}

// versions is the "un:<fetchedMs> eu:… ofac:…" stamp of the lists in use.
func (s *Service) versions() (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var parts []string
	any := false
	for _, l := range Lists {
		if ls, ok := s.status[l]; ok && ls.FetchedMs > 0 {
			parts = append(parts, fmt.Sprintf("%s:%d", l, ls.FetchedMs))
			any = true
		}
	}
	return strings.Join(parts, " "), any
}

// Check screens names and a country without recording anything.
func (s *Service) Check(names []string, country string) []Hit {
	s.mu.RLock()
	idx := s.idx
	s.mu.RUnlock()
	var hits []Hit
	seen := map[string]bool{}
	for _, n := range names {
		for _, h := range idx.Search(n) {
			if k := h.List + ":" + h.Ref; !seen[k] {
				seen[k] = true
				hits = append(hits, h)
			}
		}
	}
	if h, ok := JurisdictionHit(country); ok {
		hits = append(hits, h)
	}
	SortHits(hits)
	return hits
}

func hitKeys(h []Hit) string {
	k := make([]string, len(h))
	for i, x := range h {
		k[i] = x.List + ":" + x.Ref
	}
	sort.Strings(k)
	return strings.Join(k, ",")
}

const scols = `id, account, ts_ms, names, country, lists, hits, result, review, reviewed_by, coalesce(reviewed_ms, 0), note`

type scanner interface{ Scan(...any) error }

func scanScreening(r scanner) (Screening, error) {
	var sc Screening
	var names, hits string
	if err := r.Scan(&sc.ID, &sc.Account, &sc.TSMs, &names, &sc.Country, &sc.Lists, &hits, &sc.Result, &sc.Review, &sc.ReviewedBy,
		&sc.ReviewedMs, &sc.Note); err != nil {
		return sc, err
	}
	_ = json.Unmarshal([]byte(names), &sc.Names)
	_ = json.Unmarshal([]byte(hits), &sc.Hits)
	if sc.Hits == nil {
		sc.Hits = []Hit{}
	}
	return sc, nil
}

func cleanNames(names []string) []string {
	var out []string
	for _, n := range names {
		out = addUnique(out, n)
	}
	return out
}

// ScreenProfile screens an account's names and country and records the result when it differs
// from the account's latest screening (other names, other hits, or lists now loaded). A
// possible match waits for the operator's review; hits the operator already cleared as false
// positives are not raised again unless something changes.
func (s *Service) ScreenProfile(ctx context.Context, account string, names []string, country string) (Screening, error) {
	names = cleanNames(names)
	country = strings.ToUpper(strings.TrimSpace(country))
	hits := s.Check(names, country)
	if hits == nil {
		hits = []Hit{}
	}
	lists, loaded := s.versions()
	result := Clear
	switch {
	case len(hits) > 0:
		result = PossibleMatch
	case !loaded:
		result = NotScreened
	}
	prev, ok, err := s.Latest(ctx, account)
	if err != nil {
		return Screening{}, err
	}
	if ok && prev.Country == country && slices.Equal(prev.Names, names) && hitKeys(prev.Hits) == hitKeys(hits) && prev.Result == result {
		return prev, nil
	}
	review := ReviewNone
	if result == PossibleMatch {
		review = ReviewPending
	}
	nb, _ := json.Marshal(names)
	hb, _ := json.Marshal(hits)
	return scanScreening(s.DB.QueryRowContext(ctx, `INSERT INTO sanctions_screenings
		(account, ts_ms, names, country, lists, hits, result, review) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING `+scols,
		account, s.now().UnixMilli(), string(nb), country, lists, string(hb), result, review))
}

// ScreenAccount is ScreenProfile for package kyc.
func (s *Service) ScreenAccount(ctx context.Context, account string, names []string, country string) error {
	_, err := s.ScreenProfile(ctx, account, names, country)
	return err
}

// Latest returns the account's latest screening.
func (s *Service) Latest(ctx context.Context, account string) (Screening, bool, error) {
	sc, err := scanScreening(s.DB.QueryRowContext(ctx, `SELECT `+scols+` FROM sanctions_screenings WHERE account = $1 ORDER BY id DESC LIMIT 1`, account))
	if errors.Is(err, sql.ErrNoRows) {
		return Screening{}, false, nil
	}
	return sc, err == nil, err
}

// Blocked reports whether the account's latest screening stops its approval: a possible match
// not yet reviewed, or a confirmed match.
func (s *Service) Blocked(ctx context.Context, account string) (bool, string, error) {
	sc, ok, err := s.Latest(ctx, account)
	if err != nil || !ok {
		return false, "", err
	}
	switch sc.Review {
	case ReviewPending:
		return true, "sanctions screening found a possible match; the operator must review it first", nil
	case ReviewConfirmed:
		return true, "sanctions screening confirmed a match on a sanctions list", nil
	}
	return false, "", nil
}

// Queue lists screenings by review state ("" = all), newest first, at most 500.
func (s *Service) Queue(ctx context.Context, review string) ([]Screening, error) {
	switch review {
	case "", ReviewNone, ReviewPending, ReviewFalsePositive, ReviewConfirmed:
	default:
		return nil, fmt.Errorf("%w: review must be none, pending, false_positive or confirmed", ErrInvalid)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+scols+` FROM sanctions_screenings WHERE $1 = '' OR review = $1 ORDER BY id DESC LIMIT 500`, review)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Screening{}
	for rows.Next() {
		sc, err := scanScreening(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

var noteRe = regexp.MustCompile(`^[\p{L}\p{M}\p{N} .,:;'&()/#%+_-]{3,240}$`)

// Review records the operator's decision on a pending screening: false_positive (the account is
// not the listed party) or confirmed. Both need a note saying how it was decided.
func (s *Service) Review(ctx context.Context, operator string, id int64, outcome, note string) (Screening, error) {
	if outcome != ReviewFalsePositive && outcome != ReviewConfirmed {
		return Screening{}, fmt.Errorf("%w: outcome must be false_positive or confirmed", ErrInvalid)
	}
	note = strings.Join(strings.Fields(note), " ")
	if !noteRe.MatchString(note) || utf8.RuneCountInString(note) > 240 {
		return Screening{}, fmt.Errorf("%w: a note of 3-240 characters must say how the match was checked", ErrInvalid)
	}
	sc, err := scanScreening(s.DB.QueryRowContext(ctx, `UPDATE sanctions_screenings SET review = $2, reviewed_by = $3, reviewed_ms = $4, note = $5
		WHERE id = $1 AND review = 'pending' RETURNING `+scols, id, outcome, operator, s.now().UnixMilli(), note))
	if errors.Is(err, sql.ErrNoRows) {
		var n int
		if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM sanctions_screenings WHERE id = $1`, id).Scan(&n); err != nil {
			return Screening{}, err
		}
		if n == 0 {
			return Screening{}, ErrNotFound
		}
		return Screening{}, ErrState
	}
	return sc, err
}

// Rescreen screens every submitted and approved profile again (after a list update) and returns
// how many got a new screening.
func (s *Service) Rescreen(ctx context.Context) (int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT account, legal_name, organisation, beneficial_owner, country FROM kyc_profiles
		WHERE status IN ('submitted', 'approved') ORDER BY account`)
	if err != nil {
		return 0, err
	}
	type p struct{ account, legal, org, owner, country string }
	var ps []p
	for rows.Next() {
		var x p
		if err := rows.Scan(&x.account, &x.legal, &x.org, &x.owner, &x.country); err != nil {
			rows.Close()
			return 0, err
		}
		ps = append(ps, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, x := range ps {
		before, _, err := s.Latest(ctx, x.account)
		if err != nil {
			return n, err
		}
		after, err := s.ScreenProfile(ctx, x.account, []string{x.legal, x.org, x.owner}, x.country)
		if err != nil {
			return n, err
		}
		if after.ID != before.ID {
			n++
		}
	}
	return n, nil
}
