package agdata

import (
	"context"
	"fmt"
	"io"
)

// PrintCheck makes one weather and one field call for a farm near Nairobi and prints what each
// source answered (`farmexcd agdata-check`). It returns false when a source that is on failed.
func PrintCheck(ctx context.Context, w io.Writer, s *Service) bool {
	if !s.Live() {
		fmt.Fprintln(w, "outside data is off (set FARMEXC_OPEN_DATA=live)")
		return true
	}
	c := Coord{LatE4: -12900, LonE4: 368200}
	ok := true
	r, err := s.Weather(ctx, c)
	if err != nil {
		fmt.Fprintln(w, "FAIL weather:", err)
		ok = false
	} else {
		fmt.Fprintf(w, "ok   MET Norway forecast: %d days\n", len(r.Forecast))
		fmt.Fprintf(w, "ok   NASA POWER recent: %d days\n", len(r.Recent))
		if s.cfg.TomorrowNowToken != "" {
			fmt.Fprintf(w, "ok   TomorrowNow Africa forecast: %d days\n", len(r.AfricaForecast))
		}
		for _, p := range r.Problems {
			fmt.Fprintln(w, "FAIL", p)
			ok = false
		}
		fmt.Fprintf(w, "     %d risk signal(s)\n", len(r.Signals))
	}
	if s.cfg.ALUKey != "" {
		f, err := s.Fields(ctx, Coord{LatE4: 186200, LonE4: 730800}) // Pune district, India
		if err != nil {
			fmt.Fprintln(w, "FAIL Google field mapping:", err)
			ok = false
		} else {
			fmt.Fprintf(w, "ok   Google field mapping: %d fields, %d m²\n", f.FieldCount, f.FieldAreaM2)
		}
	}
	return ok
}
