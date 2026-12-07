package connect

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/logistics"
)

// CheckResult is one connector's live check.
type CheckResult struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Check makes one small read call with each connector that is on, to prove its key works
// (`farmexcd partners-check`, run by `farmexc-set-keys`). Shanghai → Rotterdam is used because
// every main-line carrier serves it. A probe container the partner does not know, or rejects as
// malformed, still proves the key: a bad key answers 401 or 403.
func (s Set) Check(ctx context.Context, now time.Time) []CheckResult {
	var out []CheckResult
	add := func(name string, err error, ok string) {
		r := CheckResult{Name: name, OK: err == nil, Detail: ok}
		if err != nil {
			r.Detail = err.Error()
		}
		out = append(out, r)
	}
	const probe = "MSKU0000000"
	if s.Schedules != nil {
		ss, err := s.Schedules.PointToPoint(ctx, "CNSHA", "NLRTM", now)
		add("DCSA schedules", err, fmt.Sprintf("%d sailings Shanghai → Rotterdam", len(ss)))
	}
	if s.TnT != nil {
		_, err := s.TnT.Events(ctx, probe)
		add("DCSA track & trace", notFoundOK(err), "key accepted")
	}
	if s.Maersk != nil {
		ls, err := s.Maersk.Lanes(ctx, logistics.Ocean, "CNSHA", "NLRTM", false)
		add("Maersk spot offers", err, fmt.Sprintf("%d priced lane(s) Shanghai → Rotterdam", len(ls)))
	}
	if s.Tracking != nil {
		_, err := s.Tracking.Events(ctx, probe)
		add("Terminal49 tracking", notFoundOK(err), "key accepted")
	}
	return out
}

func notFoundOK(err error) error {
	var he *HTTPError
	if errors.Is(err, ErrUnknownContainer) || (errors.As(err, &he) && (he.Status == 404 || he.Status == 400)) {
		return nil
	}
	return err
}

// PrintChecks writes the results and reports whether all passed. With nothing on it says so and
// fails, so a mistyped key file is noticed.
func PrintChecks(w io.Writer, rs []CheckResult) bool {
	if len(rs) == 0 {
		fmt.Fprintln(w, "No partner connector is on (FARMEXC_PARTNERS=live and at least one key are needed).")
		return false
	}
	ok := true
	for _, r := range rs {
		mark := "OK    "
		if !r.OK {
			mark, ok = "FAILED", false
		}
		fmt.Fprintf(w, "%s %-22s %s\n", mark, r.Name, r.Detail)
	}
	return ok
}
