// Package httpapi implements fridayd's bounded, authenticated HTTP control surface.
package httpapi

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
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

// Server wraps fridayd's HTTP routes, storage health, and graceful shutdown state.
type Server struct {
	store        *store.Store
	tasks        *tasks.Service
	auth         Authenticator
	logger       *slog.Logger
	shuttingDown atomic.Bool
	mux          *http.ServeMux
}

// NewServer constructs a configured HTTP handler for fridayd.
func NewServer(st *store.Store, auth Authenticator, logger *slog.Logger) *Server {
	if auth == nil {
		auth = FailClosedAuthenticator{}
	}
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	s := &Server{
		store:  st,
		tasks:  tasks.NewService(st),
		auth:   auth,
		logger: logger,
		mux:    http.NewServeMux(),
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

	s.mux.HandleFunc("GET /v1/diagnostics", s.requireAuth(s.handleDiagnostics))
	s.mux.HandleFunc("POST /v1/tasks", s.requireAuth(s.handleCreateTask))
	s.mux.HandleFunc("GET /v1/tasks/{id}", s.requireAuth(s.handleGetTask))
	s.mux.HandleFunc("POST /v1/tasks/{id}/cancel", s.requireAuth(s.handleCancelTask))
	s.mux.HandleFunc("GET /v1/events", s.requireAuth(s.handleListEvents))
	s.mux.HandleFunc("POST /v1/steps/claim", s.requireAuth(s.handleClaimStep))
	s.mux.HandleFunc("POST /v1/steps/{task}/{step}/renew", s.requireAuth(s.handleRenewStep))
	s.mux.HandleFunc("POST /v1/steps/{task}/{step}/receipt", s.requireAuth(s.handleSubmitReceipt))
	s.mux.HandleFunc("POST /v1/steps/{task}/{step}/reconcile", s.requireAuth(s.handleReconcileStep))
}

func (s *Server) requireAuth(next func(http.ResponseWriter, *http.Request, string, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.shuttingDown.Load() {
			writeErr(w, http.StatusServiceUnavailable, "SHUTTING_DOWN", "service is shutting down")
			return
		}
		owner, device, ok := s.auth.Authenticate(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "valid device authentication required")
			return
		}
		next(w, r, owner, device)
	}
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
	if err != nil || count < 2 {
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

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request, owner, _ string) {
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

	res, err := s.tasks.CreateTask(r.Context(), in)
	if err != nil {
		s.writeTaskErr(w, err)
		return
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
	events, err := s.tasks.ListEvents(r.Context(), owner, after, 25)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "EVENTS_QUERY_ERROR", "failed to list events")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"after": after, "events": events})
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
