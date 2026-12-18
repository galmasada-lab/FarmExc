package agdata

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ErrBadCoord is an unusable latitude or longitude.
var ErrBadCoord = errors.New("agdata: lat must be -90..90 and lon -180..180, at most 4 decimals")

// Coord is a position in ten-thousandths of a degree (no floats on the wire, D3).
type Coord struct{ LatE4, LonE4 int64 }

// ParseCoord reads decimal degrees such as "-1.2921" and "36.8219".
func ParseCoord(lat, lon string) (Coord, error) {
	a, err1 := parseE4(lat)
	b, err2 := parseE4(lon)
	if err1 != nil || err2 != nil || a < -900000 || a > 900000 || b < -1800000 || b > 1800000 {
		return Coord{}, ErrBadCoord
	}
	return Coord{a, b}, nil
}

func parseE4(s string) (int64, error) {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" || len(whole) > 3 || len(frac) > 4 {
		return 0, ErrBadCoord
	}
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, ErrBadCoord
		}
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt((frac + "0000")[:4], 10, 64)
	v := w*10000 + f
	if neg {
		v = -v
	}
	return v, nil
}

// Rounded returns the position rounded to 2 decimals (about 1 km): what leaves FarmExc.
func (c Coord) Rounded() Coord {
	r := func(v int64) int64 {
		if v < 0 {
			return -((-v + 50) / 100 * 100)
		}
		return (v + 50) / 100 * 100
	}
	return Coord{r(c.LatE4), r(c.LonE4)}
}

// Lat and Lon format the position as decimal degrees with 4 decimals at most.
func (c Coord) Lat() string { return e4(c.LatE4) }
func (c Coord) Lon() string { return e4(c.LonE4) }

func e4(v int64) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	s := fmt.Sprintf("%s%d.%04d", sign, v/10000, v%10000)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

func (c Coord) key() string { return c.Lat() + "," + c.Lon() }

// tenths converts a JSON number to an integer count of tenths, rounding half away from zero.
// ok is false for a missing value or a fill value (NASA POWER uses -999).
func tenths(n json.Number) (int64, bool) {
	if n == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(n), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= -999 {
		return 0, false
	}
	return int64(math.Round(f * 10)), true
}

func ptr(v int64) *int64 { return &v }
