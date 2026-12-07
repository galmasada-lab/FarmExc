package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
)

func TestAdminToken(t *testing.T) {
	secret := strings.Repeat("s", 40)
	env := func(k string) string {
		if k == "FARMEXC_JWT_SECRET" {
			return secret
		}
		return ""
	}
	now := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	if err := adminToken([]string{"gal-ops"}, env, func() time.Time { return now }, &out); err != nil {
		t.Fatal(err)
	}
	tok := strings.SplitN(out.String(), "\n", 2)[0]
	signer, _ := auth.NewSigner([]byte(secret), time.Hour, func() time.Time { return now.Add(11 * time.Hour) })
	c, err := signer.Verify(tok)
	if err != nil || c.Sub != "gal-ops" || c.Role != auth.RoleAdmin || c.Mode != "simulation" {
		t.Fatalf("token does not verify as an admin: %+v %v", c, err)
	}
	if !strings.Contains(out.String(), "valid until 2026-12-07 18:00 UTC") || !strings.Contains(out.String(), "/admin/") {
		t.Fatalf("message: %s", out.String())
	}
	late, _ := auth.NewSigner([]byte(secret), time.Hour, func() time.Time { return now.Add(13 * time.Hour) })
	if _, err := late.Verify(tok); err == nil {
		t.Fatal("token valid after 12 hours")
	}
	out.Reset()
	if err := adminToken(nil, env, time.Now, &out); err != nil || !strings.Contains(out.String(), `"operator"`) {
		t.Fatalf("default name: %v %s", err, out.String())
	}
	for _, c := range []struct {
		args []string
		env  func(string) string
	}{
		{[]string{"Bad Name"}, env},
		{[]string{"mm-sim-1"}, env},
		{[]string{"a", "b"}, env},
		{nil, func(string) string { return "short" }},
	} {
		if err := adminToken(c.args, c.env, time.Now, &out); err == nil {
			t.Fatalf("%v accepted", c.args)
		}
	}
}
