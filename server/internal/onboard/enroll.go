package onboard

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/galmasada-lab/farmexc/server/internal/agdata"
)

// MaxEnroll is the most farmers one enrollment request may list.
const MaxEnroll = 1000

// EnrollRow is one farmer on a co-op's or ministry's list. Only Phone is required.
type EnrollRow struct {
	Phone   string `json:"phone"`
	Name    string `json:"name"`
	Village string `json:"village"`
	Crop    string `json:"crop"`
	Lat     string `json:"lat"`
	Lon     string `json:"lon"`
}

// EnrollResult says what happened to one row.
type EnrollResult struct {
	Row     int    `json:"row"` // 1-based
	Account string `json:"account,omitempty"`
	Status  string `json:"status"` // added, updated, invalid
	Error   string `json:"error,omitempty"`
}

// Enroll adds the farmers on an organisation's list. The organisation vouches for each farmer it
// lists (unless another organisation already does). A farmer's phone counts as confirmed only
// when the farmer answers from it, so the welcome message goes out and the farmer replies to
// claim the account. Rows that fail are reported and the rest are kept.
func (s *Service) Enroll(ctx context.Context, org string, rows []EnrollRow) ([]EnrollResult, error) {
	if len(rows) == 0 || len(rows) > MaxEnroll {
		return nil, fmt.Errorf("%w: send 1 to %d farmers at a time", ErrInvalid, MaxEnroll)
	}
	out := make([]EnrollResult, 0, len(rows))
	for i, r := range rows {
		res := EnrollResult{Row: i + 1}
		acct, added, err := s.enrollOne(ctx, org, r)
		switch {
		case errors.Is(err, ErrInvalid):
			res.Status, res.Error = "invalid", strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")
		case err != nil:
			return out, err
		case added:
			res.Status, res.Account = "added", acct
		default:
			res.Status, res.Account = "updated", acct
		}
		out = append(out, res)
	}
	return out, nil
}

func (s *Service) enrollOne(ctx context.Context, org string, r EnrollRow) (string, bool, error) {
	phone, err := NormalizePhone(r.Phone)
	if err != nil {
		return "", false, err
	}
	name, err := cleanName("name", r.Name, false)
	if err != nil {
		return "", false, err
	}
	village, err := cleanName("village", r.Village, false)
	if err != nil {
		return "", false, err
	}
	crop := ""
	if strings.TrimSpace(r.Crop) != "" {
		var ok bool
		if crop, ok = CropID(r.Crop); !ok {
			return "", false, fmt.Errorf("%w: unknown crop %q", ErrInvalid, r.Crop)
		}
	}
	var coord *agdata.Coord
	if r.Lat != "" || r.Lon != "" {
		c, err := agdata.ParseCoord(r.Lat, r.Lon)
		if err != nil {
			return "", false, fmt.Errorf("%w: location must be latitude and longitude in degrees", ErrInvalid)
		}
		coord = &c
	}
	acct := s.AccountFor(phone)
	now := s.ms()
	var inserted bool
	err = s.DB.QueryRowContext(ctx, `INSERT INTO farmers (account, phone, country, channel, enrolled_by, vouched_by, vouched_ms, created_ms, updated_ms)
		VALUES ($1, $2, $3, 'sms', $4, $4, $5, $5, $5)
		ON CONFLICT (account) DO UPDATE SET
			enrolled_by = CASE WHEN farmers.enrolled_by = '' THEN EXCLUDED.enrolled_by ELSE farmers.enrolled_by END,
			vouched_by  = CASE WHEN farmers.vouched_by = '' THEN EXCLUDED.vouched_by ELSE farmers.vouched_by END,
			vouched_ms  = CASE WHEN farmers.vouched_by = '' THEN EXCLUDED.vouched_ms ELSE farmers.vouched_ms END,
			updated_ms  = EXCLUDED.updated_ms
		RETURNING (xmax = 0)`, acct, phone, CountryForPhone(phone), org, now).Scan(&inserted)
	if err != nil {
		return "", false, err
	}
	// Fill only what the farmer has not said themselves.
	if _, err := s.DB.ExecContext(ctx, `UPDATE farmers SET
			name = CASE WHEN name = '' THEN $2 ELSE name END,
			village = CASE WHEN village = '' THEN $3 ELSE village END
		WHERE account = $1`, acct, name, village); err != nil {
		return "", false, err
	}
	if coord != nil {
		if _, err := s.DB.ExecContext(ctx, `UPDATE farmers SET lat_e4 = $2, lon_e4 = $3 WHERE account = $1 AND lat_e4 IS NULL`,
			acct, coord.LatE4, coord.LonE4); err != nil {
			return "", false, err
		}
	}
	if crop != "" {
		f, err := s.get(ctx, acct)
		if err != nil {
			return "", false, err
		}
		if err := s.addCrop(ctx, f, crop); err != nil {
			return "", false, err
		}
	}
	if inserted && s.Sender != nil {
		f, err := s.get(ctx, acct)
		if err == nil {
			err = s.Sender.Send(ctx, Outbound{To: phone, Channel: ChannelSMS, Text: T(f.Lang, "enrolled", org)})
		}
		if err != nil {
			s.log().Warn("onboard: welcome message", "account", acct, "err", err)
		}
	}
	return acct, inserted, nil
}

// Vouch records (or withdraws) an organisation's vouch for a farmer. Withdrawing is allowed only
// to the organisation that vouched.
func (s *Service) Vouch(ctx context.Context, org, account string, vouch bool) (Member, error) {
	f, err := s.get(ctx, account)
	if err != nil {
		return Member{}, err
	}
	switch {
	case vouch && f.VouchedBy != "" && f.VouchedBy != org:
		return Member{}, fmt.Errorf("%w: another organisation already vouches for this farmer", ErrNotAllowed)
	case !vouch && f.VouchedBy != org:
		return Member{}, fmt.Errorf("%w: only the organisation that vouched can withdraw it", ErrNotAllowed)
	}
	by, at := "", int64(0)
	if vouch {
		by, at = org, s.ms()
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE farmers SET vouched_by = $2, vouched_ms = $3, updated_ms = $4 WHERE account = $1`,
		account, by, at, s.ms()); err != nil {
		return Member{}, err
	}
	f.VouchedBy = by
	return s.member(ctx, f)
}

// Member is a farmer as their organisation sees them: no full phone number.
type Member struct {
	Account       string   `json:"account"`
	Name          string   `json:"name"`
	Village       string   `json:"village"`
	Phone         string   `json:"phone"` // masked
	PhoneVerified bool     `json:"phoneVerified"`
	Crops         []string `json:"crops"`
	Vouched       bool     `json:"vouched"`
	Invited       bool     `json:"invited"` // joined through the organisation's invite link
	Rung          int      `json:"rung"`
	Score         int      `json:"score"`
	Next          string   `json:"next,omitempty"`
}

func (s *Service) member(ctx context.Context, f Farmer) (Member, error) {
	sup, err := s.supply(ctx, f.Account)
	if err != nil {
		return Member{}, err
	}
	identity := false
	if s.Identity != nil {
		if identity, err = s.Identity(ctx, f.Account); err != nil {
			return Member{}, err
		}
	}
	l := Climb(f, sup, identity)
	return Member{Account: f.Account, Name: f.Name, Village: f.Village, Phone: MaskPhone(f.Phone), PhoneVerified: f.PhoneVerified,
		Crops: f.Crops, Vouched: f.VouchedBy != "", Invited: f.Invite != "", Rung: l.Rung, Score: l.Score, Next: l.Next}, nil
}

// Members lists the farmers an organisation enrolled or vouches for.
func (s *Service) Members(ctx context.Context, org string) ([]Member, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+farmerCols+` FROM farmers
		WHERE enrolled_by = $1 OR vouched_by = $1
			OR invite IN (SELECT code FROM farmer_invites WHERE org_account = $1)
		ORDER BY name, account LIMIT 5000`, org)
	if err != nil {
		return nil, err
	}
	var fs []Farmer
	for rows.Next() {
		f, err := scanFarmer(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		fs = append(fs, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Member, 0, len(fs))
	for _, f := range fs {
		m, err := s.member(ctx, f)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}
