package httpapi

import (
	"archive/tar"
	"compress/gzip"
	"embed"
	"io"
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

func resolveRepoRootForDist() string {
	for _, base := range []string{".", "..", "../..", "/opt/friday"} {
		if info, err := os.Stat(filepath.Join(base, "clients", "linux", "scripts")); err == nil && info.IsDir() {
			return base
		}
	}
	return ""
}

func (s *Server) handleInstallLinuxBundle(w http.ResponseWriter, _ *http.Request) {
	root := resolveRepoRootForDist()
	if root == "" {
		writeErr(w, http.StatusNotFound, "BUNDLE_NOT_FOUND", "linux desktop bundle unavailable")
		return
	}
	patterns := []string{
		filepath.Join(root, "clients", "linux", "scripts", "desk_*.py"),
		filepath.Join(root, "clients", "linux", "scripts", "desk_*.html"),
		filepath.Join(root, "clients", "linux", "scripts", "panel_gtk4.py"),
		filepath.Join(root, "clients", "linux", "scripts", "friday_pc_agent.py"),
		filepath.Join(root, "clients", "linux", "scripts", "friday_voice_card.py"),
		filepath.Join(root, "clients", "linux", "scripts", "friday-setup-hands"),
		filepath.Join(root, "clients", "linux", "scripts", "friday-volunteer"),
		filepath.Join(root, "clients", "linux", "scripts", "models", "*"),
		filepath.Join(root, "workers", "jobs", "vision_desktop_agent.py"),
		filepath.Join(root, "packaging", "linux", "friday-*.desktop"),
		filepath.Join(root, "packaging", "linux", "friday-pc-agent.service"),
	}
	files := make([]string, 0, 48)
	for _, pat := range patterns {
		matches, err := filepath.Glob(pat)
		if err == nil {
			for _, m := range matches {
				if info, stErr := os.Stat(m); stErr == nil && info.Mode().IsRegular() {
					files = append(files, m)
				}
			}
		}
	}
	if len(files) == 0 {
		writeErr(w, http.StatusNotFound, "BUNDLE_EMPTY", "no desktop bundle files found")
		return
	}

	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	gz := gzip.NewWriter(w)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()

	absRoot, _ := filepath.Abs(root)
	for _, path := range files {
		absPath, err := filepath.Abs(path)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(absRoot, absPath)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		info, err := os.Stat(absPath)
		if err != nil {
			continue
		}
		f, err := os.Open(absPath)
		if err != nil {
			continue
		}
		hdr := &tar.Header{
			Name:    filepath.ToSlash(rel),
			Mode:    int64(info.Mode().Perm()),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		}
		if err := tw.WriteHeader(hdr); err == nil {
			_, _ = io.Copy(tw, f)
		}
		_ = f.Close()
	}
}
