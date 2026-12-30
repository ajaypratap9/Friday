package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
)

const DefaultOwnerZone = "Asia/Kolkata"

var (
	ErrInvalidReminder = errors.New("owner, title, and valid local/UTC schedule time are required")
	ErrReminderMissing = errors.New("reminder schedule not found")
)

// ReminderSchedule describes a durable calendar commitment with its active next occurrence ID.
type ReminderSchedule struct {
	Owner            string `json:"owner"`
	ScheduleID       string `json:"schedule_id"`
	Title            string `json:"title"`
	LocalTime        string `json:"local_time"`
	IANAZone         string `json:"iana_zone"`
	RRule            string `json:"rrule,omitempty"`
	NextOccurrenceID string `json:"next_occurrence_id"`
	NextFireUTC      int64  `json:"next_fire_utc"`
	EventTimeUTC     int64  `json:"event_time_utc"`
	LeadMinutes      int    `json:"lead_minutes"`
	Project          string `json:"project,omitempty"`
	State            string `json:"state"`
	Version          int64  `json:"version"`
	SourceRef        string `json:"source_ref,omitempty"`
	UpdatedUTC       int64  `json:"updated_utc"`
}

// DatePreview resolves unclear relative phrases like "kal" into an explicit calendar preview.
type DatePreview struct {
	RawPhrase       string `json:"raw_phrase"`
	ResolvedDateISO string `json:"resolved_date_iso"`
	LocalDateTime   string `json:"local_date_datetime"`
	IANAZone        string `json:"iana_zone"`
	PreviewQuestion string `json:"preview_question"`
}

// CreateReminderInput creates a deterministic zoned reminder.
type CreateReminderInput struct {
	Owner           string `json:"-"`
	ScheduleID      string `json:"schedule_id,omitempty"`
	Title           string `json:"title"`
	LocalTime       string `json:"local_time,omitempty"` // RFC3339 or "YYYY-MM-DD HH:MM"
	RelativePhrase  string `json:"relative_phrase,omitempty"`
	IANAZone        string `json:"iana_zone,omitempty"`
	LeadMinutes     int    `json:"lead_minutes,omitempty"`
	RRule           string `json:"rrule,omitempty"` // "", "DAILY", "WEEKLY"
	Project         string `json:"project,omitempty"`
	SourceRef       string `json:"source_ref,omitempty"`
	ConfirmRelative bool   `json:"confirm_relative,omitempty"`
}

// CreateReminderResult returns either a date preview confirmation prompt or the persisted schedule.
type CreateReminderResult struct {
	NeedsPreviewConfirmation bool              `json:"needs_preview_confirmation"`
	Preview                  *DatePreview      `json:"preview,omitempty"`
	Schedule                 *ReminderSchedule `json:"schedule,omitempty"`
	ReplyText                string            `json:"reply_text"`
}

// ShiftReminderInput shifts an existing commitment atomically (cancelling its prior occurrence ID).
type ShiftReminderInput struct {
	Owner          string `json:"-"`
	ScheduleID     string `json:"schedule_id,omitempty"`
	TargetHint     string `json:"target_hint"`
	NewLocalTime   string `json:"new_local_time,omitempty"` // "2006-01-02 15:04" or "14:00" on same local day
	NewHourLocal   int    `json:"new_hour_local,omitempty"`
	NewMinuteLocal int    `json:"new_minute_local,omitempty"`
	HasHourMinute  bool   `json:"has_hour_minute,omitempty"`
	LeadMinutes    int    `json:"lead_minutes,omitempty"`
}

// ShiftReminderResult reports either a disambiguation question (P08-03) or atomic shift receipt (P08-02).
type ShiftReminderResult struct {
	Updated               bool               `json:"updated"`
	Ambiguous             bool               `json:"ambiguous"`
	ClarificationQuestion string             `json:"clarification_question,omitempty"`
	Candidates            []ReminderSchedule `json:"candidates,omitempty"`
	CancelledOccurrenceID string             `json:"cancelled_occurrence_id,omitempty"`
	Schedule              *ReminderSchedule  `json:"schedule,omitempty"`
	ReplyText             string             `json:"reply_text"`
}

// DeliveredReminder is a single idempotent reminder fire receipt.
type DeliveredReminder struct {
	CallRequested bool   `json:"call_requested"`
	IANAZone      string `json:"iana_zone"`
	Owner         string `json:"owner"`
	OccurrenceID  string `json:"occurrence_id"`
	ScheduleID    string `json:"schedule_id"`
	DeliveredUTC  int64  `json:"delivered_utc"`
	Channel       string `json:"channel"`
	MessageText   string `json:"message_text"`
}

// Phase8DrillReport records the deterministic exam shift and fake-clock delivery check.
type Phase8DrillReport struct {
	ScheduleID             string `json:"schedule_id"`
	OldOccurrenceCancelled string `json:"old_occurrence_cancelled"`
	NewOccurrenceID        string `json:"new_occurrence_id"`
	DeliveriesAfter1230    int    `json:"deliveries_after_1230"`
	DeliveriesAfter1330    int    `json:"deliveries_after_1330"`
	DeliveriesOnReplay     int    `json:"deliveries_on_replay"`
	ReplyText              string `json:"reply_text"`
}

// ReminderService manages timezone-aware reminders, atomic shifts, and deduplicated delivery.
type ReminderService struct {
	store *store.Store
}

// NewReminderService constructs a deterministic scheduler backed by st.
func NewReminderService(st *store.Store) *ReminderService {
	return &ReminderService{store: st}
}

// ResolveRelativeDate converts phrases like "kal 14:00" or "parso 09:30" into an explicit Asia/Kolkata date preview.
func ResolveRelativeDate(phrase string, nowUTC int64, zoneName string) (DatePreview, time.Time, error) {
	if strings.TrimSpace(zoneName) == "" {
		zoneName = DefaultOwnerZone
	}
	loc, err := time.LoadLocation(zoneName)
	if err != nil {
		return DatePreview{}, time.Time{}, err
	}
	base := time.UnixMilli(nowUTC).In(loc)
	low := strings.ToLower(strings.TrimSpace(phrase))

	dayOffset := 0
	switch {
	case strings.Contains(low, "kal") || strings.Contains(low, "tomorrow"):
		dayOffset = 1
	case strings.Contains(low, "parso") || strings.Contains(low, "day after"):
		dayOffset = 2
	case strings.Contains(low, "aaj") || strings.Contains(low, "today"):
		dayOffset = 0
	default:
		return DatePreview{}, time.Time{}, errors.New("unsupported relative date phrase")
	}

	hour, min := 9, 0
	for _, field := range strings.Fields(low) {
		if strings.Contains(field, ":") {
			if parsed, pErr := time.Parse("15:04", strings.Trim(field, ".,?!")); pErr == nil {
				hour, min = parsed.Hour(), parsed.Minute()
			}
		}
	}
	targetDay := base.AddDate(0, 0, dayOffset)
	resolved := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), hour, min, 0, 0, loc)
	dateISO := resolved.Format("2006-01-02")
	localDT := resolved.Format("2006-01-02 15:04")

	return DatePreview{
		RawPhrase:       phrase,
		ResolvedDateISO: dateISO,
		LocalDateTime:   localDT,
		IANAZone:        zoneName,
		PreviewQuestion: fmt.Sprintf("Resolved date: %s (%s, %s). Set reminder?", localDT, resolved.Weekday().String(), zoneName),
	}, resolved, nil
}

// CreateReminder persists a zoned reminder schedule after explicit relative-date preview confirmation.
func (s *ReminderService) CreateReminder(ctx context.Context, in CreateReminderInput) (CreateReminderResult, error) {
	in.Owner = strings.TrimSpace(in.Owner)
	in.Title = strings.TrimSpace(in.Title)
	if in.Owner == "" || in.Title == "" {
		return CreateReminderResult{}, ErrInvalidReminder
	}
	zone := strings.TrimSpace(in.IANAZone)
	if zone == "" {
		zone = DefaultOwnerZone
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return CreateReminderResult{}, fmt.Errorf("%w: invalid timezone %q", ErrInvalidReminder, zone)
	}
	lead := in.LeadMinutes
	if lead <= 0 {
		lead = 30
	}
	now := s.store.Clock().NowUnixMS()

	var eventLocal time.Time
	if strings.TrimSpace(in.RelativePhrase) != "" {
		preview, resolved, rErr := ResolveRelativeDate(in.RelativePhrase, now, zone)
		if rErr != nil {
			return CreateReminderResult{}, fmt.Errorf("%w: %v", ErrInvalidReminder, rErr)
		}
		if !in.ConfirmRelative {
			return CreateReminderResult{
				NeedsPreviewConfirmation: true,
				Preview:                  &preview,
				ReplyText:                preview.PreviewQuestion,
			}, nil
		}
		eventLocal = resolved
	} else {
		parsed, pErr := parseLocalOrRFC3339(in.LocalTime, loc)
		if pErr != nil {
			return CreateReminderResult{}, fmt.Errorf("%w: %v", ErrInvalidReminder, pErr)
		}
		eventLocal = parsed
	}

	schedID := strings.TrimSpace(in.ScheduleID)
	if schedID == "" {
		schedID = "REM-" + uuid.NewString()[:12]
	}
	occID := "OCC-" + uuid.NewString()[:12]
	eventUTC := eventLocal.UTC().UnixMilli()
	fireUTC := eventUTC - int64(lead)*60_000
	localStr := eventLocal.Format("2006-01-02 15:04")
	src := strings.TrimSpace(in.SourceRef)
	if src == "" {
		src = "owner:calendar"
	}

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return CreateReminderResult{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO occurrence_schedules(owner, schedule_id, title, local_time, iana_zone, rrule, next_occurrence_id, next_fire_utc, state, version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active', 1)`,
		in.Owner, schedID, in.Title, localStr, zone, strings.ToUpper(strings.TrimSpace(in.RRule)), occID, fireUTC,
	); err != nil {
		return CreateReminderResult{}, fmt.Errorf("insert schedule: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO reminder_meta(owner, schedule_id, event_time_utc, lead_minutes, project, notes, source_ref, updated_utc)
		 VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
		in.Owner, schedID, eventUTC, lead, strings.TrimSpace(in.Project), src, now,
	); err != nil {
		return CreateReminderResult{}, fmt.Errorf("insert reminder_meta: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return CreateReminderResult{}, err
	}

	sched := ReminderSchedule{
		Owner:            in.Owner,
		ScheduleID:       schedID,
		Title:            in.Title,
		LocalTime:        localStr,
		IANAZone:         zone,
		RRule:            strings.ToUpper(strings.TrimSpace(in.RRule)),
		NextOccurrenceID: occID,
		NextFireUTC:      fireUTC,
		EventTimeUTC:     eventUTC,
		LeadMinutes:      lead,
		Project:          strings.TrimSpace(in.Project),
		State:            "active",
		Version:          1,
		SourceRef:        src,
		UpdatedUTC:       now,
	}
	fireLocalStr := time.UnixMilli(fireUTC).In(loc).Format("15:04")
	return CreateReminderResult{
		Schedule:  &sched,
		ReplyText: fmt.Sprintf("%s %s (%s) par set hai. Reminder %s ko milega.", sched.Title, localStr, zone, fireLocalStr),
	}, nil
}

// ShiftReminder finds matching active schedules; asks clarification if ambiguous (P08-03),
// or atomically updates the event time and replaces the pending occurrence ID (P08-02).
func (s *ReminderService) ShiftReminder(ctx context.Context, in ShiftReminderInput) (ShiftReminderResult, error) {
	in.Owner = strings.TrimSpace(in.Owner)
	if in.Owner == "" {
		return ShiftReminderResult{}, ErrInvalidReminder
	}
	active, err := s.ListReminders(ctx, in.Owner, "active")
	if err != nil {
		return ShiftReminderResult{}, err
	}

	var matches []ReminderSchedule
	if strings.TrimSpace(in.ScheduleID) != "" {
		for _, item := range active {
			if item.ScheduleID == in.ScheduleID {
				matches = append(matches, item)
			}
		}
	} else {
		hint := strings.ToLower(strings.TrimSpace(in.TargetHint))
		if hint == "" || hint == "it" || hint == "event" || hint == "meeting" || hint == "reminder" {
			matches = append(matches, active...)
		} else {
			for _, item := range active {
				if strings.Contains(strings.ToLower(item.Title), hint) ||
					strings.Contains(strings.ToLower(item.Project), hint) {
					matches = append(matches, item)
				}
			}
		}
	}

	if len(matches) == 0 {
		return ShiftReminderResult{}, ErrReminderMissing
	}
	if len(matches) > 1 {
		var options []string
		for i, m := range matches {
			options = append(options, fmt.Sprintf("%d) %s (%s)", i+1, m.Title, m.LocalTime))
		}
		q := "Kaunsa reminder badalna hai? " + strings.Join(options, " · ")
		return ShiftReminderResult{
			Updated:               false,
			Ambiguous:             true,
			ClarificationQuestion: q,
			Candidates:            matches,
			ReplyText:             q,
		}, nil
	}

	target := matches[0]
	loc, err := time.LoadLocation(target.IANAZone)
	if err != nil {
		loc = time.UTC
	}

	var newEventLocal time.Time
	if strings.TrimSpace(in.NewLocalTime) != "" {
		parsed, pErr := parseLocalOrRFC3339(in.NewLocalTime, loc)
		if pErr != nil {
			// Also support "14:00" shifting hour/minute on the existing scheduled day.
			hhmm, hmErr := time.Parse("15:04", strings.TrimSpace(in.NewLocalTime))
			if hmErr != nil {
				return ShiftReminderResult{}, fmt.Errorf("%w: %v", ErrInvalidReminder, pErr)
			}
			curLocal := time.UnixMilli(target.EventTimeUTC).In(loc)
			newEventLocal = time.Date(curLocal.Year(), curLocal.Month(), curLocal.Day(), hhmm.Hour(), hhmm.Minute(), 0, 0, loc)
		} else {
			newEventLocal = parsed
		}
	} else if in.HasHourMinute || in.NewHourLocal > 0 {
		curLocal := time.UnixMilli(target.EventTimeUTC).In(loc)
		newEventLocal = time.Date(curLocal.Year(), curLocal.Month(), curLocal.Day(), in.NewHourLocal, in.NewMinuteLocal, 0, 0, loc)
	} else {
		return ShiftReminderResult{}, fmt.Errorf("%w: new time required", ErrInvalidReminder)
	}

	lead := target.LeadMinutes
	if in.LeadMinutes > 0 {
		lead = in.LeadMinutes
	}
	now := s.store.Clock().NowUnixMS()
	newEventUTC := newEventLocal.UTC().UnixMilli()
	newFireUTC := newEventUTC - int64(lead)*60_000
	newLocalStr := newEventLocal.Format("2006-01-02 15:04")
	oldOccID := target.NextOccurrenceID
	newOccID := "OCC-" + uuid.NewString()[:12]
	newVer := target.Version + 1

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return ShiftReminderResult{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(
		ctx,
		`UPDATE occurrence_schedules
		 SET local_time = ?, next_occurrence_id = ?, next_fire_utc = ?, version = ?
		 WHERE owner = ? AND schedule_id = ? AND version = ? AND state = 'active'`,
		newLocalStr, newOccID, newFireUTC, newVer, target.Owner, target.ScheduleID, target.Version,
	)
	if err != nil {
		return ShiftReminderResult{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ShiftReminderResult{}, ErrReminderMissing
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE reminder_meta SET event_time_utc = ?, lead_minutes = ?, updated_utc = ? WHERE owner = ? AND schedule_id = ?`,
		newEventUTC, lead, now, target.Owner, target.ScheduleID,
	); err != nil {
		return ShiftReminderResult{}, err
	}

	payload, _ := json.Marshal(map[string]any{
		"schedule_id":             target.ScheduleID,
		"cancelled_occurrence_id": oldOccID,
		"next_occurrence_id":      newOccID,
		"next_fire_utc":           newFireUTC,
		"local_time":              newLocalStr,
	})
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO sync_events(owner, kind, entity_id, thread_id, payload_json, created_utc)
		 VALUES (?, 'reminder.shifted', ?, '', ?, ?)`,
		target.Owner, target.ScheduleID, string(payload), now,
	); err != nil {
		return ShiftReminderResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return ShiftReminderResult{}, err
	}

	target.LocalTime = newLocalStr
	target.NextOccurrenceID = newOccID
	target.NextFireUTC = newFireUTC
	target.EventTimeUTC = newEventUTC
	target.LeadMinutes = lead
	target.Version = newVer
	target.UpdatedUTC = now

	newFireClock := time.UnixMilli(newFireUTC).In(loc).Format("15:04")
	newEventClock := newEventLocal.Format("15:04")
	reply := fmt.Sprintf("%s ab %s (%s) hai. Purana reminder cancel karke %s ka set kar diya.", target.Title, newEventClock, target.IANAZone, newFireClock)
	return ShiftReminderResult{
		Updated:               true,
		CancelledOccurrenceID: oldOccID,
		Schedule:              &target,
		ReplyText:             reply,
	}, nil
}

// ProcessDueReminders fires overdue active occurrences idempotently using occurrence_id deduplication.
func (s *ReminderService) ProcessDueReminders(ctx context.Context, owner string) ([]DeliveredReminder, error) {
	now := s.store.Clock().NowUnixMS()
	rows, err := s.store.Reader().QueryContext(
		ctx,
		`SELECT o.owner, o.schedule_id, o.title, o.local_time, o.iana_zone, o.rrule, o.next_occurrence_id, o.next_fire_utc,
		        rm.event_time_utc, rm.lead_minutes, rm.project, o.state, o.version, rm.source_ref, rm.updated_utc
		 FROM occurrence_schedules o
		 JOIN reminder_meta rm ON rm.owner = o.owner AND rm.schedule_id = o.schedule_id
		 WHERE o.owner = ? AND o.state = 'active' AND o.next_fire_utc <= ?
		 ORDER BY o.next_fire_utc ASC`,
		owner, now,
	)
	if err != nil {
		return nil, err
	}
	var due []ReminderSchedule
	for rows.Next() {
		var r ReminderSchedule
		if err := rows.Scan(
			&r.Owner, &r.ScheduleID, &r.Title, &r.LocalTime, &r.IANAZone, &r.RRule,
			&r.NextOccurrenceID, &r.NextFireUTC, &r.EventTimeUTC, &r.LeadMinutes,
			&r.Project, &r.State, &r.Version, &r.SourceRef, &r.UpdatedUTC,
		); err == nil {
			due = append(due, r)
		}
	}
	_ = rows.Close()

	var delivered []DeliveredReminder
	for _, item := range due {
		loc, lErr := time.LoadLocation(item.IANAZone)
		if lErr != nil {
			loc = time.UTC
		}
		evClock := time.UnixMilli(item.EventTimeUTC).In(loc).Format("15:04")
		msg := fmt.Sprintf("Reminder: %s at %s (%s)", item.Title, evClock, item.IANAZone)

		tx, err := s.store.Writer().BeginTx(ctx, nil)
		if err != nil {
			return delivered, err
		}
		ins, err := tx.ExecContext(
			ctx,
			`INSERT OR IGNORE INTO reminder_deliveries(owner, occurrence_id, schedule_id, delivered_utc, channel, message_text)
			 VALUES (?, ?, ?, ?, 'notification', ?)`,
			item.Owner, item.NextOccurrenceID, item.ScheduleID, now, msg,
		)
		if err != nil {
			_ = tx.Rollback()
			return delivered, err
		}
		affected, _ := ins.RowsAffected()
		if affected == 0 {
			_ = tx.Rollback()
			continue
		}

		if item.RRule == "DAILY" || item.RRule == "WEEKLY" {
			days := 1
			if item.RRule == "WEEKLY" {
				days = 7
			}
			nextEvLocal := time.UnixMilli(item.EventTimeUTC).In(loc).AddDate(0, 0, days)
			nextEvUTC := nextEvLocal.UTC().UnixMilli()
			nextFireUTC := nextEvUTC - int64(item.LeadMinutes)*60_000
			nextOcc := "OCC-" + uuid.NewString()[:12]
			_, err = tx.ExecContext(
				ctx,
				`UPDATE occurrence_schedules SET local_time = ?, next_occurrence_id = ?, next_fire_utc = ?, version = version + 1
				 WHERE owner = ? AND schedule_id = ?`,
				nextEvLocal.Format("2006-01-02 15:04"), nextOcc, nextFireUTC, item.Owner, item.ScheduleID,
			)
			if err == nil {
				_, err = tx.ExecContext(
					ctx,
					`UPDATE reminder_meta SET event_time_utc = ?, updated_utc = ? WHERE owner = ? AND schedule_id = ?`,
					nextEvUTC, now, item.Owner, item.ScheduleID,
				)
			}
		} else {
			_, err = tx.ExecContext(
				ctx,
				`UPDATE occurrence_schedules SET state = 'completed', version = version + 1 WHERE owner = ? AND schedule_id = ?`,
				item.Owner, item.ScheduleID,
			)
		}
		if err != nil {
			_ = tx.Rollback()
			return delivered, err
		}
		if err := tx.Commit(); err != nil {
			return delivered, err
		}
		delivered = append(delivered, DeliveredReminder{
			CallRequested: item.SourceRef == "voice:reminder",
			IANAZone:      item.IANAZone,
			Owner:         item.Owner,
			OccurrenceID:  item.NextOccurrenceID,
			ScheduleID:    item.ScheduleID,
			DeliveredUTC:  now,
			Channel:       "notification",
			MessageText:   msg,
		})
	}
	return delivered, nil
}

// ListReminders returns owner schedules filtered cleanly by optional state ("active", "completed", or "").
func (s *ReminderService) ListReminders(ctx context.Context, owner, stateFilter string) ([]ReminderSchedule, error) {
	query := `SELECT o.owner, o.schedule_id, o.title, o.local_time, o.iana_zone, o.rrule, o.next_occurrence_id, o.next_fire_utc,
	                 rm.event_time_utc, rm.lead_minutes, rm.project, o.state, o.version, rm.source_ref, rm.updated_utc
	          FROM occurrence_schedules o
	          JOIN reminder_meta rm ON rm.owner = o.owner AND rm.schedule_id = o.schedule_id
	          WHERE o.owner = ?`
	args := []any{owner}
	if strings.TrimSpace(stateFilter) != "" {
		query += ` AND o.state = ?`
		args = append(args, stateFilter)
	}
	query += ` ORDER BY o.next_fire_utc ASC`

	rows, err := s.store.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReminderSchedule
	for rows.Next() {
		var r ReminderSchedule
		if err := rows.Scan(
			&r.Owner, &r.ScheduleID, &r.Title, &r.LocalTime, &r.IANAZone, &r.RRule,
			&r.NextOccurrenceID, &r.NextFireUTC, &r.EventTimeUTC, &r.LeadMinutes,
			&r.Project, &r.State, &r.Version, &r.SourceRef, &r.UpdatedUTC,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RunPhase8Drill executes the reproducible exam shift drill from phase8.md under FakeClock.
func RunPhase8Drill(ctx context.Context, st *store.Store, clk *clock.FakeClock, owner string) (Phase8DrillReport, error) {
	if err := st.EnsureOwner(ctx, owner, "Drill Owner"); err != nil {
		return Phase8DrillReport{}, err
	}
	loc, _ := time.LoadLocation(DefaultOwnerZone)
	clk.SetUnixMS(time.Date(2026, 12, 25, 11, 0, 0, 0, loc).UTC().UnixMilli())

	svc := NewReminderService(st)
	created, err := svc.CreateReminder(ctx, CreateReminderInput{
		Owner:       owner,
		Title:       "Exam",
		LocalTime:   "2026-12-25 13:00",
		IANAZone:    DefaultOwnerZone,
		LeadMinutes: 30,
	})
	if err != nil {
		return Phase8DrillReport{}, err
	}

	shifted, err := svc.ShiftReminder(ctx, ShiftReminderInput{
		Owner:          owner,
		TargetHint:     "Exam",
		NewHourLocal:   14,
		NewMinuteLocal: 0,
		HasHourMinute:  true,
	})
	if err != nil {
		return Phase8DrillReport{}, err
	}

	// Step past 12:30 IST -> must deliver 0 times because 12:30 occurrence was cancelled.
	clk.SetUnixMS(time.Date(2026, 12, 25, 12, 35, 0, 0, loc).UTC().UnixMilli())
	after1230, err := svc.ProcessDueReminders(ctx, owner)
	if err != nil {
		return Phase8DrillReport{}, err
	}

	// Step past 13:30 IST -> must deliver exactly 1 time.
	clk.SetUnixMS(time.Date(2026, 12, 25, 13, 35, 0, 0, loc).UTC().UnixMilli())
	after1330, err := svc.ProcessDueReminders(ctx, owner)
	if err != nil {
		return Phase8DrillReport{}, err
	}

	// Replay after simulated restart -> 0 duplicates.
	replay, err := svc.ProcessDueReminders(ctx, owner)
	if err != nil {
		return Phase8DrillReport{}, err
	}

	return Phase8DrillReport{
		ScheduleID:             created.Schedule.ScheduleID,
		OldOccurrenceCancelled: shifted.CancelledOccurrenceID,
		NewOccurrenceID:        shifted.Schedule.NextOccurrenceID,
		DeliveriesAfter1230:    len(after1230),
		DeliveriesAfter1330:    len(after1330),
		DeliveriesOnReplay:     len(replay),
		ReplyText:              shifted.ReplyText,
	}, nil
}

func parseLocalOrRFC3339(raw string, loc *time.Location) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, errors.New("empty timestamp")
	}
	if ts, err := time.Parse(time.RFC3339, raw); err == nil {
		return ts.In(loc), nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 3:04 PM"} {
		if ts, err := time.ParseInLocation(layout, raw, loc); err == nil {
			return ts, nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported time format %q", raw)
}
