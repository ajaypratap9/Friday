// Package alerts implements Phase 11 incident grouping, quiet-hour checks,
// two-signal escalation, 30-minute call cooldowns, and missed-incident chat recovery (R13, R19).
package alerts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/chat"
	"github.com/ajay/friday/internal/store"
)

const (
	DefaultEscalationWindowMS int64 = 2 * 60 * 1000  // Two independent health failures in 2 minutes
	DefaultCooldownMinutes          = 30             // 30-minute anti-ring cooldown per incident family
	DefaultAlertZone                = "Asia/Kolkata" // Default owner time zone
)

var (
	ErrInvalidSignal   = errors.New("valid owner, dedup_key, source, and severity are required")
	ErrIncidentMissing = errors.New("incident not found")
)

type AlertPreferences struct {
	Owner                 string `json:"owner"`
	CallSubscribed        bool   `json:"call_subscribed"`
	QuietStartHour        int    `json:"quiet_start_hour"`
	QuietEndHour          int    `json:"quiet_end_hour"`
	QuietZone             string `json:"quiet_zone"`
	AllowCriticalOverride bool   `json:"allow_critical_override"`
	CooldownMinutes       int    `json:"cooldown_minutes"`
	UpdatedUTC            int64  `json:"updated_utc"`
}

type SignalInput struct {
	Owner              string `json:"-"`
	DedupKey           string `json:"dedup_key"`
	Source             string `json:"source"`
	Severity           string `json:"severity"` // "low", "warning", "critical"
	Summary            string `json:"summary"`
	VerifiedFacts      string `json:"verified_facts,omitempty"`
	NextAction         string `json:"next_action,omitempty"`
	ThreadID           string `json:"thread_id,omitempty"`
	ConfirmedImmediate bool   `json:"confirmed_immediate,omitempty"`
}

type IncidentRecord struct {
	Owner             string `json:"owner"`
	IncidentID        string `json:"incident_id"`
	DedupKey          string `json:"dedup_key"`
	Severity          string `json:"severity"`
	Source            string `json:"source"`
	Summary           string `json:"summary"`
	VerifiedFacts     string `json:"verified_facts"`
	NextAction        string `json:"next_action"`
	HealthFailCount   int    `json:"health_fail_count"`
	FirstOccurrenceMS int64  `json:"first_occurrence_utc"`
	LastOccurrenceMS  int64  `json:"last_occurrence_utc"`
	CooldownUntilMS   int64  `json:"cooldown_until_utc"`
	LastCallMS        int64  `json:"last_call_utc"`
	AcknowledgedMS    int64  `json:"acknowledged_utc,omitempty"`
	MissedCardCreated bool   `json:"missed_card_created"`
	State             string `json:"state"`
}

type SignalOutcome struct {
	Incident          IncidentRecord `json:"incident"`
	GroupedRepeat     bool           `json:"grouped_repeat"`
	ChatMessageSent   bool           `json:"chat_message_sent"`
	ChatMessageText   string         `json:"chat_message_text,omitempty"`
	PushAlertEmitted  bool           `json:"push_alert_emitted"`
	ShouldStartCall   bool           `json:"should_start_call"`
	SuppressedReason  string         `json:"suppressed_reason,omitempty"`
}

type Service struct {
	store *store.Store
	chat  *chat.Service
}

func NewService(st *store.Store) *Service {
	return &Service{
		store: st,
		chat:  chat.NewService(st),
	}
}

func (s *Service) GetPreferences(ctx context.Context, owner string) (AlertPreferences, error) {
	var p AlertPreferences
	var sub, over int
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT owner, call_subscribed, quiet_start_hour, quiet_end_hour, quiet_zone, allow_critical_override, cooldown_minutes, updated_utc
		 FROM alert_preferences WHERE owner = ?`,
		owner,
	).Scan(&p.Owner, &sub, &p.QuietStartHour, &p.QuietEndHour, &p.QuietZone, &over, &p.CooldownMinutes, &p.UpdatedUTC)
	if errors.Is(err, sql.ErrNoRows) {
		return AlertPreferences{
			Owner:           owner,
			CallSubscribed:  false,
			QuietStartHour:  23,
			QuietEndHour:    7,
			QuietZone:       DefaultAlertZone,
			CooldownMinutes: DefaultCooldownMinutes,
		}, nil
	}
	if err != nil {
		return AlertPreferences{}, err
	}
	p.CallSubscribed = sub == 1
	p.AllowCriticalOverride = over == 1
	return p, nil
}

func (s *Service) SetPreferences(ctx context.Context, in AlertPreferences) (AlertPreferences, error) {
	if strings.TrimSpace(in.Owner) == "" {
		return AlertPreferences{}, ErrInvalidSignal
	}
	if strings.TrimSpace(in.QuietZone) == "" {
		in.QuietZone = DefaultAlertZone
	}
	if in.CooldownMinutes <= 0 {
		in.CooldownMinutes = DefaultCooldownMinutes
	}
	now := s.store.Clock().NowUnixMS()
	in.UpdatedUTC = now
	sub, over := 0, 0
	if in.CallSubscribed {
		sub = 1
	}
	if in.AllowCriticalOverride {
		over = 1
	}
	if _, err := s.store.Writer().ExecContext(
		ctx,
		`INSERT INTO alert_preferences(owner, call_subscribed, quiet_start_hour, quiet_end_hour, quiet_zone, allow_critical_override, cooldown_minutes, updated_utc)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(owner) DO UPDATE SET
		     call_subscribed = excluded.call_subscribed,
		     quiet_start_hour = excluded.quiet_start_hour,
		     quiet_end_hour = excluded.quiet_end_hour,
		     quiet_zone = excluded.quiet_zone,
		     allow_critical_override = excluded.allow_critical_override,
		     cooldown_minutes = excluded.cooldown_minutes,
		     updated_utc = excluded.updated_utc`,
		in.Owner, sub, in.QuietStartHour, in.QuietEndHour, in.QuietZone, over, in.CooldownMinutes, now,
	); err != nil {
		return AlertPreferences{}, err
	}
	return in, nil
}

// IngestSignal groups repeated failures by dedup_key, sends a single chat message on low events
// (P11-01), enforces 2-signal confirmation + 30-min cooldown + quiet hours on critical calls (P11-02).
func (s *Service) IngestSignal(ctx context.Context, in SignalInput) (SignalOutcome, error) {
	in.Owner = strings.TrimSpace(in.Owner)
	in.DedupKey = strings.TrimSpace(in.DedupKey)
	in.Source = strings.TrimSpace(in.Source)
	in.Severity = strings.ToLower(strings.TrimSpace(in.Severity))
	in.Summary = strings.TrimSpace(in.Summary)
	if in.Owner == "" || in.DedupKey == "" || in.Source == "" ||
		(in.Severity != "low" && in.Severity != "warning" && in.Severity != "critical") {
		return SignalOutcome{}, ErrInvalidSignal
	}
	if in.Summary == "" {
		in.Summary = fmt.Sprintf("%s %s event", in.Source, in.Severity)
	}
	threadID := strings.TrimSpace(in.ThreadID)
	if threadID == "" {
		threadID = "thread-alerts"
	}

	prefs, err := s.GetPreferences(ctx, in.Owner)
	if err != nil {
		return SignalOutcome{}, err
	}
	now := s.store.Clock().NowUnixMS()

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return SignalOutcome{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var inc IncidentRecord
	var ack sql.NullInt64
	var missed int
	err = tx.QueryRowContext(
		ctx,
		`SELECT owner, incident_id, dedup_key, severity, source, summary, verified_facts, next_action,
		        health_fail_count, first_occurrence_utc, last_occurrence_utc, cooldown_until_utc, last_call_utc,
		        acknowledged_utc, missed_card_created, state
		 FROM incidents WHERE owner = ? AND dedup_key = ?`,
		in.Owner, in.DedupKey,
	).Scan(
		&inc.Owner, &inc.IncidentID, &inc.DedupKey, &inc.Severity, &inc.Source, &inc.Summary, &inc.VerifiedFacts, &inc.NextAction,
		&inc.HealthFailCount, &inc.FirstOccurrenceMS, &inc.LastOccurrenceMS, &inc.CooldownUntilMS, &inc.LastCallMS,
		&ack, &missed, &inc.State,
	)

	groupedRepeat := false
	isNewLow := false
	if errors.Is(err, sql.ErrNoRows) {
		inc = IncidentRecord{
			Owner:             in.Owner,
			IncidentID:        "INC-" + uuid.NewString()[:10],
			DedupKey:          in.DedupKey,
			Severity:          in.Severity,
			Source:            in.Source,
			Summary:           in.Summary,
			VerifiedFacts:     in.VerifiedFacts,
			NextAction:        in.NextAction,
			HealthFailCount:   1,
			FirstOccurrenceMS: now,
			LastOccurrenceMS:  now,
			State:             "observing",
		}
		if in.Severity == "low" {
			inc.State = "resolved"
			isNewLow = true
		} else if in.Severity == "warning" {
			inc.State = "open"
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO incidents(owner, incident_id, dedup_key, severity, source, summary, verified_facts, next_action,
			                       health_fail_count, first_occurrence_utc, last_occurrence_utc, cooldown_until_utc, last_call_utc, missed_card_created, state)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, 0, 0, 0, ?)`,
			inc.Owner, inc.IncidentID, inc.DedupKey, inc.Severity, inc.Source, inc.Summary, inc.VerifiedFacts, inc.NextAction,
			now, now, inc.State,
		); err != nil {
			return SignalOutcome{}, fmt.Errorf("insert incident: %w", err)
		}
	} else if err != nil {
		return SignalOutcome{}, err
	} else {
		groupedRepeat = true
		if ack.Valid {
			inc.AcknowledgedMS = ack.Int64
		}
		inc.MissedCardCreated = missed == 1
		// Reset rolling window if prior check was older than 2 minutes and still only observing.
		if inc.State == "observing" && (now-inc.LastOccurrenceMS) > DefaultEscalationWindowMS {
			inc.HealthFailCount = 1
			inc.FirstOccurrenceMS = now
		} else {
			inc.HealthFailCount++
		}
		inc.LastOccurrenceMS = now
		if in.VerifiedFacts != "" {
			inc.VerifiedFacts = in.VerifiedFacts
		}
		if in.NextAction != "" {
			inc.NextAction = in.NextAction
		}
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE incidents
			 SET health_fail_count = ?, first_occurrence_utc = ?, last_occurrence_utc = ?, verified_facts = ?, next_action = ?
			 WHERE owner = ? AND incident_id = ?`,
			inc.HealthFailCount, inc.FirstOccurrenceMS, inc.LastOccurrenceMS, inc.VerifiedFacts, inc.NextAction, inc.Owner, inc.IncidentID,
		); err != nil {
			return SignalOutcome{}, err
		}
	}

	out := SignalOutcome{Incident: inc, GroupedRepeat: groupedRepeat}

	// P11-01: Low severity event emits a single calm chat message and NEVER rings.
	if in.Severity == "low" {
		var chatBody string
		if isNewLow {
			chatBody = fmt.Sprintf("[BUILD/STATUS] %s (%s)", inc.Summary, inc.Source)
			out.ChatMessageText = chatBody
			out.ChatMessageSent = true
		}
		if err := tx.Commit(); err != nil {
			return SignalOutcome{}, err
		}
		if isNewLow {
			if _, postErr := s.chat.PostMessage(ctx, chat.PostMessageInput{
				Owner:        in.Owner,
				SenderDevice: "friday-alerts",
				ThreadID:     threadID,
				ThreadTitle:  "Alerts & Status",
				ClientID:     "chat-low-" + inc.IncidentID,
				Body:         chatBody,
			}); postErr != nil {
				return SignalOutcome{}, postErr
			}
		}
		return out, nil
	}

	if in.Severity == "warning" {
		out.PushAlertEmitted = !groupedRepeat
		out.SuppressedReason = "WARNING_SEVERITY_NO_CALL"
		if err := tx.Commit(); err != nil {
			return SignalOutcome{}, err
		}
		return out, nil
	}

	// Critical incident escalation checks:
	// 1) Require 2 independent health failures within 2 min (or ConfirmedImmediate) before call escalation.
	twoSignalConfirmed := in.ConfirmedImmediate || (inc.HealthFailCount >= 2 && (inc.LastOccurrenceMS-inc.FirstOccurrenceMS) <= DefaultEscalationWindowMS)
	if !twoSignalConfirmed {
		out.PushAlertEmitted = true
		out.SuppressedReason = "AWAITING_SECOND_HEALTH_SIGNAL"
		if err := tx.Commit(); err != nil {
			return SignalOutcome{}, err
		}
		return out, nil
	}

	// 2) Respect 30-minute cooldown (P11-02: prevents repeated ringing across duplicate critical signals).
	if inc.CooldownUntilMS > now {
		out.SuppressedReason = "INCIDENT_COOLDOWN_ACTIVE"
		if err := tx.Commit(); err != nil {
			return SignalOutcome{}, err
		}
		return out, nil
	}

	// 3) Check owner call opt-in & quiet hours unless explicit critical override is configured.
	if !prefs.CallSubscribed {
		out.PushAlertEmitted = true
		out.SuppressedReason = "CALL_SUBSCRIPTION_DISABLED"
		inc.State = "open"
		_, _ = tx.ExecContext(ctx, `UPDATE incidents SET state = 'open' WHERE owner = ? AND incident_id = ?`, inc.Owner, inc.IncidentID)
		if err := tx.Commit(); err != nil {
			return SignalOutcome{}, err
		}
		out.Incident = inc
		return out, nil
	}

	if isQuietHour(now, prefs.QuietZone, prefs.QuietStartHour, prefs.QuietEndHour) && !prefs.AllowCriticalOverride {
		out.PushAlertEmitted = true
		out.SuppressedReason = "QUIET_HOURS_ACTIVE"
		inc.State = "open"
		_, _ = tx.ExecContext(ctx, `UPDATE incidents SET state = 'open' WHERE owner = ? AND incident_id = ?`, inc.Owner, inc.IncidentID)
		if err := tx.Commit(); err != nil {
			return SignalOutcome{}, err
		}
		out.Incident = inc
		return out, nil
	}

	// Escalate to Priority Call Invitation and stamp 30-minute cooldown.
	cooldownMS := int64(prefs.CooldownMinutes) * 60 * 1000
	inc.State = "escalated"
	inc.LastCallMS = now
	inc.CooldownUntilMS = now + cooldownMS
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE incidents SET state = 'escalated', last_call_utc = ?, cooldown_until_utc = ? WHERE owner = ? AND incident_id = ?`,
		inc.LastCallMS, inc.CooldownUntilMS, inc.Owner, inc.IncidentID,
	); err != nil {
		return SignalOutcome{}, err
	}
	if err := tx.Commit(); err != nil {
		return SignalOutcome{}, err
	}
	out.Incident = inc
	out.PushAlertEmitted = true
	out.ShouldStartCall = true
	return out, nil
}

// RecordMissedIncident attaches verified facts & next action into owner chat on decline/expiry/timeout.
func (s *Service) RecordMissedIncident(ctx context.Context, owner, incidentID, callID, reason, verifiedFacts, nextAction string) (string, error) {
	facts := strings.TrimSpace(verifiedFacts)
	action := strings.TrimSpace(nextAction)
	if facts == "" {
		facts = "Incident call invitation unanswered (" + reason + ")."
	}
	if action == "" {
		action = "Inspect active alerts or open Tasks to review incident facts."
	}

	cardBody := fmt.Sprintf("[MISSED INCIDENT CARD]\nIncident: %s • Call: %s (%s)\nVerified facts: %s\nNext action: %s",
		incidentID, callID, reason, facts, action)

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	if strings.TrimSpace(incidentID) != "" {
		_, _ = tx.ExecContext(
			ctx,
			`UPDATE incidents SET missed_card_created = 1, state = CASE WHEN state = 'escalated' THEN 'missed' ELSE state END,
			 verified_facts = CASE WHEN ? != '' THEN ? ELSE verified_facts END,
			 next_action = CASE WHEN ? != '' THEN ? ELSE next_action END
			 WHERE owner = ? AND incident_id = ?`,
			facts, facts, action, action, owner, incidentID,
		)
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	if _, err := s.chat.PostMessage(ctx, chat.PostMessageInput{
		Owner:        owner,
		SenderDevice: "friday-alerts",
		ThreadID:     "thread-alerts",
		ThreadTitle:  "Alerts & Status",
		ClientID:     "missed-" + callID,
		Body:         cardBody,
	}); err != nil {
		return "", err
	}
	return cardBody, nil
}

func (s *Service) ListIncidents(ctx context.Context, owner string) ([]IncidentRecord, error) {
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT owner, incident_id, dedup_key, severity, source, summary, verified_facts, next_action,
		        health_fail_count, first_occurrence_utc, last_occurrence_utc, cooldown_until_utc, last_call_utc,
		        acknowledged_utc, missed_card_created, state
		 FROM incidents WHERE owner = ? ORDER BY last_occurrence_utc DESC LIMIT 50`,
		owner,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IncidentRecord
	for rows.Next() {
		var r IncidentRecord
		var ack sql.NullInt64
		var missed int
		if err := rows.Scan(
			&r.Owner, &r.IncidentID, &r.DedupKey, &r.Severity, &r.Source, &r.Summary, &r.VerifiedFacts, &r.NextAction,
			&r.HealthFailCount, &r.FirstOccurrenceMS, &r.LastOccurrenceMS, &r.CooldownUntilMS, &r.LastCallMS,
			&ack, &missed, &r.State,
		); err != nil {
			return nil, err
		}
		if ack.Valid {
			r.AcknowledgedMS = ack.Int64
		}
		r.MissedCardCreated = missed == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

func isQuietHour(nowMS int64, ianaZone string, startHour, endHour int) bool {
	if startHour == endHour {
		return false
	}
	loc, err := time.LoadLocation(ianaZone)
	if err != nil {
		loc = time.FixedZone("IST", 5*3600+30*60)
	}
	h := time.UnixMilli(nowMS).In(loc).Hour()
	if startHour > endHour {
		return h >= startHour || h < endHour
	}
	return h >= startHour && h < endHour
}
