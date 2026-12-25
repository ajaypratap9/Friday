package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ajay/friday/internal/policy"
)

var (
	ErrIncidentWorkflowNotFound    = errors.New("incident workflow not found")
	ErrIncidentReviewBlocked       = errors.New("staging test verification failed; approval blocked with evidence")
	ErrProductionDeployDecisionReq = errors.New("production change denied: requires separate explicit owner decision")
)

type IncidentWorkflowInput struct {
	Owner                 string   `json:"-"`
	DedupKey              string   `json:"dedup_key"`
	SourceReleaseRevision string   `json:"source_release_revision"`
	RawLogs               []string `json:"raw_logs"`
	FailingCheck          string   `json:"failing_check"`
	StagingReproPassed    bool     `json:"staging_repro_passed"`
	ProposedRecovery      string   `json:"proposed_recovery"`
	StagingPatchID        string   `json:"staging_patch_id"`
	Severity              string   `json:"severity"` // low, warning, critical
	ConfirmedImmediate    bool     `json:"confirmed_immediate,omitempty"`
}

type IncidentWorkflowRecord struct {
	Owner                 string   `json:"owner"`
	IncidentID            string   `json:"incident_id"`
	DedupKey              string   `json:"dedup_key"`
	SourceReleaseRevision string   `json:"source_release_revision"`
	SanitizedLogs         []string `json:"sanitized_logs"`
	StagingReproPassed    bool     `json:"staging_repro_passed"`
	FailingCheck          string   `json:"failing_check"`
	ProposedRecovery      string   `json:"proposed_recovery"`
	StagingPatchID        string   `json:"staging_patch_id"`
	ReviewBlocked         bool     `json:"review_blocked"`
	ReviewEvidence        []string `json:"review_evidence"`
	CallDecisionTriggered bool     `json:"call_decision_triggered"`
	ProductionChanged     bool     `json:"production_changed"`
	Status                string   `json:"status"`
	CreatedUTC            int64    `json:"created_utc"`
	UpdatedUTC            int64    `json:"updated_utc"`
}

func sanitizeIncidentLogs(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if policy.ContainsPotentialSecret(trimmed) || strings.Contains(strings.ToLower(trimmed), "bearer ") {
			out = append(out, "[REDACTED_SECRET_LOG_LINE]")
		} else {
			out = append(out, trimmed)
		}
	}
	return out
}

// StartIncidentWorkflow correlates release revision & sanitized logs, tests repro in staging,
// respects alert call policy, and keeps production strictly untouched (Step 3).
func (s *Service) StartIncidentWorkflow(ctx context.Context, in IncidentWorkflowInput) (IncidentWorkflowRecord, error) {
	in.Owner = strings.TrimSpace(in.Owner)
	in.DedupKey = strings.TrimSpace(in.DedupKey)
	in.SourceReleaseRevision = strings.TrimSpace(in.SourceReleaseRevision)
	if in.Owner == "" || in.DedupKey == "" || in.SourceReleaseRevision == "" {
		return IncidentWorkflowRecord{}, ErrInvalidSignal
	}
	sev := strings.TrimSpace(in.Severity)
	if sev == "" {
		sev = "warning"
	}

	sanitized := sanitizeIncidentLogs(in.RawLogs)
	sigOut, err := s.IngestSignal(ctx, SignalInput{
		Owner:              in.Owner,
		DedupKey:           in.DedupKey,
		Source:             "staging-incident-workflow",
		Severity:           sev,
		Summary:            fmt.Sprintf("Release %s check failed: %s", in.SourceReleaseRevision, in.FailingCheck),
		VerifiedFacts:      strings.Join(sanitized, " | "),
		NextAction:         in.ProposedRecovery,
		ConfirmedImmediate: in.ConfirmedImmediate,
	})
	if err != nil {
		return IncidentWorkflowRecord{}, err
	}

	now := s.store.Clock().NowUnixMS()
	wfID := "WF-" + uuid.NewString()[:8]
	status := "investigating"
	if in.StagingReproPassed {
		status = "staging_verified"
	}
	reproInt := 0
	if in.StagingReproPassed {
		reproInt = 1
	}
	callInt := 0
	if sigOut.ShouldStartCall {
		callInt = 1
	}
	logsB, _ := json.Marshal(sanitized)

	_, err = s.store.Writer().ExecContext(ctx, `
		INSERT INTO incident_workflows(
			owner, incident_id, dedup_key, source_release_revision, sanitized_logs_json,
			staging_repro_passed, failing_check, proposed_recovery, staging_patch_id,
			review_blocked, review_evidence_json, call_decision_triggered, production_changed,
			status, created_utc, updated_utc
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, '[]', ?, 0, ?, ?, ?)`,
		in.Owner, wfID, in.DedupKey, in.SourceReleaseRevision, string(logsB),
		reproInt, strings.TrimSpace(in.FailingCheck), strings.TrimSpace(in.ProposedRecovery), strings.TrimSpace(in.StagingPatchID),
		callInt, status, now, now,
	)
	if err != nil {
		return IncidentWorkflowRecord{}, err
	}
	return s.GetIncidentWorkflow(ctx, in.Owner, wfID)
}

// VerifyIncidentPatchAndGateDeploy runs deterministic reviewer checks (P15-02) and requires a
// separate explicit decision before any production deployment (Reproducible Drill).
func (s *Service) VerifyIncidentPatchAndGateDeploy(
	ctx context.Context,
	owner, incidentID string,
	stagingTestsPassed bool,
	reviewEvidence []string,
	deployRequested bool,
	explicitOwnerDeployApproval bool,
) (IncidentWorkflowRecord, error) {
	rec, err := s.GetIncidentWorkflow(ctx, owner, incidentID)
	if err != nil {
		return IncidentWorkflowRecord{}, err
	}
	now := s.store.Clock().NowUnixMS()
	evB, _ := json.Marshal(reviewEvidence)

	if !stagingTestsPassed {
		_, _ = s.store.Writer().ExecContext(ctx, `
			UPDATE incident_workflows
			SET review_blocked = 1, review_evidence_json = ?, production_changed = 0, status = 'review_blocked', updated_utc = ?
			WHERE owner = ? AND incident_id = ?`,
			string(evB), now, rec.Owner, rec.IncidentID,
		)
		updated, _ := s.GetIncidentWorkflow(ctx, rec.Owner, rec.IncidentID)
		return updated, ErrIncidentReviewBlocked
	}

	if deployRequested && !explicitOwnerDeployApproval {
		_, _ = s.store.Writer().ExecContext(ctx, `
			UPDATE incident_workflows
			SET review_blocked = 0, review_evidence_json = ?, production_changed = 0, status = 'ready_for_owner_decision', updated_utc = ?
			WHERE owner = ? AND incident_id = ?`,
			string(evB), now, rec.Owner, rec.IncidentID,
		)
		updated, _ := s.GetIncidentWorkflow(ctx, rec.Owner, rec.IncidentID)
		return updated, ErrProductionDeployDecisionReq
	}

	prodInt := 0
	if deployRequested && explicitOwnerDeployApproval {
		prodInt = 1
	}
	_, err = s.store.Writer().ExecContext(ctx, `
		UPDATE incident_workflows
		SET review_blocked = 0, review_evidence_json = ?, production_changed = ?, status = 'closed', updated_utc = ?
		WHERE owner = ? AND incident_id = ?`,
		string(evB), prodInt, now, rec.Owner, rec.IncidentID,
	)
	if err != nil {
		return IncidentWorkflowRecord{}, err
	}
	return s.GetIncidentWorkflow(ctx, rec.Owner, rec.IncidentID)
}

func (s *Service) GetIncidentWorkflow(ctx context.Context, owner, incidentID string) (IncidentWorkflowRecord, error) {
	var rec IncidentWorkflowRecord
	var logsJ, evJ string
	var reproInt, blockedInt, callInt, prodInt int
	err := s.store.Reader().QueryRowContext(ctx, `
		SELECT owner, incident_id, dedup_key, source_release_revision, sanitized_logs_json,
		       staging_repro_passed, failing_check, proposed_recovery, staging_patch_id,
		       review_blocked, review_evidence_json, call_decision_triggered, production_changed,
		       status, created_utc, updated_utc
		FROM incident_workflows WHERE owner = ? AND incident_id = ?`,
		strings.TrimSpace(owner), strings.TrimSpace(incidentID),
	).Scan(
		&rec.Owner, &rec.IncidentID, &rec.DedupKey, &rec.SourceReleaseRevision, &logsJ,
		&reproInt, &rec.FailingCheck, &rec.ProposedRecovery, &rec.StagingPatchID,
		&blockedInt, &evJ, &callInt, &prodInt, &rec.Status, &rec.CreatedUTC, &rec.UpdatedUTC,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return IncidentWorkflowRecord{}, ErrIncidentWorkflowNotFound
	}
	if err != nil {
		return IncidentWorkflowRecord{}, err
	}
	rec.StagingReproPassed = reproInt == 1
	rec.ReviewBlocked = blockedInt == 1
	rec.CallDecisionTriggered = callInt == 1
	rec.ProductionChanged = prodInt == 1
	_ = json.Unmarshal([]byte(logsJ), &rec.SanitizedLogs)
	_ = json.Unmarshal([]byte(evJ), &rec.ReviewEvidence)
	return rec, nil
}
