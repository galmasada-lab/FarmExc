// Package credentials stores and checks account passwords (ARCHITECTURE.md §9).
//
// Passwords are hashed with Argon2id (RFC 9106) using the OWASP-recommended minimum parameters
// (19 MiB memory, 2 passes, 1 lane) and kept as PHC strings in account_credentials. At most
// MaxConcurrentHashes hashes run at once, so a burst of logins cannot exhaust the server's memory.
// After MaxFailures wrong passwords for one account within FailureWindow, further attempts for
// that account are refused until the window has passed (online guessing protection; the gateway's
// per-address rate limit is the other half).
package credentials

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters.
const (
	memoryKiB = 19 * 1024
	passes    = 2
	lanes     = 1
	saltLen   = 16
	keyLen    = 32
)

// Policy and protection limits.
const (
	MinPasswordRunes    = 10
	MaxPasswordBytes    = 256
	MaxConcurrentHashes = 4
	MaxFailures         = 10
	FailureWindow       = 15 * time.Minute
)

var (
	// ErrTaken: the account already has a password.
	ErrTaken = errors.New("this account name is taken; sign in instead, or choose another name")
	// ErrWrong: unknown account or wrong password (deliberately the same answer).
	ErrWrong = errors.New("wrong account name or password")
	// ErrLocked: too many wrong passwords recently.
	ErrLocked = errors.New("too many wrong passwords for this account; try again in 15 minutes")
)

// PolicyProblem explains why password is not acceptable for account, or returns "".
func PolicyProblem(account, password string) string {
	switch {
	case !utf8.ValidString(password):
		return "password must be valid text"
	case len(password) > MaxPasswordBytes:
		return fmt.Sprintf("password must be at most %d bytes", MaxPasswordBytes)
	case utf8.RuneCountInString(password) < MinPasswordRunes:
		return fmt.Sprintf("password must be at least %d characters", MinPasswordRunes)
	case strings.Contains(strings.ToLower(password), strings.ToLower(account)):
		return "password must not contain the account name"
	}
	return ""
}

// Hash returns the PHC string of password with a fresh random salt.
func Hash(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, passes, memoryKiB, lanes, keyLen)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, memoryKiB, passes, lanes,
		enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

// Check reports whether password matches the PHC string (parameters are read from the string, so
// stronger parameters can be introduced later without breaking stored hashes).
func Check(phc, password string) (bool, error) {
	parts := strings.Split(phc, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("credentials: not an argon2id hash")
	}
	var v int
	var m uint32
	var t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return false, errors.New("credentials: unsupported argon2 version")
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m < 8*1024 || m > 256*1024 || t < 1 || t > 10 || p < 1 {
		return false, errors.New("credentials: bad argon2 parameters")
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[4])
	if err != nil {
		return false, err
	}
	want, err := enc.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, errors.New("credentials: bad hash")
	}
	got := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// Store keeps credentials in PostgreSQL.
type Store struct {
	DB  *sql.DB
	Now func() time.Time

	once     sync.Once
	sem      chan struct{}
	mu       sync.Mutex
	failures map[string][]time.Time
	dummy    string
}

func (s *Store) init() {
	s.once.Do(func() {
		s.sem = make(chan struct{}, MaxConcurrentHashes)
		s.failures = map[string][]time.Time{}
		if s.Now == nil {
			s.Now = time.Now
		}
		s.dummy, _ = Hash("farmexc-dummy-password-for-timing")
	})
}

func (s *Store) hashSlot(ctx context.Context) (func(), error) {
	select {
	case s.sem <- struct{}{}:
		return func() { <-s.sem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Register stores a new password for account. ErrTaken if the account already has one.
func (s *Store) Register(ctx context.Context, account, password string) error {
	s.init()
	if p := PolicyProblem(account, password); p != "" {
		return errors.New(p)
	}
	release, err := s.hashSlot(ctx)
	if err != nil {
		return err
	}
	phc, err := Hash(password)
	release()
	if err != nil {
		return err
	}
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO account_credentials (account, hash, created_ms) VALUES ($1, $2, $3) ON CONFLICT (account) DO NOTHING`,
		account, phc, s.Now().UnixMilli())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTaken
	}
	return nil
}

// Verify checks account's password. Unknown accounts take the same time as wrong passwords.
func (s *Store) Verify(ctx context.Context, account, password string) error {
	s.init()
	if s.locked(account) {
		return ErrLocked
	}
	if len(password) > MaxPasswordBytes {
		s.fail(account)
		return ErrWrong
	}
	var phc string
	err := s.DB.QueryRowContext(ctx, `SELECT hash FROM account_credentials WHERE account = $1`, account).Scan(&phc)
	known := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !known {
		phc = s.dummy
	}
	release, err := s.hashSlot(ctx)
	if err != nil {
		return err
	}
	ok, err := Check(phc, password)
	release()
	if err != nil {
		return err
	}
	if !ok || !known {
		s.fail(account)
		return ErrWrong
	}
	s.mu.Lock()
	delete(s.failures, account)
	s.mu.Unlock()
	return nil
}

func (s *Store) recent(account string, now time.Time) []time.Time {
	ts := s.failures[account]
	keep := ts[:0]
	for _, t := range ts {
		if now.Sub(t) < FailureWindow {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(s.failures, account)
		return nil
	}
	s.failures[account] = keep
	return keep
}

func (s *Store) locked(account string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.recent(account, s.Now())) >= MaxFailures
}

func (s *Store) fail(account string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	if len(s.failures) > 100_000 { // bound memory under a spray of random names
		for a := range s.failures {
			s.recent(a, now)
		}
	}
	s.failures[account] = append(s.recent(account, now), now)
}
