package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/chat"
)

const DefaultDailyInterruptBudget = 4

var (
	ErrInvalidDigestRequest = errors.New("valid owner, trigger_key, and digest_kind are required")
)

type DigestSourceLink struct {
	Label string `json:"label"`
	URI   string `json:"uri"`
	Kind  string `json:"kind"` // e.g. "commit", "task", "incident", "doc"
}

type DigestPreferences struct {
	Owner                string `json:"owner"`
	DailyInterruptBudget int    `json:"daily_interrupt_budget"`
	Muted                bool   `json:"muted"`
	SnoozedUntilUTC      int64  `json:"snoozed_until_utc"`
	UpdatedUTC           int64  `json:"updated_utc"`
}

type DigestRequest struct {
	Owner           string             `json:"-"`
	TriggerKey      string             `json:"trigger_key"`
	DigestKind      string             `json:"digest_kind"` // morning_brief, since_last_wake, meeting_brief, health_summary
	VerifiedChanges []string           `json:"verified_changes,omitempty"`
	Blockers        []string           `json:"blockers,omitempty"`
	SourceLinks     []DigestSourceLink `json:"source_links,omitempty"`
	UrgencyOverride bool               `json:"urgency_override,omitempty"`
}

type DigestRecord struct {
	Owner               string             `json:"owner"`
	DigestID            string             `json:"digest_id"`
	TriggerKey          string             `json:"trigger_key"`
	DigestKind          string             `json:"digest_kind"`
	Summary             string             `json:"summary"`
	VerifiedChanges     []string           `json:"verified_changes"`
	SourceLinks         []DigestSourceLink `json:"source_links"`
	BlockedItems        []string           `json:"blocked_items"`
	GroupedAlertsCount  int                `json:"grouped_alerts_count"`
	WhySeeingThis       string             `json:"why_seeing_this"`
	MuteAction          string             `json:"mute_action"`
	SnoozeAction        string             `json:"snooze_action"`
	DeliveredUTC        int64              `json:"delivered_utc,omitempty"`
	DuplicateSuppressed bool               `json:"duplicate_suppressed"`
	SuppressedReason    string             `json:"suppressed_reason,omitempty"`
}

func (s *Service) GetDigestPreferences(ctx context.Context, owner string) (DigestPreferences, error) {
	var p DigestPreferences
	var muted int
	err := s.store.Reader().QueryRowContext(ctx, `
		SELECT owner, daily_interrupt_budget, muted, snoozed_until_utc, updated_utc
		FROM digest_preferences WHERE owner = ?`,
		strings.TrimSpace(owner),
	).Scan(&p.Owner, &p.DailyInterruptBudget, &muted, &p.SnoozedUntilUTC, &p.UpdatedUTC)
	if errors.Is(err, sql.ErrNoRows) {
		return DigestPreferences{
			Owner:                strings.TrimSpace(owner),
			DailyInterruptBudget: DefaultDailyInterruptBudget,
			Muted:                false,
			SnoozedUntilUTC:      0,
		}, nil
	}
	if err != nil {
		return DigestPreferences{}, err
	}
	p.Muted = muted == 1
	return p, nil
}

func (s *Service) SetDigestMute(ctx context.Context, owner string, muted bool, budget int) (DigestPreferences, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return DigestPreferences{}, ErrInvalidDigestRequest
	}
	if budget <= 0 {
		budget = DefaultDailyInterruptBudget
	}
	mutedInt := 0
	if muted {
		mutedInt = 1
	}
	now := s.store.Clock().NowUnixMS()
	_, err := s.store.Writer().ExecContext(ctx, `
		INSERT INTO digest_preferences(owner, daily_interrupt_budget, muted, snoozed_until_utc, updated_utc)
		VALUES (?, ?, ?, 0, ?)
		ON CONFLICT(owner) DO UPDATE SET
			daily_interrupt_budget = excluded.daily_interrupt_budget,
			muted = excluded.muted,
			updated_utc = excluded.updated_utc`,
		owner, budget, mutedInt, now,
	)
	if err != nil {
		return DigestPreferences{}, err
	}
	return s.GetDigestPreferences(ctx, owner)
}

func (s *Service) SnoozeDigests(ctx context.Context, owner string, snoozeDurationMS int64) (DigestPreferences, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" || snoozeDurationMS <= 0 {
		return DigestPreferences{}, ErrInvalidDigestRequest
	}
	cur, err := s.GetDigestPreferences(ctx, owner)
	if err != nil {
		return DigestPreferences{}, err
	}
	now := s.store.Clock().NowUnixMS()
	until := now + snoozeDurationMS
	mutedInt := 0
	if cur.Muted {
		mutedInt = 1
	}
	_, err = s.store.Writer().ExecContext(ctx, `
		INSERT INTO digest_preferences(owner, daily_interrupt_budget, muted, snoozed_until_utc, updated_utc)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(owner) DO UPDATE SET
			snoozed_until_utc = excluded.snoozed_until_utc,
			updated_utc = excluded.updated_utc`,
		owner, cur.DailyInterruptBudget, mutedInt, until, now,
	)
	if err != nil {
		return DigestPreferences{}, err
	}
	return s.GetDigestPreferences(ctx, owner)
}

// GenerateAndDeliverDigest builds a deterministic brief from verified changes, blockers,
// and grouped incidents cleanly (`P14-03`: duplicate trigger_key emits strictly ONE digest).
func (s *Service) GenerateAndDeliverDigest(ctx context.Context, req DigestRequest) (DigestRecord, error) {
	req.Owner = strings.TrimSpace(req.Owner)
	req.TriggerKey = strings.TrimSpace(req.TriggerKey)
	req.DigestKind = strings.TrimSpace(req.DigestKind)
	if req.Owner == "" || req.TriggerKey == "" ||
		(req.DigestKind != "morning_brief" && req.DigestKind != "since_last_wake" && req.DigestKind != "meeting_brief" && req.DigestKind != "health_summary") {
		return DigestRecord{}, ErrInvalidDigestRequest
	}

	if existing, err := s.getDigestByTrigger(ctx, req.Owner, req.TriggerKey); err == nil {
		existing.DuplicateSuppressed = true
		existing.SuppressedReason = "duplicate_trigger_deduped"
		return existing, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return DigestRecord{}, err
	}

	now := s.store.Clock().NowUnixMS()
	dPrefs, err := s.GetDigestPreferences(ctx, req.Owner)
	if err != nil {
		return DigestRecord{}, err
	}
	if dPrefs.Muted && !req.UrgencyOverride {
		return DigestRecord{
			Owner:            req.Owner,
			TriggerKey:       req.TriggerKey,
			DigestKind:       req.DigestKind,
			MuteAction:       "POST /v1/digests/mute",
			SnoozeAction:     "POST /v1/digests/snooze",
			WhySeeingThis:    "Suppressed by owner mute control",
			SuppressedReason: "muted_by_owner",
		}, nil
	}
	if dPrefs.SnoozedUntilUTC > now && !req.UrgencyOverride {
		return DigestRecord{
			Owner:            req.Owner,
			TriggerKey:       req.TriggerKey,
			DigestKind:       req.DigestKind,
			MuteAction:       "POST /v1/digests/mute",
			SnoozeAction:     "POST /v1/digests/snooze",
			WhySeeingThis:    "Snoozed until configured resume timestamp",
			SuppressedReason: "snoozed_by_owner",
		}, nil
	}

	aPrefs, err := s.GetPreferences(ctx, req.Owner)
	if err == nil && !req.UrgencyOverride && isQuietHour(now, aPrefs.QuietZone, aPrefs.QuietStartHour, aPrefs.QuietEndHour) {
		return DigestRecord{
			Owner:            req.Owner,
			TriggerKey:       req.TriggerKey,
			DigestKind:       req.DigestKind,
			MuteAction:       "POST /v1/digests/mute",
			SnoozeAction:     "POST /v1/digests/snooze",
			WhySeeingThis:    "Held cleanly until quiet hours end",
			SuppressedReason: "quiet_hours",
		}, nil
	}

	// Enforce daily interruption budget across past 24 hours.
	var deliveredToday int
	_ = s.store.Reader().QueryRowContext(ctx, `
		SELECT count(*) FROM proactive_digests WHERE owner = ? AND delivered_utc >= ?`,
		req.Owner, now-24*3600*1000,
	).Scan(&deliveredToday)
	if deliveredToday >= dPrefs.DailyInterruptBudget && !req.UrgencyOverride {
		return DigestRecord{
			Owner:            req.Owner,
			TriggerKey:       req.TriggerKey,
			DigestKind:       req.DigestKind,
			MuteAction:       "POST /v1/digests/mute",
			SnoozeAction:     "POST /v1/digests/snooze",
			WhySeeingThis:    fmt.Sprintf("Daily interruption budget (%d) reached", dPrefs.DailyInterruptBudget),
			SuppressedReason: "daily_budget_exhausted",
		}, nil
	}

	incidents, err := s.ListIncidents(ctx, req.Owner)
	if err != nil {
		return DigestRecord{}, err
	}
	groupedCount := 0
	blockers := append([]string{}, req.Blockers...)
	links := append([]DigestSourceLink{}, req.SourceLinks...)
	for _, inc := range incidents {
		if inc.State != "resolved" {
			groupedCount += inc.HealthFailCount
			blockers = append(blockers, fmt.Sprintf("[%s x%d] %s", inc.Severity, inc.HealthFailCount, inc.Summary))
			links = append(links, DigestSourceLink{
				Label: fmt.Sprintf("Incident %s", inc.IncidentID),
				URI:   fmt.Sprintf("friday://alerts/incidents/%s", inc.IncidentID),
				Kind:  "incident",
			})
		}
	}

	changes := append([]string{}, req.VerifiedChanges...)
	if len(changes) == 0 {
		changes = []string{"No unverified speculative items added"}
	}
	linkLabels := make([]string, 0, len(links))
	for _, l := range links {
		linkLabels = append(linkLabels, fmt.Sprintf("%s (%s)", l.Label, l.URI))
	}

	summary := fmt.Sprintf(
		"[%s] Verified changes (%d): %s | Blockers (%d): %s | Sources: %s",
		strings.ToUpper(req.DigestKind),
		len(req.VerifiedChanges),
		strings.Join(changes, "; "),
		len(blockers),
		strings.Join(blockers, "; "),
		strings.Join(linkLabels, ", "),
	)
	why := fmt.Sprintf(
		"Triggered by %s with %d verified change(s), %d blocker(s), and %d grouped alert signal(s); mute or snooze anytime.",
		req.DigestKind, len(req.VerifiedChanges), len(blockers), groupedCount,
	)

	digestID := "DIG-" + uuid.NewString()[:8]
	changesB, _ := json.Marshal(changes)
	linksB, _ := json.Marshal(links)
	blockersB, _ := json.Marshal(blockers)

	res, err := s.store.Writer().ExecContext(ctx, `
		INSERT INTO proactive_digests(
			owner, digest_id, trigger_key, digest_kind, summary, verified_changes_json,
			source_links_json, blocked_items_json, grouped_alerts_count, why_seeing_this, delivered_utc
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(owner, trigger_key) DO NOTHING`,
		req.Owner, digestID, req.TriggerKey, req.DigestKind, summary, string(changesB),
		string(linksB), string(blockersB), groupedCount, why, now,
	)
	if err != nil {
		return DigestRecord{}, err
	}
	rowsAff, _ := res.RowsAffected()
	if rowsAff == 0 {
		existing, err := s.getDigestByTrigger(ctx, req.Owner, req.TriggerKey)
		if err != nil {
			return DigestRecord{}, err
		}
		existing.DuplicateSuppressed = true
		existing.SuppressedReason = "duplicate_trigger_deduped"
		return existing, nil
	}

	_, _ = s.chat.PostMessage(ctx, chat.PostMessageInput{
		Owner:        req.Owner,
		SenderDevice: "friday-proactive",
		ThreadID:     "thread-alerts",
		ThreadTitle:  "Alerts & Status",
		ClientID:     "digest-" + digestID,
		Body:         fmt.Sprintf("%s\nWhy am I seeing this: %s", summary, why),
	})

	return DigestRecord{
		Owner:               req.Owner,
		DigestID:            digestID,
		TriggerKey:          req.TriggerKey,
		DigestKind:          req.DigestKind,
		Summary:             summary,
		VerifiedChanges:     changes,
		SourceLinks:         links,
		BlockedItems:        blockers,
		GroupedAlertsCount:  groupedCount,
		WhySeeingThis:       why,
		MuteAction:          "POST /v1/digests/mute",
		SnoozeAction:        "POST /v1/digests/snooze",
		DeliveredUTC:        now,
		DuplicateSuppressed: false,
	}, nil
}

// ListDigests lists delivered proactive digests for owner newest-first.
func (s *Service) ListDigests(ctx context.Context, owner string) ([]DigestRecord, error) {
	rows, err := s.store.Reader().QueryContext(ctx, `
		SELECT owner, digest_id, trigger_key, digest_kind, summary, verified_changes_json,
		       source_links_json, blocked_items_json, grouped_alerts_count, why_seeing_this, delivered_utc
		FROM proactive_digests WHERE owner = ? ORDER BY delivered_utc DESC LIMIT 50`,
		strings.TrimSpace(owner),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []DigestRecord{}
	for rows.Next() {
		rec, err := scanDigestRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *Service) getDigestByTrigger(ctx context.Context, owner, triggerKey string) (DigestRecord, error) {
	row := s.store.Reader().QueryRowContext(ctx, `
		SELECT owner, digest_id, trigger_key, digest_kind, summary, verified_changes_json,
		       source_links_json, blocked_items_json, grouped_alerts_count, why_seeing_this, delivered_utc
		FROM proactive_digests WHERE owner = ? AND trigger_key = ?`,
		owner, triggerKey,
	)
	return scanDigestRow(row)
}

func scanDigestRow(scanner interface{ Scan(...any) error }) (DigestRecord, error) {
	var rec DigestRecord
	var cJSON, lJSON, bJSON string
	if err := scanner.Scan(
		&rec.Owner, &rec.DigestID, &rec.TriggerKey, &rec.DigestKind, &rec.Summary,
		&cJSON, &lJSON, &bJSON, &rec.GroupedAlertsCount, &rec.WhySeeingThis, &rec.DeliveredUTC,
	); err != nil {
		return DigestRecord{}, err
	}
	_ = json.Unmarshal([]byte(cJSON), &rec.VerifiedChanges)
	_ = json.Unmarshal([]byte(lJSON), &rec.SourceLinks)
	_ = json.Unmarshal([]byte(bJSON), &rec.BlockedItems)
	rec.MuteAction = "POST /v1/digests/mute"
	rec.SnoozeAction = "POST /v1/digests/snooze"
	return rec, nil
}
