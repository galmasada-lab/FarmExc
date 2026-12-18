package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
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
