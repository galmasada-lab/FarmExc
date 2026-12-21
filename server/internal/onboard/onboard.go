// Package onboard is easy farmer onboarding: a farmer joins with a phone number and a one-time
// code (no password, no form), shares a location and names one crop, and from that minute gets
// free official prices and weather alerts. The assistant then fills the profile one question at a
// time, by web chat, SMS or WhatsApp, until the farmer is real supply data, and a co-op's vouch or
// an identity check makes the farmer a verified seller who may list produce for sale
// (docs/farmer-onboarding.md).
//
// The ladder:
//
//	rung 1 "joined"    phone verified + location + one crop    → free prices and weather alerts
//	rung 2 "supplier"  + name + what, how much and when          → counted on the supply board
//	rung 3 "verified"  + co-op vouch or approved identity check  → may list and sell
//
// Co-ops and institutions can enroll hundreds of farmers from a list; they vouch for the farmers
// they list. Everything runs in simulation mode (D1).
package onboard

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/galmasada-lab/farmexc/server/internal/agdata"
	"github.com/galmasada-lab/farmexc/server/internal/assistant"
	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

//go:embed schema.sql
var schema string

// Errors the API maps to 4xx.
var (
	ErrInvalid    = errors.New("invalid input")
	ErrNotFarmer  = errors.New("not a farmer account")
	ErrCode       = errors.New("wrong or expired code")
	ErrTooMany    = errors.New("too many codes requested; try again in an hour")
	ErrNoChannel  = errors.New("sign-in by phone opens when SMS is connected at launch")
	ErrNotAllowed = errors.New("not allowed")
)

// Prices is the official market data the welcome digest quotes (package marketintel).
type Prices interface {
	Latest(ctx context.Context, f marketintel.Filter, limit int) ([]marketintel.Series, error)
}

// Weather is the forecast and crop-risk source (package agdata).
type Weather interface {
	Weather(ctx context.Context, c agdata.Coord) (agdata.Report, error)
}

// Assistant answers a farmer's free question (package assistant).
type Assistant interface {
	Answer(ctx context.Context, q assistant.Question) (string, error)
}

// Service stores farmers in the ledger database.
type Service struct {
	DB  *sql.DB
	Now func() time.Time
	// Key keys the phone → account mapping and the code hashes (at least 32 bytes).
	Key []byte
	// Sender delivers codes and assistant replies (nil: none connected yet).
	Sender Sender
	// Demo returns sign-in codes in the API reply when no Sender is connected. Simulation only:
	// it lets people try the flow before SMS is connected at launch.
	Demo bool
	// Identity reports whether the account passed the operator's identity review (package kyc).
	Identity func(ctx context.Context, account string) (bool, error)
	Prices   Prices  // optional
	Weather  Weather // optional
	// Assistant answers free questions with a language model (package assistant); nil or
	// switched off: the rule-based replies only.
	Assistant Assistant
	Log       *slog.Logger
}

// Init creates the tables.
func (s *Service) Init(ctx context.Context) error {
	if len(s.Key) < 32 {
		return errors.New("onboard: key must be at least 32 bytes")
	}
	_, err := s.DB.ExecContext(ctx, schema)
	return err
}

func (s *Service) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

func (s *Service) ms() int64 { return s.now().UnixMilli() }

func (s *Service) log() *slog.Logger {
	if s.Log == nil {
		return slog.Default()
	}
	return s.Log
}

// --- phone numbers and accounts ---

var (
	phoneRe   = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
	accountRe = regexp.MustCompile(`^f-[0-9a-f]{12}$`)
	nameRe    = regexp.MustCompile(`^[\p{L}\p{M}\p{N} .,'&()/-]{2,80}$`)
	spaces    = regexp.MustCompile(`\s+`)
)

// NormalizePhone turns "+254 712-345 678" or "00254712345678" into E.164 "+254712345678".
func NormalizePhone(p string) (string, error) {
	var b strings.Builder
	for i, r := range strings.TrimSpace(p) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0:
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '.' || r == '(' || r == ')':
		default:
			return "", fmt.Errorf("%w: phone number must be digits with the country code, e.g. +254712345678", ErrInvalid)
		}
	}
	out := b.String()
	if strings.HasPrefix(out, "00") {
		out = "+" + out[2:]
	}
	if !phoneRe.MatchString(out) {
		return "", fmt.Errorf("%w: phone number must start with + and the country code, e.g. +254712345678", ErrInvalid)
	}
	return out, nil
}

// AccountFor is the farmer account a phone number signs in to: stable, and not reversible
// without the server key, so the account name never reveals the number.
func (s *Service) AccountFor(phone string) string {
	m := hmac.New(sha256.New, s.Key)
	m.Write([]byte("farmer-account:" + phone))
	return "f-" + hex.EncodeToString(m.Sum(nil))[:12]
}

// IsFarmerAccount reports whether the account name has the farmer form.
func IsFarmerAccount(a string) bool { return accountRe.MatchString(a) }

// MaskPhone shows only the country code and last three digits.
func MaskPhone(p string) string {
	if len(p) < 7 {
		return "***"
	}
	cc := p[:4]
	if c := CountryForPhone(p); c != "" {
		cc = "+" + callingCodeOf(p)
	}
	return cc + " *** " + p[len(p)-3:]
}

// ensure creates the farmer row for a phone number if it is new. verified marks the phone as
// proven (a correct code, or a message that arrived from that number on SMS or WhatsApp).
func (s *Service) ensure(ctx context.Context, phone, channel string, verified bool) (string, error) {
	acct := s.AccountFor(phone)
	now := s.ms()
	ver := int64(0)
	if verified {
		ver = now
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO farmers (account, phone, phone_verified_ms, country, channel, created_ms, updated_ms)
		VALUES ($1, $2, $3, $4, $5, $6, $6)
		ON CONFLICT (account) DO UPDATE SET
			phone_verified_ms = CASE WHEN farmers.phone_verified_ms = 0 THEN EXCLUDED.phone_verified_ms ELSE farmers.phone_verified_ms END,
			channel = CASE WHEN EXCLUDED.phone_verified_ms > 0 THEN EXCLUDED.channel ELSE farmers.channel END,
			updated_ms = EXCLUDED.updated_ms`,
		acct, phone, ver, CountryForPhone(phone), channel, now)
	return acct, err
}

// --- farmer record ---

// Farmer is a farmer's own record.
type Farmer struct {
	Account       string   `json:"account"`
	Phone         string   `json:"phone"`
	PhoneVerified bool     `json:"phoneVerified"`
	Name          string   `json:"name"`
	Village       string   `json:"village"`
	Country       string   `json:"country"`
	Lat           string   `json:"lat,omitempty"`
	Lon           string   `json:"lon,omitempty"`
	Lang          string   `json:"lang"`
	Crops         []string `json:"crops"`
	FarmHaE1      int64    `json:"farmHaE1"` // hectares x 10
	Channel       string   `json:"channel"`
	EnrolledBy    string   `json:"enrolledBy,omitempty"`
	VouchedBy     string   `json:"vouchedBy,omitempty"`
	Invite        string   `json:"invite,omitempty"` // the invite code they joined through
	OptedOut      bool     `json:"optedOut"`
	CreatedMs     int64    `json:"createdMs"`

	latE4, lonE4 sql.NullInt64
	asked        string
}

// Coord returns the farm's location, if shared.
func (f Farmer) Coord() (agdata.Coord, bool) {
	if !f.latE4.Valid || !f.lonE4.Valid {
		return agdata.Coord{}, false
	}
	return agdata.Coord{LatE4: f.latE4.Int64, LonE4: f.lonE4.Int64}, true
}

// Supply is one expected harvest.
type Supply struct {
	Product      string `json:"product"`
	HarvestMonth string `json:"harvestMonth"` // YYYY-MM
	Kg           int64  `json:"kg"`
	Storage      string `json:"storage"` // cold, ambient, field or empty
}

// View is GET /api/v1/farmer/me.
type View struct {
	Farmer Farmer   `json:"farmer"`
	Supply []Supply `json:"supply"`
	Ladder Ladder   `json:"ladder"`
}

const farmerCols = `account, phone, phone_verified_ms, name, village, country, lat_e4, lon_e4, lang, crops,
	farm_ha_e1, channel, enrolled_by, vouched_by, opted_out, created_ms, asked, invite`

func scanFarmer(row interface{ Scan(...any) error }) (Farmer, error) {
	var f Farmer
	var ver int64
	var crops string
	err := row.Scan(&f.Account, &f.Phone, &ver, &f.Name, &f.Village, &f.Country, &f.latE4, &f.lonE4, &f.Lang, &crops,
		&f.FarmHaE1, &f.Channel, &f.EnrolledBy, &f.VouchedBy, &f.OptedOut, &f.CreatedMs, &f.asked, &f.Invite)
	if err != nil {
		return f, err
	}
	f.PhoneVerified = ver > 0
	f.Crops = []string{}
	if crops != "" {
		f.Crops = strings.Split(crops, ",")
	}
	if c, ok := f.Coord(); ok {
		f.Lat, f.Lon = e4(c.LatE4), e4(c.LonE4)
	}
	return f, nil
}

func e4(v int64) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%04d", sign, v/10000, v%10000)
}

func (s *Service) get(ctx context.Context, account string) (Farmer, error) {
	f, err := scanFarmer(s.DB.QueryRowContext(ctx, `SELECT `+farmerCols+` FROM farmers WHERE account = $1`, account))
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFarmer
	}
	return f, err
}

func (s *Service) supply(ctx context.Context, account string) ([]Supply, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT product, harvest_month, kg, storage FROM farmer_supply
		WHERE account = $1 ORDER BY harvest_month, product`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Supply{}
	for rows.Next() {
		var x Supply
		if err := rows.Scan(&x.Product, &x.HarvestMonth, &x.Kg, &x.Storage); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Me returns the farmer's record, expected harvests and place on the ladder.
func (s *Service) Me(ctx context.Context, account string) (View, error) {
	f, err := s.get(ctx, account)
	if err != nil {
		return View{}, err
	}
	sup, err := s.supply(ctx, account)
	if err != nil {
		return View{}, err
	}
	identity := false
	if s.Identity != nil {
		if identity, err = s.Identity(ctx, account); err != nil {
			return View{}, err
		}
	}
	return View{Farmer: f, Supply: sup, Ladder: Climb(f, sup, identity)}, nil
}

// CanSell reports whether a farmer account may list produce for sale. Accounts that are not
// phone-joined farmers (paper-trading accounts, co-ops) are not gated here: farmer is false.
func (s *Service) CanSell(ctx context.Context, account string) (farmer, ok bool, next string, err error) {
	if !IsFarmerAccount(account) {
		return false, false, "", nil
	}
	v, err := s.Me(ctx, account)
	if errors.Is(err, ErrNotFarmer) {
		return false, false, "", nil
	}
	if err != nil {
		return true, false, "", err
	}
	return true, v.Ladder.CanSell, v.Ladder.NextHint, nil
}

// --- joining and the profile ---

// JoinInput is rung 1: one crop and a location. Lat/Lon are decimal degrees.
type JoinInput struct {
	Crop    string `json:"crop"`
	Lat     string `json:"lat"`
	Lon     string `json:"lon"`
	Country string `json:"country"` // optional; defaults to the phone number's country
	Lang    string `json:"lang"`    // optional
}

// Join records the first crop and the location.
func (s *Service) Join(ctx context.Context, account string, in JoinInput) (View, error) {
	crop, ok := CropID(in.Crop)
	if !ok {
		return View{}, fmt.Errorf("%w: choose a crop from the list", ErrInvalid)
	}
	c, err := agdata.ParseCoord(in.Lat, in.Lon)
	if err != nil {
		return View{}, fmt.Errorf("%w: location must be latitude and longitude in degrees", ErrInvalid)
	}
	f, err := s.get(ctx, account)
	if err != nil {
		return View{}, err
	}
	if err := s.setLocation(ctx, account, c); err != nil {
		return View{}, err
	}
	if err := s.addCrop(ctx, f, crop); err != nil {
		return View{}, err
	}
	p := ProfileInput{}
	if in.Country != "" {
		p.Country = &in.Country
	}
	if in.Lang != "" {
		p.Lang = &in.Lang
	}
	if p.Country != nil || p.Lang != nil {
		if _, err := s.Update(ctx, account, p); err != nil {
			return View{}, err
		}
	}
	return s.Me(ctx, account)
}

func (s *Service) setLocation(ctx context.Context, account string, c agdata.Coord) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE farmers SET lat_e4 = $2, lon_e4 = $3, updated_ms = $4 WHERE account = $1`,
		account, c.LatE4, c.LonE4, s.ms())
	return err
}

func (s *Service) addCrop(ctx context.Context, f Farmer, crop string) error {
	for _, c := range f.Crops {
		if c == crop {
			return nil
		}
	}
	crops := append(append([]string{}, f.Crops...), crop)
	if len(crops) > 12 {
		return fmt.Errorf("%w: at most 12 crops", ErrInvalid)
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE farmers SET crops = $2, updated_ms = $3 WHERE account = $1`,
		f.Account, strings.Join(crops, ","), s.ms())
	return err
}

// ProfileInput changes the fields that are set.
type ProfileInput struct {
	Name     *string  `json:"name,omitempty"`
	Village  *string  `json:"village,omitempty"`
	Country  *string  `json:"country,omitempty"`
	Lang     *string  `json:"lang,omitempty"`
	Crops    []string `json:"crops,omitempty"`
	FarmHaE1 *int64   `json:"farmHaE1,omitempty"`
	OptedOut *bool    `json:"optedOut,omitempty"`
}

func cleanName(field, v string, required bool) (string, error) {
	if !utf8.ValidString(v) || strings.ContainsAny(v, "\n\r\t\x00") {
		return "", fmt.Errorf("%w: %s must be one line", ErrInvalid, field)
	}
	v = spaces.ReplaceAllString(strings.TrimSpace(v), " ")
	if v == "" && !required {
		return "", nil
	}
	if !nameRe.MatchString(v) {
		return "", fmt.Errorf("%w: %s must be 2-80 letters, digits, spaces or basic punctuation", ErrInvalid, field)
	}
	return v, nil
}

var countryRe = regexp.MustCompile(`^[A-Z]{2}$`)

// Update changes the profile.
func (s *Service) Update(ctx context.Context, account string, in ProfileInput) (View, error) {
	f, err := s.get(ctx, account)
	if err != nil {
		return View{}, err
	}
	if in.Name != nil {
		if f.Name, err = cleanName("name", *in.Name, false); err != nil {
			return View{}, err
		}
	}
	if in.Village != nil {
		if f.Village, err = cleanName("village", *in.Village, false); err != nil {
			return View{}, err
		}
	}
	if in.Country != nil {
		c := strings.ToUpper(strings.TrimSpace(*in.Country))
		if c != "" && !countryRe.MatchString(c) {
			return View{}, fmt.Errorf("%w: country must be a two-letter code", ErrInvalid)
		}
		f.Country = c
	}
	if in.Lang != nil {
		if !KnownLang(*in.Lang) {
			return View{}, fmt.Errorf("%w: language must be one of %s", ErrInvalid, strings.Join(Langs, ", "))
		}
		f.Lang = *in.Lang
	}
	if in.Crops != nil {
		if len(in.Crops) > 12 {
			return View{}, fmt.Errorf("%w: at most 12 crops", ErrInvalid)
		}
		seen := map[string]bool{}
		out := []string{}
		for _, c := range in.Crops {
			id, ok := CropID(c)
			if !ok {
				return View{}, fmt.Errorf("%w: unknown crop %q", ErrInvalid, c)
			}
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		f.Crops = out
	}
	if in.FarmHaE1 != nil {
		if *in.FarmHaE1 < 0 || *in.FarmHaE1 > 10_000_000 {
			return View{}, fmt.Errorf("%w: farm size must be 0 to 1,000,000 hectares", ErrInvalid)
		}
		f.FarmHaE1 = *in.FarmHaE1
	}
	if in.OptedOut != nil {
		f.OptedOut = *in.OptedOut
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE farmers SET name = $2, village = $3, country = $4, lang = $5, crops = $6,
		farm_ha_e1 = $7, opted_out = $8, updated_ms = $9 WHERE account = $1`,
		account, f.Name, f.Village, f.Country, f.Lang, strings.Join(f.Crops, ","), f.FarmHaE1, f.OptedOut, s.ms())
	if err != nil {
		return View{}, err
	}
	return s.Me(ctx, account)
}

var monthRe = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

// PutSupply adds or replaces one expected harvest (product + month); kg 0 deletes it.
func (s *Service) PutSupply(ctx context.Context, account string, in Supply) (View, error) {
	id, ok := CropID(in.Product)
	if !ok {
		return View{}, fmt.Errorf("%w: choose a crop from the list", ErrInvalid)
	}
	if !monthRe.MatchString(in.HarvestMonth) {
		return View{}, fmt.Errorf("%w: harvest month must be YYYY-MM", ErrInvalid)
	}
	switch in.Storage {
	case "", "cold", "ambient", "field":
	default:
		return View{}, fmt.Errorf("%w: storage must be cold, ambient or field", ErrInvalid)
	}
	if in.Kg < 0 || in.Kg > 100_000_000 {
		return View{}, fmt.Errorf("%w: quantity must be 1 kg to 100,000 t", ErrInvalid)
	}
	f, err := s.get(ctx, account)
	if err != nil {
		return View{}, err
	}
	if in.Kg == 0 {
		_, err = s.DB.ExecContext(ctx, `DELETE FROM farmer_supply WHERE account = $1 AND product = $2 AND harvest_month = $3`,
			account, id, in.HarvestMonth)
	} else {
		var n int
		if err = s.DB.QueryRowContext(ctx, `SELECT count(*) FROM farmer_supply WHERE account = $1`, account).Scan(&n); err != nil {
			return View{}, err
		}
		if n >= 48 {
			return View{}, fmt.Errorf("%w: at most 48 expected harvests", ErrInvalid)
		}
		_, err = s.DB.ExecContext(ctx, `INSERT INTO farmer_supply (account, product, harvest_month, kg, storage, updated_ms)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (account, product, harvest_month) DO UPDATE SET kg = EXCLUDED.kg,
				storage = CASE WHEN EXCLUDED.storage = '' THEN farmer_supply.storage ELSE EXCLUDED.storage END,
				updated_ms = EXCLUDED.updated_ms`, account, id, in.HarvestMonth, in.Kg, in.Storage, s.ms())
		if err == nil {
			err = s.addCrop(ctx, f, id)
		}
	}
	if err != nil {
		return View{}, err
	}
	return s.Me(ctx, account)
}

// --- the supply board ---

// BoardRow is aggregated expected supply. Rows with fewer than MinFarmers farmers are left out,
// so no single farmer's harvest can be read off the board.
type BoardRow struct {
	Product      string `json:"product"`
	Country      string `json:"country"`
	HarvestMonth string `json:"harvestMonth"`
	Kg           int64  `json:"kg"`
	Farmers      int    `json:"farmers"`
	Verified     int    `json:"verified"` // farmers vouched for by a co-op or institution
}

// MinFarmers is the smallest group shown on the public supply board.
const MinFarmers = 3

// Board returns expected supply by product, country and harvest month, from phone-verified
// farmers, for harvests from this month on.
func (s *Service) Board(ctx context.Context) ([]BoardRow, error) {
	from := s.now().UTC().Format("2006-01")
	rows, err := s.DB.QueryContext(ctx, `SELECT x.product, f.country, x.harvest_month, sum(x.kg), count(*),
			count(*) FILTER (WHERE f.vouched_by <> '')
		FROM farmer_supply x JOIN farmers f USING (account)
		WHERE f.phone_verified_ms > 0 AND x.harvest_month >= $1
		GROUP BY 1, 2, 3 HAVING count(*) >= $2
		ORDER BY 3, 1, 2 LIMIT 2000`, from, MinFarmers)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BoardRow{}
	for rows.Next() {
		var r BoardRow
		if err := rows.Scan(&r.Product, &r.Country, &r.HarvestMonth, &r.Kg, &r.Farmers, &r.Verified); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
