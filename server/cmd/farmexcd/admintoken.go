package main

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/auth"
)

// AdminTokenTTL is how long an operator token printed by `farmexcd admin-token` is valid.
const AdminTokenTTL = 12 * time.Hour

// adminToken implements `farmexcd admin-token [name]`: it prints a 12-hour operator (admin) token
// signed with FARMEXC_JWT_SECRET. Only someone with a shell on the server (where the secret
// lives) can mint one; the token is pasted into the site's /admin/ page. There are no operator
// passwords to store or leak until operator login is built (ARCHITECTURE.md §9).
func adminToken(args []string, getenv func(string) string, now func() time.Time, out io.Writer) error {
	name := "operator"
	switch len(args) {
	case 0:
	case 1:
		name = args[0]
	default:
		return errors.New("usage: farmexcd admin-token [operator-name]")
	}
	if !auth.ValidAccount(name, auth.RoleAdmin) {
		return fmt.Errorf("operator name %q: use 3-32 lowercase letters, digits, - or _", name)
	}
	secret := []byte(getenv("FARMEXC_JWT_SECRET"))
	if len(secret) < 32 {
		return errors.New("FARMEXC_JWT_SECRET must be set to at least 32 characters (it is in /etc/farmexc/env on the server)")
	}
	signer, err := auth.NewSigner(secret, AdminTokenTTL, now)
	if err != nil {
		return err
	}
	tok, c, err := signer.Issue(name, auth.RoleAdmin)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s\n\nOperator token for %q, valid until %s (simulation mode).\nPaste it on https://www.farmexc.com/admin/ . Anyone holding it can halt markets and settle deliveries: do not share it.\n",
		tok, name, time.Unix(c.Exp, 0).UTC().Format("2006-01-02 15:04 UTC"))
	return err
}
