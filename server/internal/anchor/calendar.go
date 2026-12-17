package anchor

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultCalendars are the public OpenTimestamps calendars, run free of charge by the
// OpenTimestamps project and others. Each one independently commits our root to Bitcoin.
var DefaultCalendars = []string{
	"https://a.pool.opentimestamps.org",
	"https://b.pool.opentimestamps.org",
	"https://a.pool.eternitywall.com",
}

// Calendars stamps digests at OpenTimestamps calendars.
type Calendars struct {
	URLs   []string
	Client *http.Client // nil = 20 s timeout
}

func (c *Calendars) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (c *Calendars) do(ctx context.Context, method, url string, body []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/vnd.opentimestamps.v1")
	req.Header.Set("User-Agent", "farmexc-anchor/1")
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := c.client().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, int64(maxOTSBytes)+1))
	if err != nil {
		return nil, res.StatusCode, err
	}
	if len(b) > maxOTSBytes {
		return nil, res.StatusCode, errors.New("anchor: calendar answer too large")
	}
	return b, res.StatusCode, nil
}

// Stamp submits the digest to every calendar and merges the answers into one timestamp. It
// succeeds if at least one calendar answered; used lists those that did.
func (c *Calendars) Stamp(ctx context.Context, digest [32]byte) (*Timestamp, []string, error) {
	out := &Timestamp{}
	var used []string
	var errs []error
	for _, u := range c.URLs {
		b, code, err := c.do(ctx, http.MethodPost, strings.TrimRight(u, "/")+"/digest", digest[:])
		if err == nil && code != http.StatusOK {
			err = fmt.Errorf("HTTP %d", code)
		}
		var t *Timestamp
		if err == nil {
			t, err = ParseTimestamp(b)
		}
		if err == nil && len(t.Pendings(digest[:])) == 0 {
			err = errors.New("no pending attestation in the answer")
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", u, err))
			continue
		}
		out.Merge(t)
		used = append(used, u)
	}
	if len(used) == 0 {
		return nil, nil, fmt.Errorf("anchor: no calendar answered: %w", errors.Join(errs...))
	}
	return out, used, nil
}

// Upgrade asks each pending calendar (only those in URLs) whether its commitment is in a Bitcoin
// block yet, and merges the completed parts into t. It reports whether t changed.
func (c *Calendars) Upgrade(ctx context.Context, t *Timestamp, digest [32]byte) (bool, error) {
	allowed := map[string]bool{}
	for _, u := range c.URLs {
		allowed[strings.TrimRight(u, "/")] = true
	}
	changed := false
	var errs []error
	for _, p := range t.Pendings(digest[:]) {
		base := strings.TrimRight(p.URI, "/")
		if !allowed[base] {
			continue
		}
		b, code, err := c.do(ctx, http.MethodGet, base+"/timestamp/"+hex.EncodeToString(p.Commitment), nil)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if code == http.StatusNotFound {
			continue // not in a block yet
		}
		if code != http.StatusOK {
			errs = append(errs, fmt.Errorf("%s: HTTP %d", base, code))
			continue
		}
		up, err := ParseTimestamp(b)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", base, err))
			continue
		}
		if len(up.BitcoinHeights()) == 0 {
			continue
		}
		p.node.Merge(up)
		changed = true
	}
	return changed, errors.Join(errs...)
}
