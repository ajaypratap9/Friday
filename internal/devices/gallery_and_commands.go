package devices

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// GalleryItem stores one compressed thumbnail entry ordered by recency (index 0 = newest).
type GalleryItem struct {
	Index       int    `json:"index"`
	MediaID     string `json:"media_id"`
	Filename    string `json:"filename"`
	TakenUTC    int64  `json:"taken_utc"`
	ThumbBase64 string `json:"thumb_base64"`
}

// GalleryPageResponse returns paginated photos for a device (e.g., 30 per page + load more).
type GalleryPageResponse struct {
	DeviceID string        `json:"device_id"`
	Offset   int           `json:"offset"`
	Limit    int           `json:"limit"`
	Total    int           `json:"total"`
	HasMore  bool          `json:"has_more"`
	Items    []GalleryItem `json:"items"`
}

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
	"sync_gallery":      true,
	"check_mic":         true,
	"check_audio_route": true,
	"wake_word_on":      true,
	"wake_word_off":     true,
	"wake_word_toggle":  true,
	"open_voice_card":   true,
}

// SaveGalleryPage upserts a page of gallery thumbnails starting at offset (preserving index ordering).
func (s *Service) SaveGalleryPage(ctx context.Context, owner, deviceID string, totalReported int, items []GalleryItem) error {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(deviceID) == "" {
		return ErrInvalidCapabilities
	}
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, it := range items {
		if it.Index < 0 {
			continue
		}
		if len(it.ThumbBase64) > 350*1024 {
			continue
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO device_gallery_items(owner, device_id, item_index, media_id, filename, taken_utc, thumb_base64, updated_utc)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(owner, device_id, item_index) DO UPDATE SET
			     media_id = excluded.media_id,
			     filename = excluded.filename,
			     taken_utc = excluded.taken_utc,
			     thumb_base64 = excluded.thumb_base64,
			     updated_utc = excluded.updated_utc`,
			owner, deviceID, it.Index, it.MediaID, it.Filename, it.TakenUTC, it.ThumbBase64, now,
		); err != nil {
			return err
		}
	}
	if totalReported >= 0 {
		_, _ = tx.ExecContext(
			ctx,
			`INSERT INTO device_telemetry(owner, device_id, category, payload_json, granted, updated_utc)
			 VALUES (?, ?, 'gallery', ?, 1, ?)
			 ON CONFLICT(owner, device_id, category) DO UPDATE SET
			     payload_json = excluded.payload_json,
			     granted = 1,
			     updated_utc = excluded.updated_utc`,
			owner, deviceID, fmt.Sprintf(`{"count":%d,"paginated":true}`, totalReported), now,
		)
	}
	return tx.Commit()
}

// GetWorkspaceDeviceGallery returns paginated newest-first photos for Admin inspection.
func (s *Service) GetWorkspaceDeviceGallery(ctx context.Context, adminOwner, deviceID string, offset, limit int) (GalleryPageResponse, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 60 {
		limit = 30
	}
	var devOwner string
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT owner FROM devices WHERE device = ? AND (owner = ? OR owner LIKE 'team:%') LIMIT 1`,
		deviceID, adminOwner,
	).Scan(&devOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return GalleryPageResponse{}, ErrDeviceNotFound
	}
	if err != nil {
		return GalleryPageResponse{}, err
	}

	var storedTotal int
	_ = s.store.Reader().QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM device_gallery_items WHERE owner = ? AND device_id = ?`,
		devOwner, deviceID,
	).Scan(&storedTotal)

	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT item_index, media_id, filename, taken_utc, thumb_base64
		 FROM device_gallery_items
		 WHERE owner = ? AND device_id = ?
		 ORDER BY item_index ASC LIMIT ? OFFSET ?`,
		devOwner, deviceID, limit, offset,
	)
	if err != nil {
		return GalleryPageResponse{}, err
	}
	defer rows.Close()

	var items []GalleryItem
	for rows.Next() {
		var it GalleryItem
		if err := rows.Scan(&it.Index, &it.MediaID, &it.Filename, &it.TakenUTC, &it.ThumbBase64); err != nil {
			return GalleryPageResponse{}, err
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return GalleryPageResponse{}, err
	}
	if items == nil {
		items = []GalleryItem{}
	}
	return GalleryPageResponse{
		DeviceID: deviceID,
		Offset:   offset,
		Limit:    limit,
		Total:    storedTotal,
		HasMore:  offset+len(items) < storedTotal,
		Items:    items,
	}, nil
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
		`SELECT owner FROM devices WHERE device = ? AND (owner = ? OR owner LIKE 'team:%') LIMIT 1`,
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
		 WHERE owner = ? AND device_id = ? AND status = 'queued'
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
		`SELECT owner FROM devices WHERE device = ? AND (owner = ? OR owner LIKE 'team:%') LIMIT 1`,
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
