// Command panel is a small web control panel for a phone running Termux, with
// the frontend compiled into the binary so deployment is a single file copy.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"termux-panel/internal/auth"
	"termux-panel/internal/config"
	"termux-panel/internal/files"
	"termux-panel/internal/httpapi"
	"termux-panel/internal/metrics"
	"termux-panel/internal/supervisor"
	"termux-panel/internal/term"
)

// The frontend is embedded at compile time, which is why build.ps1 must run the
// Vite build before `go build`. The `all:` prefix keeps files Vite may emit with
// a leading underscore or dot.
//
//go:embed all:web/dist
var webFS embed.FS

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	log.SetFlags(log.Ldate | log.Ltime)

	configPath := flag.String("config", "panel.yaml", "path to the config file")
	listen := flag.String("listen", "", "override the configured listen address")
	logPath := flag.String("log", "", "append the panel's own log to this file as well as stderr")
	setPassword := flag.Bool("set-password", false, "prompt for a new panel password, then exit")
	diag := flag.Bool("diag", false, "probe which /proc and /sys counters this device exposes, then exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		log.Printf("termux-panel %s", version)
		return
	}

	// A phone panel is usually started from a boot script whose stderr goes
	// somewhere inconvenient, and the diagnostics it logs — a goroutine dump when
	// a kernel read stalls — are worthless if they cannot be retrieved.
	if *logPath != "" {
		f, err := os.OpenFile(*logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			log.Fatalf("log file: %v", err)
		}
		defer f.Close()
		log.SetOutput(io.MultiWriter(os.Stderr, f))
	}

	// -diag runs before the config is loaded: it needs no password and no
	// listening socket, and the whole point is to be runnable on a phone where
	// the panel is not yet working.
	if *diag {
		metrics.Diagnose(os.Stdout, "/")
		return
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	if *setPassword {
		if err := promptAndSetPassword(cfg); err != nil {
			log.Fatalf("set-password: %v", err)
		}
		log.Printf("password updated in %s", cfg.Path())
		return
	}

	if !authConfigured(cfg) {
		log.Fatalf("no password set — run %q first", os.Args[0]+" -set-password")
	}

	if *listen != "" {
		cfg.Listen = *listen
	}

	if err := run(cfg); err != nil {
		log.Fatal(err)
	}
}

func run(cfg *config.Config) error {
	fileMgr, err := files.New(cfg.FileRoots)
	if err != nil {
		return err
	}

	static, source, err := resolveStatic(webFS)
	if err != nil {
		return err
	}
	log.Printf("frontend served from %s", source)

	sampler := metrics.NewSampler(
		time.Duration(cfg.SampleSeconds)*time.Second,
		cfg.HistoryHours,
		"/",
	)
	// Android denies /sys/class/power_supply, so the charge level comes from a
	// thermal zone the operator identified on the settings page. Applied before
	// sampling starts; the settings handler re-applies it on a change.
	metrics.SetBatteryChargeZoneType(cfg.Battery.ChargeZoneType)

	sup := supervisor.New(cfg.Services)
	// Editing the service list from the web UI has to survive a restart, so the
	// supervisor writes every change back through the config file it came from.
	sup.SetPersist(cfg.SetServices)
	sessions := auth.NewManager(cfg.PasswordHash, time.Duration(cfg.SessionHours)*time.Hour)

	api := httpapi.New(httpapi.Deps{
		Auth:     sessions,
		Sampler:  sampler,
		Super:    sup,
		Files:    fileMgr,
		Term:     term.NewHandler(cfg.Shell, cfg.TerminalRows, cfg.TerminalCols),
		Settings: cfg,
		Static:   static,
		Version:  version,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go sampler.Run(ctx)
	go sessions.RunSweeper(ctx.Done())
	sup.StartAutostart()

	srv := &http.Server{
		Addr:    cfg.Listen,
		Handler: api.Handler(),
		// Only the header read is bounded. A blanket ReadTimeout or
		// WriteTimeout would sever the SSE streams and the terminal WebSocket,
		// which are meant to stay open for hours.
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("termux-panel %s listening on http://%s", version, cfg.Listen)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Print("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("http shutdown: %v", err)
	}
	// Children are stopped last so their exit shows up in the logs before the
	// process goes away.
	sup.StopAll()
	return nil
}

func authConfigured(cfg *config.Config) bool {
	return auth.NewManager(cfg.PasswordHash, time.Hour).Configured()
}
