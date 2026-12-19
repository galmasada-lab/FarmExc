package onboard

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// InviteBase is the public link a farmer opens; the invite code is appended.
const InviteBase = "https://farmexc.com/farmers/?i="

// MaxInvites is the most invites one request may create.
const MaxInvites = 1000

// Invite is an organisation's invite link.
type Invite struct {
	Code       string `json:"code"`
	Link       string `json:"link"`
	WhatsApp   string `json:"whatsappLink,omitempty"` // wa.me link with "JOIN <code>" typed in
	OrgName    string `json:"orgName"`
	Country    string `json:"country,omitempty"`
	Ref        string `json:"ref,omitempty"`        // outreach database id
	OrgAccount string `json:"orgAccount,omitempty"` // set once the organisation has an account
	Active     bool   `json:"active"`
	Joined     int    `json:"joined"`    // farmers who joined through it
	Confirmed  int    `json:"confirmed"` // of those, with a confirmed phone
	CreatedMs  int64  `json:"createdMs"`
}

// InviteInput names an organisation to invite.
type InviteInput struct {
	OrgName string `json:"orgName"`
	Country string `json:"country"`
	Ref     string `json:"ref"`
}

var (
	codeRe = regexp.MustCompile(`^[a-z0-9]{8}$`)
	refRe  = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)
	joinRe = regexp.MustCompile(`(?i)^\s*(?:join|jiunge|rejoindre|unirse|unir|aderir|entrar|انضمام|انضم|הצטרף|הצטרפות)?\s*([a-z0-9]{8})\s*$`)
)

const codeAlphabet = "abcdefghjkmnpqrstuvwxyz23456789" // no 0/o, 1/l/i

func newCode() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(b), nil
}

const inviteCols = `i.code, i.org_name, i.country, i.ref, i.org_account, i.active, i.created_ms,
	(SELECT count(*) FROM farmers f WHERE f.invite = i.code),
	(SELECT count(*) FROM farmers f WHERE f.invite = i.code AND f.phone_verified_ms > 0)`

func scanInvite(row interface{ Scan(...any) error }) (Invite, error) {
	var x Invite
	err := row.Scan(&x.Code, &x.OrgName, &x.Country, &x.Ref, &x.OrgAccount, &x.Active, &x.CreatedMs, &x.Joined, &x.Confirmed)
	x.Link = InviteBase + x.Code
	return x, err
}

func (s *Service) invite(ctx context.Context, where string, arg any) (Invite, error) {
	x, err := scanInvite(s.DB.QueryRowContext(ctx, `SELECT `+inviteCols+` FROM farmer_invites i WHERE `+where, arg))
	if errors.Is(err, sql.ErrNoRows) {
		return x, fmt.Errorf("%w: no such invite", ErrInvalid)
	}
	return x, err
}

func (s *Service) createInvite(ctx context.Context, in InviteInput, orgAccount string) (Invite, error) {
	name, err := cleanName("orgName", in.OrgName, true)
	if err != nil {
		return Invite{}, err
	}
	country := strings.ToUpper(strings.TrimSpace(in.Country))
	if country != "" && !countryRe.MatchString(country) {
		return Invite{}, fmt.Errorf("%w: country must be a two-letter code", ErrInvalid)
	}
	ref := strings.TrimSpace(in.Ref)
	if ref != "" && !refRe.MatchString(ref) {
		return Invite{}, fmt.Errorf("%w: ref must be 1-64 letters, digits or . _ : -", ErrInvalid)
	}
	if ref != "" {
		if x, err := s.invite(ctx, `i.ref = $1`, ref); err == nil {
			return x, nil // one invite per outreach record
		}
	}
	for try := 0; try < 5; try++ {
		code, err := newCode()
		if err != nil {
			return Invite{}, err
		}
		res, err := s.DB.ExecContext(ctx, `INSERT INTO farmer_invites (code, org_name, country, ref, org_account, created_ms)
			VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING`, code, name, country, ref, orgAccount, s.ms())
		if err != nil {
			return Invite{}, err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			return s.invite(ctx, `i.code = $1`, code)
		}
		if ref != "" { // lost a race on the same ref
			if x, err := s.invite(ctx, `i.ref = $1`, ref); err == nil {
				return x, nil
			}
		}
	}
	return Invite{}, errors.New("onboard: could not draw a free invite code")
}

// CreateInvites creates (or returns the existing) invites for organisations, for the operator.
func (s *Service) CreateInvites(ctx context.Context, ins []InviteInput) ([]Invite, error) {
	if len(ins) == 0 || len(ins) > MaxInvites {
		return nil, fmt.Errorf("%w: send 1 to %d organisations at a time", ErrInvalid, MaxInvites)
	}
	out := make([]Invite, 0, len(ins))
	for i, in := range ins {
		x, err := s.createInvite(ctx, in, "")
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", i+1, err)
		}
		out = append(out, x)
	}
	return out, nil
}

// OrgInvite returns a registered organisation's own invite, creating it on first use.
func (s *Service) OrgInvite(ctx context.Context, orgAccount, orgName, country string) (Invite, error) {
	if x, err := s.invite(ctx, `i.org_account = $1 ORDER BY i.created_ms LIMIT 1`, orgAccount); err == nil {
		return x, nil
	} else if !errors.Is(err, ErrInvalid) {
		return Invite{}, err
	}
	return s.createInvite(ctx, InviteInput{OrgName: orgName, Country: country}, orgAccount)
}

// LinkInvite hands an invite (and the farmers who joined through it) to an organisation's
// account, once the organisation has joined FarmExc.
func (s *Service) LinkInvite(ctx context.Context, code, orgAccount string) (Invite, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE farmer_invites SET org_account = $2 WHERE code = $1`, code, orgAccount)
	if err != nil {
		return Invite{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Invite{}, fmt.Errorf("%w: no such invite", ErrInvalid)
	}
	return s.invite(ctx, `i.code = $1`, code)
}

// Invites lists every invite with how many farmers joined through it.
func (s *Service) Invites(ctx context.Context) ([]Invite, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+inviteCols+` FROM farmer_invites i ORDER BY i.created_ms DESC, i.code LIMIT 5000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invite{}
	for rows.Next() {
		x, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// PublicInvite is what the landing page shows about an invite.
type PublicInvite struct {
	Code    string `json:"code"`
	OrgName string `json:"orgName"`
	Country string `json:"country,omitempty"`
}

// CountryOrg is an organisation listed on a country page with its join link.
type CountryOrg struct {
	OrgName  string `json:"orgName"`
	Code     string `json:"code"`
	Link     string `json:"link"`
	WhatsApp string `json:"whatsappLink,omitempty"`
	Joined   int    `json:"joined"`
}

// CountryOrgs lists the active invites of one country's organisations, those with the most
// farmers first, for the public country page. The outreach reference and account stay private.
func (s *Service) CountryOrgs(ctx context.Context, country string) ([]CountryOrg, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	if !countryRe.MatchString(country) {
		return nil, fmt.Errorf("%w: country must be a two-letter code", ErrInvalid)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+inviteCols+` FROM farmer_invites i WHERE i.country = $1 AND i.active
		ORDER BY 8 DESC, i.org_name, i.code LIMIT 200`, country)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CountryOrg{}
	for rows.Next() {
		x, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, CountryOrg{OrgName: x.OrgName, Code: x.Code, Link: x.Link, Joined: x.Joined})
	}
	return out, rows.Err()
}

// InviteInfo returns an active invite for the landing page.
func (s *Service) InviteInfo(ctx context.Context, code string) (PublicInvite, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	if !codeRe.MatchString(code) {
		return PublicInvite{}, fmt.Errorf("%w: no such invite", ErrInvalid)
	}
	x, err := s.invite(ctx, `i.code = $1 AND i.active`, code)
	if err != nil {
		return PublicInvite{}, err
	}
	return PublicInvite{Code: x.Code, OrgName: x.OrgName, Country: x.Country}, nil
}

// UseInvite attributes a farmer to the invite they joined through. The first invite counts.
func (s *Service) UseInvite(ctx context.Context, account, code string) (PublicInvite, error) {
	p, err := s.InviteInfo(ctx, code)
	if err != nil {
		return p, err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE farmers SET invite = $2, updated_ms = $3 WHERE account = $1 AND invite = ''`,
		account, p.Code, s.ms())
	return p, err
}
