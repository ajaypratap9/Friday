package devices

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// DeviceCommandRecord tracks remote utility control commands sent to a paired device.
type DeviceCommandRecord struct {
	ID         int64  `json:"id"`
	DeviceID   string `json:"device_id"`
	Command    string `json:"command"`
	ArgsJSON   string `json:"args_json"`
	Status     string `json:"status"`
	ResultJSON string `json:"result_json"`
	CreatedUTC int64  `json:"created_utc"`
	UpdatedUTC int64  `json:"updated_utc"`
}

var allowedUtilityCommands = map[string]bool{
	"refresh_telemetry": true,
	"location_ping":     true,
	"ring_alert":        true,
	"check_mic":         true,
	"check_audio_route": true,
	"wake_word_on":      true,
	"wake_word_off":     true,
	"wake_word_toggle":  true,
	"open_voice_card":   true,
}

// EnqueueDeviceCommand queues an Admin utility control command for a device.
func (s *Service) EnqueueDeviceCommand(ctx context.Context, adminOwner, deviceID, command string, args json.RawMessage) (DeviceCommandRecord, error) {
	cmd := strings.ToLower(strings.TrimSpace(command))
	if !allowedUtilityCommands[cmd] {
		return DeviceCommandRecord{}, fmt.Errorf("%w: unsupported utility command %q", ErrInvalidCapabilities, command)
	}
	var devOwner string
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT owner FROM devices WHERE device = ? AND revoked_utc IS NULL AND mode<>'revoked' AND (owner = ? OR owner LIKE 'team:%') LIMIT 1`,
		deviceID, adminOwner,
	).Scan(&devOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return DeviceCommandRecord{}, ErrDeviceNotFound
	}
	if err != nil {
		return DeviceCommandRecord{}, err
	}
	argsStr := strings.TrimSpace(string(args))
	if argsStr == "" {
		argsStr = "{}"
	}
	now := s.store.Clock().NowUnixMS()
	res, err := s.store.Writer().ExecContext(
		ctx,
		`INSERT INTO device_commands(owner, device_id, command, args_json, status, result_json, created_utc, updated_utc)
		 VALUES (?, ?, ?, ?, 'queued', '{}', ?, ?)`,
		devOwner, deviceID, cmd, argsStr, now, now,
	)
	if err != nil {
		return DeviceCommandRecord{}, err
	}
	id, _ := res.LastInsertId()
	return DeviceCommandRecord{
		ID:         id,
		DeviceID:   deviceID,
		Command:    cmd,
		ArgsJSON:   argsStr,
		Status:     "queued",
		ResultJSON: "{}",
		CreatedUTC: now,
		UpdatedUTC: now,
	}, nil
}

// PollPendingDeviceCommands marks queued commands for caller device as dispatched and returns them.
func (s *Service) PollPendingDeviceCommands(ctx context.Context, owner, deviceID string) ([]DeviceCommandRecord, error) {
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(
		ctx,
		`SELECT id, device_id, command, args_json, status, result_json, created_utc, updated_utc
		 FROM device_commands
		 WHERE owner = ? AND device_id = ? AND status = 'queued' AND command <> 'sync_gallery'
 AND EXISTS (SELECT 1 FROM devices d WHERE d.owner=device_commands.owner AND d.device=device_commands.device_id AND d.mode<>'revoked' AND d.revoked_utc IS NULL)
		 ORDER BY id ASC LIMIT 20`,
		owner, deviceID,
	)
	if err != nil {
		return nil, err
	}
	var out []DeviceCommandRecord
	var ids []int64
	for rows.Next() {
		var rec DeviceCommandRecord
		if err := rows.Scan(&rec.ID, &rec.DeviceID, &rec.Command, &rec.ArgsJSON, &rec.Status, &rec.ResultJSON, &rec.CreatedUTC, &rec.UpdatedUTC); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, rec)
		ids = append(ids, rec.ID)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE device_commands SET status = 'dispatched', updated_utc = ? WHERE id = ?`, now, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []DeviceCommandRecord{}
	}
	return out, nil
}

// AckDeviceCommand records execution outcome of a utility control command.
func (s *Service) AckDeviceCommand(ctx context.Context, owner string, cmdID int64, status string, resultJSON json.RawMessage) error {
	st := strings.TrimSpace(status)
	if st != "succeeded" && st != "failed" {
		st = "succeeded"
	}
	resStr := strings.TrimSpace(string(resultJSON))
	if resStr == "" {
		resStr = "{}"
	}
	_, err := s.store.Writer().ExecContext(
		ctx,
		`UPDATE device_commands SET status = ?, result_json = ?, updated_utc = ? WHERE id = ? AND owner = ?`,
		st, resStr, s.store.Clock().NowUnixMS(), cmdID, owner,
	)
	return err
}

// ListWorkspaceDeviceCommands returns recent utility commands for Admin device panel.
func (s *Service) ListWorkspaceDeviceCommands(ctx context.Context, adminOwner, deviceID string) ([]DeviceCommandRecord, error) {
	var devOwner string
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT owner FROM devices WHERE device = ? AND revoked_utc IS NULL AND mode<>'revoked' AND (owner = ? OR owner LIKE 'team:%') LIMIT 1`,
		deviceID, adminOwner,
	).Scan(&devOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDeviceNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT id, device_id, command, args_json, status, result_json, created_utc, updated_utc
		 FROM device_commands WHERE owner = ? AND device_id = ? ORDER BY id DESC LIMIT 20`,
		devOwner, deviceID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeviceCommandRecord
	for rows.Next() {
		var rec DeviceCommandRecord
		if err := rows.Scan(&rec.ID, &rec.DeviceID, &rec.Command, &rec.ArgsJSON, &rec.Status, &rec.ResultJSON, &rec.CreatedUTC, &rec.UpdatedUTC); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	if out == nil {
		out = []DeviceCommandRecord{}
	}
	return out, rows.Err()
}
