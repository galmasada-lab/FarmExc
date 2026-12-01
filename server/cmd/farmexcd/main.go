// Command farmexcd is the FarmExc exchange server: REST gateway in front of the sharded matching
// engine. It runs in simulation mode only (ARCHITECTURE.md D1).
//
// Environment:
//
//	FARMEXC_MODE        must be "simulation" (default); anything else refuses to start
//	FARMEXC_LISTEN      listen address (default ":8080")
//	FARMEXC_DATA        journal directory (default "/var/lib/farmexc/journal")
//	FARMEXC_SHARDS      engine shards (default 2; fixed for a data directory)
//	FARMEXC_JWT_SECRET  token signing secret, at least 32 bytes (required)
//	FARMEXC_HORIZON     months of futures to list (default 12)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/galmasada-lab/farmexc/engine/contracts"
	"github.com/galmasada-lab/farmexc/server/internal/api"
	"github.com/galmasada-lab/farmexc/server/internal/auth"
	"github.com/galmasada-lab/farmexc/server/internal/marketdata"
	"github.com/galmasada-lab/farmexc/server/internal/refdata"
	"github.com/galmasada-lab/farmexc/server/internal/shard"
)

// Config is the server configuration.
type Config struct {
	Listen  string
	Data    string
	Shards  int
	Secret  []byte
	Horizon int
}

// LoadConfig reads the environment. It refuses any mode other than simulation.
func LoadConfig(getenv func(string) string) (Config, error) {
	c := Config{Listen: ":8080", Data: "/var/lib/farmexc/journal", Shards: 2, Horizon: 12}
	if m := getenv("FARMEXC_MODE"); m != "" && m != api.Mode {
		return c, fmt.Errorf("FARMEXC_MODE=%q: this build only runs in simulation mode (ARCHITECTURE.md D1)", m)
	}
	if v := getenv("FARMEXC_LISTEN"); v != "" {
		c.Listen = v
	}
	if v := getenv("FARMEXC_DATA"); v != "" {
		c.Data = v
	}
	for name, dst := range map[string]*int{"FARMEXC_SHARDS": &c.Shards, "FARMEXC_HORIZON": &c.Horizon} {
		if v := getenv(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 64 {
				return c, fmt.Errorf("%s must be an integer from 1 to 64", name)
			}
			*dst = n
		}
	}
	c.Secret = []byte(getenv("FARMEXC_JWT_SECRET"))
	if len(c.Secret) < 32 {
		return c, errors.New("FARMEXC_JWT_SECRET must be set to at least 32 characters")
	}
	return c, nil
}

// Build opens the engine and returns the HTTP server and a close function.
func Build(c Config, now func() time.Time) (*http.Server, func() error, error) {
	if now == nil {
		now = time.Now
	}
	hub := marketdata.NewHub(c.Shards)
	r, err := shard.Open(c.Data, c.Shards, contracts.All(now(), c.Horizon), refdata.Opening, shard.Options{Now: now, OnCommit: hub.OnCommit})
	if err != nil {
		return nil, nil, err
	}
	hub.SetRouter(r)
	signer, err := auth.NewSigner(c.Secret, 12*time.Hour, now)
	if err != nil {
		r.Close()
		return nil, nil, err
	}
	srv := &http.Server{
		Addr:              c.Listen,
		Handler:           (&api.Server{Router: r, Signer: signer, Hub: hub}).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	return srv, r.Close, nil
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	cfg, err := LoadConfig(os.Getenv)
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(2)
	}
	srv, closeEngine, err := Build(cfg, nil)
	if err != nil {
		log.Error("engine start", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Info("farmexcd listening", "addr", cfg.Listen, "mode", api.Mode, "shards", cfg.Shards)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("listen", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	if err := closeEngine(); err != nil {
		log.Error("engine checkpoint on shutdown", "err", err)
		os.Exit(1)
	}
	log.Info("farmexcd stopped cleanly")
}
