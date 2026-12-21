package apikeys

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/pgtest"
)

func TestKeys(t *testing.T) {
	db, err := sql.Open("postgres", pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	s := &Store{DB: db, Now: func() time.Time { return now }}
	ctx := context.Background()
	for range 2 {
		if err := s.Init(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Create(ctx, "mill-co", "", Read); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty name: %v", err)
	}
	if _, err := s.Create(ctx, "mill-co", "erp", "admin"); !errors.Is(err, ErrInvalid) {
		t.Errorf("scope: %v", err)
	}
	c, err := s.Create(ctx, "mill-co", "SAP procurement", Read)
	if err != nil || !IsKey(c.Secret) || !strings.HasPrefix(c.Secret, "fxk_"+c.ID+"_") || len(c.Secret) != 4+16+1+64 {
		t.Fatalf("create %v %+v", err, c)
	}
	acct, scope, err := s.Resolve(ctx, c.Secret)
	if err != nil || acct != "mill-co" || scope != Read {
		t.Fatalf("resolve %v %s %s", err, acct, scope)
	}
	var stored []byte
	db.QueryRow(`SELECT secret_hash FROM api_keys WHERE id = $1`, c.ID).Scan(&stored)
	if strings.Contains(string(stored), c.Secret[21:]) {
		t.Fatal("secret stored in clear")
	}
	for _, bad := range []string{"", "fxk_", c.Secret + "0", c.Secret[:len(c.Secret)-1] + "x", "fxk_" + strings.Repeat("0", 16) + "_" + strings.Repeat("0", 64),
		c.Secret[:21] + strings.Repeat("a", 64)} {
		if _, _, err := s.Resolve(ctx, bad); !errors.Is(err, ErrBadKey) {
			t.Errorf("bad key %q: %v", bad, err)
		}
	}
	ks, _ := s.List(ctx, "mill-co")
	if len(ks) != 1 || ks[0].LastUsedMs != now.UnixMilli() || ks[0].Hint != "fxk_"+c.ID+"_…" {
		t.Fatalf("list %+v", ks)
	}
	if ks, _ := s.List(ctx, "other"); len(ks) != 0 {
		t.Fatal("other account sees keys")
	}
	if _, err := s.Revoke(ctx, "other", c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("revoke by other: %v", err)
	}
	r, err := s.Revoke(ctx, "mill-co", c.ID)
	if err != nil || r.RevokedMs == 0 {
		t.Fatalf("revoke %v %+v", err, r)
	}
	if _, _, err := s.Resolve(ctx, c.Secret); !errors.Is(err, ErrBadKey) {
		t.Errorf("revoked key works: %v", err)
	}
	for i := range MaxActive {
		if _, err := s.Create(ctx, "mill-co", "k", Trade); err != nil {
			t.Fatalf("key %d: %v", i, err)
		}
	}
	if _, err := s.Create(ctx, "mill-co", "k", Trade); !errors.Is(err, ErrLimit) {
		t.Errorf("limit: %v", err)
	}
}
