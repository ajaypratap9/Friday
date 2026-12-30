// Package httpapi implements fridayd's bounded, authenticated HTTP control surface.
package httpapi

import (
	"bufio"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/alerts"
	"github.com/ajay/friday/internal/artifacts"
	"github.com/ajay/friday/internal/auth"
	"github.com/ajay/friday/internal/calls"
	"github.com/ajay/friday/internal/chat"
	"github.com/ajay/friday/internal/devices"
	"github.com/ajay/friday/internal/memory"
	"github.com/ajay/friday/internal/models"
	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/recipes"
	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
	"github.com/ajay/friday/internal/tools"
)

// MaxControlMessageBytes caps HTTP control payloads at 64 KiB per reference/vps.md.
const MaxControlMessageBytes int64 = 64 * 1024

// Authenticator resolves the authenticated owner and device from an HTTP request.
type Authenticator interface {
	Authenticate(r *http.Request) (owner string, device string, ok bool)
}

// FailClosedAuthenticator denies all protected requests until device enrollment (Phase 3) or dev auth is configured.
type FailClosedAuthenticator struct{}

// Authenticate always returns false to fail closed when no authentication mechanism is active.
func (FailClosedAuthenticator) Authenticate(_ *http.Request) (string, string, bool) {
	return "", "", false
}

// DevTokenAuthenticator validates a single loopback development bearer token for a configured owner.
type DevTokenAuthenticator struct {
	Owner  string
	Device string
	Token  string
}

// Authenticate checks the Authorization Bearer header in constant time and forbids query-string tokens.
func (d DevTokenAuthenticator) Authenticate(r *http.Request) (string, string, bool) {
	if d.Owner == "" || d.Token == "" {
		return "", "", false
	}
	if r.URL.Query().Get("token") != "" || r.URL.Query().Get("access_token") != "" {
		return "", "", false
	}
	authz := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(authz, prefix) {
		return "", "", false
	}
	presented := strings.TrimPrefix(authz, prefix)
	if subtle.ConstantTimeCompare([]byte(presented), []byte(d.Token)) != 1 {
		return "", "", false
	}
	dev := d.Device
	if dev == "" {
		dev = "dev-client"
	}
	return d.Owner, dev, true
}

// ValidateListenAddress enforces loopback-only binding unless explicit non-loopback + TLS is configured.
func ValidateListenAddress(addr string, allowNonLoopback bool, tlsCert, tlsKey string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return errors.New("listen address must be host:port")
	}
	ip := net.ParseIP(host)
	isLoopback := host == "localhost" || (ip != nil && ip.IsLoopback())
	if !isLoopback && !allowNonLoopback {
		return errors.New("non-loopback listen address refused without --allow-non-loopback and TLS")
	}
	if !isLoopback && (tlsCert == "" || tlsKey == "") {
		return errors.New("non-loopback listen address requires --tls-cert and --tls-key")
	}
	return nil
}

// AdminLoginConfig configures pre-provisioned credentials (no public signup).
type AdminLoginConfig struct {
	Owner       string
	DisplayName string
	Username    string
	Password    string
	Role        string // "admin" (default) or "teammate"
	AccessToken string
}

// Server wraps fridayd's HTTP routes, storage health, and graceful shutdown state.
type Server struct {
	store        *store.Store
	tasks        *tasks.Service
	graphs       *tasks.GraphService
	reminders    *tasks.ReminderService
	memory       *memory.Service
	artifacts    *artifacts.Service
	alerts       *alerts.Service
	calls        *calls.Service
	authSvc      *auth.Service
	chatSvc      *chat.Service
	devices      *devices.Service
	tools        *tools.Service
	recipes      *recipes.Service
	router       *models.Router
	live         *models.LiveSessionService
	taskLauncher func(TaskLaunchRequest)
	auth         Authenticator
	accounts     []AdminLoginConfig
	updates      *updateManager
	cognee       *memory.CogneeClient
	logger       *slog.Logger
	shuttingDown atomic.Bool
	mux          *http.ServeMux
}

// SetTaskLauncher registers an optional local host/worker launcher for chat-triggered tasks.
func (s *Server) SetTaskLauncher(fn func(TaskLaunchRequest)) {
	s.taskLauncher = fn
}

// SetModelRouter attaches a policy-checked AI role router to the HTTP server.
func (s *Server) SetModelRouter(r *models.Router) {
	s.router = r
	s.live = models.NewLiveSessionService(r, s.store.Clock())
}

// SetCogneeClient attaches or replaces the optional Cognee knowledge-graph sidecar client.
func (s *Server) SetCogneeClient(c *memory.CogneeClient) {
	if c != nil {
		s.cognee = c
	}
}
func (s *Server) SetAdminLoginConfig(cfg AdminLoginConfig) {
	if cfg.Role == "" {
		cfg.Role = "admin"
	}
	s.accounts = append(s.accounts, cfg)
}

// AddPreProvisionedAccount registers a pre-created admin or read-only teammate account.
func (s *Server) AddPreProvisionedAccount(cfg AdminLoginConfig) {
	s.SetAdminLoginConfig(cfg)
}

// NewServer constructs a configured HTTP handler for fridayd.
func NewServer(st *store.Store, authenticator Authenticator, logger *slog.Logger) *Server {
	if authenticator == nil {
		authenticator = FailClosedAuthenticator{}
	}
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	blobDir := filepath.Join(filepath.Dir(st.Path()), "artifacts")
	updatesDir := filepath.Join(filepath.Dir(st.Path()), "updates")
	if st.Path() == "" || st.Path() == ":memory:" {
		blobDir = filepath.Join(os.TempDir(), "friday-artifacts")
		updatesDir = filepath.Join(os.TempDir(), "friday-updates-"+uuid.NewString()[:8])
	}
	s := &Server{
		store:     st,
		tasks:     tasks.NewService(st),
		graphs:    tasks.NewGraphService(st),
		reminders: tasks.NewReminderService(st),
		memory:    memory.NewService(st),
		artifacts: artifacts.NewService(st, blobDir),
		alerts:    alerts.NewService(st),
		calls:     calls.NewService(st),
		authSvc:   auth.NewService(st),
		chatSvc:   chat.NewService(st),
		devices:   devices.NewService(st),
		tools:     tools.NewService(st),
		recipes:   recipes.NewService(st),
		live:      models.NewLiveSessionService(nil, st.Clock()),
		auth:      authenticator,
		updates:   newUpdateManager(updatesDir),
		cognee:    memory.NewCogneeClient(""),
		logger:    logger,
		mux:       http.NewServeMux(),
	}
	s.routes()
	return s
}

// ServeHTTP dispatches incoming requests with correlation IDs and content-free access logging.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	corrID := r.Header.Get("X-Correlation-ID")
	if corrID == "" {
		corrID = uuid.NewString()[:12]
	}
	w.Header().Set("X-Correlation-ID", corrID)
	w.Header().Set("Cache-Control", "no-store")

	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	s.mux.ServeHTTP(rec, r)

	// Log only safe metadata — never prompt bodies, bearer tokens, or owner payload content.
	s.logger.Info("http_request",
		"method", r.Method,
		"path", r.URL.Path,
		"status", rec.status,
		"duration_ms", time.Since(start).Milliseconds(),
		"correlation_id", corrID,
		"error_code", rec.errorCode,
	)
}

// BeginShutdown flips readiness to 503 during graceful drain.
func (s *Server) BeginShutdown() {
	s.shuttingDown.Store(true)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /readyz", s.handleReadyz)
	s.mux.HandleFunc("GET /admin", s.handleAdminWebIndex)
	s.mux.HandleFunc("GET /admin/", s.handleAdminWebIndex)
	s.mux.HandleFunc("GET /admin/assets/{name}", s.handleAdminWebAsset)
	s.mux.HandleFunc("GET /install", s.handleInstallScript)
	s.mux.HandleFunc("GET /install.sh", s.handleInstallScript)
	s.mux.HandleFunc("GET /install.ps1", s.handleInstallPowerShell)
	s.mux.HandleFunc("GET /install/agent.py", s.handleInstallAgentScript)
	s.mux.HandleFunc("GET /install/ca.crt", s.handleInstallCACert)
	s.mux.HandleFunc("GET /install/linux-bundle.tar.gz", s.handleInstallLinuxBundle)

	// Pairing claim, admin pre-provisioned login, and session refresh authenticate explicitly.
	s.mux.HandleFunc("POST /v1/auth/login", s.handleAdminLogin)
	s.mux.HandleFunc("GET /v1/auth/scopes", s.requireAuthWithRole(s.handleGetCallerScopes))
	s.mux.HandleFunc("GET /v1/users/scopes", s.requireAdmin(s.handleListAllUserScopes))
	s.mux.HandleFunc("PUT /v1/users/scopes", s.requireAdmin(s.handleUpdateUserScopes))
	s.mux.HandleFunc("POST /v1/volunteers/sync", s.handleVolunteerSync)
	s.mux.HandleFunc("PUT /v1/volunteers/{id}/preview", s.requireAdmin(s.handleVolunteerPreview))
	s.mux.HandleFunc("GET /v1/volunteers/{id}/preview", s.requireAdmin(s.handleVolunteerPreview))
	s.mux.HandleFunc("POST /v1/pairings/{id}/claim", s.handleClaimPairing)
	s.mux.HandleFunc("POST /v1/sessions/refresh", s.handleRefreshSession)

	s.mux.HandleFunc("GET /v1/diagnostics", s.requireAdmin(s.handleDiagnostics))
	s.mux.HandleFunc("POST /v1/pairings", s.requireAdmin(s.handleCreatePairing))
	s.mux.HandleFunc("POST /v1/pairings/{id}/approve", s.requireAdmin(s.handleApprovePairing))
	s.mux.HandleFunc("GET /v1/devices", s.requireAdmin(s.handleListDevices))
	s.mux.HandleFunc("PUT /v1/devices/self/capabilities", s.requireAdmin(s.handleUpdateCapabilities))
	s.mux.HandleFunc("POST /v1/devices/self/heartbeat", s.requireAdmin(s.handleHeartbeat))
	s.mux.HandleFunc("POST /v1/devices/self/telemetry", s.requireAuthWithRole(s.handlePushSelfTelemetry))
	s.mux.HandleFunc("POST /v1/devices/self/gallery", s.requireAuthWithRole(s.handlePushSelfGallery))
	s.mux.HandleFunc("GET /v1/devices/self/commands", s.requireAuthWithRole(s.handlePollSelfCommands))
	s.mux.HandleFunc("POST /v1/devices/self/commands/{cmd_id}/ack", s.requireAuthWithRole(s.handleAckSelfCommand))
	s.mux.HandleFunc("GET /v1/devices/{id}/telemetry", s.requireAdmin(s.handleGetDeviceTelemetry))
	s.mux.HandleFunc("GET /v1/devices/{id}/gallery", s.requireAdmin(s.handleGetDeviceGallery))
	s.mux.HandleFunc("POST /v1/devices/{id}/commands", s.requireAdmin(s.handleCreateDeviceCommand))
	s.mux.HandleFunc("GET /v1/devices/{id}/commands", s.requireAdmin(s.handleListDeviceCommands))
	s.mux.HandleFunc("DELETE /v1/devices/{id}", s.requireAdmin(s.handleRevokeDevice))
	s.mux.HandleFunc("POST /v1/grants", s.requireAdmin(s.handleIssueGrant))
	s.mux.HandleFunc("POST /v1/decisions", s.requireAdmin(s.handleSubmitDecision))
	s.mux.HandleFunc("GET /v1/models/status", s.requireAdmin(s.handleModelStatus))
	s.mux.HandleFunc("POST /v1/models/route", s.requireAuthWithRole(s.handleModelRoute))
	s.mux.HandleFunc("POST /v1/chat/dispatch", s.requireAuthWithRole(s.handleChatDispatch))
	s.mux.HandleFunc("GET /v1/live/duplex", s.requireAuthWithRole(s.handleLiveDuplexWS))
	s.mux.HandleFunc("POST /v1/live/sessions", s.requireAdmin(s.handleStartLiveSession))
	s.mux.HandleFunc("GET /v1/live/sessions/{id}", s.requireAdmin(s.handleGetLiveSession))
	s.mux.HandleFunc("POST /v1/live/sessions/{id}/turn", s.requireAdmin(s.handleSubmitLiveTurn))
	s.mux.HandleFunc("POST /v1/live/sessions/{id}/interrupt", s.requireAdmin(s.handleInterruptLiveSession))
	s.mux.HandleFunc("POST /v1/live/sessions/{id}/drop", s.requireAdmin(s.handleDropLiveSession))
	s.mux.HandleFunc("POST /v1/live/sessions/{id}/reconnect", s.requireAdmin(s.handleReconnectLiveSession))
	s.mux.HandleFunc("POST /v1/live/sessions/{id}/end", s.requireAdmin(s.handleEndLiveSession))
	s.mux.HandleFunc("GET /v1/alerts/preferences", s.requireAdmin(s.handleGetAlertPreferences))
	s.mux.HandleFunc("PUT /v1/alerts/preferences", s.requireAdmin(s.handleSetAlertPreferences))
	s.mux.HandleFunc("GET /v1/alerts/incidents", s.requireAdmin(s.handleListIncidents))
	s.mux.HandleFunc("POST /v1/alerts/signals", s.requireAdmin(s.handleIngestSignal))
	s.mux.HandleFunc("GET /v1/desk/briefing", s.requireAdmin(s.handleDeskBrief))
	s.mux.HandleFunc("PUT /v1/calls/endpoint", s.requireAuthWithRole(s.handlePushRegistration))
	s.mux.HandleFunc("DELETE /v1/calls/endpoint", s.requireAuthWithRole(s.handlePushRegistration))
	s.mux.HandleFunc("POST /v1/calls/{id}/ringing", s.requireAuthWithRole(s.handleRinging))
	s.mux.HandleFunc("GET /v1/calls", s.requireAdmin(s.handleListCalls))
	s.mux.HandleFunc("GET /v1/calls/pending", s.requireAuthWithRole(s.handlePendingCalls))
	s.mux.HandleFunc("GET /v1/calls/transcripts", s.requireAuthWithRole(s.handleListCallTranscripts))
	s.mux.HandleFunc("GET /v1/relays", s.requireAuthWithRole(s.handleListRelays))
	s.mux.HandleFunc("GET /v1/profiles", s.requireAdmin(s.handleListBehaviorProfiles))
	s.mux.HandleFunc("POST /v1/calls", s.requireAdmin(s.handleCreateCallInvite))
	s.mux.HandleFunc("POST /v1/calls/{id}/accept", s.requireAuthWithRole(s.handleAcceptCall))
	s.mux.HandleFunc("POST /v1/calls/{id}/decline", s.requireAuth(s.handleDeclineCall))
	s.mux.HandleFunc("POST /v1/calls/{id}/end", s.requireAuth(s.handleEndCall))
	s.mux.HandleFunc("POST /v1/proactive/tick", s.requireAdmin(s.handleProactiveTick))
	s.mux.HandleFunc("POST /v1/proactive/trigger", s.requireAdmin(s.handleProactiveTrigger))

	s.mux.HandleFunc("POST /v1/messages", s.requireAuth(s.handlePostMessage))
	s.mux.HandleFunc("PATCH /v1/messages/{id}", s.requireAuth(s.handleEditMessage))
	s.mux.HandleFunc("DELETE /v1/messages/{id}", s.requireAuth(s.handleDeleteMessage))
	s.mux.HandleFunc("DELETE /v1/chats/wipe", s.requireAdmin(s.handleWipeAllChats))
	s.mux.HandleFunc("GET /v1/snapshot", s.requireAuth(s.handleGetSnapshot))

	s.mux.HandleFunc("GET /v1/memory", s.requireAdmin(s.handleListOrSearchMemory))
	s.mux.HandleFunc("POST /v1/memory", s.requireAdmin(s.handleWriteMemory))
	s.mux.HandleFunc("PATCH /v1/memory/{id}", s.requireAdmin(s.handlePatchMemory))
	s.mux.HandleFunc("DELETE /v1/memory/{id}", s.requireAdmin(s.handleDeleteMemory))
	s.mux.HandleFunc("GET /v1/memory/export", s.requireAdmin(s.handleExportMemory))
	s.mux.HandleFunc("GET /v1/reminders", s.requireAdmin(s.handleListReminders))
	s.mux.HandleFunc("POST /v1/reminders", s.requireAdmin(s.handleCreateReminder))
	s.mux.HandleFunc("POST /v1/reminders/shift", s.requireAdmin(s.handleShiftReminder))
	s.mux.HandleFunc("POST /v1/reminders/process", s.requireAdmin(s.handleProcessReminders))

	s.mux.HandleFunc("GET /v1/tasks", s.requireAdmin(s.handleListTasks))
	s.mux.HandleFunc("POST /v1/tasks", s.requireAdmin(s.handleCreateTask))
	s.mux.HandleFunc("GET /v1/tasks/{id}", s.requireAdmin(s.handleGetTask))
	s.mux.HandleFunc("POST /v1/tasks/{id}/cancel", s.requireAdmin(s.handleCancelTask))
	s.mux.HandleFunc("GET /v1/tasks/{id}/takeover", s.requireAuthWithRole(s.handleGetTakeover))
	s.mux.HandleFunc("POST /v1/tasks/{id}/takeover/pause", s.requireAuthWithRole(s.handlePauseTakeover))
	s.mux.HandleFunc("POST /v1/tasks/{id}/takeover/resume", s.requireAuthWithRole(s.handleResumeTakeover))
	s.mux.HandleFunc("POST /v1/tasks/{id}/takeover/stop", s.requireAuthWithRole(s.handleStopTakeover))
	s.mux.HandleFunc("GET /v1/tasks/{id}/takeover/frame", s.requireAuthWithRole(s.handleGetTakeoverFrame))
	s.mux.HandleFunc("POST /v1/tasks/{id}/takeover/frame", s.requireAuthWithRole(s.handlePostTakeoverFrame))
	s.mux.HandleFunc("POST /v1/tasks/{id}/takeover/input", s.requireAuthWithRole(s.handlePostTakeoverInput))
	s.mux.HandleFunc("GET /v1/tasks/{id}/takeover/inputs", s.requireAuthWithRole(s.handleConsumeTakeoverInputs))
	s.mux.HandleFunc("GET /v1/desk/history", s.requireAdmin(s.handleDeskHistory))
	s.mux.HandleFunc("GET /v1/desk/overview", s.requireAdmin(s.handleDeskOverview))
	s.mux.HandleFunc("GET /v1/desk/tasks", s.requireAdmin(s.handleDeskTasks))
	s.mux.HandleFunc("POST /v1/desk/reference", s.requireAdmin(s.handleDeskReference))
	s.mux.HandleFunc("POST /v1/tasks/{id}/checkpoint", s.requireAdmin(s.handleCheckpoint))
	s.mux.HandleFunc("POST /v1/tasks/{id}/resume", s.requireAuthWithRole(s.handleResumeLive))
	s.mux.HandleFunc("POST /v1/tasks/{id}/worker-status", s.requireAdmin(s.handleWorkerTaskStatus))
	s.mux.HandleFunc("POST /v1/artifacts", s.requireAdmin(s.handleCreateArtifact))
	s.mux.HandleFunc("GET /v1/artifacts", s.requireAdmin(s.handleListArtifacts))
	s.mux.HandleFunc("POST /v1/artifacts/{id}/complete", s.requireAdmin(s.handleCompleteArtifact))
	s.mux.HandleFunc("GET /v1/artifacts/{id}/content", s.requireAdmin(s.handleGetArtifactContent))
	s.mux.HandleFunc("GET /v1/events", s.requireAuth(s.handleListEvents))
	s.mux.HandleFunc("POST /v1/steps/claim", s.requireAdmin(s.handleClaimStep))
	s.mux.HandleFunc("POST /v1/steps/{task}/{step}/renew", s.requireAdmin(s.handleRenewStep))
	s.mux.HandleFunc("POST /v1/steps/{task}/{step}/receipt", s.requireAdmin(s.handleSubmitReceipt))
	s.mux.HandleFunc("POST /v1/steps/{task}/{step}/reconcile", s.requireAdmin(s.handleReconcileStep))

	s.mux.HandleFunc("GET /v1/tools", s.requireAdmin(s.handleListTools))
	s.mux.HandleFunc("POST /v1/tools/evidence", s.requireAdmin(s.handleProposeEvidence))
	s.mux.HandleFunc("POST /v1/recipes/evidence", s.requireAdmin(s.handleCompileEvidence))
	s.mux.HandleFunc("POST /v1/tools/propose", s.requireAdmin(s.handleProposeTool))
	s.mux.HandleFunc("POST /v1/tools/{id}/approve", s.requireAdmin(s.handleApproveTool))
	s.mux.HandleFunc("POST /v1/tools/{id}/authorize", s.requireAdmin(s.handleAuthorizeTool))
	s.mux.HandleFunc("DELETE /v1/tools/{id}", s.requireAdmin(s.handleRevokeTool))

	s.mux.HandleFunc("POST /v1/teach/start", s.requireAdmin(s.handleStartTeachSession))
	s.mux.HandleFunc("POST /v1/teach/{id}/event", s.requireAdmin(s.handleRecordTeachEvent))
	s.mux.HandleFunc("POST /v1/teach/{id}/compile", s.requireAdmin(s.handleCompileTeachSession))
	s.mux.HandleFunc("GET /v1/recipes", s.requireAdmin(s.handleListRecipes))
	s.mux.HandleFunc("POST /v1/recipes/axe", s.requireAdmin(s.handleCompileAxeRecipe))
	s.mux.HandleFunc("POST /v1/recipes/{id}/review", s.requireAdmin(s.handleReviewRecipe))
	s.mux.HandleFunc("POST /v1/recipes/{id}/dry-run", s.requireAdmin(s.handleDryRunRecipe))
	s.mux.HandleFunc("POST /v1/recipes/{id}/schedule", s.requireAdmin(s.handleScheduleRecipe))
	s.mux.HandleFunc("POST /v1/recipes/{id}/execute", s.requireAdmin(s.handleExecuteRecipe))
	s.mux.HandleFunc("POST /v1/recipes/{id}/disable", s.requireAdmin(s.handleDisableRecipe))
	s.mux.HandleFunc("DELETE /v1/recipes/{id}", s.requireAdmin(s.handleDeleteRecipe))
	s.mux.HandleFunc("POST /v1/digests/deliver", s.requireAdmin(s.handleDeliverDigest))
	s.mux.HandleFunc("GET /v1/digests", s.requireAdmin(s.handleListDigests))
	s.mux.HandleFunc("POST /v1/digests/mute", s.requireAdmin(s.handleMuteDigests))
	s.mux.HandleFunc("POST /v1/digests/snooze", s.requireAdmin(s.handleSnoozeDigests))

	s.mux.HandleFunc("POST /v1/orchestration/graphs", s.requireAdmin(s.handlePlanWorkGraph))
	s.mux.HandleFunc("GET /v1/orchestration/graphs/{id}", s.requireAdmin(s.handleGetWorkGraph))
	s.mux.HandleFunc("POST /v1/orchestration/graphs/{id}/steps", s.requireAdmin(s.handleQueueGraphStep))
	s.mux.HandleFunc("POST /v1/orchestration/graphs/{id}/dispatch", s.requireAdmin(s.handleDispatchGraphNode))
	s.mux.HandleFunc("POST /v1/orchestration/graphs/{id}/cancel", s.requireAdmin(s.handleCancelWorkGraph))
	s.mux.HandleFunc("POST /v1/orchestration/handoff", s.requireAdmin(s.handleIssueHandoff))
	s.mux.HandleFunc("POST /v1/orchestration/handoff/{id}/resume", s.requireAdmin(s.handleResumeHandoff))
	s.mux.HandleFunc("POST /v1/incidents/workflow", s.requireAdmin(s.handleStartIncidentWorkflow))
	s.mux.HandleFunc("POST /v1/incidents/{id}/review", s.requireAdmin(s.handleReviewIncidentWorkflow))

	s.mux.HandleFunc("GET /v1/updates/runtime", s.requireAuthWithRole(s.handleGetRuntimeUpdate))
	s.mux.HandleFunc("PUT /v1/updates/runtime", s.requireAdmin(s.handlePutRuntimeUpdate))
	s.mux.HandleFunc("GET /v1/updates/apk/latest", s.requireAuthWithRole(s.handleGetLatestAPK))
	s.mux.HandleFunc("GET /v1/updates/apk/download/{flavor}", s.requireAuthWithRole(s.handleDownloadAPK))
	s.mux.HandleFunc("POST /v1/updates/admin/publish", s.handlePublishAPK)
	s.mux.HandleFunc("POST /v1/updates/github-webhook", s.handleGithubWebhook)
}

func (s *Server) authenticateWithRole(r *http.Request) (owner, device, role string, ok bool) {
	if owner, device, authed := s.auth.Authenticate(r); authed {
		return owner, device, "admin", true
	}
	if r.URL.Query().Get("token") != "" || r.URL.Query().Get("access_token") != "" {
		return "", "", "", false
	}
	authz := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(authz, prefix) {
		return "", "", "", false
	}
	presented := strings.TrimPrefix(authz, prefix)
	for _, acc := range s.accounts {
		if acc.AccessToken != "" && subtle.ConstantTimeCompare([]byte(presented), []byte(acc.AccessToken)) == 1 {
			accRole := acc.Role
			if accRole == "" {
				accRole = "admin"
			}
			return acc.Owner, accRole + ":" + acc.Username, accRole, true
		}
	}
	return "", "", "", false
}

func (s *Server) requireAuthWithRole(next func(http.ResponseWriter, *http.Request, string, string, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.shuttingDown.Load() {
			writeErr(w, http.StatusServiceUnavailable, "SHUTTING_DOWN", "service is shutting down")
			return
		}
		owner, device, role, ok := s.authenticateWithRole(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "valid device authentication required")
			return
		}
		next(w, r, owner, device, role)
	}
}

func (s *Server) requireAdmin(next func(http.ResponseWriter, *http.Request, string, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.shuttingDown.Load() {
			writeErr(w, http.StatusServiceUnavailable, "SHUTTING_DOWN", "service is shutting down")
			return
		}
		owner, device, role, ok := s.authenticateWithRole(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "valid device authentication required")
			return
		}
		if role != "admin" {
			writeErr(w, http.StatusForbidden, "TEAMMATE_FORBIDDEN", "teammate account is restricted to chat-only access")
			return
		}
		next(w, r, owner, device)
	}
}

func (s *Server) requireAuth(next func(http.ResponseWriter, *http.Request, string, string)) http.HandlerFunc {
	return s.requireAuthWithRole(func(w http.ResponseWriter, r *http.Request, owner, device, _ string) {
		next(w, r, owner, device)
	})
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if s.shuttingDown.Load() {
		writeErr(w, http.StatusServiceUnavailable, "SHUTTING_DOWN", "coordinator is draining")
		return
	}
	count, err := s.store.MigrationCount(r.Context())
	if err != nil || count < store.ExpectedMigrationCount() {
		writeErr(w, http.StatusServiceUnavailable, "STORE_NOT_READY", "database unavailable")
		return
	}
	metrics, err := s.store.Metrics(r.Context())
	if err != nil || metrics.ReserveOnly95 {
		writeErr(w, http.StatusServiceUnavailable, "STORAGE_PRESSURE", "storage capacity critically full")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "migrations": count})
}

func (s *Server) handleDiagnostics(w http.ResponseWriter, r *http.Request, owner, _ string) {
	m, err := s.store.Metrics(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "METRICS_ERROR", "failed to inspect storage metrics")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"owner":   owner,
		"storage": m,
	})
}

func (s *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if s.shuttingDown.Load() {
		writeErr(w, http.StatusServiceUnavailable, "SHUTTING_DOWN", "service is shutting down")
		return
	}
	if len(s.accounts) == 0 {
		writeErr(w, http.StatusUnauthorized, "LOGIN_DISABLED", "login not configured on server")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	user := strings.TrimSpace(body.Username)
	pass := body.Password
	for _, acc := range s.accounts {
		if acc.Username == "" || acc.AccessToken == "" {
			continue
		}
		userMatch := subtle.ConstantTimeCompare([]byte(strings.ToLower(user)), []byte(strings.ToLower(acc.Username))) == 1 ||
			subtle.ConstantTimeCompare([]byte(strings.ToLower(user)), []byte(strings.ToLower(acc.Owner))) == 1
		passMatch := (acc.Password != "" && subtle.ConstantTimeCompare([]byte(pass), []byte(acc.Password)) == 1) ||
			subtle.ConstantTimeCompare([]byte(pass), []byte(acc.AccessToken)) == 1
		if userMatch && passMatch {
			display := acc.DisplayName
			if display == "" {
				display = acc.Username
			}
			role := acc.Role
			if role == "" {
				role = "admin"
			}
			scopes := s.resolveUserScopes(r.Context(), acc.Username, role)
			writeJSON(w, http.StatusOK, map[string]any{
				"owner":        acc.Owner,
				"display_name": display,
				"username":     acc.Username,
				"role":         role,
				"access_token": acc.AccessToken,
				"scopes":       scopes,
			})
			return
		}
	}
	writeErr(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid username or password")
}

func (s *Server) handleCreatePairing(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var body struct {
		DeviceName string `json:"device_name"`
	}
	if r.ContentLength > 0 {
		if !decodeBoundedJSON(w, r, &body) {
			return
		}
	}
	chal, err := s.authSvc.CreatePairingChallenge(r.Context(), owner, body.DeviceName)
	if errors.Is(err, auth.ErrRecoveryRequired) {
		writeErr(w, http.StatusConflict, "RECOVERY_REQUIRED", err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, "PAIRING_CREATE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, chal)
}

func (s *Server) handleClaimPairing(w http.ResponseWriter, r *http.Request) {
	if s.shuttingDown.Load() {
		writeErr(w, http.StatusServiceUnavailable, "SHUTTING_DOWN", "service is shutting down")
		return
	}
	var in auth.ClaimPairingInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.PairingID = r.PathValue("id")
	res, err := s.authSvc.ClaimPairing(r.Context(), in)
	if err != nil {
		s.writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleApprovePairing(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var in auth.ApprovePairingInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	in.PairingID = r.PathValue("id")
	sess, err := s.authSvc.ApprovePairing(r.Context(), in)
	if err != nil {
		s.writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleRefreshSession(w http.ResponseWriter, r *http.Request) {
	if s.shuttingDown.Load() {
		writeErr(w, http.StatusServiceUnavailable, "SHUTTING_DOWN", "service is shutting down")
		return
	}
	var body struct {
		RefreshToken string `json:"refresh_token"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	sess, err := s.authSvc.RefreshSession(r.Context(), body.RefreshToken)
	if err != nil {
		s.writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleUpdateCapabilities(w http.ResponseWriter, r *http.Request, owner, device string) {
	var in devices.CapabilitiesInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	view, err := s.devices.UpdateCapabilities(r.Context(), owner, device, in)
	if err != nil {
		s.writeDeviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request, owner, device string) {
	view, err := s.devices.RecordHeartbeat(r.Context(), owner, device)
	if err != nil {
		s.writeDeviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleRevokeDevice(w http.ResponseWriter, r *http.Request, owner, _ string) {
	targetID := r.PathValue("id")
	var body struct {
		Confirm bool   `json:"confirm"`
		Reason  string `json:"reason"`
	}
	if r.ContentLength > 0 {
		if !decodeBoundedJSON(w, r, &body) {
			return
		}
	}
	if !body.Confirm && r.URL.Query().Get("confirm") != "true" {
		writeErr(w, http.StatusBadRequest, "CONFIRMATION_REQUIRED", "device revocation requires owner confirmation")
		return
	}
	rep, err := s.authSvc.RevokeDevice(r.Context(), owner, targetID, body.Reason)
	if err != nil {
		s.writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleIssueGrant(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var in auth.GrantInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	grant, err := s.authSvc.IssueGrant(r.Context(), in)
	if err != nil {
		s.writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, grant)
}

func (s *Server) handleSubmitDecision(w http.ResponseWriter, r *http.Request, owner, device string) {
	var in auth.DecisionInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	in.Device = device
	if err := s.authSvc.SubmitDecision(r.Context(), in); err != nil {
		writeErr(w, http.StatusConflict, "DECISION_CONFLICT", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"decision_id": in.DecisionID, "status": "recorded"})
}

func (s *Server) handleModelStatus(w http.ResponseWriter, _ *http.Request, _ string, _ string) {
	if s.router == nil {
		writeErr(w, http.StatusServiceUnavailable, "ROUTER_NOT_CONFIGURED", "model router is disabled")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"roles": s.router.RoleStatuses(),
	})
}

func (s *Server) handleModelRoute(w http.ResponseWriter, r *http.Request, owner, _ string, role string) {
	if s.router == nil {
		writeErr(w, http.StatusServiceUnavailable, "ROUTER_NOT_CONFIGURED", "model router is disabled")
		return
	}
	var raw policy.RawModelRequest
	if !decodeBoundedJSON(w, r, &raw) {
		return
	}
	// Owner and role boundaries are strictly derived server-side from session context.
	raw.Owner = owner
	if role != "admin" {
		raw.ReadOnly = true
		raw.Purpose = policy.PurposeSimpleQA
		raw.Modality = policy.ModalityText
		raw.PreferredRole = policy.RoleChat
		raw.LiveSessionActive = false
		raw.LiveMediaEnabled = false
	}
	res := s.router.Route(r.Context(), raw)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePostMessage(w http.ResponseWriter, r *http.Request, owner, device string) {
	var in chat.PostMessageInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	in.SenderDevice = device
	msg, err := s.chatSvc.PostMessage(r.Context(), in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_MESSAGE", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, msg)
}

func (s *Server) handleEditMessage(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var body struct {
		Body            string `json:"body"`
		ExpectedVersion int64  `json:"expected_version"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	msg, err := s.chatSvc.EditMessage(r.Context(), owner, r.PathValue("id"), body.Body, body.ExpectedVersion)
	if errors.Is(err, chat.ErrMessageNotFound) {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	if errors.Is(err, chat.ErrMessageDeleted) || errors.Is(err, chat.ErrVersionConflict) {
		writeErr(w, http.StatusConflict, "MESSAGE_CONFLICT", err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, "MESSAGE_EDIT_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, msg)
}

func (s *Server) handleDeleteMessage(w http.ResponseWriter, r *http.Request, owner, _ string) {
	seq, err := s.chatSvc.DeleteMessage(r.Context(), owner, r.PathValue("id"))
	if errors.Is(err, chat.ErrMessageNotFound) {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "MESSAGE_DELETE_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "seq": seq})
}

func (s *Server) handleGetSnapshot(w http.ResponseWriter, r *http.Request, owner, _ string) {
	snap, err := s.chatSvc.GetSnapshot(r.Context(), owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "SNAPSHOT_ERROR", "failed to read snapshot")
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request, owner, device string) {
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey == "" {
		writeErr(w, http.StatusBadRequest, "MISSING_IDEMPOTENCY_KEY", "Idempotency-Key header is required")
		return
	}
	var in tasks.CreateTaskInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	in.RequestKey = idemKey
	sc := s.resolveCallerScopes(r, owner, device, "admin")
	if strings.HasPrefix(in.Operation, "desktop.") && !sc.CanDesktopControl || strings.HasPrefix(in.Operation, "browser.") && !sc.CanBrowserTask {
		writeErr(w, 403, "SCOPE_FORBIDDEN", errScope.Error())
		return
	}
	if strings.HasPrefix(in.Operation, "desktop.") || in.Operation == "browser.vision_agent" || in.Operation == "browser.search" {
		var p struct{ Prompt string }
		_ = json.Unmarshal(in.Payload, &p)
		if p.Prompt == "" {
			p.Prompt = in.Operation
		}
		if discussionOnly(p.Prompt) {
			writeErr(w, 400, "NO_ACTION", "Action not confirmed")
			return
		}
		in.Live = &tasks.LivePlan{Thread: "thread-default", Goal: p.Prompt}
	}

	// Check paired target device readiness so wake-only/stale devices wait cleanly and revoked targets fail closed.
	if readiness, err := s.devices.CheckDispatchAvailability(r.Context(), owner, in.Target); err == nil {
		if !readiness.Available {
			if readiness.Reason == "DEVICE_REVOKED" {
				writeErr(w, http.StatusForbidden, "DEVICE_REVOKED", "target device is revoked")
				return
			}
			in.InitialState = "waiting_device"
			in.InitialReason = readiness.Reason
			if in.Live != nil && (readiness.Reason == "DEVICE_OFFLINE_OR_STALE" || readiness.Reason == "DEVICE_DORMANT") {
				in.InitialReason = "NO_WORKER"
			}
		}
	} else if strings.HasPrefix(in.Operation, "browser.") && in.Operation != "browser.vision_agent" && in.Operation != "browser.search" && strings.HasPrefix(in.Target, "cloud-worker") {
		if !s.hasOnlineCloudWorker(r.Context(), owner, in.Target) {
			in.InitialState = "waiting_device"
			in.InitialReason = "NO_WORKER"
		}
	}

	res, err := s.tasks.CreateTask(r.Context(), in)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	if !res.Deduplicated && s.taskLauncher != nil && (res.State == "queued" || res.State == "waiting_device") &&
		(strings.HasPrefix(in.Operation, "desktop.") || in.Operation == "browser.vision_agent" || in.Operation == "browser.search") {
		var p map[string]any
		_ = json.Unmarshal(in.Payload, &p)
		promptStr, _ := p["prompt"].(string)
		urlStr, _ := p["url"].(string)
		if strings.TrimSpace(promptStr) == "" {
			promptStr = strings.TrimSpace(in.Operation)
		}
		s.taskLauncher(TaskLaunchRequest{
			Owner:     owner,
			Role:      "admin",
			TaskID:    res.TaskID,
			Operation: in.Operation,
			Target:    in.Target,
			Prompt:    promptStr,
			URL:       urlStr,
			UseBrave:  strings.HasPrefix(in.Operation, "desktop."),
		})
	}
	writeJSON(w, http.StatusAccepted, res)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request, owner, _ string) {
	taskID := r.PathValue("id")
	view, err := s.tasks.GetTask(r.Context(), owner, taskID)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleCancelTask(w http.ResponseWriter, r *http.Request, owner, _ string) {
	taskID := r.PathValue("id")
	var body struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 {
		if !decodeBoundedJSON(w, r, &body) {
			return
		}
	}
	state, err := s.tasks.CancelTask(r.Context(), owner, taskID, body.Reason)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"task_id": taskID, "state": state})
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request, owner, _ string) {
	after := int64(0)
	if raw := r.URL.Query().Get("after"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			writeErr(w, http.StatusBadRequest, "INVALID_CURSOR", "after must be a non-negative integer")
			return
		}
		after = v
	}
	if r.URL.Query().Get("stream") == "tasks" {
		events, err := s.tasks.ListEvents(r.Context(), owner, after, 25)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "EVENTS_QUERY_ERROR", "failed to list events")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"after": after, "events": events})
		return
	}
	deltas, err := s.chatSvc.ListSyncEvents(r.Context(), owner, after, 25)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "EVENTS_QUERY_ERROR", "failed to list sync events")
		return
	}
	writeJSON(w, http.StatusOK, deltas)
}

func (s *Server) handleClaimStep(w http.ResponseWriter, r *http.Request, owner, device string) {
	var in tasks.ClaimInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	if in.Worker == "" {
		in.Worker = device
	}
	claimed, err := s.tasks.ClaimNextStep(r.Context(), in)
	if errors.Is(err, tasks.ErrNoRunnableStep) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, claimed)
}

func (s *Server) handleRenewStep(w http.ResponseWriter, r *http.Request, owner, device string) {
	var in tasks.RenewInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	in.TaskID = r.PathValue("task")
	in.Step = r.PathValue("step")
	if in.Worker == "" {
		in.Worker = device
	}
	leaseUntil, err := s.tasks.RenewStep(r.Context(), in)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lease_until": leaseUntil})
}

func (s *Server) handleSubmitReceipt(w http.ResponseWriter, r *http.Request, owner, device string) {
	var in tasks.ReceiptInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	in.TaskID = r.PathValue("task")
	in.Step = r.PathValue("step")
	if in.Worker == "" {
		in.Worker = device
	}
	if err := s.tasks.SubmitReceipt(r.Context(), in); err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}

func (s *Server) handleReconcileStep(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var in tasks.ReconcileInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	in.TaskID = r.PathValue("task")
	in.Step = r.PathValue("step")
	if err := s.tasks.ReconcileUncertainStep(r.Context(), in); err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "reconciled"})
}

func (s *Server) handleListOrSearchMemory(w http.ResponseWriter, r *http.Request, owner, device string) {
	q := r.URL.Query()
	res, err := s.memory.Search(r.Context(), memory.QueryInput{
		Owner:             owner,
		Query:             q.Get("query"),
		DeviceID:          q.Get("device"),
		Project:           q.Get("project"),
		StrictProject:     q.Get("strict_project") == "true",
		AllowLocalOnly:    device != "" && q.Get("allow_local_only") != "false",
		IncludeCandidates: q.Get("include_candidates") == "true",
	})
	if err != nil {
		s.writeMemoryErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleWriteMemory(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var in memory.WriteInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	res, err := s.memory.Write(r.Context(), in)
	if err != nil {
		s.writeMemoryErr(w, err)
		return
	}
	status := http.StatusOK
	if res.Recorded {
		status = http.StatusCreated
	}
	writeJSON(w, status, res)
}

func (s *Server) handlePatchMemory(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var body struct {
		ExpectedVersion int64    `json:"expected_version"`
		ContentText     string   `json:"content_text"`
		Aliases         []string `json:"aliases"`
		Pinned          *bool    `json:"pinned"`
		Approve         *bool    `json:"approve"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	var rec memory.MemoryRecord
	var err error
	switch {
	case body.Approve != nil:
		rec, err = s.memory.ReviewCandidate(r.Context(), owner, id, *body.Approve)
	case body.Pinned != nil:
		rec, err = s.memory.Pin(r.Context(), owner, id, *body.Pinned)
	default:
		rec, err = s.memory.Edit(r.Context(), owner, id, body.ExpectedVersion, body.ContentText, body.Aliases)
	}
	if err != nil {
		s.writeMemoryErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDeleteMemory(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var expectedVer int64
	if raw := r.URL.Query().Get("expected_version"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			writeErr(w, http.StatusBadRequest, "INVALID_VERSION", "expected_version must be non-negative")
			return
		}
		expectedVer = v
	}
	id := r.PathValue("id")
	if err := s.memory.Forget(r.Context(), owner, id, expectedVer, "owner_forget"); err != nil {
		s.writeMemoryErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"memory_id": id, "forgotten": true})
}

func (s *Server) handleExportMemory(w http.ResponseWriter, r *http.Request, owner, _ string) {
	bundle, err := s.memory.Export(r.Context(), owner)
	if err != nil {
		s.writeMemoryErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

func (s *Server) handleListReminders(w http.ResponseWriter, r *http.Request, owner, _ string) {
	list, err := s.reminders.ListReminders(r.Context(), owner, r.URL.Query().Get("state"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "REMINDER_QUERY_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reminders": list})
}

func (s *Server) handleCreateReminder(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var in tasks.CreateReminderInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	res, err := s.reminders.CreateReminder(r.Context(), in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_REMINDER", err.Error())
		return
	}
	status := http.StatusOK
	if res.Schedule != nil {
		status = http.StatusCreated
	}
	writeJSON(w, status, res)
}

func (s *Server) handleShiftReminder(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var in tasks.ShiftReminderInput
	if !decodeBoundedJSON(w, r, &in) {
		return
	}
	in.Owner = owner
	res, err := s.reminders.ShiftReminder(r.Context(), in)
	if errors.Is(err, tasks.ErrReminderMissing) {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, "REMINDER_SHIFT_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleProcessReminders(w http.ResponseWriter, r *http.Request, owner, _ string) {
	delivered, err := s.reminders.ProcessDueReminders(r.Context(), owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "REMINDER_PROCESS_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"delivered": delivered})
}

func (s *Server) writeMemoryErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, memory.ErrNotFound), errors.Is(err, memory.ErrTombstoned):
		writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, memory.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "STALE_VERSION", err.Error())
	case errors.Is(err, memory.ErrUntrustedWriteBlocked):
		writeErr(w, http.StatusForbidden, "UNTRUSTED_WRITE_BLOCKED", err.Error())
	default:
		writeErr(w, http.StatusBadRequest, "INVALID_MEMORY", err.Error())
	}
}

func (s *Server) writeAuthErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrPairingNotFound), errors.Is(err, auth.ErrDeviceNotFound):
		writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, auth.ErrPairingExpired):
		writeErr(w, http.StatusGone, "PAIRING_EXPIRED", err.Error())
	case errors.Is(err, auth.ErrPairingAlreadyUsed):
		writeErr(w, http.StatusConflict, "PAIRING_ALREADY_USED", err.Error())
	case errors.Is(err, auth.ErrInvalidProof), errors.Is(err, auth.ErrInvalidShortCode), errors.Is(err, auth.ErrWakeOnlyRestricted):
		writeErr(w, http.StatusForbidden, "FORBIDDEN", err.Error())
	case errors.Is(err, auth.ErrDeviceRevoked), errors.Is(err, auth.ErrTokenExpired), errors.Is(err, auth.ErrTokenReused):
		writeErr(w, http.StatusUnauthorized, "SESSION_INVALID", err.Error())
	default:
		writeErr(w, http.StatusBadRequest, "AUTH_ERROR", err.Error())
	}
}

func (s *Server) writeDeviceErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, devices.ErrDeviceNotFound):
		writeErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, devices.ErrDeviceRevoked):
		writeErr(w, http.StatusForbidden, "DEVICE_REVOKED", err.Error())
	case errors.Is(err, devices.ErrStaleRevision):
		writeErr(w, http.StatusConflict, "STALE_REVISION", err.Error())
	default:
		writeErr(w, http.StatusBadRequest, "INVALID_CAPABILITIES", err.Error())
	}
}

func (s *Server) writeTaskErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tasks.ErrInvalidRequest):
		writeErr(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	case errors.Is(err, tasks.ErrIdempotencyConflict):
		writeErr(w, http.StatusConflict, "IDEMPOTENCY_CONFLICT", err.Error())
	case errors.Is(err, tasks.ErrStaleLease), errors.Is(err, tasks.ErrInvalidReconciliation):
		writeErr(w, http.StatusConflict, "STALE_GENERATION_OR_LEASE", err.Error())
	case errors.Is(err, tasks.ErrTaskNotFound):
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "task not found")
	case errors.Is(err, tasks.ErrStorageFull):
		writeErr(w, http.StatusServiceUnavailable, "STORAGE_PRESSURE", err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal coordinator error")
	}
}

func decodeBoundedJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, MaxControlMessageBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeErr(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "request exceeds 64 KiB control budget")
			return false
		}
		writeErr(w, http.StatusBadRequest, "BAD_JSON", "malformed or unsupported JSON body")
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "BAD_JSON", "trailing data after JSON object")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	if rec, ok := w.(*statusRecorder); ok {
		rec.errorCode = code
	}
	writeJSON(w, status, map[string]string{
		"error_code": code,
		"message":    msg,
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status    int
	errorCode string
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("underlying ResponseWriter does not implement http.Hijacker")
	}
	return h.Hijack()
}
