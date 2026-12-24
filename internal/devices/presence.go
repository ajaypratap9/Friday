// Package devices tracks per-device capabilities, server-timestamped heartbeats,
// presence status (connected vs last_seen vs wake_only vs dormant vs revoked), and dispatch readiness.
package devices

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ajay/friday/internal/store"
)

const (
	// HeartbeatIntervalMS is the expected desktop relay heartbeat cadence (30s).
	HeartbeatIntervalMS int64 = 30 * 1000
	// StaleThresholdMS marks an unrefreshed connection as last_seen/stale after 90s.
	StaleThresholdMS int64 = 90 * 1000
)

var (
	ErrDeviceNotFound     = errors.New("device not found")
	ErrDeviceRevoked      = errors.New("device revoked")
	ErrStaleRevision      = errors.New("capability revision must strictly increase")
	ErrInvalidCapabilities = errors.New("invalid capability manifest")
)

// CapabilitiesInput is submitted by an authenticated device to report its own manifest.
type CapabilitiesInput struct {
	Revision     int64    `json:"revision"`
	Mode         string   `json:"mode"`
	Dormant      bool     `json:"dormant"`
	Capabilities []string `json:"capabilities"`
}

// DeviceView represents a device's current server-observed presence and permissions.
type DeviceView struct {
	DeviceID       string   `json:"device_id"`
	DisplayName    string   `json:"display_name"`
	Platform       string   `json:"platform"`
	Mode           string   `json:"mode"`
	PresenceStatus string   `json:"presence_status"`
	LastSeenUTC    int64    `json:"last_seen_utc"`
	LastSeenAgoMS  int64    `json:"last_seen_ago_ms"`
	Epoch          int64    `json:"epoch"`
	AccessRevision int64    `json:"access_revision"`
	Capabilities   []string `json:"capabilities"`
	RemoteReady    bool     `json:"remote_ready"`
	WaitingReason  string   `json:"waiting_reason,omitempty"`
}

// DispatchReadiness tells task routing whether a target device can run immediately.
type DispatchReadiness struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason"`
}

// Service manages device capabilities and server-clock presence.
type Service struct {
	store *store.Store
}

// NewService constructs a devices Service backed by st.
func NewService(st *store.Store) *Service {
	return &Service{store: st}
}

// ComputePresence derives presence strictly from mode, dormant flag, revocation, and server clock delta.
func ComputePresence(mode string, dormant bool, lastSeenUTC, nowUTC int64, revoked bool) string {
	if revoked || mode == "revoked" {
		return "revoked"
	}
	if mode == "wake_only" {
		return "wake_only"
	}
	if dormant {
		return "dormant"
	}
	if lastSeenUTC <= 0 || (nowUTC-lastSeenUTC) > StaleThresholdMS {
		return "last_seen"
	}
	return "connected"
}

// UpdateCapabilities validates and applies a device's own strictly increasing capability manifest.
func (s *Service) UpdateCapabilities(ctx context.Context, owner, deviceID string, in CapabilitiesInput) (DeviceView, error) {
	var zero DeviceView
	if in.Revision <= 0 {
		return zero, fmt.Errorf("%w: revision must be positive", ErrInvalidCapabilities)
	}
	mode := normalizeDeviceMode(in.Mode)
	if mode == "" {
		return zero, fmt.Errorf("%w: mode must be wake_only, remote_ready, or active", ErrInvalidCapabilities)
	}
	if mode == "wake_only" && in.Dormant {
		// wake_only already prevents remote execution; keep flag explicit.
	}
	capsBytes, err := json.Marshal(in.Capabilities)
	if err != nil {
		return zero, ErrInvalidCapabilities
	}

	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer func() { _ = tx.Rollback() }()

	var currentMode string
	var rev sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT mode, revoked_utc FROM devices WHERE owner = ? AND device = ?`,
		owner, deviceID,
	).Scan(&currentMode, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return zero, ErrDeviceNotFound
	}
	if err != nil {
		return zero, err
	}
	if rev.Valid || currentMode == "revoked" {
		return zero, ErrDeviceRevoked
	}

	res, err := tx.ExecContext(
		ctx,
		`UPDATE device_keys
		 SET capability_revision = ?, capabilities_json = ?, last_seen_utc = ?
		 WHERE owner = ? AND device = ? AND capability_revision < ?`,
		in.Revision, string(capsBytes), now, owner, deviceID, in.Revision,
	)
	if err != nil {
		return zero, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return zero, ErrStaleRevision
	}

	dormantInt := 0
	if in.Dormant {
		dormantInt = 1
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE devices SET mode = ?, dormant = ?, last_seen_utc = ? WHERE owner = ? AND device = ?`,
		mode, dormantInt, now, owner, deviceID,
	); err != nil {
		return zero, err
	}

	if err := tx.Commit(); err != nil {
		return zero, err
	}
	return s.GetDevice(ctx, owner, deviceID)
}

// RecordHeartbeat records a server-timestamped liveness ping from a connected device.
// Note: wake_only devices update last_seen_utc without ever becoming remotely controllable,
// and FCM registrations never trigger this endpoint.
func (s *Service) RecordHeartbeat(ctx context.Context, owner, deviceID string) (DeviceView, error) {
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return DeviceView{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var mode string
	var rev sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT mode, revoked_utc FROM devices WHERE owner = ? AND device = ?`,
		owner, deviceID,
	).Scan(&mode, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return DeviceView{}, ErrDeviceNotFound
	}
	if err != nil {
		return DeviceView{}, err
	}
	if rev.Valid || mode == "revoked" {
		return DeviceView{}, ErrDeviceRevoked
	}

	dormantVal := 0
	if mode == "wake_only" {
		// wake_only remains wake_only; do not auto-promote to active.
		dormantVal = 0
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE devices SET last_seen_utc = ?, dormant = ? WHERE owner = ? AND device = ?`,
		now, dormantVal, owner, deviceID,
	); err != nil {
		return DeviceView{}, err
	}
	_, _ = tx.ExecContext(
		ctx,
		`UPDATE device_keys SET last_seen_utc = ? WHERE owner = ? AND device = ?`,
		now, owner, deviceID,
	)
	if err := tx.Commit(); err != nil {
		return DeviceView{}, err
	}
	return s.GetDevice(ctx, owner, deviceID)
}

// GetDevice reads a single owner-scoped device view with computed presence status.
func (s *Service) GetDevice(ctx context.Context, owner, deviceID string) (DeviceView, error) {
	now := s.store.Clock().NowUnixMS()
	var d DeviceView
	var dormantInt int
	var rev sql.NullInt64
	var capsJSON string

	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT d.device, d.display_name, d.platform, d.mode, d.last_seen_utc, d.dormant, d.epoch, d.revoked_utc,
		        COALESCE(k.capability_revision, 0), COALESCE(k.capabilities_json, '[]')
		 FROM devices d
		 LEFT JOIN device_keys k ON k.owner = d.owner AND k.device = d.device
		 WHERE d.owner = ? AND d.device = ?`,
		owner, deviceID,
	).Scan(&d.DeviceID, &d.DisplayName, &d.Platform, &d.Mode, &d.LastSeenUTC, &dormantInt, &d.Epoch, &rev, &d.AccessRevision, &capsJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrDeviceNotFound
	}
	if err != nil {
		return d, err
	}

	_ = json.Unmarshal([]byte(capsJSON), &d.Capabilities)
	if d.Capabilities == nil {
		d.Capabilities = []string{}
	}
	d.PresenceStatus = ComputePresence(d.Mode, dormantInt == 1, d.LastSeenUTC, now, rev.Valid)
	if d.LastSeenUTC > 0 && now >= d.LastSeenUTC {
		d.LastSeenAgoMS = now - d.LastSeenUTC
	}
	d.RemoteReady = d.PresenceStatus == "connected" && d.Mode == "remote_ready"
	d.WaitingReason = waitingReasonFor(d.PresenceStatus, d.Mode)
	return d, nil
}

// ListDevices lists all devices for owner with live server-computed presence states.
func (s *Service) ListDevices(ctx context.Context, owner string) ([]DeviceView, error) {
	now := s.store.Clock().NowUnixMS()
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT d.device, d.display_name, d.platform, d.mode, d.last_seen_utc, d.dormant, d.epoch, d.revoked_utc,
		        COALESCE(k.capability_revision, 0), COALESCE(k.capabilities_json, '[]')
		 FROM devices d
		 LEFT JOIN device_keys k ON k.owner = d.owner AND k.device = d.device
		 WHERE d.owner = ?
		 ORDER BY d.device ASC`,
		owner,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []DeviceView
	for rows.Next() {
		var d DeviceView
		var dormantInt int
		var rev sql.NullInt64
		var capsJSON string
		if err := rows.Scan(&d.DeviceID, &d.DisplayName, &d.Platform, &d.Mode, &d.LastSeenUTC, &dormantInt, &d.Epoch, &rev, &d.AccessRevision, &capsJSON); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(capsJSON), &d.Capabilities)
		if d.Capabilities == nil {
			d.Capabilities = []string{}
		}
		d.PresenceStatus = ComputePresence(d.Mode, dormantInt == 1, d.LastSeenUTC, now, rev.Valid)
		if d.LastSeenUTC > 0 && now >= d.LastSeenUTC {
			d.LastSeenAgoMS = now - d.LastSeenUTC
		}
		d.RemoteReady = d.PresenceStatus == "connected" && d.Mode == "remote_ready"
		d.WaitingReason = waitingReasonFor(d.PresenceStatus, d.Mode)
		out = append(out, d)
	}
	return out, rows.Err()
}

// CheckDispatchAvailability checks if a task targeting deviceID can execute immediately.
func (s *Service) CheckDispatchAvailability(ctx context.Context, owner, deviceID string) (DispatchReadiness, error) {
	dev, err := s.GetDevice(ctx, owner, deviceID)
	if err != nil {
		return DispatchReadiness{Available: false, Reason: "DEVICE_UNKNOWN"}, err
	}
	if dev.PresenceStatus == "connected" && (dev.Mode == "remote_ready" || dev.Mode == "active") {
		return DispatchReadiness{Available: true}, nil
	}
	return DispatchReadiness{
		Available: false,
		Reason:    waitingReasonFor(dev.PresenceStatus, dev.Mode),
	}, nil
}

func waitingReasonFor(presence, mode string) string {
	switch presence {
	case "revoked":
		return "DEVICE_REVOKED"
	case "wake_only":
		return "DEVICE_WAKE_ONLY"
	case "dormant":
		return "DEVICE_DORMANT"
	case "last_seen":
		return "DEVICE_OFFLINE_OR_STALE"
	default:
		if mode == "wake_only" {
			return "DEVICE_WAKE_ONLY"
		}
		return ""
	}
}

func normalizeDeviceMode(raw string) string {
	switch strings.TrimSpace(raw) {
	case "wake_only", "remote_ready", "active":
		return strings.TrimSpace(raw)
	default:
		return ""
	}
}
