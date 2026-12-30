package httpapi

import (
	"embed"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

//go:embed agent_dist/*
var agentDistFS embed.FS

func requestOriginURL(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "http") {
		scheme = "http"
	} else if r.TLS == nil && (strings.HasPrefix(r.Host, "127.0.0.1") || strings.HasPrefix(r.Host, "localhost")) {
		scheme = "http"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "43.204.217.190:18443"
	}
	return scheme + "://" + host
}

func (s *Server) handleInstallScript(w http.ResponseWriter, r *http.Request) {
	raw, err := agentDistFS.ReadFile("agent_dist/install.sh")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "INSTALL_MISSING", "installer unavailable")
		return
	}
	body := strings.ReplaceAll(string(raw), "__FRIDAY_SERVER_URL__", requestOriginURL(r))
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (s *Server) handleInstallPowerShell(w http.ResponseWriter, r *http.Request) {
	raw, err := agentDistFS.ReadFile("agent_dist/install.ps1")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "INSTALL_MISSING", "windows installer unavailable")
		return
	}
	body := strings.ReplaceAll(string(raw), "__FRIDAY_SERVER_URL__", requestOriginURL(r))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (s *Server) handleInstallAgentScript(w http.ResponseWriter, _ *http.Request) {
	raw, err := agentDistFS.ReadFile("agent_dist/friday_agent.py")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "AGENT_MISSING", "agent script unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/x-python; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handleInstallCACert(w http.ResponseWriter, _ *http.Request) {
	candidates := []string{
		os.Getenv("FRIDAY_PUBLIC_CA_FILE"),
		filepath.Join("clients", "android", "app", "src", "main", "res", "raw", "friday_ca.crt"),
		"/opt/friday/clients/android/app/src/main/res/raw/friday_ca.crt",
	}
	for _, p := range candidates {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
			w.Header().Set("Content-Type", "application/x-pem-file")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
	}
	writeErr(w, http.StatusNotFound, "CA_NOT_FOUND", "CA certificate not configured")
}
