// Package kyc keeps participant profiles and the operator's identity review queue
// (ARCHITECTURE.md §8, D10).
//
// Simulation mode (D1): no identity documents, ID numbers or real checks exist. A profile records
// what a real onboarding would ask for first: the participant type (farmer, trader, institution,
// broker), legal name, country, organisation and beneficial owner. The operator approves or
// rejects it. Approved beneficial owners feed wash-trade surveillance: two accounts with the same
// owner trading with each other is a wash trade.
//
//	(none) → submitted → approved | rejected;  any state → submitted on a changed resubmission
package kyc

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Profile statuses.
const (
	None      = "none" // no profile yet (never stored)
	Submitted = "submitted"
	Approved  = "approved"
	Rejected  = "rejected"
)

// Types are the participant types (D10: every account is typed).
var Types = []string{"farmer", "cooperative", "trader", "institution", "broker", "landowner", "investor", "input_supplier"}

// Errors the API maps to 4xx.
var (
	ErrNotFound = errors.New("profile not found")
	ErrState    = errors.New("the profile is not waiting for review")
	ErrInvalid  = errors.New("invalid profile")
)

// Profile is a participant profile. Times are Unix milliseconds.
type Profile struct {
	Account         string `json:"account"`
	AccountType     string `json:"accountType"`
	LegalName       string `json:"legalName"`
	Country         string `json:"country"`
	Organisation    string `json:"organisation"`
	BeneficialOwner string `json:"beneficialOwner"`
	Plan            string `json:"plan"`
	Status          string `json:"status"`
	SubmittedMs     int64  `json:"submittedMs,omitempty"`
	DecidedMs       int64  `json:"decidedMs,omitempty"`
	DecidedBy       string `json:"decidedBy,omitempty"`
	Note            string `json:"note,omitempty"`
}

// Input is what a participant submits.
type Input struct {
	AccountType     string `json:"accountType"`
	LegalName       string `json:"legalName"`
	Country         string `json:"country"`
	Organisation    string `json:"organisation"`
	BeneficialOwner string `json:"beneficialOwner"`
}

// Service stores profiles in the ledger database.
type Service struct {
	DB  *sql.DB
	Now func() time.Time
	// OnOwners, if set, is called after a decision with every approved account → owner key, so
	// surveillance always groups accounts by the current approved owners.
	OnOwners func(map[string]string)
	// Screener, if set, screens every submission against the sanctions lists (package sanctions)
	// and stops approval while a possible match is open or confirmed.
	Screener Screener
}

// Screener is sanctions screening as the identity review needs it.
type Screener interface {
	// ScreenAccount screens the profile's names and country and records the result.
	ScreenAccount(ctx context.Context, account string, names []string, country string) error
	// Blocked reports whether the account's latest screening stops approval, and why.
	Blocked(ctx context.Context, account string) (bool, string, error)
}

// ErrScreening: the sanctions screening holds the approval.
var ErrScreening = errors.New("approval held by sanctions screening")

var (
	nameRe    = regexp.MustCompile(`^[\p{L}\p{M}\p{N} .,'&()/-]{2,80}$`)
	countryRe = regexp.MustCompile(`^[A-Z]{2}$`)
	noteRe    = regexp.MustCompile(`^[\p{L}\p{N} .,:;()/'&+_-]{3,120}$`)
	spaces    = regexp.MustCompile(`\s+`)
)

// OwnerKey normalises a beneficial owner's name so trivial differences (case, spacing) do not
// hide a shared owner.
func OwnerKey(name string) string {
	return strings.ToLower(spaces.ReplaceAllString(strings.TrimSpace(name), " "))
}

func clean(field, v string, required bool) (string, error) {
	if strings.ContainsAny(v, "\n\r\t\x00") {
		return "", fmt.Errorf("%w: %s must be on one line", ErrInvalid, field)
	}
	v = spaces.ReplaceAllString(strings.TrimSpace(v), " ")
	if v == "" && !required {
		return "", nil
	}
	if !nameRe.MatchString(v) {
		return "", fmt.Errorf("%w: %s must be 2-80 letters, digits, spaces or basic punctuation", ErrInvalid, field)
	}
	return v, nil
}

// Validate checks and normalises a submission.
func Validate(in Input) (Input, error) {
	ok := false
	for _, t := range Types {
		ok = ok || in.AccountType == t
	}
	if !ok {
		return in, fmt.Errorf("%w: accountType must be one of %s", ErrInvalid, strings.Join(Types, ", "))
	}
	var err error
	if in.LegalName, err = clean("legalName", in.LegalName, true); err != nil {
		return in, err
	}
	if in.Organisation, err = clean("organisation", in.Organisation, false); err != nil {
		return in, err
	}
	if strings.TrimSpace(in.BeneficialOwner) == "" {
		in.BeneficialOwner = in.LegalName
	}
	if in.BeneficialOwner, err = clean("beneficialOwner", in.BeneficialOwner, true); err != nil {
		return in, err
	}
	if !countryRe.MatchString(in.Country) || !ValidCountry(in.Country) {
		return in, fmt.Errorf("%w: country must be an ISO 3166 two-letter code", ErrInvalid)
	}
	return in, nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

const cols = `account, account_type, legal_name, country, organisation, beneficial_owner, plan, status,
	submitted_ms, coalesce(decided_ms, 0), decided_by, note`

type scanner interface{ Scan(...any) error }

func scan(r scanner) (Profile, error) {
	var p Profile
	err := r.Scan(&p.Account, &p.AccountType, &p.LegalName, &p.Country, &p.Organisation, &p.BeneficialOwner,
		&p.Plan, &p.Status, &p.SubmittedMs, &p.DecidedMs, &p.DecidedBy, &p.Note)
	return p, err
}

// Get returns the account's profile, or a profile with status "none".
func (s *Service) Get(ctx context.Context, account string) (Profile, error) {
	p, err := scan(s.DB.QueryRowContext(ctx, `SELECT `+cols+` FROM kyc_profiles WHERE account = $1`, account))
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{Account: account, Status: None, Plan: "free"}, nil
	}
	return p, err
}

// Submit creates or updates the account's profile and puts it in the review queue. Submitting
// exactly what is already on file changes nothing (an approved profile stays approved).
func (s *Service) Submit(ctx context.Context, account string, in Input) (Profile, error) {
	in, err := Validate(in)
	if err != nil {
		return Profile{}, err
	}
	now := s.now().UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Profile{}, err
	}
	defer tx.Rollback()
	cur, err := scan(tx.QueryRowContext(ctx, `SELECT `+cols+` FROM kyc_profiles WHERE account = $1 FOR UPDATE`, account))
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return Profile{}, err
	case cur.AccountType == in.AccountType && cur.LegalName == in.LegalName && cur.Country == in.Country &&
		cur.Organisation == in.Organisation && cur.BeneficialOwner == in.BeneficialOwner && cur.Status != Rejected:
		tx.Rollback()
		return cur, s.screen(ctx, cur)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO kyc_profiles
		(account, account_type, legal_name, country, organisation, beneficial_owner, owner_key, status, submitted_ms)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'submitted', $8)
		ON CONFLICT (account) DO UPDATE SET account_type = excluded.account_type, legal_name = excluded.legal_name,
			country = excluded.country, organisation = excluded.organisation, beneficial_owner = excluded.beneficial_owner,
			owner_key = excluded.owner_key, status = 'submitted', submitted_ms = excluded.submitted_ms,
			decided_ms = NULL, decided_by = '', note = ''`,
		account, in.AccountType, in.LegalName, in.Country, in.Organisation, in.BeneficialOwner, OwnerKey(in.BeneficialOwner), now); err != nil {
		return Profile{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO kyc_events (account, ts_ms, actor, action) VALUES ($1, $2, $1, 'submitted')`, account, now); err != nil {
		return Profile{}, err
	}
	p, err := scan(tx.QueryRowContext(ctx, `SELECT `+cols+` FROM kyc_profiles WHERE account = $1`, account))
	if err != nil {
		return Profile{}, err
	}
	if err := tx.Commit(); err != nil {
		return Profile{}, err
	}
	if cur.Status == Approved { // the account left the approved set until it is reviewed again
		s.publish(ctx)
	}
	return p, s.screen(ctx, p)
}

// screen runs the sanctions screening of p (idempotent: an unchanged result is not recorded
// again). An error leaves the profile saved; resubmitting it screens it again.
func (s *Service) screen(ctx context.Context, p Profile) error {
	if s.Screener == nil {
		return nil
	}
	if err := s.Screener.ScreenAccount(ctx, p.Account, []string{p.LegalName, p.Organisation, p.BeneficialOwner}, p.Country); err != nil {
		return fmt.Errorf("sanctions screening: %w", err)
	}
	return nil
}

// Queue lists profiles by status ("" = all), oldest submission first, at most 500.
func (s *Service) Queue(ctx context.Context, status string) ([]Profile, error) {
	switch status {
	case "", Submitted, Approved, Rejected:
	default:
		return nil, fmt.Errorf("%w: status must be submitted, approved or rejected", ErrInvalid)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+cols+` FROM kyc_profiles WHERE $1 = '' OR status = $1
		ORDER BY submitted_ms, account LIMIT 500`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Decide approves or rejects a submitted profile. A rejection needs a note (shown to the
// participant); an approval's note is optional.
func (s *Service) Decide(ctx context.Context, operator, account string, approve bool, note string) (Profile, error) {
	note = strings.TrimSpace(note)
	if note != "" && (!noteRe.MatchString(note) || utf8.RuneCountInString(note) > 120) {
		return Profile{}, fmt.Errorf("%w: note must be 3-120 letters, digits, spaces or basic punctuation", ErrInvalid)
	}
	if !approve && note == "" {
		return Profile{}, fmt.Errorf("%w: a rejection needs a note telling the participant what to fix", ErrInvalid)
	}
	status := Rejected
	if approve {
		status = Approved
		if s.Screener != nil {
			blocked, why, err := s.Screener.Blocked(ctx, account)
			if err != nil {
				return Profile{}, err
			}
			if blocked {
				return Profile{}, fmt.Errorf("%w: %s", ErrScreening, why)
			}
		}
	}
	now := s.now().UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Profile{}, err
	}
	defer tx.Rollback()
	var cur string
	err = tx.QueryRowContext(ctx, `SELECT status FROM kyc_profiles WHERE account = $1 FOR UPDATE`, account).Scan(&cur)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, ErrNotFound
	}
	if err != nil {
		return Profile{}, err
	}
	if cur != Submitted {
		return Profile{}, ErrState
	}
	if _, err := tx.ExecContext(ctx, `UPDATE kyc_profiles SET status = $2, decided_ms = $3, decided_by = $4, note = $5 WHERE account = $1`,
		account, status, now, operator, note); err != nil {
		return Profile{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO kyc_events (account, ts_ms, actor, action, note) VALUES ($1, $2, $3, $4, $5)`,
		account, now, operator, status, note); err != nil {
		return Profile{}, err
	}
	p, err := scan(tx.QueryRowContext(ctx, `SELECT `+cols+` FROM kyc_profiles WHERE account = $1`, account))
	if err != nil {
		return Profile{}, err
	}
	if err := tx.Commit(); err != nil {
		return Profile{}, err
	}
	s.publish(ctx)
	return p, nil
}

// Owners returns every approved account's owner key.
func (s *Service) Owners(ctx context.Context) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT account, owner_key FROM kyc_profiles WHERE status = 'approved'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]string{}
	for rows.Next() {
		var a, k string
		if err := rows.Scan(&a, &k); err != nil {
			return nil, err
		}
		m[a] = k
	}
	return m, rows.Err()
}

func (s *Service) publish(ctx context.Context) {
	if s.OnOwners == nil {
		return
	}
	if m, err := s.Owners(ctx); err == nil {
		s.OnOwners(m)
	}
}
