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
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ajay/friday/internal/auth"
	"github.com/ajay/friday/internal/calls"
	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/devices"
	"github.com/ajay/friday/internal/httpapi"
	"github.com/ajay/friday/internal/models"
	"github.com/ajay/friday/internal/policy"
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
	loopbackListen := fs.String("loopback-listen", "", "optional companion loopback HTTP listen address (e.g. 127.0.0.1:18080)")
	enableLocalWorker := fs.Bool("enable-local-worker", false, "enable local desktop-linux presence and live Brave/Playwright worker launcher")
	dbPath := fs.String("db", defaultDBPath(), "SQLite database path")
	artifactsDir := fs.String("artifacts-dir", "", "off-database artifact blob directory (defaults near --db)")
	allowNonLoopback := fs.Bool("allow-non-loopback", false, "permit non-loopback listen address when TLS is configured")
	tlsCert := fs.String("tls-cert", "", "path to TLS certificate PEM")
	tlsKey := fs.String("tls-key", "", "path to TLS private key PEM")
	devOwner := fs.String("dev-owner", "", "local dev owner ID (requires --dev-token or FRIDAY_DEV_TOKEN)")
	devToken := fs.String("dev-token", "", "local dev bearer token (fallback: FRIDAY_DEV_TOKEN)")
	devTeammateToken := fs.String("dev-teammate-token", "", "optional local dev read-only teammate bearer token")
	shutdownTimeout := fs.Duration("shutdown-timeout", 10*time.Second, "graceful HTTP shutdown deadline")
	runDrill := fs.Bool("drill", false, "run deterministic Phase 2 drill on an isolated temp DB and exit")
	runDrillPhase3 := fs.Bool("drill-phase3", false, "run deterministic Phase 3 pairing/revocation drill and exit")
	runDrillPhase4 := fs.Bool("drill-phase4", false, "run deterministic Phase 4 four-role routing drill and exit")
	runDrillPhase8 := fs.Bool("drill-phase8", false, "run deterministic Phase 8 memory/reminder drill and exit")
	providersConfigPath := fs.String("providers-config", "config/providers.mock.json", "path to non-secret providers JSON config")
	envFile := fs.String("env-file", ".env", "optional server-side .env file loaded without overwriting existing env vars")
	bootstrapOwner := fs.String("bootstrap-owner", "", "enroll first owner via trusted local admin session and exit")
	bootstrapName := fs.String("bootstrap-name", "Owner", "display name for --bootstrap-owner")
	bootstrapCredID := fs.String("bootstrap-cred-id", "passkey-primary", "passkey credential ID for --bootstrap-owner")
	bootstrapPubPEM := fs.String("bootstrap-pub-pem", "", "passkey PKIX PEM file path for --bootstrap-owner")
	bootstrapKind := fs.String("bootstrap-kind", "passkey_ed25519", "passkey kind: passkey_ed25519 or passkey_p256")
	backupTo := fs.String("backup-to", "", "write consistent online SQLite snapshot to path and exit")
	restoreVerify := fs.String("restore-verify", "", "restore snapshot into isolated temp path, verify integrity, fence stale leases, and exit")
	wipeChats := fs.Bool("wipe-chats", false, "wipe all persisted chat messages, threads, call logs, and memory while preserving accounts and devices, then exit")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx := context.Background()
	loadDotEnvIfPresent(*envFile)
	if *runDrill {
		return executeDrill(ctx)
	}
	if *runDrillPhase3 {
		return executePhase3Drill(ctx)
	}
	if *runDrillPhase4 {
		return executePhase4Drill(ctx, *providersConfigPath)
	}
	if *runDrillPhase8 {
		return executePhase8Drill(ctx)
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
	if *wipeChats {
		if err := httpapi.WipeAllChatsDB(ctx, st); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, `{"wiped":true,"preserved":["owners","credentials","devices","telemetry","user_scopes"]}`)
		return nil
	}
	if *bootstrapOwner != "" {
		return executeBootstrapOwner(ctx, st, *bootstrapOwner, *bootstrapName, *bootstrapCredID, *bootstrapPubPEM, *bootstrapKind)
	}
	if *backupTo != "" {
		return st.BackupTo(ctx, *backupTo)
	}

	if err := httpapi.ValidateListenAddress(*listen, *allowNonLoopback, *tlsCert, *tlsKey); err != nil {
		return err
	}
	if strings.TrimSpace(*loopbackListen) != "" {
		if err := httpapi.ValidateListenAddress(*loopbackListen, false, "", ""); err != nil {
			return fmt.Errorf("--loopback-listen: %w", err)
		}
	}

	authSvc := auth.NewService(st)
	var devFallback auth.FallbackAuthenticator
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
		devFallback = httpapi.DevTokenAuthenticator{
			Owner:  *devOwner,
			Device: "dev-loopback",
			Token:  token,
		}
	}

	authenticator := auth.DeviceSessionAuthenticator{
		Service:     authSvc,
		DevFallback: devFallback,
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	api := httpapi.NewServer(st, authenticator, logger)
	if *artifactsDir != "" {
		api.SetArtifactsDir(*artifactsDir)
	}
	if *devOwner != "" && token != "" {
		adminUser := strings.TrimSpace(os.Getenv("FRIDAY_ADMIN_USER"))
		if adminUser == "" {
			adminUser = *devOwner
		}
		adminName := strings.TrimSpace(os.Getenv("FRIDAY_ADMIN_NAME"))
		if adminName == "" {
			adminName = "Ajay Pratap Singh"
		}
		api.SetAdminLoginConfig(httpapi.AdminLoginConfig{
			Owner:       *devOwner,
			DisplayName: adminName,
			Username:    adminUser,
			Password:    os.Getenv("FRIDAY_ADMIN_PASS"),
			Role:        "admin",
			AccessToken: token,
		})
	}
	registeredTeam := map[string]bool{}
	registerTeammate := func(u, name, pass, tok string) error {
		u = strings.TrimSpace(u)
		tok = strings.TrimSpace(tok)
		if u == "" || tok == "" {
			return nil
		}
		key := strings.ToLower(u)
		if registeredTeam[key] {
			return nil
		}
		registeredTeam[key] = true
		teamOwner := "team:" + key
		if strings.TrimSpace(name) == "" {
			name = u
		}
		if err := st.EnsureOwner(ctx, teamOwner, name); err != nil {
			return fmt.Errorf("ensure teammate owner: %w", err)
		}
		api.AddPreProvisionedAccount(httpapi.AdminLoginConfig{
			Owner:       teamOwner,
			DisplayName: strings.TrimSpace(name),
			Username:    u,
			Password:    pass,
			Role:        "teammate",
			AccessToken: tok,
		})
		return nil
	}
	if rawTeamList := strings.TrimSpace(os.Getenv("FRIDAY_TEAMMATES_JSON")); rawTeamList != "" {
		var entries []struct {
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
			Password    string `json:"password"`
			Token       string `json:"token"`
		}
		if err := json.Unmarshal([]byte(rawTeamList), &entries); err == nil {
			for _, e := range entries {
				if err := registerTeammate(e.Username, e.DisplayName, e.Password, e.Token); err != nil {
					return err
				}
			}
		} else {
			logger.Warn("invalid_friday_teammates_json", "err", err)
		}
	}
	teamUser := strings.TrimSpace(os.Getenv("FRIDAY_TEAMMATE_USER"))
	teamToken := strings.TrimSpace(*devTeammateToken)
	if teamToken == "" {
		teamToken = strings.TrimSpace(os.Getenv("FRIDAY_TEAMMATE_TOKEN"))
	}
	if teamToken != "" && teamUser == "" {
		teamUser = "teammate"
	}
	if err := registerTeammate(teamUser, os.Getenv("FRIDAY_TEAMMATE_NAME"), os.Getenv("FRIDAY_TEAMMATE_PASS"), teamToken); err != nil {
		return err
	}

	if cfg, err := loadProvidersConfig(*providersConfigPath); err == nil {
		var router *models.Router
		if cfg.Mode == "mock" {
			router, err = models.NewMockRouter(cfg, clock.RealClock{})
		} else {
			router, err = models.NewLiveRouter(cfg, policy.EnvSecretResolver{}, clock.RealClock{})
		}
		if err != nil {
			return fmt.Errorf("init model router: %w", err)
		}
		api.SetModelRouter(router)
	}

	httpSrv := &http.Server{
		Addr:              *listen,
		Handler:           api,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      75 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	var loopSrv *http.Server
	if loopAddr := strings.TrimSpace(*loopbackListen); loopAddr != "" {
		loopSrv = &http.Server{
			Addr:              loopAddr,
			Handler:           api,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       15 * time.Second,
			WriteTimeout:      75 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
	}

	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	receivers, err := calls.NewProviders()
	if err != nil {
		return err
	}
	var sender calls.Sender
	if receivers.FCM != nil || receivers.Apple != nil {
		sender = receivers
	}
	api.StartCompanionLoop(sigCtx, sender)
	api.StartProactiveLoop(sigCtx)

	if *enableLocalWorker && *devOwner != "" && token != "" {
		if os.Getenv("FRIDAY_EXTERNAL_PC_AGENT") != "1" {
			devSvc := devices.NewService(st)
			_, _ = devSvc.RegisterOrHeartbeatSelf(ctx, *devOwner, "desktop-linux", "Ajay's Linux Laptop", "linux", "remote_ready",
				[]string{"desktop_brave", "screen_capture", "pointer_keyboard", "browser_agent"})
			_ = devSvc.SaveTelemetry(ctx, *devOwner, "desktop-linux", []devices.TelemetryEntry{
				{
					Category: string(devices.TelemetrySummary),
					Granted:  true,
					Payload:  json.RawMessage(`{"os":"linux-wayland","browser":"brave-browser","display":":0","agent_ready":true}`),
				},
			})
			go func() {
				tk := time.NewTicker(25 * time.Second)
				defer tk.Stop()
				for {
					select {
					case <-sigCtx.Done():
						return
					case <-tk.C:
						_, _ = devSvc.RecordHeartbeat(sigCtx, *devOwner, "desktop-linux")
					}
				}
			}()
		}
	}

	if *devOwner != "" && token != "" {
		workerCoordURL := "http://" + strings.TrimSpace(*loopbackListen)
		if strings.TrimSpace(*loopbackListen) == "" {
			if *tlsCert != "" {
				workerCoordURL = "https://" + *listen
			} else {
				workerCoordURL = "http://" + *listen
			}
		}
		api.SetTaskLauncher(func(req httpapi.TaskLaunchRequest) {
			if strings.HasPrefix(req.Operation, "desktop.") && (!*enableLocalWorker || os.Getenv("FRIDAY_EXTERNAL_PC_AGENT") == "1") {
				// Standalone PC agent daemon (friday-pc-agent) claims desktop-linux steps via /v1/steps/claim.
				logger.Info("desktop_task_queued_for_pc_agent", "task_id", req.TaskID, "target", req.Target)
				return
			}
			if req.Operation != "browser.vision_agent" && req.Operation != "browser.search" && !strings.HasPrefix(req.Operation, "desktop.") {
				return
			}
			go func() {
				lease, e := api.LeaseLaunch(sigCtx, req)
				if e != nil {
					return
				}
				var cmd *exec.Cmd
				if strings.HasPrefix(req.Operation, "desktop.") {
					scriptPath := filepath.Join("workers", "jobs", "vision_desktop_agent.py")
					if _, statErr := os.Stat(scriptPath); statErr != nil {
						logger.Warn("vision_desktop_agent_missing", "path", scriptPath)
						api.LaunchFailed(sigCtx, lease)
						return
					}
					cmd = exec.CommandContext(sigCtx, "python3", scriptPath,
						"--coord-url", workerCoordURL,
						"--task-id", req.TaskID,
						"--prompt", req.Prompt,
					)
				} else {
					scriptPath := filepath.Join("workers", "jobs", "live_browser_agent.ts")
					if _, statErr := os.Stat(scriptPath); statErr != nil {
						logger.Warn("live_browser_agent_missing", "path", scriptPath)
						api.LaunchFailed(sigCtx, lease)
						return
					}
					cmd = exec.CommandContext(sigCtx, "node", "--experimental-strip-types", scriptPath,
						"--coord-url", workerCoordURL,
						"--task-id", req.TaskID,
						"--operation", req.Operation,
						"--prompt", req.Prompt,
						"--url", req.URL,
					)
				}
				env := append(os.Environ(), "FRIDAY_WORKER_TOKEN="+token, "FRIDAY_WORKER_ID="+lease.Worker, fmt.Sprintf("FRIDAY_WORKER_GENERATION=%d", lease.Generation))
				if req.UseBrave {
					env = append(env, "FRIDAY_USE_BRAVE=1")
				}
				cmd.Env = env
				out, runErr := cmd.CombinedOutput()
				if runErr != nil {
					errMsg := strings.TrimSpace(string(out))
					if errMsg == "" {
						errMsg = runErr.Error()
					}
					if len(errMsg) > 200 {
						errMsg = errMsg[len(errMsg)-200:]
					}
					logger.Warn("vision_agent_failed", "task_id", req.TaskID, "op", req.Operation, "err", runErr.Error(), "out", errMsg)
					api.LaunchFailed(sigCtx, lease)
				} else {
					logger.Info("vision_agent_done", "task_id", req.TaskID, "op", req.Operation)
				}
			}()
		})
	}

	go api.RunContinuity(sigCtx)
	errCh := make(chan error, 2)
	if loopSrv != nil {
		go func() {
			logger.Info("fridayd_loopback_listening", "addr", loopSrv.Addr)
			if serveErr := loopSrv.ListenAndServe(); !errors.Is(serveErr, http.ErrServerClosed) {
				errCh <- serveErr
				return
			}
			errCh <- nil
		}()
	}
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
		if loopSrv != nil {
			_ = loopSrv.Shutdown(drainCtx)
		}
		if err := httpSrv.Shutdown(drainCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		_, _ = st.CheckpointWAL(context.Background(), "PASSIVE")
		return <-errCh
	}
}

func executeBootstrapOwner(ctx context.Context, st *store.Store, owner, name, credID, pubPath, kind string) error {
	if pubPath == "" {
		return errors.New("--bootstrap-pub-pem is required")
	}
	rawPEM, err := os.ReadFile(pubPath)
	if err != nil {
		return fmt.Errorf("read passkey PEM: %w", err)
	}
	res, err := auth.NewService(st).BootstrapOwner(ctx, owner, name, credID, string(rawPEM), kind)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(res)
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

func executePhase3Drill(ctx context.Context) error {
	tmpDir, err := os.MkdirTemp("", "friday-phase3-drill-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	clk := clock.NewFakeClock(0)
	st, err := store.Open(ctx, filepath.Join(tmpDir, "drill-p3.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if err := st.Migrate(ctx); err != nil {
		return err
	}
	rep, err := auth.RunPhase3Drill(ctx, st, clk)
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

func executePhase4Drill(ctx context.Context, cfgPath string) error {
	cfg, err := loadProvidersConfig(cfgPath)
	if err != nil {
		return err
	}
	rep, err := models.RunPhase4Drill(ctx, cfg, clock.NewFakeClock(0))
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

func executePhase8Drill(ctx context.Context) error {
	tmpDir, err := os.MkdirTemp("", "friday-phase8-drill-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	clk := clock.NewFakeClock(0)
	st, err := store.Open(ctx, filepath.Join(tmpDir, "drill-p8.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		return err
	}
	rep, err := tasks.RunPhase8Drill(ctx, st, clk, "drill-owner")
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

func loadProvidersConfig(path string) (policy.ProvidersConfig, error) {
	if raw, err := os.ReadFile(path); err == nil {
		return policy.LoadAndValidateConfig(raw)
	}
	return policy.LoadAndValidateConfig([]byte(`{
		"mode":"mock",
		"allow_paid":false,
		"roles":{
			"chat":{"provider":"gemini","account":"google-A","project":"friday-chat-A","credential":"GEMINI_CHAT_KEY","model":"gemini-3.5-flash-lite"},
			"plan":{"provider":"gemini","account":"google-B","project":"friday-plan-B","credential":"GEMINI_PLAN_KEY","model":"gemini-helium"},
			"live":{"provider":"gemini","account":"google-C","project":"friday-live-C","credential":"GEMINI_LIVE_KEY","model":"gemini-live-duplex-1","alternative_same_role":"gemini-live-1"},
			"fallback":{"provider":"groq","account":"groq-D","project":"friday-rescue","credential":"GROQ_FALLBACK_KEY","model":"openai/gpt-oss-20b"}
		},
		"fallback_on":["timeout_before_output","429","502","503","504"],
		"fallback_from":["chat","plan"],
		"fallback_modalities":["text"],
		"max_fallbacks":1,
		"allow_cross_account_rotation":false,
		"allow_unattended_media":false
	}`))
}

func defaultDBPath() string {
	if stateDir := os.Getenv("STATE_DIRECTORY"); stateDir != "" {
		return filepath.Join(stateDir, "fridayd.db")
	}
	return "fridayd.db"
}

func loadDotEnvIfPresent(path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if key != "" && os.Getenv(key) == "" {
			_ = os.Setenv(key, val)
		}
	}
}
