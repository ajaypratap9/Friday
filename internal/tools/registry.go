// Package tools manages FRIDAY's reviewed local and host tool installations,
// binding each tool to typed inputs, directory bounds, smoke tests, digests,
// and explicit owner approval before execution (Phase 13, R15, P13-04).
package tools

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/store"
)

var (
	ErrInvalidToolSpec      = errors.New("valid name, version, publisher, license, arch, 64-hex sha256, allowed_dirs, verify_cmd, and uninstall_instructions are required")
	ErrWebConsentForbidden  = errors.New("webpage commands cannot serve as installation consent without isolated smoke test and explicit approval")
	ErrSmokeTestRequired    = errors.New("disposable credential-free smoke test must pass before registering a tool")
	ErrToolNotFound         = errors.New("tool not found")
	ErrDigestMismatch       = errors.New("tool manifest or version changed after review; re-approval required")
	ErrHostApprovalRequired = errors.New("unapproved package or missing exact owner authorization for host installation")
	ErrDirectoryOutOfBounds = errors.New("target directory is outside tool allowed_dirs boundary")
)

type ToolRecord struct {
	Owner                 string   `json:"owner"`
	ToolID                string   `json:"tool_id"`
	Name                  string   `json:"name"`
	Version               string   `json:"version"`
	Publisher             string   `json:"publisher"`
	License               string   `json:"license"`
	Arch                  string   `json:"arch"`
	SHA256                string   `json:"sha256"`
	InputsSchemaJSON      string   `json:"inputs_schema_json"`
	AllowedDirs           []string `json:"allowed_dirs"`
	TimeoutMs             int64    `json:"timeout_ms"`
	VerifyCmd             string   `json:"verify_cmd"`
	UninstallInstructions string   `json:"uninstall_instructions"`
	InstallScope          string   `json:"install_scope"`
	SmokeTested           bool     `json:"smoke_tested"`
	NoHostCredentials     bool     `json:"no_host_credentials"`
	Status                string   `json:"status"`
	ReviewDigest          string   `json:"review_digest"`
	ApprovedDigest        string   `json:"approved_digest,omitempty"`
	ReviewedUTC           int64    `json:"reviewed_utc,omitempty"`
	CreatedUTC            int64    `json:"created_utc"`
	UpdatedUTC            int64    `json:"updated_utc"`
}

type ProposeToolInput struct {
	Owner                 string   `json:"-"`
	ToolID                string   `json:"tool_id,omitempty"`
	Name                  string   `json:"name"`
	Version               string   `json:"version"`
	Publisher             string   `json:"publisher"`
	License               string   `json:"license"`
	Arch                  string   `json:"arch"`
	SHA256                string   `json:"sha256"`
	InputsSchemaJSON      string   `json:"inputs_schema_json"`
	AllowedDirs           []string `json:"allowed_dirs"`
	TimeoutMs             int64    `json:"timeout_ms"`
	VerifyCmd             string   `json:"verify_cmd"`
	UninstallInstructions string   `json:"uninstall_instructions"`
	InstallScope          string   `json:"install_scope"` // "job_local" or "host"
	SmokeTested           bool     `json:"smoke_tested"`
	NoHostCredentials     bool     `json:"no_host_credentials"`
	FromUntrustedWeb      bool     `json:"from_untrusted_web,omitempty"`
}

type Service struct {
	store *store.Store
}

// NewService constructs a SQLite-backed reviewed tool registry service.
func NewService(st *store.Store) *Service {
	return &Service{store: st}
}

func isValidHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

func sanitizeAllowedDirs(dirs []string) ([]string, error) {
	if len(dirs) == 0 {
		return nil, ErrInvalidToolSpec
	}
	clean := make([]string, 0, len(dirs))
	for _, d := range dirs {
		trimmed := strings.TrimSpace(d)
		if trimmed == "" || strings.Contains(trimmed, "..") || strings.ContainsRune(trimmed, '\x00') {
			return nil, fmt.Errorf("%w: unsafe allowed_dir %q", ErrInvalidToolSpec, d)
		}
		clean = append(clean, filepath.Clean(trimmed))
	}
	return clean, nil
}

// ComputeReviewDigest derives the canonical binding SHA-256 over immutable tool review properties.
func ComputeReviewDigest(t ToolRecord) string {
	dirsJSON, _ := json.Marshal(t.AllowedDirs)
	payload := strings.Join([]string{
		t.Owner,
		t.ToolID,
		t.Name,
		t.Version,
		t.Publisher,
		t.License,
		t.Arch,
		strings.ToLower(t.SHA256),
		t.InputsSchemaJSON,
		string(dirsJSON),
		fmt.Sprintf("%d", t.TimeoutMs),
		t.VerifyCmd,
		t.UninstallInstructions,
		t.InstallScope,
	}, "|")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// ProposeTool validates metadata, rejects untrusted webpage commands and un-smoketested tools,
// invalidates any prior version approval if upgrading an existing tool_id, and records pending_review.
func (s *Service) ProposeTool(ctx context.Context, in ProposeToolInput) (ToolRecord, error) {
	if strings.TrimSpace(in.Name) == EvidenceOperation {
		return ToolRecord{}, ErrInvalidToolSpec
	}
	return s.proposeTool(ctx, in)
}

func (s *Service) proposeTool(ctx context.Context, in ProposeToolInput) (ToolRecord, error) {
	in.Owner = strings.TrimSpace(in.Owner)
	in.Name = strings.TrimSpace(in.Name)
	in.Version = strings.TrimSpace(in.Version)
	in.Publisher = strings.TrimSpace(in.Publisher)
	in.License = strings.TrimSpace(in.License)
	in.Arch = strings.TrimSpace(in.Arch)
	in.SHA256 = strings.ToLower(strings.TrimSpace(in.SHA256))
	in.VerifyCmd = strings.TrimSpace(in.VerifyCmd)
	in.UninstallInstructions = strings.TrimSpace(in.UninstallInstructions)
	in.InstallScope = strings.TrimSpace(in.InstallScope)
	if in.InstallScope == "" {
		in.InstallScope = "job_local"
	}
	if in.InputsSchemaJSON == "" {
		in.InputsSchemaJSON = "{}"
	}
	if in.FromUntrustedWeb {
		return ToolRecord{}, ErrWebConsentForbidden
	}
	if !in.SmokeTested || !in.NoHostCredentials {
		return ToolRecord{}, ErrSmokeTestRequired
	}
	if in.Owner == "" || in.Name == "" || in.Version == "" || in.Publisher == "" ||
		in.License == "" || in.Arch == "" || !isValidHexSHA256(in.SHA256) ||
		in.VerifyCmd == "" || in.UninstallInstructions == "" ||
		(in.InstallScope != "job_local" && in.InstallScope != "host") {
		return ToolRecord{}, ErrInvalidToolSpec
	}
	if in.TimeoutMs < 100 || in.TimeoutMs > 600_000 {
		return ToolRecord{}, fmt.Errorf("%w: timeout_ms must be 100..600000", ErrInvalidToolSpec)
	}
	if !json.Valid([]byte(in.InputsSchemaJSON)) {
		return ToolRecord{}, fmt.Errorf("%w: inputs_schema_json must be valid JSON", ErrInvalidToolSpec)
	}
	allowedDirs, err := sanitizeAllowedDirs(in.AllowedDirs)
	if err != nil {
		return ToolRecord{}, err
	}

	toolID := strings.TrimSpace(in.ToolID)
	if toolID == "" {
		toolID = "TOOL-" + uuid.NewString()[:8]
	}
	now := s.store.Clock().NowUnixMS()
	rec := ToolRecord{
		Owner:                 in.Owner,
		ToolID:                toolID,
		Name:                  in.Name,
		Version:               in.Version,
		Publisher:             in.Publisher,
		License:               in.License,
		Arch:                  in.Arch,
		SHA256:                in.SHA256,
		InputsSchemaJSON:      in.InputsSchemaJSON,
		AllowedDirs:           allowedDirs,
		TimeoutMs:             in.TimeoutMs,
		VerifyCmd:             in.VerifyCmd,
		UninstallInstructions: in.UninstallInstructions,
		InstallScope:          in.InstallScope,
		SmokeTested:           true,
		NoHostCredentials:     true,
		Status:                "pending_review",
		CreatedUTC:            now,
		UpdatedUTC:            now,
	}
	rec.ReviewDigest = ComputeReviewDigest(rec)
	dirsBytes, _ := json.Marshal(rec.AllowedDirs)

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return ToolRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var prevVersion, prevStatus string
	err = tx.QueryRowContext(ctx,
		`SELECT version, status FROM registered_tools WHERE owner = ? AND tool_id = ?`,
		in.Owner, toolID,
	).Scan(&prevVersion, &prevStatus)
	upgrading := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ToolRecord{}, err
	}

	if upgrading {
		if _, err := tx.ExecContext(ctx, `
			UPDATE registered_tools SET
				name = ?, version = ?, publisher = ?, license = ?, arch = ?, sha256 = ?,
				inputs_schema_json = ?, allowed_dirs_json = ?, timeout_ms = ?, verify_cmd = ?,
				uninstall_instructions = ?, install_scope = ?, smoke_tested = 1, no_host_credentials = 1,
				status = 'pending_review', review_digest = ?, approved_digest = '', reviewed_utc = NULL,
				updated_utc = ?
			WHERE owner = ? AND tool_id = ?`,
			rec.Name, rec.Version, rec.Publisher, rec.License, rec.Arch, rec.SHA256,
			rec.InputsSchemaJSON, string(dirsBytes), rec.TimeoutMs, rec.VerifyCmd,
			rec.UninstallInstructions, rec.InstallScope, rec.ReviewDigest, now,
			rec.Owner, rec.ToolID,
		); err != nil {
			return ToolRecord{}, err
		}
		if prevStatus == "approved" {
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO tool_reviews(review_id, owner, tool_id, version, action, review_digest, note, created_utc)
				VALUES (?, ?, ?, ?, 'invalidated', ?, ?, ?)`,
				"REV-"+uuid.NewString()[:8], rec.Owner, rec.ToolID, rec.Version, rec.ReviewDigest,
				fmt.Sprintf("new version %s invalidated previous approved review (%s)", rec.Version, prevVersion), now,
			)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO registered_tools(
				owner, tool_id, name, version, publisher, license, arch, sha256,
				inputs_schema_json, allowed_dirs_json, timeout_ms, verify_cmd, uninstall_instructions,
				install_scope, smoke_tested, no_host_credentials, status, review_digest,
				approved_digest, created_utc, updated_utc
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 1, 'pending_review', ?, '', ?, ?)`,
			rec.Owner, rec.ToolID, rec.Name, rec.Version, rec.Publisher, rec.License, rec.Arch, rec.SHA256,
			rec.InputsSchemaJSON, string(dirsBytes), rec.TimeoutMs, rec.VerifyCmd, rec.UninstallInstructions,
			rec.InstallScope, rec.ReviewDigest, now, now,
		); err != nil {
			return ToolRecord{}, err
		}
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO tool_reviews(review_id, owner, tool_id, version, action, review_digest, note, created_utc)
		VALUES (?, ?, ?, ?, 'proposed', ?, ?, ?)`,
		"REV-"+uuid.NewString()[:8], rec.Owner, rec.ToolID, rec.Version, rec.ReviewDigest,
		fmt.Sprintf("smoke-tested %s tool %s@%s", rec.InstallScope, rec.Name, rec.Version), now,
	); err != nil {
		return ToolRecord{}, err
	}

	if err := tx.Commit(); err != nil {
		return ToolRecord{}, err
	}
	return rec, nil
}

// ApproveTool binds owner approval strictly to expectedDigest, rejecting stale versions or edits.
func (s *Service) ApproveTool(ctx context.Context, owner, toolID, expectedDigest string) (ToolRecord, error) {
	owner = strings.TrimSpace(owner)
	toolID = strings.TrimSpace(toolID)
	expectedDigest = strings.TrimSpace(expectedDigest)
	if owner == "" || toolID == "" || expectedDigest == "" {
		return ToolRecord{}, ErrDigestMismatch
	}

	rec, err := s.GetTool(ctx, owner, toolID)
	if err != nil {
		return ToolRecord{}, err
	}
	if rec.Status == "revoked" {
		return ToolRecord{}, ErrHostApprovalRequired
	}
	if subtle.ConstantTimeCompare([]byte(rec.ReviewDigest), []byte(expectedDigest)) != 1 {
		return ToolRecord{}, ErrDigestMismatch
	}

	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return ToolRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		UPDATE registered_tools
		SET status = 'approved', approved_digest = ?, reviewed_utc = ?, updated_utc = ?
		WHERE owner = ? AND tool_id = ? AND review_digest = ?`,
		expectedDigest, now, now, owner, toolID, expectedDigest,
	); err != nil {
		return ToolRecord{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO tool_reviews(review_id, owner, tool_id, version, action, review_digest, note, created_utc)
		VALUES (?, ?, ?, ?, 'approved', ?, 'owner exact digest approval granted', ?)`,
		"REV-"+uuid.NewString()[:8], owner, toolID, rec.Version, expectedDigest, now,
	); err != nil {
		return ToolRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return ToolRecord{}, err
	}
	return s.GetTool(ctx, owner, toolID)
}

// AuthorizeExecution enforces reviewed approval, immutable review digest, directory boundary,
// and exact host authorization (P13-04: unapproved host installs always fail closed).
func (s *Service) AuthorizeExecution(ctx context.Context, owner, toolID, targetPath string, hostInstall bool) (ToolRecord, error) {
	rec, err := s.GetTool(ctx, owner, toolID)
	if err != nil {
		return ToolRecord{}, err
	}
	expected := ComputeReviewDigest(rec)
	if rec.Status != "approved" ||
		rec.ApprovedDigest == "" ||
		subtle.ConstantTimeCompare([]byte(rec.ApprovedDigest), []byte(expected)) != 1 {
		now := s.store.Clock().NowUnixMS()
		_, _ = s.store.Writer().ExecContext(ctx, `
			INSERT INTO tool_reviews(review_id, owner, tool_id, version, action, review_digest, note, created_utc)
			VALUES (?, ?, ?, ?, 'host_blocked', ?, 'blocked unapproved or invalidated tool execution', ?)`,
			"REV-"+uuid.NewString()[:8], owner, toolID, rec.Version, rec.ReviewDigest, now,
		)
		return ToolRecord{}, ErrHostApprovalRequired
	}
	if hostInstall && rec.InstallScope != "host" {
		return ToolRecord{}, fmt.Errorf("%w: tool %s is scoped as %s, not approved host install", ErrHostApprovalRequired, rec.Name, rec.InstallScope)
	}
	cleanTarget := filepath.Clean(strings.TrimSpace(targetPath))
	if strings.TrimSpace(targetPath) == "" || strings.Contains(targetPath, "..") {
		return ToolRecord{}, ErrDirectoryOutOfBounds
	}
	allowed := false
	for _, root := range rec.AllowedDirs {
		if cleanTarget == root || strings.HasPrefix(cleanTarget, root+string(filepath.Separator)) {
			allowed = true
			break
		}
	}
	if !allowed {
		return ToolRecord{}, ErrDirectoryOutOfBounds
	}
	return rec, nil
}

// RevokeTool removes active approval cleanly and records the uninstall/revocation event.
func (s *Service) RevokeTool(ctx context.Context, owner, toolID string) (ToolRecord, error) {
	rec, err := s.GetTool(ctx, owner, toolID)
	if err != nil {
		return ToolRecord{}, err
	}
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return ToolRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		UPDATE registered_tools
		SET status = 'revoked', approved_digest = '', updated_utc = ?
		WHERE owner = ? AND tool_id = ?`,
		now, owner, toolID,
	); err != nil {
		return ToolRecord{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO tool_reviews(review_id, owner, tool_id, version, action, review_digest, note, created_utc)
		VALUES (?, ?, ?, ?, 'revoked', ?, 'tool revoked / removed', ?)`,
		"REV-"+uuid.NewString()[:8], owner, toolID, rec.Version, rec.ReviewDigest, now,
	); err != nil {
		return ToolRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return ToolRecord{}, err
	}
	return s.GetTool(ctx, owner, toolID)
}

// GetTool fetches a single tool registration for owner.
func (s *Service) GetTool(ctx context.Context, owner, toolID string) (ToolRecord, error) {
	var rec ToolRecord
	var dirsJSON string
	var smokeInt, noCredInt int
	var reviewedUTC sql.NullInt64
	err := s.store.Reader().QueryRowContext(ctx, `
		SELECT owner, tool_id, name, version, publisher, license, arch, sha256,
		       inputs_schema_json, allowed_dirs_json, timeout_ms, verify_cmd,
		       uninstall_instructions, install_scope, smoke_tested, no_host_credentials,
		       status, review_digest, approved_digest, reviewed_utc, created_utc, updated_utc
		FROM registered_tools
		WHERE owner = ? AND tool_id = ?`,
		strings.TrimSpace(owner), strings.TrimSpace(toolID),
	).Scan(
		&rec.Owner, &rec.ToolID, &rec.Name, &rec.Version, &rec.Publisher, &rec.License, &rec.Arch, &rec.SHA256,
		&rec.InputsSchemaJSON, &dirsJSON, &rec.TimeoutMs, &rec.VerifyCmd,
		&rec.UninstallInstructions, &rec.InstallScope, &smokeInt, &noCredInt,
		&rec.Status, &rec.ReviewDigest, &rec.ApprovedDigest, &reviewedUTC, &rec.CreatedUTC, &rec.UpdatedUTC,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ToolRecord{}, ErrToolNotFound
	}
	if err != nil {
		return ToolRecord{}, err
	}
	rec.SmokeTested = smokeInt == 1
	rec.NoHostCredentials = noCredInt == 1
	if reviewedUTC.Valid {
		rec.ReviewedUTC = reviewedUTC.Int64
	}
	_ = json.Unmarshal([]byte(dirsJSON), &rec.AllowedDirs)
	return rec, nil
}

// ListTools lists all registered and pending tools for owner ordered by latest update.
func (s *Service) ListTools(ctx context.Context, owner string) ([]ToolRecord, error) {
	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT owner, tool_id, name, version, publisher, license, arch, sha256,
		       inputs_schema_json, allowed_dirs_json, timeout_ms, verify_cmd,
		       uninstall_instructions, install_scope, smoke_tested, no_host_credentials,
		       status, review_digest, approved_digest, reviewed_utc, created_utc, updated_utc
		FROM registered_tools
		WHERE owner = ?
		ORDER BY updated_utc DESC, tool_id ASC`,
		strings.TrimSpace(owner),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []ToolRecord{}
	for rows.Next() {
		var rec ToolRecord
		var dirsJSON string
		var smokeInt, noCredInt int
		var reviewedUTC sql.NullInt64
		if err := rows.Scan(
			&rec.Owner, &rec.ToolID, &rec.Name, &rec.Version, &rec.Publisher, &rec.License, &rec.Arch, &rec.SHA256,
			&rec.InputsSchemaJSON, &dirsJSON, &rec.TimeoutMs, &rec.VerifyCmd,
			&rec.UninstallInstructions, &rec.InstallScope, &smokeInt, &noCredInt,
			&rec.Status, &rec.ReviewDigest, &rec.ApprovedDigest, &reviewedUTC, &rec.CreatedUTC, &rec.UpdatedUTC,
		); err != nil {
			return nil, err
		}
		rec.SmokeTested = smokeInt == 1
		rec.NoHostCredentials = noCredInt == 1
		if reviewedUTC.Valid {
			rec.ReviewedUTC = reviewedUTC.Int64
		}
		_ = json.Unmarshal([]byte(dirsJSON), &rec.AllowedDirs)
		out = append(out, rec)
	}
	return out, rows.Err()
}
