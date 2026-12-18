package marketintel

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// hundredths parses a published decimal ("263.65", "€263,65", "1,480.5", "1480") into
// hundredths, rounding half away from zero. A comma is the decimal mark when it is the only
// separator and is followed by one or two digits (European style).
func hundredths(s string) (int64, error) {
	s = strings.TrimSpace(s)
	s = strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || r == '.' || r == ',' || r == '-' {
			return r
		}
		return -1
	}, s)
	if s == "" || s == "-" {
		return 0, fmt.Errorf("no number")
	}
	if strings.Contains(s, ",") {
		if i := strings.LastIndex(s, ","); !strings.Contains(s, ".") && len(s)-i-1 <= 2 && strings.Count(s, ",") == 1 {
			s = s[:i] + "." + s[i+1:]
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > 1e15 {
		return 0, fmt.Errorf("bad number %q", s)
	}
	frac += "000"
	f, err := strconv.ParseInt(frac[:3], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("bad number %q", s)
	}
	v := w*100 + (f+5)/10
	if neg {
		v = -v
	}
	return v, nil
}

// dmy turns "17/12/2026" into "2026-12-17".
func dmy(s string) (string, error) {
	t, err := time.Parse("02/01/2006", strings.TrimSpace(s))
	if err != nil {
		return "", err
	}
	return t.Format("2006-01-02"), nil
}

// monthStart turns "2026-11", "2026M11" or "2026-11-15" into "2026-11-01".
func monthStart(s string) (string, error) {
	s = strings.TrimSpace(s)
	s = strings.Replace(s, "M", "-", 1)
	if len(s) >= 7 {
		if t, err := time.Parse("2006-01", s[:7]); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("bad month %q", s)
}
