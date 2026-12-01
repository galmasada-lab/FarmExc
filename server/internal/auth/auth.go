// Package auth issues and verifies FarmExc session tokens (HS256 JWT, standard library only).
//
// This is the Phase 2 auth stub: a session is opened for a paper-money account name without a
// password. Argon2id passwords and TOTP (ARCHITECTURE.md §9) replace the session endpoint in the
// Phase 4 security work; the token format and verification stay.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Roles.
const (
	RoleTrader = "trader"
	RoleMM     = "mm"    // simulated market maker (account names mm-sim-*)
	RoleAdmin  = "admin" // exchange operator
)

// MMPrefix marks simulated market-maker accounts (ARCHITECTURE.md D1).
const MMPrefix = "mm-sim-"

var (
	ErrInvalid = errors.New("invalid token")
	ErrExpired = errors.New("token expired")

	accountRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,31}$`)
	header    = b64([]byte(`{"alg":"HS256","typ":"JWT"}`))
)

// Claims carried by a token.
type Claims struct {
	Sub  string `json:"sub"`  // account
	Role string `json:"role"` // trader | mm | admin
	Exp  int64  `json:"exp"`  // unix seconds
	Mode string `json:"mode"` // always "simulation"
}

// Signer issues and verifies tokens.
type Signer struct {
	key []byte
	ttl time.Duration
	now func() time.Time
}

// NewSigner requires a secret of at least 32 bytes.
func NewSigner(secret []byte, ttl time.Duration, now func() time.Time) (*Signer, error) {
	if len(secret) < 32 {
		return nil, errors.New("auth: secret must be at least 32 bytes")
	}
	if now == nil {
		now = time.Now
	}
	return &Signer{key: append([]byte(nil), secret...), ttl: ttl, now: now}, nil
}

// ValidAccount reports whether name is a well-formed account name for role.
// Market-maker names must start with mm-sim-; nobody else may use that prefix.
func ValidAccount(name, role string) bool {
	if !accountRE.MatchString(name) {
		return false
	}
	isMM := strings.HasPrefix(name, MMPrefix)
	switch role {
	case RoleMM:
		return isMM
	case RoleTrader, RoleAdmin:
		return !isMM
	}
	return false
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (s *Signer) sign(msg string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

// Issue creates a token for account with role.
func (s *Signer) Issue(account, role string) (string, Claims, error) {
	if !ValidAccount(account, role) {
		return "", Claims{}, errors.New("auth: invalid account name for role")
	}
	c := Claims{Sub: account, Role: role, Exp: s.now().Add(s.ttl).Unix(), Mode: "simulation"}
	body, err := json.Marshal(c)
	if err != nil {
		return "", Claims{}, err
	}
	msg := header + "." + b64(body)
	return msg + "." + b64(s.sign(msg)), c, nil
}

// Verify checks signature, header, expiry and claims.
func (s *Signer) Verify(tok string) (Claims, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 || parts[0] != header {
		return Claims{}, ErrInvalid
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(sig, s.sign(parts[0]+"."+parts[1])) {
		return Claims{}, ErrInvalid
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, ErrInvalid
	}
	var c Claims
	if err := json.Unmarshal(body, &c); err != nil || !ValidAccount(c.Sub, c.Role) || c.Mode != "simulation" {
		return Claims{}, ErrInvalid
	}
	if s.now().Unix() >= c.Exp {
		return Claims{}, ErrExpired
	}
	return c, nil
}
