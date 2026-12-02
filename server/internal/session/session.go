// Package session ends the trading day: at the daily close it sends every instrument an
// EndSession command with its settlement price (the last traded price, or the previous
// settlement when it never traded). The engine then cancels DAY orders and adopts the new
// settlement, and the ledger and risk engine run daily variation settlement for futures.
//
// The last completed close is recorded in <data>/session.json, so a close missed while the
// server was down is run once on the next start.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/galmasada-lab/farmexc/engine/book"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// Scheduler runs the daily close.
type Scheduler struct {
	Router *shard.Router
	Dir    string        // data directory holding session.json
	Close  time.Duration // time of day of the close, UTC, as an offset from midnight
	Now    func() time.Time
}

// ParseClose parses "HH:MM" (UTC).
func ParseClose(s string) (time.Duration, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("session close %q must be HH:MM (UTC)", s)
	}
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, nil
}

// Last returns the most recent scheduled close at or before now.
func (s *Scheduler) Last(now time.Time) time.Time {
	now = now.UTC()
	c := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).Add(s.Close)
	if c.After(now) {
		c = c.AddDate(0, 0, -1)
	}
	return c
}

// Next returns the first scheduled close after now.
func (s *Scheduler) Next(now time.Time) time.Time { return s.Last(now).AddDate(0, 0, 1) }

type state struct {
	LastClose time.Time `json:"lastClose"`
}

func (s *Scheduler) path() string { return filepath.Join(s.Dir, "session.json") }

func (s *Scheduler) load() (state, bool, error) {
	var st state
	b, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, false, fmt.Errorf("session.json: %w", err)
	}
	return st, true, nil
}

func (s *Scheduler) save(st state) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp := s.path() + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, s.path())
}

// EndAll ends the session of every instrument and returns how many were settled at a price.
func (s *Scheduler) EndAll() (int, error) {
	syms := s.Router.Symbols()
	sort.Strings(syms)
	settled := 0
	for _, sym := range syms {
		sh, err := s.Router.For(sym)
		if err != nil {
			return settled, err
		}
		var px int64
		if err := sh.Read(func(e *book.Engine) {
			b := e.Book(sym)
			if v, ok := b.Last(); ok {
				px = v
			} else if v, ok := b.Settlement(); ok {
				px = v
			}
		}); err != nil {
			return settled, err
		}
		if _, err := sh.Submit(book.Command{Kind: book.CmdEndSession, Symbol: sym, Settlement: px}); err != nil {
			return settled, err
		}
		if px > 0 {
			settled++
		}
	}
	return settled, nil
}

// CatchUp runs a close missed while the server was down (at most one: positions are settled at
// the current prices either way). On a new data directory it only records the latest close.
// It reports whether a close was run.
func (s *Scheduler) CatchUp() (bool, error) {
	st, ok, err := s.load()
	if err != nil {
		return false, err
	}
	last := s.Last(s.Now())
	if ok && !st.LastClose.Before(last) {
		return false, nil
	}
	ran := false
	if ok {
		if _, err := s.EndAll(); err != nil {
			return false, err
		}
		ran = true
	}
	return ran, s.save(state{LastClose: last})
}

// Run closes the session every day until stop is closed. Errors are passed to report and the
// close is retried a minute later.
func (s *Scheduler) Run(stop <-chan struct{}, report func(error)) {
	for {
		next := s.Next(s.Now())
		if st, ok, err := s.load(); err == nil && ok {
			next = s.Next(st.LastClose) // the close after the last one done (now, if it is overdue)
		}
		wait := max(0, next.Sub(s.Now()))
		select {
		case <-stop:
			return
		case <-time.After(wait):
		}
		for {
			if _, err := s.CatchUp(); err != nil {
				report(err)
				select {
				case <-stop:
					return
				case <-time.After(time.Minute):
					continue
				}
			}
			break
		}
	}
}
