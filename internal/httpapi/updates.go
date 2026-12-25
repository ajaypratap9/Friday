package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxOTAApkBytes = 120 << 20

// RuntimeConfig holds server-driven UI/persona/feature flags delivered silently to clients.
type RuntimeConfig struct {
	Version           int64           `json:"version"`
	AssistantGreeting string          `json:"assistant_greeting"`
	TeammateGreeting  string          `json:"teammate_greeting"`
	BannerText        string          `json:"banner_text"`
	QuickPrompts      []string        `json:"quick_prompts"`
	FeatureFlags      map[string]bool `json:"feature_flags"`
	LastCommitSHA     string          `json:"last_commit_sha,omitempty"`
	UpdatedUTC        int64           `json:"updated_utc"`
}

// APKManifest describes the latest verified Android build available per flavor.
type APKManifest struct {
	Flavor       string `json:"flavor"`
	VersionCode  int    `json:"version_code"`
	VersionName  string `json:"version_name"`
	SHA256       string `json:"sha256"`
	SizeBytes    int64  `json:"size_bytes"`
	ReleaseNotes string `json:"release_notes,omitempty"`
	PublishedUTC int64  `json:"published_utc"`
	FileName     string `json:"file_name,omitempty"`
}

type updateManager struct {
	mu      sync.RWMutex
	baseDir string
}

func newUpdateManager(baseDir string) *updateManager {
	return &updateManager{baseDir: filepath.Clean(baseDir)}
}

func (u *updateManager) setDir(dir string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if strings.TrimSpace(dir) != "" {
		u.baseDir = filepath.Clean(dir)
	}
}

func (u *updateManager) defaultRuntimeLocked() RuntimeConfig {
	return RuntimeConfig{
		Version:           1,
		AssistantGreeting: "How can I help you?",
		TeammateGreeting:  "I am FRIDAY, Ajay's personal assistant. If you have access to me, it means you are very special to Ajay.",
		BannerText:        "",
		QuickPrompts:      []string{},
		FeatureFlags: map[string]bool{
			"silent_ota_enabled": true,
		},
		UpdatedUTC: 0,
	}
}

func (u *updateManager) loadRuntime() RuntimeConfig {
	u.mu.RLock()
	defer u.mu.RUnlock()
	raw, err := os.ReadFile(filepath.Join(u.baseDir, "runtime.json"))
	if err != nil {
		return u.defaultRuntimeLocked()
	}
	cfg := u.defaultRuntimeLocked()
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return u.defaultRuntimeLocked()
	}
	if cfg.FeatureFlags == nil {
		cfg.FeatureFlags = map[string]bool{"silent_ota_enabled": true}
	}
	if cfg.QuickPrompts == nil {
		cfg.QuickPrompts = []string{}
	}
	return cfg
}

func (u *updateManager) saveRuntime(mut func(*RuntimeConfig)) (RuntimeConfig, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	cfg := u.defaultRuntimeLocked()
	if raw, err := os.ReadFile(filepath.Join(u.baseDir, "runtime.json")); err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	if cfg.FeatureFlags == nil {
		cfg.FeatureFlags = map[string]bool{"silent_ota_enabled": true}
	}
	if cfg.QuickPrompts == nil {
		cfg.QuickPrompts = []string{}
	}
	mut(&cfg)
	if cfg.Version < 1 {
		cfg.Version = 1
	}
	cfg.UpdatedUTC = time.Now().UTC().UnixMilli()
	if err := os.MkdirAll(u.baseDir, 0o750); err != nil {
		return RuntimeConfig{}, err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return RuntimeConfig{}, err
	}
	return cfg, writeAtomicFile(filepath.Join(u.baseDir, "runtime.json"), b)
}

func (u *updateManager) loadManifestsLocked() map[string]APKManifest {
	out := map[string]APKManifest{}
	raw, err := os.ReadFile(filepath.Join(u.baseDir, "manifests.json"))
	if err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func (u *updateManager) getManifest(flavor string) (APKManifest, bool, string) {
	u.mu.RLock()
	defer u.mu.RUnlock()
	m, ok := u.loadManifestsLocked()[flavor]
	if !ok || m.FileName == "" {
		return APKManifest{}, false, ""
	}
	fullPath := filepath.Join(u.baseDir, "apks", flavor, filepath.Base(m.FileName))
	return m, true, fullPath
}

func (u *updateManager) saveAPK(flavor string, versionCode int, versionName, releaseNotes string, r io.Reader) (APKManifest, error) {
	if flavor != "admin" && flavor != "teammate" {
		return APKManifest{}, errors.New("flavor must be admin or teammate")
	}
	if versionCode < 1 {
		return APKManifest{}, errors.New("version_code must be >= 1")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	apkDir := filepath.Join(u.baseDir, "apks", flavor)
	if err := os.MkdirAll(apkDir, 0o750); err != nil {
		return APKManifest{}, err
	}
	tmp, err := os.CreateTemp(apkDir, "upload-*.apk.tmp")
	if err != nil {
		return APKManifest{}, err
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	magic := make([]byte, 4)
	nMagic, err := io.ReadFull(r, magic)
	if err != nil || nMagic < 4 || magic[0] != 'P' || magic[1] != 'K' {
		return APKManifest{}, errors.New("invalid APK archive (missing ZIP/APK header)")
	}
	_, _ = h.Write(magic[:nMagic])
	if _, err := tmp.Write(magic[:nMagic]); err != nil {
		return APKManifest{}, err
	}
	copied, err := io.Copy(io.MultiWriter(tmp, h), r)
	if err != nil {
		return APKManifest{}, err
	}
	totalBytes := int64(nMagic) + copied
	if err := tmp.Sync(); err != nil {
		return APKManifest{}, err
	}
	if err := tmp.Close(); err != nil {
		return APKManifest{}, err
	}
	fileName := fmt.Sprintf("app-%s-v%d.apk", flavor, versionCode)
	finalPath := filepath.Join(apkDir, fileName)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return APKManifest{}, err
	}
	cleanupTmp = false
	_ = os.Chmod(finalPath, 0o640)

	if strings.TrimSpace(versionName) == "" {
		versionName = fmt.Sprintf("0.8.%d", versionCode)
	}
	man := APKManifest{
		Flavor:       flavor,
		VersionCode:  versionCode,
		VersionName:  strings.TrimSpace(versionName),
		SHA256:       hex.EncodeToString(h.Sum(nil)),
		SizeBytes:    totalBytes,
		ReleaseNotes: strings.TrimSpace(releaseNotes),
		PublishedUTC: time.Now().UTC().UnixMilli(),
		FileName:     fileName,
	}
	manifests := u.loadManifestsLocked()
	manifests[flavor] = man
	mb, err := json.MarshalIndent(manifests, "", "  ")
	if err != nil {
		return APKManifest{}, err
	}
	if err := writeAtomicFile(filepath.Join(u.baseDir, "manifests.json"), mb); err != nil {
		return APKManifest{}, err
	}
	return man, nil
}

func writeAtomicFile(target string, data []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return os.Chmod(target, 0o640)
}

func (s *Server) handleGetRuntimeUpdate(w http.ResponseWriter, _ *http.Request, _, _, _ string) {
	writeJSON(w, http.StatusOK, s.updates.loadRuntime())
}

func (s *Server) handlePutRuntimeUpdate(w http.ResponseWriter, r *http.Request, _, _ string) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	var in struct {
		AssistantGreeting *string         `json:"assistant_greeting"`
		TeammateGreeting  *string         `json:"teammate_greeting"`
		BannerText        *string         `json:"banner_text"`
		QuickPrompts      []string        `json:"quick_prompts"`
		FeatureFlags      map[string]bool `json:"feature_flags"`
		LastCommitSHA     *string         `json:"last_commit_sha"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_JSON", "invalid runtime update payload")
		return
	}
	cfg, err := s.updates.saveRuntime(func(c *RuntimeConfig) {
		c.Version++
		if in.AssistantGreeting != nil {
			c.AssistantGreeting = strings.TrimSpace(*in.AssistantGreeting)
		}
		if in.TeammateGreeting != nil {
			c.TeammateGreeting = strings.TrimSpace(*in.TeammateGreeting)
		}
		if in.BannerText != nil {
			c.BannerText = strings.TrimSpace(*in.BannerText)
		}
		if in.QuickPrompts != nil {
			c.QuickPrompts = in.QuickPrompts
		}
		if in.FeatureFlags != nil {
			for k, v := range in.FeatureFlags {
				c.FeatureFlags[k] = v
			}
		}
		if in.LastCommitSHA != nil {
			c.LastCommitSHA = strings.TrimSpace(*in.LastCommitSHA)
		}
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "RUNTIME_SAVE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleGetLatestAPK(w http.ResponseWriter, r *http.Request, _, _, role string) {
	flavor := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("flavor")))
	if flavor == "" {
		if role == "teammate" {
			flavor = "teammate"
		} else {
			flavor = "admin"
		}
	}
	if flavor != "admin" && flavor != "teammate" {
		writeErr(w, http.StatusBadRequest, "BAD_FLAVOR", "flavor must be admin or teammate")
		return
	}
	if role == "teammate" && flavor != "teammate" {
		writeErr(w, http.StatusForbidden, "TEAMMATE_FORBIDDEN", "teammate app can only check teammate builds")
		return
	}
	man, ok, fullPath := s.updates.getManifest(flavor)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "flavor": flavor})
		return
	}
	if _, err := os.Stat(fullPath); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "flavor": flavor})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"available":     true,
		"flavor":        man.Flavor,
		"version_code":  man.VersionCode,
		"version_name":  man.VersionName,
		"sha256":        man.SHA256,
		"size_bytes":    man.SizeBytes,
		"release_notes": man.ReleaseNotes,
		"download_path": "/v1/updates/apk/download/" + man.Flavor,
		"published_utc": man.PublishedUTC,
	})
}

func (s *Server) handleDownloadAPK(w http.ResponseWriter, r *http.Request, _, _, role string) {
	flavor := strings.ToLower(strings.TrimSpace(r.PathValue("flavor")))
	if flavor != "admin" && flavor != "teammate" {
		writeErr(w, http.StatusBadRequest, "BAD_FLAVOR", "flavor must be admin or teammate")
		return
	}
	if role == "teammate" && flavor != "teammate" {
		writeErr(w, http.StatusForbidden, "TEAMMATE_FORBIDDEN", "teammate app can only download teammate builds")
		return
	}
	man, ok, fullPath := s.updates.getManifest(flavor)
	if !ok {
		writeErr(w, http.StatusNotFound, "APK_NOT_FOUND", "no APK published for flavor")
		return
	}
	f, err := os.Open(fullPath)
	if err != nil {
		writeErr(w, http.StatusNotFound, "APK_NOT_FOUND", "published APK missing on disk")
		return
	}
	defer func() { _ = f.Close() }()
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"app-%s.apk\"", flavor))
	w.Header().Set("X-Artifact-SHA256", man.SHA256)
	w.Header().Set("Content-Length", strconv.FormatInt(man.SizeBytes, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

func (s *Server) authorizeUpdatePublish(r *http.Request) bool {
	if secret := strings.TrimSpace(os.Getenv("FRIDAY_UPDATE_SECRET")); secret != "" {
		presented := strings.TrimSpace(r.Header.Get("X-Friday-Update-Key"))
		if presented != "" && subtle.ConstantTimeCompare([]byte(presented), []byte(secret)) == 1 {
			return true
		}
	}
	_, _, role, ok := s.authenticateWithRole(r)
	return ok && role == "admin"
}

func (s *Server) handlePublishAPK(w http.ResponseWriter, r *http.Request) {
	if s.shuttingDown.Load() {
		writeErr(w, http.StatusServiceUnavailable, "SHUTTING_DOWN", "service is shutting down")
		return
	}
	_, _, role, authed := s.authenticateWithRole(r)
	if !s.authorizeUpdatePublish(r) {
		if authed && role != "admin" {
			writeErr(w, http.StatusForbidden, "TEAMMATE_FORBIDDEN", "only admin or CI update secret can publish builds")
			return
		}
		writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "admin session or X-Friday-Update-Key required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxOTAApkBytes)
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	var flavor, versionName, releaseNotes string
	var versionCode int
	var reader io.Reader

	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "BAD_MULTIPART", "invalid multipart upload")
			return
		}
		flavor = strings.ToLower(strings.TrimSpace(r.FormValue("flavor")))
		versionCode, _ = strconv.Atoi(strings.TrimSpace(r.FormValue("version_code")))
		versionName = strings.TrimSpace(r.FormValue("version_name"))
		releaseNotes = strings.TrimSpace(r.FormValue("release_notes"))
		f, _, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "MISSING_FILE", "multipart field 'file' required")
			return
		}
		defer func() { _ = f.Close() }()
		reader = f
	} else {
		flavor = strings.ToLower(strings.TrimSpace(r.Header.Get("X-Friday-Flavor")))
		versionCode, _ = strconv.Atoi(strings.TrimSpace(r.Header.Get("X-Friday-Version-Code")))
		versionName = strings.TrimSpace(r.Header.Get("X-Friday-Version-Name"))
		releaseNotes = strings.TrimSpace(r.Header.Get("X-Friday-Release-Notes"))
		reader = r.Body
	}

	man, err := s.updates.saveAPK(flavor, versionCode, versionName, releaseNotes, reader)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "PUBLISH_FAILED", err.Error())
		return
	}
	s.logger.Info("ota_apk_published",
		"flavor", man.Flavor,
		"version_code", man.VersionCode,
		"version_name", man.VersionName,
		"size_bytes", man.SizeBytes,
	)
	writeJSON(w, http.StatusCreated, map[string]any{
		"published":     true,
		"flavor":        man.Flavor,
		"version_code":  man.VersionCode,
		"version_name":  man.VersionName,
		"sha256":        man.SHA256,
		"size_bytes":    man.SizeBytes,
		"release_notes": man.ReleaseNotes,
		"download_path": "/v1/updates/apk/download/" + man.Flavor,
		"published_utc": man.PublishedUTC,
	})
}

func (s *Server) handleGithubWebhook(w http.ResponseWriter, r *http.Request) {
	secret := strings.TrimSpace(os.Getenv("FRIDAY_GITHUB_WEBHOOK_SECRET"))
	if secret == "" {
		writeErr(w, http.StatusServiceUnavailable, "WEBHOOK_UNCONFIGURED", "FRIDAY_GITHUB_WEBHOOK_SECRET not configured")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_BODY", "failed to read webhook body")
		return
	}
	sig := strings.TrimSpace(r.Header.Get("X-Hub-Signature-256"))
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) != 1 {
		writeErr(w, http.StatusUnauthorized, "INVALID_SIGNATURE", "invalid GitHub webhook signature")
		return
	}

	var ev struct {
		Ref   string `json:"ref"`
		After string `json:"after"`
	}
	_ = json.Unmarshal(body, &ev)
	if ev.Ref != "" && ev.Ref != "refs/heads/main" {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true, "ref": ev.Ref})
		return
	}
	cfg, err := s.updates.saveRuntime(func(c *RuntimeConfig) {
		c.Version++
		if ev.After != "" {
			c.LastCommitSHA = ev.After
		}
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "WEBHOOK_RUNTIME_ERR", err.Error())
		return
	}
	if hookCmd := strings.TrimSpace(os.Getenv("FRIDAY_WEBHOOK_PULL_CMD")); hookCmd != "" {
		go func(cmdStr string) {
			_ = exec.Command("sh", "-c", cmdStr).Run()
		}(hookCmd)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accepted":        true,
		"runtime_version": cfg.Version,
		"commit":          cfg.LastCommitSHA,
	})
}
