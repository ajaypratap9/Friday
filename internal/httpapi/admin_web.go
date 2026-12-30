package httpapi

import (
	"embed"
	"net/http"
)

//go:embed admin_web/*
var adminWebFS embed.FS

var allowedAdminWebAssets = map[string]string{
	"app.css": "text/css; charset=utf-8",
	"app.js":  "application/javascript; charset=utf-8",
}

func setAdminWebHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set(
		"Content-Security-Policy",
		"default-src 'self'; img-src 'self' data: blob:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'",
	)
}

func (s *Server) handleAdminWebIndex(w http.ResponseWriter, _ *http.Request) {
	setAdminWebHeaders(w)
	data, err := adminWebFS.ReadFile("admin_web/index.html")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ADMIN_WEB_MISSING", "admin dashboard unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleAdminWebAsset(w http.ResponseWriter, r *http.Request) {
	setAdminWebHeaders(w)
	name := r.PathValue("name")
	contentType, ok := allowedAdminWebAssets[name]
	if !ok {
		writeErr(w, http.StatusNotFound, "ASSET_NOT_FOUND", "asset not found")
		return
	}
	data, err := adminWebFS.ReadFile("admin_web/" + name)
	if err != nil {
		writeErr(w, http.StatusNotFound, "ASSET_NOT_FOUND", "asset not found")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
