package devices

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// TelemetryCategory defines permitted on-device telemetry sections synced with owner visibility.
type TelemetryCategory string

const (
	TelemetrySummary       TelemetryCategory = "summary"
	TelemetryNotifications TelemetryCategory = "notifications"
	TelemetryContacts      TelemetryCategory = "contacts"
	TelemetryLocation      TelemetryCategory = "location"
	TelemetryGallery       TelemetryCategory = "gallery"
)

var validTelemetryCategories = map[string]bool{
	string(TelemetrySummary):       true,
	string(TelemetryNotifications): true,
	string(TelemetryContacts):      true,
	string(TelemetryLocation):      true,
	string(TelemetryGallery):       true,
}

// TelemetryEntry stores one permission-gated category of synced telemetry for a device.
type TelemetryEntry struct {
	Category   string          `json:"category"`
	Granted    bool            `json:"granted"`
	Payload    json.RawMessage `json:"payload"`
	UpdatedUTC int64           `json:"updated_utc"`
}

// DeviceTelemetryReport combines live device presence/capabilities with synced permission telemetry.
type DeviceTelemetryReport struct {
	Device    DeviceView       `json:"device"`
	Owner     string           `json:"owner"`
	Telemetry []TelemetryEntry `json:"telemetry"`
}

// RegisterOrHeartbeatSelf ensures the calling device is present in `devices` + `device_keys`
// with fresh presence (`last_seen_utc = now`) and capabilities.
func (s *Service) RegisterOrHeartbeatSelf(
	ctx context.Context,
	owner, deviceID, displayName, platform, mode string,
	capabilities []string,
) (DeviceView, error) {
	var zero DeviceView
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(deviceID) == "" {
		return zero, ErrInvalidCapabilities
	}
	normMode := normalizeDeviceMode(mode)
	if normMode == "" {
		normMode = "remote_ready"
	}
	if strings.TrimSpace(displayName) == "" {
		displayName = deviceID
	}
	if strings.TrimSpace(platform) == "" {
		platform = "unknown"
	}
	if capabilities == nil {
		capabilities = []string{}
	}
	capsBytes, err := json.Marshal(capabilities)
	if err != nil {
		return zero, ErrInvalidCapabilities
	}
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO devices(owner, device, epoch, mode, display_name, platform, last_seen_utc, dormant)
		 VALUES (?, ?, 1, ?, ?, ?, ?, 0)
		 ON CONFLICT(owner, device) DO UPDATE SET
		     mode = excluded.mode,
		     display_name = CASE WHEN excluded.display_name <> '' THEN excluded.display_name ELSE devices.display_name END,
		     platform = CASE WHEN excluded.platform <> 'unknown' THEN excluded.platform ELSE devices.platform END,
		     last_seen_utc = excluded.last_seen_utc,
		     dormant = 0`,
		owner, deviceID, normMode, displayName, platform, now,
	); err != nil {
		return zero, err
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO device_keys(owner, device, key_id, public_key_pem, capability_revision, capabilities_json, last_seen_utc)
		 VALUES (?, ?, ?, '', 1, ?, ?)
		 ON CONFLICT(owner, device) DO UPDATE SET
		     capability_revision = CASE WHEN device_keys.capability_revision < 1 THEN 1 ELSE device_keys.capability_revision END,
		     capabilities_json = excluded.capabilities_json,
		     last_seen_utc = excluded.last_seen_utc`,
		owner, deviceID, "k-"+owner+"-"+deviceID, string(capsBytes), now,
	); err != nil {
		return zero, err
	}

	if err := tx.Commit(); err != nil {
		return zero, err
	}
	return s.GetDevice(ctx, owner, deviceID)
}

// ListWorkspaceDevices returns the caller's own devices plus any supervised teammate devices (`team:%`).
func (s *Service) ListWorkspaceDevices(ctx context.Context, owner string) ([]DeviceView, error) {
	now := s.store.Clock().NowUnixMS()
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT d.owner, d.device, d.display_name, d.platform, d.mode, d.last_seen_utc, d.dormant, d.epoch, d.revoked_utc,
		        COALESCE(k.capability_revision, 0), COALESCE(k.capabilities_json, '[]')
		 FROM devices d
		 LEFT JOIN device_keys k ON k.owner = d.owner AND k.device = d.device
		 WHERE (d.owner = ? OR d.owner LIKE 'team:%')
		   AND d.revoked_utc IS NULL
		   AND d.device NOT LIKE 'team-team-%'
		 ORDER BY d.last_seen_utc DESC, d.device ASC`,
		owner,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []DeviceView
	for rows.Next() {
		var devOwner, capsJSON string
		var d DeviceView
		var dormantInt int
		var rev sql.NullInt64
		if err := rows.Scan(&devOwner, &d.DeviceID, &d.DisplayName, &d.Platform, &d.Mode, &d.LastSeenUTC, &dormantInt, &d.Epoch, &rev, &d.AccessRevision, &capsJSON); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(capsJSON), &d.Capabilities)
		if d.Capabilities == nil {
			d.Capabilities = []string{}
		}
		if strings.HasPrefix(devOwner, "team:") && d.DisplayName != "" && !strings.Contains(d.DisplayName, "Team") {
			d.DisplayName = d.DisplayName + " (Teammate)"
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

// SaveTelemetry persists permitted telemetry sections for the authenticated device itself.
func (s *Service) SaveTelemetry(ctx context.Context, owner, deviceID string, entries []TelemetryEntry) error {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(deviceID) == "" {
		return ErrInvalidCapabilities
	}
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, e := range entries {
		cat := strings.ToLower(strings.TrimSpace(e.Category))
		if !validTelemetryCategories[cat] {
			return fmt.Errorf("%w: unsupported telemetry category %q", ErrInvalidCapabilities, e.Category)
		}
		raw := strings.TrimSpace(string(e.Payload))
		if raw == "" {
			raw = "{}"
		}
		if !json.Valid([]byte(raw)) {
			return fmt.Errorf("%w: telemetry payload must be valid JSON", ErrInvalidCapabilities)
		}
		grantedInt := 0
		if e.Granted {
			grantedInt = 1
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO device_telemetry(owner, device_id, category, payload_json, granted, updated_utc)
			 VALUES (?, ?, ?, ?, ?, ?)
			 ON CONFLICT(owner, device_id, category) DO UPDATE SET
			     payload_json = excluded.payload_json,
			     granted = excluded.granted,
			     updated_utc = excluded.updated_utc`,
			owner, deviceID, cat, raw, grantedInt, now,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetWorkspaceDeviceTelemetry fetches device details & synced permission telemetry for admin inspection.
func (s *Service) GetWorkspaceDeviceTelemetry(ctx context.Context, adminOwner, deviceID string) (DeviceTelemetryReport, error) {
	var zero DeviceTelemetryReport
	var devOwner string
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT owner FROM devices WHERE device = ? AND (owner = ? OR owner LIKE 'team:%') LIMIT 1`,
		deviceID, adminOwner,
	).Scan(&devOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return zero, ErrDeviceNotFound
	}
	if err != nil {
		return zero, err
	}
	dev, err := s.GetDevice(ctx, devOwner, deviceID)
	if err != nil {
		return zero, err
	}

	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT category, payload_json, granted, updated_utc
		 FROM device_telemetry WHERE owner = ? AND device_id = ? ORDER BY category ASC`,
		devOwner, deviceID,
	)
	if err != nil {
		return zero, err
	}
	defer rows.Close()

	var entries []TelemetryEntry
	for rows.Next() {
		var cat, payloadStr string
		var grantedInt int
		var upd int64
		if err := rows.Scan(&cat, &payloadStr, &grantedInt, &upd); err != nil {
			return zero, err
		}
		entries = append(entries, TelemetryEntry{
			Category:   cat,
			Granted:    grantedInt == 1,
			Payload:    json.RawMessage(payloadStr),
			UpdatedUTC: upd,
		})
	}
	if err := rows.Err(); err != nil {
		return zero, err
	}
	if entries == nil {
		entries = []TelemetryEntry{}
	}
	return DeviceTelemetryReport{
		Device:    dev,
		Owner:     devOwner,
		Telemetry: entries,
	}, nil
}
