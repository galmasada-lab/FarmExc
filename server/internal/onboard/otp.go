package onboard

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
)

// One-time sign-in codes: 6 digits, valid 10 minutes, 5 tries, at most 5 codes per number per
// hour. Only a keyed hash of the code is stored.
const (
	codeTTLms     = 10 * 60 * 1000
	codeTries     = 5
	codesPerHour  = 5
	sendWindowMs  = 60 * 60 * 1000
	codeDigits    = 6
	codeMaxNumber = 1_000_000
)

func (s *Service) codeHash(phone, code string) []byte {
	m := hmac.New(sha256.New, s.Key)
	m.Write([]byte("farmer-code:" + phone + ":" + code))
	return m.Sum(nil)
}

// StartSignIn sends a sign-in code to the phone number. With no sender connected and Demo on,
// the code is returned so the flow can be tried in the simulation; otherwise it is never returned.
func (s *Service) StartSignIn(ctx context.Context, phoneIn, lang string) (demoCode string, err error) {
	phone, err := NormalizePhone(phoneIn)
	if err != nil {
		return "", err
	}
	if s.Sender == nil && !s.Demo {
		return "", ErrNoChannel
	}
	if s.Sender == nil {
		// Demo codes are shown on screen, so they prove nothing: never let one open an account
		// that a co-op enrolled or that was confirmed from the phone itself (SMS, WhatsApp).
		var protected bool
		err := s.DB.QueryRowContext(ctx, `SELECT enrolled_by <> '' OR channel <> 'web' FROM farmers WHERE phone = $1`, phone).Scan(&protected)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if protected {
			return "", ErrNoChannel
		}
	}
	n, err := rand.Int(rand.Reader, big.NewInt(codeMaxNumber))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%0*d", codeDigits, n.Int64())
	now := s.ms()
	var sends int
	err = s.DB.QueryRowContext(ctx, `INSERT INTO farmer_otps (phone, code_hash, expires_ms, attempts, window_ms, sends)
		VALUES ($1, $2, $3, 0, $4, 1)
		ON CONFLICT (phone) DO UPDATE SET
			code_hash = EXCLUDED.code_hash, expires_ms = EXCLUDED.expires_ms, attempts = 0,
			sends = CASE WHEN farmer_otps.window_ms + $5 <= $4 THEN 1 ELSE farmer_otps.sends + 1 END,
			window_ms = CASE WHEN farmer_otps.window_ms + $5 <= $4 THEN $4 ELSE farmer_otps.window_ms END
		RETURNING sends`, phone, s.codeHash(phone, code), now+codeTTLms, now, int64(sendWindowMs)).Scan(&sends)
	if err != nil {
		return "", err
	}
	if sends > codesPerHour {
		// The stored code was replaced; make it unusable so hammering does not help either.
		_, _ = s.DB.ExecContext(ctx, `UPDATE farmer_otps SET attempts = $2 WHERE phone = $1`, phone, codeTries)
		return "", ErrTooMany
	}
	if !KnownLang(lang) {
		lang = "en"
	}
	if s.Sender == nil {
		return code, nil
	}
	if err := s.Sender.Send(ctx, Outbound{To: phone, Channel: ChannelSMS, Text: T(lang, "code", code)}); err != nil {
		return "", fmt.Errorf("send code: %w", err)
	}
	return "", nil
}

// FinishSignIn checks the code and returns the farmer account the number signs in to, creating
// it on first sign-in.
func (s *Service) FinishSignIn(ctx context.Context, phoneIn, code string) (string, error) {
	phone, err := NormalizePhone(phoneIn)
	if err != nil {
		return "", err
	}
	if len(code) != codeDigits {
		return "", ErrCode
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var hash []byte
	var expires int64
	var attempts int
	err = tx.QueryRowContext(ctx, `SELECT code_hash, expires_ms, attempts FROM farmer_otps WHERE phone = $1 FOR UPDATE`, phone).
		Scan(&hash, &expires, &attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrCode
	}
	if err != nil {
		return "", err
	}
	if attempts >= codeTries || s.ms() >= expires {
		return "", ErrCode
	}
	if !hmac.Equal(hash, s.codeHash(phone, code)) {
		if _, err := tx.ExecContext(ctx, `UPDATE farmer_otps SET attempts = attempts + 1 WHERE phone = $1`, phone); err != nil {
			return "", err
		}
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return "", ErrCode
	}
	// Used: expire it, keep the row so the hourly sending limit still counts.
	if _, err := tx.ExecContext(ctx, `UPDATE farmer_otps SET attempts = $2, expires_ms = 0 WHERE phone = $1`, phone, codeTries); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return s.ensure(ctx, phone, "web", true)
}
