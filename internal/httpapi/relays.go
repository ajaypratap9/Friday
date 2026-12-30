package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/calls"
	"github.com/ajay/friday/internal/chat"
	"github.com/ajay/friday/internal/memory"
	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
)

// RelayMission tracks a human-like cross-party call/question between Admin and Teammates.
type RelayMission struct {
	MissionID         string `json:"mission_id"`
	RequesterOwner    string `json:"requester_owner"`
	RequesterName     string `json:"requester_name"`
	RequesterThreadID string `json:"requester_thread_id"`
	TargetOwner       string `json:"target_owner"`
	TargetName        string `json:"target_name"`
	QuestionText      string `json:"question_text"`
	CallID            string `json:"call_id"`
	State             string `json:"state"`
	AnswerText        string `json:"answer_text,omitempty"`
	TeammateNote      string `json:"teammate_note,omitempty"`
	Transcript        string `json:"transcript,omitempty"`
	ReportBackCall    bool   `json:"report_back_call"`
	CreatedUTC        int64  `json:"created_utc"`
	UpdatedUTC        int64  `json:"updated_utc"`
}

// CallTranscriptRecord captures a saved voice call log and summary scoped per user.
type CallTranscriptRecord struct {
	CallLogID   string `json:"call_log_id"`
	Owner       string `json:"owner"`
	CallID      string `json:"call_id"`
	Role        string `json:"role"`
	PartnerName string `json:"partner_name"`
	Transcript  string `json:"transcript"`
	Summary     string `json:"summary"`
	StartedUTC  int64  `json:"started_utc"`
	EndedUTC    int64  `json:"ended_utc"`
}

// UserBehaviorProfile captures FRIDAY's continuously evolving understanding of each user.
type UserBehaviorProfile struct {
	Owner            string   `json:"owner"`
	DisplayName      string   `json:"display_name"`
	Traits           []string `json:"traits"`
	RecentNotes      string   `json:"recent_notes"`
	InteractionCount int64    `json:"interaction_count"`
	UpdatedUTC       int64    `json:"updated_utc"`
}

type accountTarget struct {
	Owner       string
	Username    string
	DisplayName string
	Role        string
}

func (s *Server) displayNameForOwner(owner string) string {
	for _, acc := range s.accounts {
		if strings.EqualFold(acc.Owner, owner) {
			if strings.TrimSpace(acc.DisplayName) != "" {
				return acc.DisplayName
			}
			return acc.Username
		}
	}
	if strings.HasPrefix(owner, "team:") {
		return strings.TrimPrefix(owner, "team:")
	}
	return owner
}

// ResolveRelayTargets finds explicit target account(s) (named teammate, "all teammates", or Admin for teammate callers).
func (s *Server) ResolveRelayTargets(callerOwner, callerRole, prompt string) []accountTarget {
	low := strings.ToLower(strings.TrimSpace(prompt))
	if low == "" {
		return nil
	}
	if callerRole != "admin" {
		// Teammates can relay a direct question strictly to Admin only.
		if containsAny(low, "ajay", "sir", "boss", "admin") {
			for _, acc := range s.accounts {
				r := acc.Role
				if r == "" {
					r = "admin"
				}
				if r == "admin" && acc.Owner != callerOwner {
					name := strings.TrimSpace(acc.DisplayName)
					if name == "" {
						name = acc.Username
					}
					return []accountTarget{{Owner: acc.Owner, Username: acc.Username, DisplayName: name, Role: "admin"}}
				}
			}
		}
		return nil
	}

	// Admin plural broadcast ("teammates se pucho", "dono se pucho", "sabhi se")
	if containsAny(low, "teammates", "sabhi team", "sab team", "dono se", "all team", "both team") {
		var all []accountTarget
		seen := map[string]bool{}
		for _, acc := range s.accounts {
			if acc.Role == "teammate" && acc.Owner != callerOwner && !seen[acc.Owner] {
				seen[acc.Owner] = true
				name := strings.TrimSpace(acc.DisplayName)
				if name == "" {
					name = acc.Username
				}
				all = append(all, accountTarget{Owner: acc.Owner, Username: acc.Username, DisplayName: name, Role: "teammate"})
			}
		}
		if len(all) > 0 {
			return all
		}
	}

	// Specific teammate(s) mentioned by username or name
	var out []accountTarget
	seen := map[string]bool{}
	for _, acc := range s.accounts {
		if acc.Owner == "" || acc.Owner == callerOwner || seen[acc.Owner] {
			continue
		}
		u := strings.ToLower(strings.TrimSpace(acc.Username))
		d := strings.ToLower(strings.TrimSpace(acc.DisplayName))
		first := ""
		if fields := strings.Fields(d); len(fields) > 0 && len(fields[0]) >= 3 {
			first = fields[0]
		}
		if (u != "" && strings.Contains(low, u)) ||
			(d != "" && strings.Contains(low, d)) ||
			(first != "" && strings.Contains(low, first)) {
			seen[acc.Owner] = true
			name := strings.TrimSpace(acc.DisplayName)
			if name == "" {
				name = acc.Username
			}
			role := acc.Role
			if role == "" {
				role = "teammate"
			}
			out = append(out, accountTarget{Owner: acc.Owner, Username: acc.Username, DisplayName: name, Role: role})
		}
	}
	return out
}

// CreateRelayMission persists a human relay mission and rings the recipient's devices cleanly.
func (s *Server) CreateRelayMission(
	ctx context.Context,
	requesterOwner, requesterThreadID string,
	target accountTarget,
	questionText string,
	reportBackCall bool,
) (RelayMission, calls.CallRecord, error) {
	now := s.store.Clock().NowUnixMS()
	reqName := s.displayNameForOwner(requesterOwner)
	if strings.TrimSpace(requesterThreadID) == "" {
		requesterThreadID = "thread-proactive"
	}
	q := strings.TrimSpace(questionText)
	if q == "" {
		q = "Check in and see if there is an update for " + reqName
	}
	shortReason := q
	if len(shortReason) > 110 {
		shortReason = shortReason[:110] + "..."
	}
	m := RelayMission{
		MissionID:         "REL-" + uuid.NewString()[:10],
		RequesterOwner:    requesterOwner,
		RequesterName:     reqName,
		RequesterThreadID: requesterThreadID,
		TargetOwner:       target.Owner,
		TargetName:        target.DisplayName,
		QuestionText:      q,
		CallID:            "",
		State:             "pending",
		ReportBackCall:    reportBackCall,
		CreatedUTC:        now,
		UpdatedUTC:        now,
	}
	rb := 0
	if reportBackCall {
		rb = 1
	}
	inv, err := s.calls.CreateInviteWith(ctx, calls.CreateInviteInput{
		Owner:          target.Owner,
		Reason:         fmt.Sprintf("%s asking: %s", reqName, shortReason),
		RequestedMedia: "audio",
		TTLSeconds:     90,
		VerifiedFacts:  q,
		NextAction:     "Pick Up to talk to FRIDAY",
	}, func(tx *sql.Tx, id string) error {
		m.CallID = id
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO relay_missions(mission_id, requester_owner, requester_name, requester_thread_id, target_owner, target_name, question_text, call_id, state, report_back_call, created_utc, updated_utc)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?)`,
			m.MissionID, m.RequesterOwner, m.RequesterName, m.RequesterThreadID,
			m.TargetOwner, m.TargetName, m.QuestionText, m.CallID, rb, m.CreatedUTC, m.UpdatedUTC,
		)
		return err
	})
	if err != nil {
		return RelayMission{}, calls.CallRecord{}, err
	}
	return m, inv, nil
}

// ResolveRelayMissionForCall loads an active outbound call mission when the recipient picks up.
func (s *Server) ResolveRelayMissionForCall(ctx context.Context, callID, targetOwner string) *RelayMission {
	var m RelayMission
	var rb int
	var row *sql.Row
	if strings.TrimSpace(callID) != "" {
		row = s.store.Reader().QueryRowContext(
			ctx,
			`SELECT mission_id, requester_owner, requester_name, requester_thread_id, target_owner, target_name,
			        question_text, call_id, state, answer_text, teammate_note, transcript, report_back_call, created_utc, updated_utc
			 FROM relay_missions WHERE call_id = ? AND target_owner = ? AND state IN ('pending','ringing','in_call')
			 ORDER BY created_utc DESC LIMIT 1`,
			callID, targetOwner,
		)
	} else {
		row = s.store.Reader().QueryRowContext(
			ctx,
			`SELECT mission_id, requester_owner, requester_name, requester_thread_id, target_owner, target_name,
			        question_text, call_id, state, answer_text, teammate_note, transcript, report_back_call, created_utc, updated_utc
			 FROM relay_missions WHERE target_owner = ? AND state = 'in_call'
			 ORDER BY created_utc DESC LIMIT 1`,
			targetOwner,
		)
	}
	if err := row.Scan(
		&m.MissionID, &m.RequesterOwner, &m.RequesterName, &m.RequesterThreadID,
		&m.TargetOwner, &m.TargetName, &m.QuestionText, &m.CallID, &m.State,
		&m.AnswerText, &m.TeammateNote, &m.Transcript, &rb, &m.CreatedUTC, &m.UpdatedUTC,
	); err != nil {
		return nil
	}
	m.ReportBackCall = rb == 1
	now := s.store.Clock().NowUnixMS()
	res, err := s.store.Writer().ExecContext(ctx, `UPDATE relay_missions SET state = 'in_call', updated_utc = ? WHERE mission_id = ? AND state IN ('pending','ringing','in_call') AND EXISTS(SELECT 1 FROM calls c WHERE c.owner=relay_missions.target_owner AND c.call_id=relay_missions.call_id AND c.state='claimed')`, now, m.MissionID)
	if err != nil {
		return nil
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	m.State = "in_call"
	return &m
}

// CompleteRelayMission stores the spoken answer, delivers it straight to the requester's chat (and optionally calls back),
// and persists the outcome into SQLite memory + Cognee graph.
func (s *Server) CompleteRelayMission(
	ctx context.Context,
	missionID, answerText, teammateNote, transcript string,
	triggerCallback bool,
) (RelayMission, error) {
	var m RelayMission
	var rb int
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT mission_id, requester_owner, requester_name, requester_thread_id, target_owner, target_name,
		        question_text, call_id, state, answer_text, teammate_note, transcript, report_back_call, created_utc, updated_utc
		 FROM relay_missions WHERE mission_id = ?`,
		missionID,
	).Scan(
		&m.MissionID, &m.RequesterOwner, &m.RequesterName, &m.RequesterThreadID,
		&m.TargetOwner, &m.TargetName, &m.QuestionText, &m.CallID, &m.State,
		&m.AnswerText, &m.TeammateNote, &m.Transcript, &rb, &m.CreatedUTC, &m.UpdatedUTC,
	)
	if err != nil {
		return RelayMission{}, err
	}
	m.ReportBackCall = rb == 1
	if m.State == "completed" {
		return m, nil
	}

	now := s.store.Clock().NowUnixMS()
	ans := strings.TrimSpace(answerText)
	note := strings.TrimSpace(teammateNote)
	tx := strings.TrimSpace(transcript)
	if ans == "" {
		ans = "Call completed; check transcript summary."
	}

	res, uErr := s.store.Writer().ExecContext(
		ctx,
		`UPDATE relay_missions
		 SET state = 'completed', answer_text = ?, teammate_note = ?, transcript = ?, updated_utc = ?
		 WHERE mission_id = ? AND state != 'completed'`,
		ans, note, tx, now, missionID,
	)
	if uErr != nil {
		return RelayMission{}, uErr
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return m, nil
	}
	m.State = "completed"
	m.AnswerText = ans
	m.TeammateNote = note
	m.Transcript = tx
	m.UpdatedUTC = now

	var report strings.Builder
	report.WriteString(fmt.Sprintf("**%s ne call par bataya:**\n- **Question:** %s\n- **Answer:** %s", m.TargetName, m.QuestionText, ans))
	if note != "" {
		report.WriteString("\n- **Message for you:** " + note)
	}
	reportBody := report.String()

	shouldCallRequester := m.ReportBackCall || triggerCallback
	if shouldCallRequester {
		_ = s.InitiateProactiveOutreach(ctx, m.RequesterOwner, m.RequesterThreadID, reportBody, true, fmt.Sprintf("%s replied: %s", m.TargetName, ans))
	} else {
		_, _ = s.chatSvc.PostMessage(ctx, chat.PostMessageInput{
			Owner:        m.RequesterOwner,
			SenderDevice: "friday-ai (relay)",
			ThreadID:     m.RequesterThreadID,
			ThreadTitle:  "FRIDAY Update",
			ClientID:     "relay-" + uuid.NewString()[:8],
			Body:         reportBody,
		})
	}

	// Store durable fact in SQLite + Cognee cleanly scoped
	fact := fmt.Sprintf("Call with %s regarding '%s': %s", m.TargetName, m.QuestionText, ans)
	if note != "" {
		fact += " | Note for " + m.RequesterName + ": " + note
	}
	_, _ = s.memory.Write(ctx, memory.WriteInput{
		Owner:       m.TargetOwner,
		RecordType:  memory.TypeEpisode,
		Project:     "calls",
		Sensitivity: policy.DataShared,
		ContentText: fact,
		SourceRef:   "relay:" + m.MissionID,
	})
	if m.RequesterOwner != m.TargetOwner {
		_, _ = s.memory.Write(ctx, memory.WriteInput{
			Owner:       m.RequesterOwner,
			RecordType:  memory.TypeEpisode,
			Project:     "team-relays",
			Sensitivity: policy.DataShared,
			ContentText: fact,
			SourceRef:   "relay:" + m.MissionID,
		})
	}
	s.cognee.IngestAsync(m.TargetOwner, "Relay Call with "+m.TargetName, fact, true)
	return m, nil
}

// FinalizeLiveCallSession runs after any voice call closes: saves the full transcript, auto-completes pending relay missions,
// extracts behavioral traits + personal facts + reminders into SQLite & Cognee.
func (s *Server) FinalizeLiveCallSession(
	owner, role, callID string,
	activeMission *RelayMission,
	partnerName, transcript string,
	startedUTC int64,
) {
	tx := strings.TrimSpace(transcript)
	if tx == "" && activeMission == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	endedUTC := s.store.Clock().NowUnixMS()
	if strings.TrimSpace(partnerName) == "" {
		partnerName = s.displayNameForOwner(owner)
	}

	if tx == "" && activeMission != nil {
		var currentState string
		_ = s.store.Reader().QueryRowContext(ctx, `SELECT state FROM relay_missions WHERE mission_id = ?`, activeMission.MissionID).Scan(&currentState)
		if currentState != "" && currentState != "completed" {
			_, _ = s.CompleteRelayMission(
				ctx,
				activeMission.MissionID,
				fmt.Sprintf("%s ne call uthaya tha, lekin clear answer aane se pehle hi call disconnect ho gayi.", partnerName),
				"",
				"",
				false,
			)
		}
		return
	}

	summary := tx
	if len(summary) > 480 {
		summary = summary[:480] + "..."
	}
	var currentMissionState string
	if activeMission != nil {
		_ = s.store.Reader().QueryRowContext(ctx, `SELECT state FROM relay_missions WHERE mission_id = ?`, activeMission.MissionID).Scan(&currentMissionState)
	}

	if activeMission != nil && currentMissionState != "" && currentMissionState != "completed" {
		ans := summary
		note := ""
		cb := false
		if s.isLiveModelMode() {
			exPrompt := fmt.Sprintf(
				"FRIDAY called %s to ask on behalf of %s: %q.\nReturn ONLY JSON: {\"summary\":\"2 sentence call summary\",\"answer\":\"exact concise spoken answer from %s\",\"note\":\"optional extra personal message for %s or empty\",\"callback\":true|false}\nTranscript:\n%s",
				activeMission.TargetName, activeMission.RequesterName, activeMission.QuestionText,
				activeMission.TargetName, activeMission.RequesterName, tx,
			)
			exRes := s.router.Route(ctx, policy.RawModelRequest{
				RequestID: "relsum-" + uuid.NewString()[:8], Owner: owner, Purpose: policy.PurposeClassification,
				Modality: policy.ModalityText, Sensitivity: policy.DataShared, ProviderGrant: true, Prompt: exPrompt,
			})
			raw := cleanJSONFence(exRes.VisibleText)
			var parsed struct {
				Summary  string `json:"summary"`
				Answer   string `json:"answer"`
				Note     string `json:"note"`
				Callback bool   `json:"callback"`
			}
			if json.Unmarshal([]byte(raw), &parsed) == nil {
				if strings.TrimSpace(parsed.Summary) != "" {
					summary = strings.TrimSpace(parsed.Summary)
				}
				if strings.TrimSpace(parsed.Answer) != "" {
					ans = strings.TrimSpace(parsed.Answer)
				}
				note = strings.TrimSpace(parsed.Note)
				cb = parsed.Callback
			}
		}
		_, _ = s.CompleteRelayMission(ctx, activeMission.MissionID, ans, note, tx, cb)
	} else if s.isLiveModelMode() {
		sumPrompt := "Summarize this voice call conversation cleanly in 2-3 concise sentences mentioning exact answers, ratings/feedback, promises, or requests:\n\n" + tx
		res := s.router.Route(ctx, policy.RawModelRequest{
			RequestID: "callsum-" + uuid.NewString()[:8], Owner: owner, Purpose: policy.PurposeSimpleQA,
			Modality: policy.ModalityText, Sensitivity: policy.DataShared, ProviderGrant: true, Prompt: sumPrompt,
		})
		if res.ErrorCode == "" && strings.TrimSpace(res.VisibleText) != "" {
			summary = strings.TrimSpace(res.VisibleText)
		}
	}

	logID := "CLG-" + uuid.NewString()[:10]
	_, _ = s.store.Writer().ExecContext(
		ctx,
		`INSERT INTO call_transcripts(call_log_id, owner, call_id, role, partner_name, transcript, summary, started_utc, ended_utc)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		logID, owner, callID, role, partnerName, tx, summary, startedUTC, endedUTC,
	)

	s.analyzeAndPersistBehaviorAndCognee(ctx, owner, role, "Voice Call ("+partnerName+")", summary+"\nTranscript:\n"+tx)
}

func cleanJSONFence(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	return strings.TrimSpace(s)
}

// ScheduleCallReminder creates a zoned reminder that proactively rings the owner's phone right at the requested time.
func (s *Server) ScheduleCallReminder(ctx context.Context, owner, whenPhrase, topic string) (tasks.CreateReminderResult, error) {
	cleanTopic := strings.TrimSpace(topic)
	if cleanTopic == "" {
		cleanTopic = "Scheduled FRIDAY reminder"
	}
	phrase := strings.TrimSpace(whenPhrase)
	in := tasks.CreateReminderInput{
		Owner:           owner,
		Title:           cleanTopic,
		LeadMinutes:     1,
		SourceRef:       "voice:reminder",
		ConfirmRelative: true,
	}
	if _, _, rErr := tasks.ResolveRelativeDate(phrase, s.store.Clock().NowUnixMS(), tasks.DefaultOwnerZone); rErr == nil {
		in.RelativePhrase = phrase
	} else {
		in.LocalTime = phrase
	}
	res, err := s.reminders.CreateReminder(ctx, in)
	if err == nil {
		s.cognee.IngestAsync(owner, "Reminder Scheduled", fmt.Sprintf("%s at %s", cleanTopic, phrase), true)
	}
	return res, err
}

func (s *Server) analyzeAndPersistBehaviorAndCognee(ctx context.Context, owner, role, sourceLabel, content string) {
	txt := strings.TrimSpace(content)
	if txt == "" {
		return
	}
	display := s.displayNameForOwner(owner)
	s.cognee.IngestAsync(owner, sourceLabel+" - "+display, txt, true)

	// Load existing profile
	var traitsJSON, recentNotes string
	var count int64
	_ = s.store.Reader().QueryRowContext(
		ctx,
		`SELECT traits_json, recent_notes, interaction_count FROM user_behavior_profiles WHERE owner = ?`,
		owner,
	).Scan(&traitsJSON, &recentNotes, &count)
	var traits []string
	_ = json.Unmarshal([]byte(traitsJSON), &traits)

	if s.isLiveModelMode() {
		p := fmt.Sprintf(
			"Analyze this interaction for %s (%s) from %s.\nExisting known traits: %s\nExisting recent notes: %s\n"+
				"Return ONLY JSON: {\"new_trait\":\"short behavioral/personality/preference/feedback insight or empty\",\"summary_note\":\"concise factual note worth remembering or empty\"}\nInteraction:\n%s",
			display, role, sourceLabel, strings.Join(traits, "; "), recentNotes, txt,
		)
		res := s.router.Route(ctx, policy.RawModelRequest{
			RequestID: "beh-" + uuid.NewString()[:8], Owner: owner, Purpose: policy.PurposeClassification,
			Modality: policy.ModalityText, Sensitivity: policy.DataShared, ProviderGrant: true, Prompt: p,
		})
		if res.ErrorCode == "" {
			var parsed struct {
				NewTrait    string `json:"new_trait"`
				SummaryNote string `json:"summary_note"`
			}
			if json.Unmarshal([]byte(cleanJSONFence(res.VisibleText)), &parsed) == nil {
				nt := strings.TrimSpace(parsed.NewTrait)
				if nt != "" {
					seen := false
					for _, ex := range traits {
						if strings.EqualFold(ex, nt) {
							seen = true
							break
						}
					}
					if !seen {
						traits = append(traits, nt)
						if len(traits) > 15 {
							traits = traits[len(traits)-15:]
						}
					}
				}
				if sn := strings.TrimSpace(parsed.SummaryNote); sn != "" {
					recentNotes = sn
					_, _ = s.memory.Write(ctx, memory.WriteInput{
						Owner:       owner,
						RecordType:  memory.TypeFact,
						Project:     "profile",
						Sensitivity: policy.DataShared,
						ContentText: fmt.Sprintf("[%s] %s", display, sn),
						SourceRef:   sourceLabel,
					})
				}
			}
		}
	}

	tb, _ := json.Marshal(traits)
	now := s.store.Clock().NowUnixMS()
	_, _ = s.store.Writer().ExecContext(
		ctx,
		`INSERT INTO user_behavior_profiles(owner, display_name, traits_json, recent_notes, interaction_count, updated_utc)
		 VALUES (?, ?, ?, ?, 1, ?)
		 ON CONFLICT(owner) DO UPDATE SET
		   display_name = excluded.display_name,
		   traits_json = excluded.traits_json,
		   recent_notes = CASE WHEN excluded.recent_notes != '' THEN excluded.recent_notes ELSE user_behavior_profiles.recent_notes END,
		   interaction_count = user_behavior_profiles.interaction_count + 1,
		   updated_utc = excluded.updated_utc`,
		owner, display, string(tb), recentNotes, now,
	)
}

// BuildHumanContextForUser assembles rich per-user (or workspace-wide for Admin) Cognee, call, relay, and behavior memory.
func (s *Server) BuildHumanContextForUser(ctx context.Context, owner, role, query string) []policy.ContextItem {
	return s.buildHumanContext(ctx, ctx, owner, role, query)
}

// A separate graph deadline leaves time for on-disk memory when the sidecar is slow.
func (s *Server) buildHumanContext(ctx, graphCtx context.Context, owner, role, query string) []policy.ContextItem {
	var items []policy.ContextItem
	seen := map[string]bool{}
	add := func(kind, text, ref string) {
		t := strings.TrimSpace(text)
		if t == "" || seen[t] {
			return
		}
		seen[t] = true
		items = append(items, policy.ContextItem{
			Kind:      kind,
			DataClass: policy.DataShared,
			Text:      t,
			SourceRef: ref,
		})
	}

	// 1. Cognee knowledge graph recall (Admin searches self + friday_admin_all; teammate searches ONLY own dataset!)
	for _, hit := range s.cognee.Search(graphCtx, owner, role, query, 5) {
		add("cognee_memory", hit, "cognee")
	}

	// 2. Per-user behavioral profiles (teammates strictly see own; Admin sees self + teammates!)
	var profRows *sql.Rows
	var err error
	if role == "admin" {
		profRows, err = s.store.Reader().QueryContext(
			ctx,
			`SELECT owner, display_name, traits_json, recent_notes FROM user_behavior_profiles ORDER BY updated_utc DESC LIMIT 6`,
		)
	} else {
		profRows, err = s.store.Reader().QueryContext(
			ctx,
			`SELECT owner, display_name, traits_json, recent_notes FROM user_behavior_profiles WHERE owner = ? LIMIT 1`,
			owner,
		)
	}
	if err == nil && profRows != nil {
		for profRows.Next() {
			var pOwner, pName, tJSON, notes string
			if profRows.Scan(&pOwner, &pName, &tJSON, &notes) == nil {
				var ts []string
				_ = json.Unmarshal([]byte(tJSON), &ts)
				if len(ts) > 0 || notes != "" {
					add("behavior_profile", fmt.Sprintf("User Profile (%s / %s): traits=[%s] note=%s", pName, pOwner, strings.Join(ts, ", "), notes), "profile:"+pOwner)
				}
			}
		}
		_ = profRows.Close()
	}

	// 3. Recent call transcripts & completed relay answers
	var callRows *sql.Rows
	if role == "admin" {
		callRows, err = s.store.Reader().QueryContext(
			ctx,
			`SELECT partner_name, summary, ended_utc FROM call_transcripts ORDER BY ended_utc DESC LIMIT 6`,
		)
	} else {
		callRows, err = s.store.Reader().QueryContext(
			ctx,
			`SELECT partner_name, summary, ended_utc FROM call_transcripts WHERE owner = ? ORDER BY ended_utc DESC LIMIT 4`,
			owner,
		)
	}
	if err == nil && callRows != nil {
		for callRows.Next() {
			var partner, summary string
			var ts int64
			if callRows.Scan(&partner, &summary, &ts) == nil {
				tStr := time.UnixMilli(ts).Format("2006-01-02 15:04")
				add("past_call", fmt.Sprintf("Recent Voice Call (%s at %s): %s", partner, tStr, summary), "call_transcript")
			}
		}
		_ = callRows.Close()
	}

	var relRows *sql.Rows
	if role == "admin" {
		relRows, err = s.store.Reader().QueryContext(
			ctx,
			`SELECT requester_name, target_name, question_text, answer_text, teammate_note FROM relay_missions WHERE state = 'completed' ORDER BY updated_utc DESC LIMIT 5`,
		)
	} else {
		relRows, err = s.store.Reader().QueryContext(
			ctx,
			`SELECT requester_name, target_name, question_text, answer_text, teammate_note FROM relay_missions WHERE state = 'completed' AND (requester_owner = ? OR target_owner = ?) ORDER BY updated_utc DESC LIMIT 4`,
			owner, owner,
		)
	}
	if err == nil && relRows != nil {
		for relRows.Next() {
			var rName, tName, q, a, n string
			if relRows.Scan(&rName, &tName, &q, &a, &n) == nil {
				txt := fmt.Sprintf("Call Relay (%s -> %s, Q: %s): %s", rName, tName, q, a)
				if n != "" {
					txt += " | Extra message: " + n
				}
				add("relay_answer", txt, "relay")
			}
		}
		_ = relRows.Close()
	}

	// 4. SQLite semantic/keyword memory (Admin also searches mentioned teammates' datasets!)
	if memRes, mErr := s.memory.Search(ctx, memory.QueryInput{Owner: owner, Query: query, Limit: 4}); mErr == nil {
		for _, h := range memRes.Hits {
			add("fact", h.Record.ContentText, h.Record.SourceRef)
		}
	}
	if role == "admin" {
		for _, acc := range s.accounts {
			if acc.Owner == "" || acc.Owner == owner {
				continue
			}
			if tmRes, tErr := s.memory.Search(ctx, memory.QueryInput{Owner: acc.Owner, Query: query, Limit: 2}); tErr == nil {
				for _, h := range tmRes.Hits {
					add("team_fact", fmt.Sprintf("[%s] %s", s.displayNameForOwner(acc.Owner), h.Record.ContentText), h.Record.SourceRef)
				}
			}
		}
	}
	return items
}

// lookupInviteReason fetches the reason string attached to a specific call_id for context-aware call opening.
func (s *Server) lookupInviteReason(ctx context.Context, owner, callID string) string {
	if strings.TrimSpace(callID) == "" {
		return ""
	}
	var reason string
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT reason FROM call_invites WHERE owner = ? AND call_id = ? LIMIT 1`,
		owner, callID,
	).Scan(&reason)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return ""
	}
	return strings.TrimSpace(reason)
}

func (s *Server) handleListCallTranscripts(w http.ResponseWriter, r *http.Request, owner, _ string, role string) {
	var rows *sql.Rows
	var err error
	if role == "admin" {
		rows, err = s.store.Reader().QueryContext(
			r.Context(),
			`SELECT call_log_id, owner, call_id, role, partner_name, transcript, summary, started_utc, ended_utc
			 FROM call_transcripts ORDER BY ended_utc DESC LIMIT 30`,
		)
	} else {
		rows, err = s.store.Reader().QueryContext(
			r.Context(),
			`SELECT call_log_id, owner, call_id, role, partner_name, transcript, summary, started_utc, ended_utc
			 FROM call_transcripts WHERE owner = ? ORDER BY ended_utc DESC LIMIT 20`,
			owner,
		)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "TRANSCRIPTS_ERROR", "failed to load call transcripts")
		return
	}
	defer func() { _ = rows.Close() }()
	var list []CallTranscriptRecord
	for rows.Next() {
		var rec CallTranscriptRecord
		if rows.Scan(&rec.CallLogID, &rec.Owner, &rec.CallID, &rec.Role, &rec.PartnerName, &rec.Transcript, &rec.Summary, &rec.StartedUTC, &rec.EndedUTC) == nil {
			list = append(list, rec)
		}
	}
	if list == nil {
		list = []CallTranscriptRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"transcripts": list})
}

func (s *Server) handleListRelays(w http.ResponseWriter, r *http.Request, owner, _ string, role string) {
	var rows *sql.Rows
	var err error
	if role == "admin" {
		rows, err = s.store.Reader().QueryContext(
			r.Context(),
			`SELECT mission_id, requester_owner, requester_name, requester_thread_id, target_owner, target_name,
			        question_text, call_id, state, answer_text, teammate_note, transcript, report_back_call, created_utc, updated_utc
			 FROM relay_missions ORDER BY updated_utc DESC LIMIT 30`,
		)
	} else {
		rows, err = s.store.Reader().QueryContext(
			r.Context(),
			`SELECT mission_id, requester_owner, requester_name, requester_thread_id, target_owner, target_name,
			        question_text, call_id, state, answer_text, teammate_note, transcript, report_back_call, created_utc, updated_utc
			 FROM relay_missions WHERE requester_owner = ? OR target_owner = ? ORDER BY updated_utc DESC LIMIT 20`,
			owner, owner,
		)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "RELAYS_ERROR", "failed to load relay missions")
		return
	}
	defer func() { _ = rows.Close() }()
	var list []RelayMission
	for rows.Next() {
		var m RelayMission
		var rb int
		if rows.Scan(&m.MissionID, &m.RequesterOwner, &m.RequesterName, &m.RequesterThreadID, &m.TargetOwner, &m.TargetName, &m.QuestionText, &m.CallID, &m.State, &m.AnswerText, &m.TeammateNote, &m.Transcript, &rb, &m.CreatedUTC, &m.UpdatedUTC) == nil {
			m.ReportBackCall = rb == 1
			list = append(list, m)
		}
	}
	if list == nil {
		list = []RelayMission{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"relays": list})
}

func (s *Server) handleListBehaviorProfiles(w http.ResponseWriter, r *http.Request, owner, _ string) {
	rows, err := s.store.Reader().QueryContext(
		r.Context(),
		`SELECT owner, display_name, traits_json, recent_notes, interaction_count, updated_utc
		 FROM user_behavior_profiles ORDER BY updated_utc DESC`,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "PROFILES_ERROR", "failed to list profiles")
		return
	}
	defer func() { _ = rows.Close() }()
	var out []UserBehaviorProfile
	for rows.Next() {
		var p UserBehaviorProfile
		var tJSON string
		if rows.Scan(&p.Owner, &p.DisplayName, &tJSON, &p.RecentNotes, &p.InteractionCount, &p.UpdatedUTC) == nil {
			_ = json.Unmarshal([]byte(tJSON), &p.Traits)
			if p.Traits == nil {
				p.Traits = []string{}
			}
			out = append(out, p)
		}
	}
	if out == nil {
		out = []UserBehaviorProfile{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": out, "caller": owner})
}

// WipeAllChatsDB deletes all persisted chat history, sync streams, call transcripts, relays,
// and conversational memory while leaving all user accounts, credentials, devices, and scopes intact.
func WipeAllChatsDB(ctx context.Context, st *store.Store) error {
	tx, err := st.Writer().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmts := []string{
		`DELETE FROM messages`,
		`DELETE FROM sync_events`,
		`DELETE FROM sync_cursors`,
		`DELETE FROM outbox_deliveries`,
		`DELETE FROM relay_missions`,
		`DELETE FROM threads`,
		`DELETE FROM call_transcripts`,
		`DELETE FROM user_behavior_profiles`,
		`DELETE FROM memory_embeddings`,
		`DELETE FROM memory_tombstones`,
		`DELETE FROM memory_versions`,
		`DELETE FROM memory_meta`,
	}
	for _, stmt := range stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("%s: %w", stmt, err)
		}
	}
	return tx.Commit()
}

func (s *Server) handleWipeAllChats(w http.ResponseWriter, r *http.Request, owner, _ string) {
	if err := WipeAllChatsDB(r.Context(), s.store); err != nil {
		writeErr(w, http.StatusInternalServerError, "WIPE_FAILED", "failed to wipe chats: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"wiped":     true,
		"by":        owner,
		"preserved": []string{"owners", "credentials", "devices", "telemetry", "user_scopes"},
	})
}
