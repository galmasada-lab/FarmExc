package connect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// maxBody caps a partner response (a schedule or event list is far smaller).
const maxBody = 4 << 20

// HTTPError is a partner answering with a non-2xx status.
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("connect: partner answered %d: %s", e.Status, e.Body)
}

// ErrBadResponse is a partner answer that cannot be read.
var ErrBadResponse = errors.New("connect: unreadable partner response")

func doJSON(ctx context.Context, hc *http.Client, req *http.Request, out any) error {
	req = req.WithContext(ctx)
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b := strings.TrimSpace(string(body))
		if len(b) > 200 {
			b = b[:200]
		}
		return &HTTPError{Status: resp.StatusCode, Body: b}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%w: %v", ErrBadResponse, err)
	}
	return nil
}

// cents parses a decimal amount ("2450", "2450.5", "2450.50") into integer cents without floats
// (D3). More than two decimals are rounded half up.
func cents(s string) (int64, error) {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	var c int64
	for _, r := range whole {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%w: amount %q", ErrBadResponse, s)
		}
		c = c*10 + int64(r-'0')
		if c > 1<<50 {
			return 0, fmt.Errorf("%w: amount %q too large", ErrBadResponse, s)
		}
	}
	c *= 100
	for i, r := range frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%w: amount %q", ErrBadResponse, s)
		}
		switch {
		case i == 0:
			c += int64(r-'0') * 10
		case i == 1:
			c += int64(r - '0')
		case i == 2 && r >= '5':
			c++
		}
	}
	if neg {
		c = -c
	}
	return c, nil
}

// amount reads a JSON number or string amount.
type amount string

func (a *amount) UnmarshalJSON(b []byte) error {
	var n json.Number
	if err := json.Unmarshal(b, &n); err == nil {
		*a = amount(n)
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*a = amount(s)
	return nil
}

// setKey puts an API key in header (default API-Key) when the key is set.
func setKey(req *http.Request, header, key string) {
	if key == "" {
		return
	}
	if header == "" {
		header = "API-Key"
	}
	req.Header.Set(header, key)
}
