// Command fridayd runs the lightweight personal FRIDAY VPS coordinator.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/httpapi"
	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "fridayd error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("fridayd", flag.ContinueOnError)
	listen := fs.String("listen", "127.0.0.1:8080", "listen address (loopback default)")
	dbPath := fs.String("db", defaultDBPath(), "SQLite database path")
	allowNonLoopback := fs.Bool("allow-non-loopback", false, "permit non-loopback listen address when TLS is configured")
	tlsCert := fs.String("tls-cert", "", "path to TLS certificate PEM")
	tlsKey := fs.String("tls-key", "", "path to TLS private key PEM")
	devOwner := fs.String("dev-owner", "", "local dev owner ID (requires --dev-token or FRIDAY_DEV_TOKEN)")
	devToken := fs.String("dev-token", "", "local dev bearer token (fallback: FRIDAY_DEV_TOKEN)")
	shutdownTimeout := fs.Duration("shutdown-timeout", 10*time.Second, "graceful HTTP shutdown deadline")
	runDrill := fs.Bool("drill", false, "run deterministic Phase 2 drill on an isolated temp DB and exit")
	backupTo := fs.String("backup-to", "", "write consistent online SQLite snapshot to path and exit")
	restoreVerify := fs.String("restore-verify", "", "restore snapshot into isolated temp path, verify integrity, fence stale leases, and exit")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx := context.Background()
	if *runDrill {
		return executeDrill(ctx)
	}
	if *restoreVerify != "" {
		return executeRestoreVerify(ctx, *restoreVerify)
	}

	st, err := store.Open(ctx, *dbPath, clock.RealClock{}, store.DefaultBudgetPolicy())
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if err := st.Migrate(ctx); err != nil {
		return err
	}
	if *backupTo != "" {
		return st.BackupTo(ctx, *backupTo)
	}

	if err := httpapi.ValidateListenAddress(*listen, *allowNonLoopback, *tlsCert, *tlsKey); err != nil {
		return err
	}

	var auth httpapi.Authenticator = httpapi.FailClosedAuthenticator{}
	token := *devToken
	if token == "" {
		token = os.Getenv("FRIDAY_DEV_TOKEN")
	}
	if *devOwner != "" {
		if token == "" {
			return errors.New("--dev-owner requires --dev-token or FRIDAY_DEV_TOKEN")
		}
		if err := st.EnsureOwner(ctx, *devOwner, "Dev Owner"); err != nil {
			return fmt.Errorf("ensure dev owner: %w", err)
		}
		auth = httpapi.DevTokenAuthenticator{
			Owner:  *devOwner,
			Device: "dev-loopback",
			Token:  token,
		}
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	api := httpapi.NewServer(st, auth, logger)

	httpSrv := &http.Server{
		Addr:              *listen,
		Handler:           api,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("fridayd_listening", "addr", *listen, "tls", *tlsCert != "")
		var serveErr error
		if *tlsCert != "" && *tlsKey != "" {
			serveErr = httpSrv.ListenAndServeTLS(*tlsCert, *tlsKey)
		} else {
			serveErr = httpSrv.ListenAndServe()
		}
		if !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-sigCtx.Done():
		logger.Info("fridayd_shutting_down")
		api.BeginShutdown()
		drainCtx, cancel := context.WithTimeout(context.Background(), *shutdownTimeout)
		defer cancel()
		if err := httpSrv.Shutdown(drainCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		_, _ = st.CheckpointWAL(context.Background(), "PASSIVE")
		return <-errCh
	}
}

func executeDrill(ctx context.Context) error {
	tmpDir, err := os.MkdirTemp("", "friday-phase2-drill-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	clk := clock.NewFakeClock(0)
	st, err := store.Open(ctx, filepath.Join(tmpDir, "drill.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if err := st.Migrate(ctx); err != nil {
		return err
	}
	rep, err := tasks.RunPhase2Drill(ctx, st, clk, "drill-owner")
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

func executeRestoreVerify(ctx context.Context, backupPath string) error {
	tmpDir, err := os.MkdirTemp("", "friday-restore-verify-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	rep, err := store.RestoreAndVerify(ctx, backupPath, filepath.Join(tmpDir, "restored.db"), clock.RealClock{})
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

func defaultDBPath() string {
	if stateDir := os.Getenv("STATE_DIRECTORY"); stateDir != "" {
		return filepath.Join(stateDir, "fridayd.db")
	}
	return "fridayd.db"
}
