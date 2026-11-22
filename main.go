// Command myanonrefresher keeps MyAnonamouse's dynamic seedbox IP up to date.
// Run it from cron; it does one refresh and exits 0 on success, 1 on failure.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"MyAnonRefresher/internal/app"
	"MyAnonRefresher/internal/config"
	"MyAnonRefresher/internal/httpx"
	"MyAnonRefresher/internal/ipinfo"
	"MyAnonRefresher/internal/logging"
	"MyAnonRefresher/internal/mam"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run())
}

func run() int {
	cfg, err := config.Load(os.Args[1:], os.Getenv, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "myanonrefresher: %v\n", err)
		return 1
	}

	log, closer, err := logging.New(cfg.LogFile, cfg.LogLevel, os.Stderr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "myanonrefresher: %v\n", err)
		return 1
	}
	defer closer.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info().Str("version", version).Str("state_file", cfg.StateFile).Msg("=== MyAnonRefresher run started")
	err = app.Run(ctx, app.Options{
		Config:     cfg,
		Log:        log,
		HTTP:       httpx.NewClient(cfg.Timeout, "MyAnonRefresher/"+version),
		MAMBaseURL: mam.DefaultBaseURL,
		IPInfoURL:  ipinfo.DefaultURL,
		Attempts:   3,
		Backoff:    2 * time.Second,
		Now:        time.Now,
	})
	if err != nil {
		log.Error().Err(err).Msg("=== Run failed")
		return 1
	}
	log.Info().Msg("=== Run finished")
	return 0
}
