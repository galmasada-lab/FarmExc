package land

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

//go:embed schema.sql
var schema string

// Service stores land listings and inquiries in PostgreSQL.
type Service struct {
	DB  *sql.DB
	Now func() time.Time
	// TypeOf, if set, returns an account's participant type (kyc profile) for inquiry senders.
	TypeOf func(ctx context.Context, account string) string
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Init creates the tables.
func (s *Service) Init(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("land schema: %w", err)
	}
	return nil
}

func newID(prefix string) string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b)
}

func (s *Service) event(ctx context.Context, tx *sql.Tx, actor, kind, ref string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO land_events (at_ms, actor, kind, ref, data) VALUES ($1, $2, $3, $4, $5)`,
		s.now().UnixMilli(), actor, kind, ref, b)
	return err
}

// Create lists land.
func (s *Service) Create(ctx context.Context, owner string, r ListingRequest) (Listing, error) {
	l, err := Build(r, s.now())
	if err != nil {
		return l, err
	}
	l.ID, l.Owner, l.Mine = newID("ld_"), owner, true
	b, err := json.Marshal(l)
	if err != nil {
		return l, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return l, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO land_listings (id, owner, kind, country, area_ha_e1, status, expires_ms, data)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, l.ID, owner, l.Kind, l.Country, l.AreaHaE1, l.Status, l.ExpiresAt.UnixMilli(), b); err != nil {
		return l, err
	}
	if err := s.event(ctx, tx, owner, "listing_created", l.ID, l); err != nil {
		return l, err
	}
	return l, tx.Commit()
}

const listingCols = `l.data, l.owner, l.status,
	(SELECT count(*) FROM land_inquiries i WHERE i.listing_id = l.id AND i.status = 'open')`

func (s *Service) scan(sc interface{ Scan(...any) error }, viewer string, operator bool) (Listing, error) {
	var l Listing
	var data []byte
	var owner, status string
	var n int
	if err := sc.Scan(&data, &owner, &status, &n); err != nil {
		return l, err
	}
	if err := json.Unmarshal(data, &l); err != nil {
		return l, err
	}
	l.Status, l.Inquiries, l.Disclaimer = status, n, Disclaimer
	l.Mine = viewer != "" && viewer == owner
	if l.Mine || operator {
		l.Owner = owner
	} else {
		l.Owner = ""
	}
	return l, nil
}

// List returns open, unexpired listings, newest first.
func (s *Service) List(ctx context.Context, f Filter, viewer string) ([]Listing, error) {
	where := []string{"l.status = 'open'", "l.expires_ms > $1"}
	args := []any{s.now().UnixMilli()}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.Kind != "" {
		if !contains(Kinds, f.Kind) {
			return nil, invalid("kind must be sale, lease or partnership")
		}
		add("l.kind = $%d", f.Kind)
	}
	if f.Country != "" {
		c := strings.ToUpper(f.Country)
		if !countryRe.MatchString(c) {
			return nil, invalid("country must be an ISO 3166 alpha-2 code")
		}
		add("l.country = $%d", c)
	}
	if f.FAO != 0 {
		add(`(l.data->'suitable' @> jsonb_build_array(jsonb_build_object('fao', $%[1]d::int))
			OR l.data->'partnership'->'crops' @> to_jsonb(ARRAY[$%[1]d::int]))`, f.FAO)
	}
	if f.MinHaE1 > 0 {
		add("l.area_ha_e1 >= $%d", f.MinHaE1)
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 100
	}
	args = append(args, f.Limit)
	rows, err := s.DB.QueryContext(ctx, `SELECT `+listingCols+` FROM land_listings l WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY l.seq DESC LIMIT $%d`, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Listing{}
	for rows.Next() {
		l, err := s.scan(rows, viewer, false)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Get returns one listing in any status.
func (s *Service) Get(ctx context.Context, id, viewer string, operator bool) (Listing, error) {
	l, err := s.scan(s.DB.QueryRowContext(ctx, `SELECT `+listingCols+` FROM land_listings l WHERE l.id = $1`, id), viewer, operator)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	if err == nil && l.Status == Open && !l.ExpiresAt.After(s.now()) {
		l.Status = Withdrawn
	}
	return l, err
}

// Close ends a listing: action "withdraw" (taken down) or "close" (a buyer, tenant or partner
// was found). Open inquiries are declined.
func (s *Service) Close(ctx context.Context, id, actor, action string) (Listing, error) {
	status := map[string]string{"withdraw": Withdrawn, "close": Closed}[action]
	if status == "" {
		return Listing{}, ErrNotFound
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Listing{}, err
	}
	defer tx.Rollback()
	var owner, cur string
	err = tx.QueryRowContext(ctx, `SELECT owner, status FROM land_listings WHERE id = $1 FOR UPDATE`, id).Scan(&owner, &cur)
	if errors.Is(err, sql.ErrNoRows) {
		return Listing{}, ErrNotFound
	}
	if err != nil {
		return Listing{}, err
	}
	if owner != actor {
		return Listing{}, ErrForbidden
	}
	if cur != Open {
		return Listing{}, fmt.Errorf("%w: the listing is %s", ErrState, cur)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE land_listings SET status = $2 WHERE id = $1`, id, status); err != nil {
		return Listing{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE land_inquiries SET status = 'declined',
		data = data || jsonb_build_object('status', 'declined', 'reply', 'The listing is no longer available.')
		WHERE listing_id = $1 AND status = 'open'`, id); err != nil {
		return Listing{}, err
	}
	if err := s.event(ctx, tx, actor, "listing_"+status, id, map[string]string{}); err != nil {
		return Listing{}, err
	}
	if err := tx.Commit(); err != nil {
		return Listing{}, err
	}
	return s.Get(ctx, id, actor, false)
}

// Inquire sends the listing's owner a question or an indicative offer.
func (s *Service) Inquire(ctx context.Context, actor, listingID string, r InquiryRequest) (Inquiry, error) {
	msg, err := text("message", r.Message, maxText, true)
	if err != nil {
		return Inquiry{}, err
	}
	if r.OfferMinor < 0 || r.OfferMinor > maxMinor {
		return Inquiry{}, invalid("offerMinor must be 0 or a positive amount")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Inquiry{}, err
	}
	defer tx.Rollback()
	var data []byte
	var owner, status string
	var exp int64
	err = tx.QueryRowContext(ctx, `SELECT data, owner, status, expires_ms FROM land_listings WHERE id = $1 FOR SHARE`, listingID).Scan(&data, &owner, &status, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return Inquiry{}, ErrNotFound
	}
	if err != nil {
		return Inquiry{}, err
	}
	if owner == actor {
		return Inquiry{}, fmt.Errorf("%w: this is your own listing", ErrForbidden)
	}
	if status != Open || exp <= s.now().UnixMilli() {
		return Inquiry{}, fmt.Errorf("%w: the listing is no longer open", ErrState)
	}
	var l Listing
	if err := json.Unmarshal(data, &l); err != nil {
		return Inquiry{}, err
	}
	in := Inquiry{ID: newID("lq_"), ListingID: listingID, Listing: l.Title, Party: actor, Message: msg, OfferMinor: r.OfferMinor,
		Currency: l.Currency, Visit: r.Visit, Status: InquiryOpen, CreatedAt: s.now()}
	if s.TypeOf != nil {
		in.PartyType = s.TypeOf(ctx, actor)
	}
	b, err := json.Marshal(in)
	if err != nil {
		return in, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO land_inquiries (id, listing_id, party, status, data) VALUES ($1, $2, $3, $4, $5)`,
		in.ID, listingID, actor, in.Status, b); err != nil {
		if strings.Contains(err.Error(), "land_inquiries_one_open") {
			return in, fmt.Errorf("%w: you already have an open inquiry on this listing", ErrState)
		}
		return in, err
	}
	if err := s.event(ctx, tx, actor, "inquiry_sent", in.ID, in); err != nil {
		return in, err
	}
	return in, tx.Commit()
}

// Answer lets the owner reply to ("reply") or decline ("decline") an open inquiry, and the sender
// withdraw it ("withdraw").
func (s *Service) Answer(ctx context.Context, actor, inquiryID, action, reply string) (Inquiry, error) {
	reply, err := text("reply", reply, maxText, action == "reply")
	if err != nil {
		return Inquiry{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Inquiry{}, err
	}
	defer tx.Rollback()
	var data []byte
	var owner string
	err = tx.QueryRowContext(ctx, `SELECT i.data, l.owner FROM land_inquiries i JOIN land_listings l ON l.id = i.listing_id
		WHERE i.id = $1 FOR UPDATE OF i`, inquiryID).Scan(&data, &owner)
	if errors.Is(err, sql.ErrNoRows) {
		return Inquiry{}, ErrNotFound
	}
	if err != nil {
		return Inquiry{}, err
	}
	var in Inquiry
	if err := json.Unmarshal(data, &in); err != nil {
		return in, err
	}
	switch action {
	case "reply", "decline":
		if actor != owner {
			if actor == in.Party {
				return in, ErrForbidden
			}
			return in, ErrNotFound
		}
	case "withdraw":
		if actor != in.Party {
			if actor == owner {
				return in, ErrForbidden
			}
			return in, ErrNotFound
		}
	default:
		return in, ErrNotFound
	}
	if in.Status != InquiryOpen {
		return in, fmt.Errorf("%w: the inquiry is %s", ErrState, in.Status)
	}
	now := s.now()
	in.Status = map[string]string{"reply": InquiryAnswered, "decline": InquiryDeclined, "withdraw": InquiryWithdrawn}[action]
	if action != "withdraw" {
		in.Reply, in.RepliedAt = reply, &now
	}
	b, err := json.Marshal(in)
	if err != nil {
		return in, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE land_inquiries SET status = $2, data = $3 WHERE id = $1`, in.ID, in.Status, b); err != nil {
		return in, err
	}
	if err := s.event(ctx, tx, actor, "inquiry_"+in.Status, in.ID, map[string]string{"reply": in.Reply}); err != nil {
		return in, err
	}
	return in, tx.Commit()
}

// Mine is an account's land desk: its listings, the inquiries they received and the inquiries it sent.
type Mine struct {
	Listings []Listing `json:"listings"`
	Received []Inquiry `json:"received"`
	Sent     []Inquiry `json:"sent"`
}

// MineFor returns the account's land desk.
func (s *Service) MineFor(ctx context.Context, account string) (Mine, error) {
	m := Mine{Listings: []Listing{}, Received: []Inquiry{}, Sent: []Inquiry{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+listingCols+` FROM land_listings l WHERE l.owner = $1 ORDER BY l.seq DESC LIMIT 200`, account)
	if err != nil {
		return m, err
	}
	for rows.Next() {
		l, err := s.scan(rows, account, false)
		if err != nil {
			rows.Close()
			return m, err
		}
		if l.Status == Open && !l.ExpiresAt.After(s.now()) {
			l.Status = Withdrawn
		}
		m.Listings = append(m.Listings, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return m, err
	}
	load := func(q string, dst *[]Inquiry) error {
		rows, err := s.DB.QueryContext(ctx, q, account)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var b []byte
			var in Inquiry
			if err := rows.Scan(&b); err != nil {
				return err
			}
			if err := json.Unmarshal(b, &in); err != nil {
				return err
			}
			*dst = append(*dst, in)
		}
		return rows.Err()
	}
	if err := load(`SELECT i.data FROM land_inquiries i JOIN land_listings l ON l.id = i.listing_id
		WHERE l.owner = $1 ORDER BY i.seq DESC LIMIT 500`, &m.Received); err != nil {
		return m, err
	}
	err = load(`SELECT data FROM land_inquiries WHERE party = $1 ORDER BY seq DESC LIMIT 500`, &m.Sent)
	return m, err
}

// Opportunities summarises open partnership listings by country for the investor desk.
type Opportunities struct {
	Countries []CountryTotal `json:"countries"`
	Listings  int            `json:"listings"`
}

// CountryTotal is the open land on offer in one country.
type CountryTotal struct {
	Country     string `json:"country"`
	Sale        int    `json:"sale"`
	Lease       int    `json:"lease"`
	Partnership int    `json:"partnership"`
	AreaHaE1    int64  `json:"areaHaE1"`
}

// Summary counts open listings per country and kind.
func (s *Service) Summary(ctx context.Context) (Opportunities, error) {
	out := Opportunities{Countries: []CountryTotal{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT country,
		count(*) FILTER (WHERE kind = 'sale'), count(*) FILTER (WHERE kind = 'lease'),
		count(*) FILTER (WHERE kind = 'partnership'), coalesce(sum(area_ha_e1), 0)
		FROM land_listings WHERE status = 'open' AND expires_ms > $1 GROUP BY country ORDER BY count(*) DESC, country`, s.now().UnixMilli())
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var c CountryTotal
		if err := rows.Scan(&c.Country, &c.Sale, &c.Lease, &c.Partnership, &c.AreaHaE1); err != nil {
			return out, err
		}
		out.Listings += c.Sale + c.Lease + c.Partnership
		out.Countries = append(out.Countries, c)
	}
	return out, rows.Err()
}
