package auth

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

var secret = []byte("0123456789abcdef0123456789abcdef")

func TestIssueVerify(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s, err := NewSigner(secret, time.Hour, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	tok, c, err := s.Issue("farmer-1", RoleTrader)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Verify(tok)
	if err != nil || got != c || got.Sub != "farmer-1" || got.Mode != "simulation" {
		t.Fatalf("verify: %+v %v", got, err)
	}
	now = now.Add(time.Hour)
	if _, err := s.Verify(tok); err != ErrExpired {
		t.Fatalf("want expired, got %v", err)
	}
}

func TestRejectsForgeries(t *testing.T) {
	s, _ := NewSigner(secret, time.Hour, nil)
	other, _ := NewSigner([]byte(strings.Repeat("x", 32)), time.Hour, nil)
	tok, _, _ := s.Issue("farmer-1", RoleTrader)
	foreign, _, _ := other.Issue("farmer-1", RoleTrader)
	parts := strings.Split(tok, ".")
	admin := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"farmer-1","role":"admin","exp":9999999999,"mode":"simulation"}`))
	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	for name, bad := range map[string]string{
		"empty":          "",
		"two parts":      parts[0] + "." + parts[1],
		"other key":      foreign,
		"swapped claims": parts[0] + "." + admin + "." + parts[2],
		"alg none":       none + "." + parts[1] + ".",
		"bad sig b64":    parts[0] + "." + parts[1] + ".!!",
		"flipped sig":    parts[0] + "." + parts[1] + "." + flip(parts[2]),
	} {
		if _, err := s.Verify(bad); err != ErrInvalid {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
}

func flip(s string) string {
	b := []byte(s)
	if b[0] == 'A' {
		b[0] = 'B'
	} else {
		b[0] = 'A'
	}
	return string(b)
}

func TestAccountNames(t *testing.T) {
	cases := []struct {
		name, role string
		ok         bool
	}{
		{"farmer-1", RoleTrader, true},
		{"ab", RoleTrader, false},
		{"Farmer", RoleTrader, false},
		{"-farmer", RoleTrader, false},
		{"farmer x", RoleTrader, false},
		{strings.Repeat("a", 33), RoleTrader, false},
		{"mm-sim-1", RoleTrader, false},
		{"mm-sim-1", RoleMM, true},
		{"farmer-1", RoleMM, false},
		{"ops", RoleAdmin, true},
		{"farmer-1", "root", false},
	}
	for _, c := range cases {
		if ValidAccount(c.name, c.role) != c.ok {
			t.Errorf("ValidAccount(%q,%q) != %v", c.name, c.role, c.ok)
		}
	}
	s, _ := NewSigner(secret, time.Hour, nil)
	if _, _, err := s.Issue("mm-sim-1", RoleTrader); err == nil {
		t.Fatal("trader must not get an mm-sim- account")
	}
}

func TestShortSecret(t *testing.T) {
	if _, err := NewSigner([]byte("short"), time.Hour, nil); err == nil {
		t.Fatal("short secret accepted")
	}
}
