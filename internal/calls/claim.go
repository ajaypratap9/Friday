// Package calls implements expiring incoming call invitations, single-winner atomic claim,
// sibling device dismissal, opaque push envelopes, and missed-card fallback (R13).
package calls

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/alerts"
	"github.com/ajay/friday/internal/store"
)

const DefaultInviteTTLSeconds int64 = 35

var (
	ErrInvalidCall    = errors.New("valid owner and reason are required")
	ErrInviteNotFound = errors.New("call invitation not found")
	ErrInviteExpired  = errors.New("call invitation has expired")
	ErrAlreadyClaimed = errors.New("call invitation already claimed by another device")
	ErrCallEnded      = errors.New("call has already ended")
)

type CreateInviteInput struct {
	Owner          string `json:"-"`
	IncidentID     string `json:"incident_id,omitempty"`
	Reason         string `json:"reason"`
	RequestedMedia string `json:"media,omitempty"` // defaults "audio"; video requires separate consent
	TTLSeconds     int64  `json:"ttl_seconds,omitempty"`
	VerifiedFacts  string `json:"verified_facts,omitempty"`
	NextAction     string `json:"next_action,omitempty"`
}

// OpaquePushEnvelope carries ONLY an opaque invitation reference and matching TTL
// so lock screens never leak sensitive incident bodies before authentication.
type OpaquePushEnvelope struct {
	CallID           string `json:"call_id"`
	ExpiresUTC       int64  `json:"expires_utc"`
	TTLSeconds       int64  `json:"ttl_seconds"`
	PrivacySafeTitle string `json:"privacy_safe_title"`
	Priority         string `json:"priority"`
}

type CallRecord struct {
	Owner            string             `json:"owner"`
	CallID           string             `json:"call_id"`
	IncidentID       string             `json:"incident_id,omitempty"`
	Reason           string             `json:"reason"`
	RequestedMedia   string             `json:"requested_media"`
	VideoConsented   bool               `json:"video_consented"`
	State            string             `json:"state"` // "offered", "claimed", "ended", "expired"
	ExpiresUTC       int64              `json:"expires_utc"`
	ClaimedBy        string             `json:"claimed_by,omitempty"`
	MediaTicket      string             `json:"media_ticket,omitempty"`
	DismissDevices   []string           `json:"dismiss_devices,omitempty"`
	OpaquePush       OpaquePushEnvelope `json:"opaque_push"`
	CreatedUTC       int64              `json:"created_utc"`
	MissedCardPosted bool               `json:"missed_card_posted,omitempty"`
}

type AcceptCallInput struct {
	Owner        string `json:"-"`
	CallID       string `json:"-"`
	DeviceID     string `json:"device_id"`
	VideoConsent bool   `json:"video_consent,omitempty"`
}

type Service struct {
	store  *store.Store
	alerts *alerts.Service
}

func NewService(st *store.Store) *Service {
	return &Service{
		store:  st,
		alerts: alerts.NewService(st),
	}
}

func mintMediaTicket() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "mtk-" + hex.EncodeToString(b[:])
}

// CreateInvite persists a single short-lived (default 35s) call invitation and returns an opaque push payload.
func (s *Service) CreateInvite(ctx context.Context, in CreateInviteInput) (CallRecord, error) {
	return s.CreateInviteWith(ctx, in, nil)
}

// CreateInviteWith publishes an invite and its optional relay metadata atomically.
func (s *Service) CreateInviteWith(ctx context.Context, in CreateInviteInput, attach func(*sql.Tx, string) error) (CallRecord, error) {
	in.Owner = strings.TrimSpace(in.Owner)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Owner == "" || in.Reason == "" {
		return CallRecord{}, ErrInvalidCall
	}
	ttl := in.TTLSeconds
	if ttl <= 0 || ttl > 120 {
		ttl = DefaultInviteTTLSeconds
	}
	media := strings.ToLower(strings.TrimSpace(in.RequestedMedia))
	if media != "audio_video" {
		media = "audio"
	}

	now := s.store.Clock().NowUnixMS()
	exp := now + ttl*1000
	callID := "CAL-" + uuid.NewString()[:10]

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return CallRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO calls(owner, call_id, expires, claimed_by, state) VALUES (?, ?, ?, NULL, 'offered')`,
		in.Owner, callID, exp,
	); err != nil {
		return CallRecord{}, fmt.Errorf("insert call: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO call_invites(owner, call_id, incident_id, reason, requested_media, video_consented, push_ttl_seconds, media_ticket, dismissed_devices_json, created_utc)
		 VALUES (?, ?, ?, ?, ?, 0, ?, '', '[]', ?)`,
		in.Owner, callID, in.IncidentID, in.Reason, media, ttl, now,
	); err != nil {
		return CallRecord{}, fmt.Errorf("insert call_invite: %w", err)
	}
	if attach != nil {
		if err := attach(tx, callID); err != nil {
			return CallRecord{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return CallRecord{}, err
	}

	return CallRecord{
		Owner:          in.Owner,
		CallID:         callID,
		IncidentID:     in.IncidentID,
		Reason:         in.Reason,
		RequestedMedia: media,
		VideoConsented: false,
		State:          "offered",
		ExpiresUTC:     exp,
		OpaquePush: OpaquePushEnvelope{
			CallID:           callID,
			ExpiresUTC:       exp,
			TTLSeconds:       ttl,
			PrivacySafeTitle: "FRIDAY Priority Call",
			Priority:         "high",
		},
		CreatedUTC: now,
	}, nil
}

// AcceptCall performs a single atomic offered->claimed transition under server expiry checks,
// ensuring simultaneous multi-device answers yield at most one active winner and dismiss siblings (P11-03).
func (s *Service) AcceptCall(ctx context.Context, in AcceptCallInput) (CallRecord, error) {
	in.Owner = strings.TrimSpace(in.Owner)
	in.CallID = strings.TrimSpace(in.CallID)
	in.DeviceID = strings.TrimSpace(in.DeviceID)
	if in.Owner == "" || in.CallID == "" || in.DeviceID == "" {
		return CallRecord{}, ErrInvalidCall
	}

	now := s.store.Clock().NowUnixMS()
	ticket := mintMediaTicket()

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return CallRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	// Ensure claimed_by device satisfies FK when paired or dev loopback connects directly.
	if _, err := tx.ExecContext(
		ctx,
		`INSERT OR IGNORE INTO devices(owner, device, epoch, mode) VALUES (?, ?, 1, 'active')`,
		in.Owner, in.DeviceID,
	); err != nil {
		return CallRecord{}, fmt.Errorf("ensure claiming device row: %w", err)
	}

	var revoked int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM devices WHERE owner=? AND device=? AND mode='revoked'", in.Owner, in.DeviceID).Scan(&revoked); err != nil || revoked > 0 {
		return CallRecord{}, ErrInvalidCall
	}
	res, err := tx.ExecContext(
		ctx,
		`UPDATE calls
		 SET state = 'claimed', claimed_by = ?
		 WHERE owner = ? AND call_id = ? AND state = 'offered' AND expires > ?`,
		in.DeviceID, in.Owner, in.CallID, now,
	)
	if err != nil {
		return CallRecord{}, fmt.Errorf("atomic claim call: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		var curState, claimedBy sql.NullString
		var exp int64
		err := tx.QueryRowContext(
			ctx,
			`SELECT state, claimed_by, expires FROM calls WHERE owner = ? AND call_id = ?`,
			in.Owner, in.CallID,
		).Scan(&curState, &claimedBy, &exp)
		if errors.Is(err, sql.ErrNoRows) {
			return CallRecord{}, ErrInviteNotFound
		}
		if err != nil {
			return CallRecord{}, err
		}
		if curState.String == "offered" && now >= exp {
			_, _ = tx.ExecContext(ctx, `UPDATE calls SET state = 'expired' WHERE owner = ? AND call_id = ?`, in.Owner, in.CallID)
			_ = tx.Commit()
			return CallRecord{}, ErrInviteExpired
		}
		if curState.String == "expired" {
			return CallRecord{}, ErrInviteExpired
		}
		if curState.String == "ended" {
			return CallRecord{}, ErrCallEnded
		}
		return CallRecord{}, ErrAlreadyClaimed
	}

	// Find sibling owner devices to dismiss ringing cleanly.
	var siblings []string
	rows, err := tx.QueryContext(
		ctx,
		`SELECT device FROM devices WHERE owner = ? AND device != ? AND mode != 'revoked'`,
		in.Owner, in.DeviceID,
	)
	if err == nil {
		for rows.Next() {
			var d string
			if err := rows.Scan(&d); err == nil {
				siblings = append(siblings, d)
			}
		}
		_ = rows.Close()
	}
	dismissJSON, _ := json.Marshal(siblings)
	// Video stays OFF until owner explicitly consents separately.
	videoFlag := 0
	if in.VideoConsent {
		videoFlag = 1
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE call_invites SET media_ticket = ?, video_consented = ?, dismissed_devices_json = ? WHERE owner = ? AND call_id = ?`,
		ticket, videoFlag, string(dismissJSON), in.Owner, in.CallID,
	); err != nil {
		return CallRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return CallRecord{}, err
	}

	rec, err := s.GetCall(ctx, in.Owner, in.CallID)
	if err != nil {
		return CallRecord{}, err
	}
	return rec, nil
}

// DeclineOrExpire marks a call ended/expired and posts a missed-incident card into owner chat.
func (s *Service) DeclineOrExpire(ctx context.Context, owner, callID, reason string) (CallRecord, error) {
	now := s.store.Clock().NowUnixMS()
	rec, err := s.GetCall(ctx, owner, callID)
	if err != nil {
		return CallRecord{}, err
	}
	targetState := "ended"
	if now >= rec.ExpiresUTC && rec.State == "offered" {
		targetState = "expired"
	}

	res, err := s.store.Writer().ExecContext(ctx, `UPDATE calls SET state=? WHERE owner=? AND call_id=? AND state='offered'`, targetState, owner, callID)
	if err != nil {
		return CallRecord{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if rec.State == "claimed" {
			return CallRecord{}, ErrAlreadyClaimed
		}
		if rec.State == "offered" {
			return CallRecord{}, ErrAlreadyClaimed
		}
		if rec.State != "expired" {
			return rec, nil
		}
	}
	_, _ = s.store.Writer().ExecContext(
		ctx,
		`UPDATE call_invites SET media_ticket = '' WHERE owner = ? AND call_id = ?`,
		owner, callID,
	)

	_, err = s.alerts.RecordMissedIncident(
		ctx,
		owner,
		rec.IncidentID,
		callID,
		reason,
		"Call missed or declined: "+rec.Reason,
		"Open Alerts or Chat to inspect incident status and retry.",
	)

	if err != nil {
		return CallRecord{}, err
	}
	updated, err := s.GetCall(ctx, owner, callID)
	if err != nil {
		return CallRecord{}, err
	}
	updated.MissedCardPosted = true
	return updated, nil
}

// EndCall idempotently terminates an active call and clears temporary media tickets.
func (s *Service) EndCall(ctx context.Context, owner, callID, _ string) (CallRecord, error) {
	rec, err := s.GetCall(ctx, owner, callID)
	if err != nil {
		return CallRecord{}, err
	}
	if rec.State != "ended" && rec.State != "expired" {
		if _, err := s.store.Writer().ExecContext(
			ctx,
			`UPDATE calls SET state = 'ended' WHERE owner = ? AND call_id = ?`,
			owner, callID,
		); err != nil {
			return CallRecord{}, err
		}
		_, _ = s.store.Writer().ExecContext(
			ctx,
			`UPDATE call_invites SET media_ticket = '' WHERE owner = ? AND call_id = ?`,
			owner, callID,
		)
	}
	return s.GetCall(ctx, owner, callID)
}

func (s *Service) GetCall(ctx context.Context, owner, callID string) (CallRecord, error) {
	var r CallRecord
	var claimed sql.NullString
	var vc int
	var ttl int64
	var dismissJSON string
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT c.owner, c.call_id, c.expires, c.claimed_by, c.state,
		        i.incident_id, i.reason, i.requested_media, i.video_consented, i.push_ttl_seconds,
		        i.media_ticket, i.dismissed_devices_json, i.created_utc
		 FROM calls c
		 JOIN call_invites i ON i.owner = c.owner AND i.call_id = c.call_id
		 WHERE c.owner = ? AND c.call_id = ?`,
		owner, callID,
	).Scan(
		&r.Owner, &r.CallID, &r.ExpiresUTC, &claimed, &r.State,
		&r.IncidentID, &r.Reason, &r.RequestedMedia, &vc, &ttl,
		&r.MediaTicket, &dismissJSON, &r.CreatedUTC,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return CallRecord{}, ErrInviteNotFound
	}
	if err != nil {
		return CallRecord{}, err
	}
	if claimed.Valid {
		r.ClaimedBy = claimed.String
	}
	r.VideoConsented = vc == 1
	_ = json.Unmarshal([]byte(dismissJSON), &r.DismissDevices)
	r.OpaquePush = OpaquePushEnvelope{
		CallID:           r.CallID,
		ExpiresUTC:       r.ExpiresUTC,
		TTLSeconds:       ttl,
		PrivacySafeTitle: "FRIDAY Priority Call",
		Priority:         "high",
	}
	return r, nil
}

func (s *Service) ListCalls(ctx context.Context, owner string) ([]CallRecord, error) {
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT c.call_id FROM calls c
		 JOIN call_invites i ON i.owner = c.owner AND i.call_id = c.call_id
		 WHERE c.owner = ? ORDER BY i.created_utc DESC LIMIT 25`,
		owner,
	)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	out := make([]CallRecord, 0, len(ids))
	for _, id := range ids {
		if rec, err := s.GetCall(ctx, owner, id); err == nil {
			out = append(out, rec)
		}
	}
	return out, nil
}
