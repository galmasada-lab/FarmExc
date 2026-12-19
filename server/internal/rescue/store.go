package rescue

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/galmasada-lab/farmexc/server/internal/escrow"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/kyc"
	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

//go:embed schema.sql
var schema string

// Lot statuses.
const (
	LotOpen      = "open"
	LotWithdrawn = "withdrawn"
	LotSold      = "sold" // every kg sold through offers or standing orders
)

// Errors returned to callers (the API maps them to 4xx).
var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("not allowed for this account")
	ErrState     = errors.New("not allowed in the lot's current state")
	ErrInvalid   = errors.New("invalid request")
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Service stores lots, destinations and plans in PostgreSQL and runs the engine on them.
type Service struct {
	DB        *sql.DB
	Catalog   Catalog
	Rates     logistics.RateSource
	Corridors *logistics.Corridors
	Now       func() time.Time
	// Notifier, if set, also sends alerts over an outside channel (R4). Off by default.
	Notifier Notifier
	// Fees is the unified fee policy (package escrow) for rescue sales; nil = the default.
	Fees *escrow.FeePolicy
	// Reference, if set, serves published history and demand (FAOSTAT via marketintel) to the
	// market check; nil leaves the check to the catalogue and rate tables.
	Reference Reference
}

func (s *Service) fees() escrow.FeePolicy {
	if s.Fees != nil {
		return *s.Fees
	}
	return escrow.DefaultFeePolicy
}

// NewService returns a service with the default catalogue and v0 rate tables.
func NewService(db *sql.DB, now func() time.Time) *Service {
	t := logistics.DefaultTables()
	return &Service{DB: db, Catalog: DefaultCatalog(), Rates: t, Corridors: t.Corridors, Now: now}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) env() Env {
	return Env{Catalog: s.Catalog, Rates: s.Rates, Corridors: s.Corridors, Now: s.now(), Fees: s.fees()}
}

// Init creates the tables. With demo set and no destinations on file, it loads the simulated
// demo destinations so that the sector shows real routing from day one (D1: all simulated).
func (s *Service) Init(ctx context.Context, demo bool) error {
	if _, err := s.DB.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("rescue schema: %w", err)
	}
	if !demo {
		return nil
	}
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM rescue_destinations`).Scan(&n); err != nil || n > 0 {
		return err
	}
	for _, d := range DemoDestinations() {
		if err := s.PutDestination(ctx, "system", d); err != nil {
			return err
		}
	}
	return nil
}

// LotInput is the farmer's "I have surplus" form.
type LotInput struct {
	Product        string             `json:"product"`
	Variety        string             `json:"variety"`
	Grade          string             `json:"grade"`
	Kg             int64              `json:"kg"`
	Location       logistics.Location `json:"location"`
	Storage        Storage            `json:"storage"`
	StorageTempC   int64              `json:"storageTempC"`
	HarvestedOn    string             `json:"harvestedOn"`      // YYYY-MM-DD
	SellBy         string             `json:"sellBy,omitempty"` // YYYY-MM-DD, optional
	FloorCentsPerT int64              `json:"floorCentsPerT"`
	Trace          Trace              `json:"trace"`   // optional farm ID, plot and co-op member
	Details        LotDetails         `json:"details"` // optional: category, chain stage, region, reason, recurrence
}

// LotView is a stored lot with its status and clock.
type LotView struct {
	Lot
	Status       string `json:"status"`
	SoldKg       int64  `json:"soldKg"` // Kg is what is left to sell
	CreatedMs    int64  `json:"createdMs"`
	DaysLeft     int64  `json:"daysLeft"`     // ambient (no cold chain)
	DaysLeftCold int64  `json:"daysLeftCold"` // in cold chain
	Simulated    bool   `json:"simulated"`
	// Live & Freshness: the seller's last confirmation, its age, the sale window and status.
	Freshness Freshness `json:"freshness"`
	Kind      string    `json:"kind"` // always "live": a seller's own report, never reference data
	Ref       Ref       `json:"ref"`  // where this record comes from
}

func text(field, v string, maxLen int, required bool) error {
	if required && strings.TrimSpace(v) == "" {
		return invalid("%s is required", field)
	}
	if utf8.RuneCountInString(v) > maxLen || strings.ContainsAny(v, "\x00\r\n") {
		return invalid("%s must be at most %d characters on one line", field, maxLen)
	}
	return nil
}

func day(field, v string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return time.Time{}, invalid("%s must be a date YYYY-MM-DD", field)
	}
	return t, nil
}

// Validate checks a lot submission and returns the lot (without id and owner).
func (s *Service) Validate(in LotInput) (Lot, error) {
	if _, ok := s.Catalog[in.Product]; !ok {
		return Lot{}, invalid("unknown product %q", in.Product)
	}
	for _, c := range []struct {
		f, v string
		n    int
		req  bool
	}{{"variety", in.Variety, 64, false}, {"grade", in.Grade, 8, true}, {"location name", in.Location.Name, 80, true},
		{"port", in.Location.Port, 5, false}, {"airport", in.Location.Airport, 3, false}} {
		if err := text(c.f, c.v, c.n, c.req); err != nil {
			return Lot{}, err
		}
	}
	if in.Kg < 100 || in.Kg > 100_000_000 {
		return Lot{}, invalid("quantity must be 100 kg to 100,000 t")
	}
	if !kyc.ValidCountry(in.Location.Country) {
		return Lot{}, invalid("country must be an ISO 3166 code")
	}
	p := in.Location.Point
	if p.LatE6 < -90_000_000 || p.LatE6 > 90_000_000 || p.LonE6 < -180_000_000 || p.LonE6 > 180_000_000 {
		return Lot{}, invalid("location is outside the map")
	}
	if in.Storage != Cold && in.Storage != Ambient {
		return Lot{}, invalid("storage must be cold or ambient")
	}
	if in.StorageTempC < -30 || in.StorageTempC > 50 {
		return Lot{}, invalid("storage temperature must be -30 to 50 °C")
	}
	if in.FloorCentsPerT < 0 || in.FloorCentsPerT > 100_000_000 {
		return Lot{}, invalid("floor price out of range")
	}
	now := s.now()
	h, err := day("harvest date", in.HarvestedOn)
	if err != nil {
		return Lot{}, err
	}
	if h.After(now) || h.Before(now.AddDate(-3, 0, 0)) {
		return Lot{}, invalid("harvest date must be within the last 3 years")
	}
	l := Lot{Product: in.Product, Variety: strings.TrimSpace(in.Variety), Grade: strings.TrimSpace(in.Grade), Kg: in.Kg,
		Location: in.Location, Storage: in.Storage, StorageTempC: in.StorageTempC, HarvestedAt: h, FloorCentsPerT: in.FloorCentsPerT}
	if l.Trace, err = validTrace(in.Trace); err != nil {
		return Lot{}, err
	}
	if l.Details, err = validDetails(in.Details); err != nil {
		return Lot{}, err
	}
	if in.SellBy != "" {
		sb, err := day("sell-by date", in.SellBy)
		if err != nil {
			return Lot{}, err
		}
		if !sb.After(now) {
			return Lot{}, invalid("sell-by date must be in the future")
		}
		l.SellBy = sb
	}
	return l, nil
}

func (s *Service) event(ctx context.Context, tx *sql.Tx, actor, kind, lotID string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO rescue_events (ts_ms, actor, kind, lot_id, data) VALUES ($1,$2,$3,$4,$5)`,
		s.now().UnixMilli(), actor, kind, lotID, b)
	return err
}

// Submit stores a new surplus lot for the owner.
func (s *Service) Submit(ctx context.Context, owner string, in LotInput) (LotView, error) {
	l, err := s.Validate(in)
	if err != nil {
		return LotView{}, err
	}
	loc, _ := json.Marshal(l.Location)
	var sellBy int64
	if !l.SellBy.IsZero() {
		sellBy = l.SellBy.UnixMilli()
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return LotView{}, err
	}
	defer tx.Rollback()
	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT nextval(pg_get_serial_sequence('rescue_lots', 'seq'))`).Scan(&seq); err != nil {
		return LotView{}, err
	}
	id := fmt.Sprintf("lot-%d", seq)
	if err := s.checkMember(ctx, tx, owner, l.Trace.MemberID); err != nil {
		return LotView{}, err
	}
	trace, _ := json.Marshal(l.Trace)
	details, _ := json.Marshal(l.Details)
	_, err = tx.ExecContext(ctx, `INSERT INTO rescue_lots (seq, id, owner, product, variety, grade, kg, location, country,
		storage, storage_temp_c, harvested_ms, sell_by_ms, floor_cents_t, created_ms, trace, details, updated_ms)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$15)`,
		seq, id, owner, l.Product, l.Variety, l.Grade, l.Kg, loc, l.Location.Country, string(l.Storage), l.StorageTempC,
		l.HarvestedAt.UnixMilli(), sellBy, l.FloorCentsPerT, s.now().UnixMilli(), trace, details)
	if err != nil {
		return LotView{}, err
	}
	if err := s.event(ctx, tx, owner, "lot_submitted", id, in); err != nil {
		return LotView{}, err
	}
	l.ID, l.Owner = id, owner
	if err := s.alertBuyers(ctx, tx, LotView{Lot: l}); err != nil {
		return LotView{}, err
	}
	if err := tx.Commit(); err != nil {
		return LotView{}, err
	}
	return s.Get(ctx, id)
}

const lotCols = `id, owner, product, variety, grade, kg - sold_kg, location, storage, storage_temp_c, harvested_ms, sell_by_ms,
	floor_cents_t, status, created_ms, sold_kg, trace, details, updated_ms`

type scanner interface{ Scan(...any) error }

func (s *Service) scanLot(r scanner) (LotView, error) {
	var v LotView
	var loc, trace, details []byte
	var storage string
	var harvested, sellBy, updated int64
	if err := r.Scan(&v.ID, &v.Owner, &v.Product, &v.Variety, &v.Grade, &v.Kg, &loc, &storage, &v.StorageTempC,
		&harvested, &sellBy, &v.FloorCentsPerT, &v.Status, &v.CreatedMs, &v.SoldKg, &trace, &details, &updated); err != nil {
		return LotView{}, err
	}
	if err := json.Unmarshal(details, &v.Details); err != nil {
		return LotView{}, err
	}
	if err := json.Unmarshal(trace, &v.Trace); err != nil {
		return LotView{}, err
	}
	if err := json.Unmarshal(loc, &v.Location); err != nil {
		return LotView{}, err
	}
	v.Storage = Storage(storage)
	v.HarvestedAt = time.UnixMilli(harvested).UTC()
	if sellBy != 0 {
		v.SellBy = time.UnixMilli(sellBy).UTC()
	}
	env := s.env()
	v.DaysLeftCold, v.DaysLeft, _ = env.Clock(v.Lot)
	v.Simulated = true
	var up time.Time
	if updated > 0 {
		up = time.UnixMilli(updated).UTC()
	}
	v.Freshness = env.Freshness(v.Lot, up)
	v.Kind = DataLive
	v.Ref = sellerRef(v.ID, up)
	return v, nil
}

// Get returns one lot.
func (s *Service) Get(ctx context.Context, id string) (LotView, error) {
	v, err := s.scanLot(s.DB.QueryRowContext(ctx, `SELECT `+lotCols+` FROM rescue_lots WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return LotView{}, ErrNotFound
	}
	return v, err
}

func (s *Service) lots(ctx context.Context, where string, args ...any) ([]LotView, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+lotCols+` FROM rescue_lots WHERE `+where+` ORDER BY seq DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LotView{}
	for rows.Next() {
		v, err := s.scanLot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Mine returns the owner's lots, newest first.
func (s *Service) Mine(ctx context.Context, owner string) ([]LotView, error) {
	return s.lots(ctx, `owner = $1`, owner)
}

// Withdraw takes the owner's open lot off the market (sold elsewhere, used, or dumped).
func (s *Service) Withdraw(ctx context.Context, owner, id string) (LotView, error) {
	v, err := s.Get(ctx, id)
	if err != nil {
		return LotView{}, err
	}
	if v.Owner != owner {
		return LotView{}, ErrNotFound // do not reveal other farmers' lots
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return LotView{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE rescue_lots SET status = 'withdrawn' WHERE id = $1 AND status = 'open'`, id)
	if err != nil {
		return LotView{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return LotView{}, ErrState
	}
	if err := s.event(ctx, tx, owner, "lot_withdrawn", id, struct{}{}); err != nil {
		return LotView{}, err
	}
	if err := tx.Commit(); err != nil {
		return LotView{}, err
	}
	return s.Get(ctx, id)
}

// Valuation is a lot's ranked options.
type Valuation struct {
	Lot        LotView     `json:"lot"`
	Options    []Option    `json:"options"`
	Rejections []Rejection `json:"rejections"`
	Simulated  bool        `json:"simulated"`
}

// Options values the lot against every active destination. Only the owner (or the operator,
// with owner "") may see them.
func (s *Service) Options(ctx context.Context, owner, id string) (Valuation, error) {
	v, err := s.Get(ctx, id)
	if err != nil {
		return Valuation{}, err
	}
	if owner != "" && v.Owner != owner {
		return Valuation{}, ErrNotFound
	}
	if v.Kg <= 0 { // sold out: nothing left to value
		return Valuation{Lot: v, Options: []Option{}, Rejections: []Rejection{}, Simulated: true}, nil
	}
	ds, err := s.marketDestinations(ctx)
	if err != nil {
		return Valuation{}, err
	}
	opts, rej, err := Evaluate(ctx, s.env(), v.Lot, ds)
	if err != nil {
		return Valuation{}, err
	}
	if rej == nil {
		rej = []Rejection{}
	}
	return Valuation{Lot: v, Options: opts, Rejections: rej, Simulated: true}, nil
}

// FeedItem is an open lot as buyers see it: no owner and no exact location (the farmer owns the
// data; §10), only what a buyer needs to decide whether to bid.
type FeedItem struct {
	ID        string  `json:"id"`
	Product   string  `json:"product"`
	Variety   string  `json:"variety,omitempty"`
	Grade     string  `json:"grade"`
	Kg        int64   `json:"kg"`
	Country   string  `json:"country"`
	Port      string  `json:"port,omitempty"`
	Storage   Storage `json:"storage"`
	DaysLeft  int64   `json:"daysLeft"`
	CreatedMs int64   `json:"createdMs"`
	Traceable bool    `json:"traceable"` // the lot carries a farm ID or plot; buyers see it after buying
	Simulated bool    `json:"simulated"`
	// No Harvest Wasted record fields and Live & Freshness.
	Region     string    `json:"region,omitempty"`
	Category   string    `json:"category,omitempty"`
	ChainStage string    `json:"chainStage,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Recurrence string    `json:"recurrence,omitempty"`
	Freshness  Freshness `json:"freshness"`
	Kind       string    `json:"kind"` // "live"
	Ref        Ref       `json:"ref"`
}

// Feed returns open lots with time left, the most urgent first.
func (s *Service) Feed(ctx context.Context, product string) ([]FeedItem, error) {
	where, args := `status = 'open'`, []any{}
	if product != "" {
		where, args = where+` AND product = $1`, append(args, product)
	}
	ls, err := s.lots(ctx, where, args...)
	if err != nil {
		return nil, err
	}
	out := []FeedItem{}
	for _, l := range ls {
		// Only fresh, confirmed lots are offered as produce to trade now (Live & Freshness).
		if left := max(l.DaysLeft, l.DaysLeftCold); left <= 0 || !l.Freshness.Tradable {
			continue
		}
		out = append(out, feedItem(l))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Freshness.ExpiresAtMs != out[j].Freshness.ExpiresAtMs {
			return out[i].Freshness.ExpiresAtMs < out[j].Freshness.ExpiresAtMs
		}
		return out[i].DaysLeft < out[j].DaysLeft
	})
	return out, nil
}

// ValidateDestination checks an operator's destination.
func (s *Service) ValidateDestination(d Destination) error {
	if err := text("id", d.ID, 64, true); err != nil {
		return err
	}
	if strings.HasPrefix(d.ID, "fallback:") || strings.HasPrefix(d.ID, "standing:") || strings.ContainsAny(d.ID, " /|") {
		return invalid("id must not start with fallback: or standing: and has no spaces, / or |")
	}
	if err := text("name", d.Name, 120, true); err != nil {
		return err
	}
	p, ok := s.Catalog[d.Product]
	if !ok {
		return invalid("unknown product %q", d.Product)
	}
	if _, ok := p.Pathway(d.Pathway, d.Kind); !ok {
		return invalid("product %s has no pathway %s for %s", d.Product, d.Pathway, d.Kind)
	}
	if !kyc.ValidCountry(d.Location.Country) {
		return invalid("country must be an ISO 3166 code")
	}
	if d.Account != "" && !auth.ValidAccount(d.Account, auth.RoleTrader) {
		return invalid("account must be a participant account name")
	}
	if d.PriceCentsPerT < 0 || d.CapacityKg < 0 || d.RiskBps < 0 || d.RiskBps > 10000 {
		return invalid("price, capacity and risk must be in range")
	}
	return nil
}

// PutDestination creates or replaces a destination (operator).
func (s *Service) PutDestination(ctx context.Context, operator string, d Destination) error {
	if err := s.ValidateDestination(d); err != nil {
		return err
	}
	d.Simulated, d.BuyerGrade = true, "" // the grade is computed, never stored
	b, _ := json.Marshal(d)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO rescue_destinations (id, data, active, updated_ms) VALUES ($1,$2,true,$3)
		ON CONFLICT (id) DO UPDATE SET data = EXCLUDED.data, active = true, updated_ms = EXCLUDED.updated_ms`,
		d.ID, b, s.now().UnixMilli()); err != nil {
		return err
	}
	if err := s.event(ctx, tx, operator, "destination_put", "", d); err != nil {
		return err
	}
	return tx.Commit()
}

// Destinations returns the active destinations.
func (s *Service) Destinations(ctx context.Context) ([]Destination, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT data FROM rescue_destinations WHERE active ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Destination{}
	for rows.Next() {
		var b []byte
		var d Destination
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// RunPlan optimises all open lots that still have time on the clock and records the plan and
// its impact (operator; in v1 the optimiser runs on demand, event-driven runs come with offers).
func (s *Service) RunPlan(ctx context.Context, operator string) (*Plan, Impact, error) {
	ls, err := s.lots(ctx, `status = 'open'`)
	if err != nil {
		return nil, Impact{}, err
	}
	lots := make([]Lot, 0, len(ls))
	for _, l := range ls {
		lots = append(lots, l.Lot)
	}
	ds, err := s.marketDestinations(ctx)
	if err != nil {
		return nil, Impact{}, err
	}
	p, err := Optimise(ctx, s.env(), lots, ds, OptimiseOptions{})
	if err != nil {
		return nil, Impact{}, err
	}
	im := ImpactOf(p)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, Impact{}, err
	}
	defer tx.Rollback()
	if err := s.event(ctx, tx, operator, "plan", "", struct {
		Lots        int          `json:"lots"`
		Assignments []Assignment `json:"assignments"`
		Impact      Impact       `json:"impact"`
	}{len(lots), p.Assignments, im}); err != nil {
		return nil, Impact{}, err
	}
	return p, im, tx.Commit()
}

// PublicImpact is the public counter: the latest plan's impact and how many lots are open.
type PublicImpact struct {
	Impact
	OpenLots int64 `json:"openLots"`
	PlanMs   int64 `json:"planMs"` // when the latest plan ran; 0 = none yet
}

// LatestImpact returns the public impact counter.
func (s *Service) LatestImpact(ctx context.Context) (PublicImpact, error) {
	out := PublicImpact{Impact: Impact{Simulated: true}}
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM rescue_lots WHERE status = 'open'`).Scan(&out.OpenLots); err != nil {
		return out, err
	}
	var b []byte
	err := s.DB.QueryRowContext(ctx, `SELECT ts_ms, data->'impact' FROM rescue_events WHERE kind = 'plan' ORDER BY id DESC LIMIT 1`).Scan(&out.PlanMs, &b)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(b, &out.Impact)
	return out, err
}
