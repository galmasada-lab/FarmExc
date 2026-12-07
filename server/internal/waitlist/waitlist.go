// Package waitlist keeps the launch waitlist: people who asked on the public site to be told when
// FarmExc opens (audit 7 Dec 2026, P1). Opt-in only. One row per email address; nothing is sent
// from here (no mail service exists yet), the operator lists and exports the rows.
//
// Privacy: the form keeps an email, a name, a country, a role and the produce named, and nothing
// else (no IP address). A repeated sign-up with the same email changes nothing and gets the same
// answer, so the form never reveals who is on the list. The operator can delete a row on request.
package waitlist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/galmasada-lab/farmexc/server/internal/kyc"
)

// Roles a person can pick on the form.
var Roles = []string{"farmer", "cooperative", "buyer", "processor", "other"}

// Errors the API maps to 4xx.
var (
	ErrInvalid  = errors.New("invalid sign-up")
	ErrNotFound = errors.New("sign-up not found")
)

// Input is what the form sends.
type Input struct {
	Email   string `json:"email"`
	Name    string `json:"name"`
	Country string `json:"country"`
	Role    string `json:"role"`
	Produce string `json:"produce"`
	// Consent must be true: the person asked to be emailed when FarmExc opens.
	Consent bool `json:"consent"`
	// Website is a field hidden from people; a bot that fills it is answered as usual and dropped.
	Website string `json:"website"`
}

// Signup is a stored row. Times are Unix milliseconds.
type Signup struct {
	ID        int64  `json:"id"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	Country   string `json:"country"`
	Role      string `json:"role"`
	Produce   string `json:"produce"`
	CreatedMs int64  `json:"createdMs"`
}

var (
	// A practical email check: one @, a dot in the domain, no spaces or angle brackets.
	emailRe   = regexp.MustCompile(`^[a-z0-9.!#$%&'*+/=?^_{|}~-]+@[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)
	nameRe    = regexp.MustCompile(`^[\p{L}\p{M}\p{N} .,'&()/-]{2,80}$`)
	produceRe = regexp.MustCompile(`^[\p{L}\p{M}\p{N} .,'&()/;+-]{0,120}$`)
	spaces    = regexp.MustCompile(`\s+`)
)

func oneLine(field, v string) (string, error) {
	if !utf8.ValidString(v) || strings.ContainsAny(v, "\n\r\t\x00") {
		return "", fmt.Errorf("%w: %s must be one line of text", ErrInvalid, field)
	}
	return spaces.ReplaceAllString(strings.TrimSpace(v), " "), nil
}

// Validate checks and normalises a sign-up. Bot reports whether the hidden field was filled.
func Validate(in Input) (out Input, bot bool, err error) {
	if strings.TrimSpace(in.Website) != "" {
		return in, true, nil
	}
	if !in.Consent {
		return in, false, fmt.Errorf("%w: tick the box to be emailed when FarmExc opens", ErrInvalid)
	}
	if in.Email, err = oneLine("email", in.Email); err != nil {
		return in, false, err
	}
	in.Email = strings.ToLower(in.Email)
	if len(in.Email) > 254 || !emailRe.MatchString(in.Email) || strings.Contains(in.Email, "..") {
		return in, false, fmt.Errorf("%w: enter a valid email address", ErrInvalid)
	}
	if in.Name, err = oneLine("name", in.Name); err != nil {
		return in, false, err
	}
	if !nameRe.MatchString(in.Name) {
		return in, false, fmt.Errorf("%w: name must be 2-80 letters, spaces or basic punctuation", ErrInvalid)
	}
	if !kyc.ValidCountry(in.Country) {
		return in, false, fmt.Errorf("%w: pick a country", ErrInvalid)
	}
	ok := false
	for _, r := range Roles {
		ok = ok || in.Role == r
	}
	if !ok {
		return in, false, fmt.Errorf("%w: role must be one of %s", ErrInvalid, strings.Join(Roles, ", "))
	}
	if in.Produce, err = oneLine("produce", in.Produce); err != nil {
		return in, false, err
	}
	if !produceRe.MatchString(in.Produce) {
		return in, false, fmt.Errorf("%w: produce must be up to 120 letters, spaces or basic punctuation", ErrInvalid)
	}
	return in, false, nil
}

// Store keeps sign-ups in the ledger database.
type Store struct {
	DB  *sql.DB
	Now func() time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Join validates and stores a sign-up. It reports whether a new row was stored: false for a bot
// or an email already on the list (whose row is left unchanged).
func (s *Store) Join(ctx context.Context, in Input) (bool, error) {
	in, bot, err := Validate(in)
	if err != nil || bot {
		return false, err
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO waitlist_signups (email, name, country, role, produce, created_ms)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (email) DO NOTHING`,
		in.Email, in.Name, in.Country, in.Role, in.Produce, s.now().UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// List returns every sign-up, newest first.
func (s *Store) List(ctx context.Context) ([]Signup, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, email, name, country, role, produce, created_ms
		FROM waitlist_signups ORDER BY created_ms DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Signup{}
	for rows.Next() {
		var x Signup
		if err := rows.Scan(&x.ID, &x.Email, &x.Name, &x.Country, &x.Role, &x.Produce, &x.CreatedMs); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Delete removes a sign-up (the person asked to be taken off the list).
func (s *Store) Delete(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM waitlist_signups WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
