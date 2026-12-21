// Package apikeys issues API keys so a buyer's or trader's own system (ERP, procurement or
// trading software) can use the FarmExc API without a person signing in (ARCHITECTURE.md §14).
//
// A key looks like fxk_<id>_<secret>: the id finds the row, the secret is checked against its
// SHA-256 hash in constant time, and only the hash is stored, so a database leak gives no usable
// key. A key acts as its account with one of two scopes: "read" (GET requests only) or "trade"
// (also bids, orders and the other writes a participant may make). Keys never manage keys and
// never act as an operator. Simulation mode (D1): a key trades paper money only.
package apikeys

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

//go:embed schema.sql
var schema string

// Scopes.
const (
	Read  = "read"
	Trade = "trade"
)

// Prefix starts every key, so a key is easy to recognise (and to find if leaked in code).
const Prefix = "fxk_"

// MaxActive is how many unrevoked keys one account may hold.
const MaxActive = 10

var (
	ErrInvalid  = errors.New("invalid request")
	ErrNotFound = errors.New("not found")
	ErrLimit    = errors.New("too many keys")
	// ErrBadKey is any key that does not resolve: unknown, wrong secret or revoked.
	ErrBadKey = errors.New("invalid API key")
)

var (
	nameRe = regexp.MustCompile(`^[\p{L}\p{N} ._()/-]{1,60}$`)
	keyRe  = regexp.MustCompile(`^fxk_([0-9a-f]{16})_([0-9a-f]{64})$`)
)

// Key is a key's public record (the secret is never returned after creation).
type Key struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Scope      string `json:"scope"`
	Hint       string `json:"hint"` // fxk_<id>_… so the owner can tell keys apart
	CreatedMs  int64  `json:"createdMs"`
	LastUsedMs int64  `json:"lastUsedMs,omitempty"`
	RevokedMs  int64  `json:"revokedMs,omitempty"`
}

// Created is the reply to a new key: the only time the full key is shown.
type Created struct {
	Key
	Secret string `json:"key"`
}

// Store keeps keys in PostgreSQL.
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

// Init creates the table.
func (s *Store) Init(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("apikeys schema: %w", err)
	}
	return nil
}

func hash(secret string) []byte {
	h := sha256.Sum256([]byte(secret))
	return h[:]
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// Create makes a key for the account.
func (s *Store) Create(ctx context.Context, account, name, scope string) (Created, error) {
	name = strings.TrimSpace(name)
	if !nameRe.MatchString(name) {
		return Created{}, fmt.Errorf("%w: name must be 1-60 letters, digits, spaces or . _ ( ) / -", ErrInvalid)
	}
	if scope != Read && scope != Trade {
		return Created{}, fmt.Errorf("%w: scope must be read or trade", ErrInvalid)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Created{}, err
	}
	defer tx.Rollback()
	// Serialise one account's key creation so the limit holds under concurrent requests.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('api_keys:' || $1))`, account); err != nil {
		return Created{}, err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE account = $1 AND revoked_ms = 0`, account).Scan(&n); err != nil {
		return Created{}, err
	}
	if n >= MaxActive {
		return Created{}, fmt.Errorf("%w: revoke a key first (at most %d active)", ErrLimit, MaxActive)
	}
	id, secret := randHex(8), randHex(32)
	k := Key{ID: id, Name: name, Scope: scope, Hint: Prefix + id + "_…", CreatedMs: s.now().UnixMilli()}
	if _, err := tx.ExecContext(ctx, `INSERT INTO api_keys (id, account, name, scope, secret_hash, created_ms) VALUES ($1, $2, $3, $4, $5, $6)`,
		id, account, name, scope, hash(secret), k.CreatedMs); err != nil {
		return Created{}, err
	}
	if err := tx.Commit(); err != nil {
		return Created{}, err
	}
	return Created{Key: k, Secret: Prefix + id + "_" + secret}, nil
}

// List returns the account's keys, newest first, revoked ones included.
func (s *Store) List(ctx context.Context, account string) ([]Key, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, scope, created_ms, last_used_ms, revoked_ms FROM api_keys
		WHERE account = $1 ORDER BY created_ms DESC, id`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Key{}
	for rows.Next() {
		var k Key
		if err := rows.Scan(&k.ID, &k.Name, &k.Scope, &k.CreatedMs, &k.LastUsedMs, &k.RevokedMs); err != nil {
			return nil, err
		}
		k.Hint = Prefix + k.ID + "_…"
		out = append(out, k)
	}
	return out, rows.Err()
}

// Revoke stops a key at once. Revoking a revoked key is a no-op.
func (s *Store) Revoke(ctx context.Context, account, id string) (Key, error) {
	if _, err := s.DB.ExecContext(ctx, `UPDATE api_keys SET revoked_ms = $3 WHERE id = $1 AND account = $2 AND revoked_ms = 0`,
		id, account, s.now().UnixMilli()); err != nil {
		return Key{}, err
	}
	keys, err := s.List(ctx, account)
	if err != nil {
		return Key{}, err
	}
	for _, k := range keys {
		if k.ID == id {
			return k, nil
		}
	}
	return Key{}, ErrNotFound
}

// Resolve checks a presented key and returns its account and scope.
func (s *Store) Resolve(ctx context.Context, key string) (account, scope string, err error) {
	m := keyRe.FindStringSubmatch(key)
	if m == nil {
		return "", "", ErrBadKey
	}
	var stored []byte
	var revoked, last int64
	err = s.DB.QueryRowContext(ctx, `SELECT account, scope, secret_hash, revoked_ms, last_used_ms FROM api_keys WHERE id = $1`, m[1]).
		Scan(&account, &scope, &stored, &revoked, &last)
	if errors.Is(err, sql.ErrNoRows) {
		// Hash anyway so an unknown id takes as long as a wrong secret.
		subtle.ConstantTimeCompare(hash(m[2]), make([]byte, sha256.Size))
		return "", "", ErrBadKey
	}
	if err != nil {
		return "", "", err
	}
	if subtle.ConstantTimeCompare(hash(m[2]), stored) != 1 || revoked != 0 {
		return "", "", ErrBadKey
	}
	// Record use at most once a minute per key.
	if now := s.now().UnixMilli(); now-last >= 60_000 {
		_, _ = s.DB.ExecContext(ctx, `UPDATE api_keys SET last_used_ms = $2 WHERE id = $1`, m[1], now)
	}
	return account, scope, nil
}

// IsKey reports whether a bearer credential looks like an API key (rather than a session token).
func IsKey(tok string) bool { return strings.HasPrefix(tok, Prefix) }
