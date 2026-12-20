package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/galmasada-lab/farmexc/server/internal/marketintel"
)

// marketIntelSync is `farmexcd marketintel-sync [source]`: one sync of every official data source
// that is on (or only the one named), printed one line per source.
func marketIntelSync(args []string, getenv func(string) string, w io.Writer) error {
	c, err := LoadConfig(getenv)
	if err != nil {
		return err
	}
	db, err := sql.Open("postgres", c.DB)
	if err != nil {
		return err
	}
	defer db.Close()
	only := ""
	if len(args) > 0 {
		only = args[0]
	}
	mi := marketintel.New(marketintel.FromEnv(getenv), db, nil, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if !mi.Live() {
		return errors.New("official data is off: set FARMEXC_OPEN_DATA=live")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if err := mi.Init(ctx); err != nil {
		return err
	}
	res := mi.SyncAll(ctx, only)
	ids := make([]string, 0, len(res))
	for id := range res {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	failed := 0
	for _, id := range ids {
		if res[id] != nil {
			failed++
			fmt.Fprintf(w, "FAIL %-15s %v\n", id, res[id])
		} else {
			fmt.Fprintf(w, "ok   %s\n", id)
		}
	}
	for _, s := range mi.Sources() {
		if !s.On && (only == "" || only == s.ID) {
			fmt.Fprintf(w, "off  %-15s needs %s\n", s.ID, s.Needs)
		}
	}
	if st, err := mi.Status(ctx); err == nil {
		for _, x := range st {
			fmt.Fprintf(w, "     %-15s last rows %d\n", x.Source, x.Rows)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d source(s) failed", failed)
	}
	if len(res) == 0 {
		return errors.New("no source synced")
	}
	return nil
}

// marketIntelCrossCheck is `farmexcd marketintel-crosscheck [days]`: compares every product that
// two or more sources price in the same country and stage (and, with FARMEXC_AWP_KEY, the
// aggregator agriculturalwholesaleprices.com), and prints the disagreements first. Exit 1 when
// any pair differs by more than marketintel.CheckSpread.
func marketIntelCrossCheck(args []string, getenv func(string) string, w io.Writer) error {
	c, err := LoadConfig(getenv)
	if err != nil {
		return err
	}
	days := 60
	if len(args) > 0 {
		if days, err = strconv.Atoi(args[0]); err != nil || days < 1 {
			return fmt.Errorf("days must be a positive number, not %q", args[0])
		}
	}
	db, err := sql.Open("postgres", c.DB)
	if err != nil {
		return err
	}
	defer db.Close()
	mi := marketintel.New(marketintel.FromEnv(getenv), db, nil, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	rep, err := mi.CrossCheck(ctx, days, true)
	if err != nil {
		return err
	}
	return printCheck(w, rep)
}

func printCheck(w io.Writer, rep *marketintel.CheckReport) error {
	fmt.Fprintf(w, "Cross-check since %s: %d products compared, %d agree (within x%.1f)\n", rep.Since, rep.Compared, rep.Agree, marketintel.CheckSpread)
	if rep.External != "" {
		fmt.Fprintln(w, rep.External)
	}
	for _, r := range rep.Rows {
		mark := "ok  "
		if !r.OK {
			mark = "DIFF"
		}
		srcs := make([]string, 0, len(r.PerKg))
		for s := range r.PerKg {
			srcs = append(srcs, s)
		}
		sort.Strings(srcs)
		parts := make([]string, len(srcs))
		for i, s := range srcs {
			parts[i] = fmt.Sprintf("%s %.2f", s, r.PerKg[s])
		}
		fmt.Fprintf(w, "%s %s FAO %d %s x%.2f  %s/kg: %s\n", mark, r.Country, r.FAO, r.Stage, r.Spread, r.Currency, strings.Join(parts, ", "))
	}
	if rep.Compared > rep.Agree {
		return fmt.Errorf("%d product(s) disagree", rep.Compared-rep.Agree)
	}
	return nil
}
