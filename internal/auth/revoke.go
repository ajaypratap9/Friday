package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

var (
	ErrDeviceNotFound     = errors.New("device not found")
	ErrDeviceRevoked      = errors.New("device revoked")
	ErrTokenExpired       = errors.New("session token expired")
	ErrTokenReused        = errors.New("rotated refresh token reused; session epoch revoked")
	ErrGrantDenied        = errors.New("device grant missing, expired, revoked, or mismatched")
	ErrDecisionConflict   = errors.New("decision missing, expired, or already used")
	ErrWakeOnlyRestricted = errors.New("wake-only device cannot receive background control grants")
)

// GrantInput defines a short-lived device-bound permission grant.
type GrantInput struct {
	Owner         string `json:"-"`
	Device        string `json:"device"`
	Scope         string `json:"scope"`
	Target        string `json:"target"`
	ActionDigest  string `json:"action_digest"`
	BoundRevision string `json:"bound_revision"`
	SingleUse     bool   `json:"single_use"`
	TTLSeconds    int64  `json:"ttl_seconds"`
}

// GrantRecord represents a persisted grant returned to the caller.
type GrantRecord struct {
	GrantID       string `json:"grant_id"`
	Device        string `json:"device"`
	Scope         string `json:"scope"`
	Target        string `json:"target"`
	ActionDigest  string `json:"action_digest"`
	BoundRevision string `json:"bound_revision"`
	ExpiresUTC    int64  `json:"expires_utc"`
}

// DecisionInput records an owner's single-use approval/denial bound to an action digest.
type DecisionInput struct {
	Owner         string `json:"-"`
	Device        string `json:"-"`
	DecisionID    string `json:"decision_id"`
	ActionDigest  string `json:"action_digest"`
	BoundRevision string `json:"bound_revision"`
	Approved      bool   `json:"approved"`
	TTLSeconds    int64  `json:"ttl_seconds"`
}

// RevokeReport summarizes effects invalidated during device revocation.
type RevokeReport struct {
	Owner                 string `json:"owner"`
	DeviceID              string `json:"device_id"`
	NewEpoch              int64  `json:"new_epoch"`
	AccessSessionsRevoked int64  `json:"access_sessions_revoked"`
	RefreshTokensRevoked  int64  `json:"refresh_tokens_revoked"`
	GrantsRevoked         int64  `json:"grants_revoked"`
	QueuedTasksCancelled  int64  `json:"queued_tasks_cancelled"`
}

// FallbackAuthenticator allows optional loopback development fallback without importing httpapi.
type FallbackAuthenticator interface {
	Authenticate(r *http.Request) (string, string, bool)
}

// DeviceSessionAuthenticator validates device bearer tokens against active epochs and revocation state.
// Optional DevFallback may be provided strictly in local loopback dev/test setups.
type DeviceSessionAuthenticator struct {
	Service     *Service
	DevFallback FallbackAuthenticator
}

// Authenticate implements httpapi.Authenticator, checking revocation and epoch on every request.
func (a DeviceSessionAuthenticator) Authenticate(r *http.Request) (string, string, bool) {
	if r.URL.Query().Get("token") != "" || r.URL.Query().Get("access_token") != "" {
		return "", "", false
	}
	authz := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(authz, prefix) {
		return "", "", false
	}
	raw := strings.TrimPrefix(authz, prefix)
	if a.Service != nil {
		if owner, device, ok := a.Service.VerifyAccessToken(r.Context(), raw); ok {
			return owner, device, true
		}
	}
	if a.DevFallback != nil {
		return a.DevFallback.Authenticate(r)
	}
	return "", "", false
}

// VerifyAccessToken validates a bearer token against access_sessions, devices, and session_epochs.
func (s *Service) VerifyAccessToken(ctx context.Context, rawToken string) (string, string, bool) {
	if strings.TrimSpace(rawToken) == "" {
		return "", "", false
	}
	now := s.store.Clock().NowUnixMS()
	var owner, device, devMode string
	var tokEpoch, devEpoch int64
	var tokExp, epochExp int64
	var tokRev, devRev, epochRev sql.NullInt64

	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT a.owner, a.device, a.epoch, a.expires_utc, a.revoked_utc,
		        d.mode, d.epoch, d.revoked_utc,
		        e.expires_utc, e.revoked_utc
		 FROM access_sessions a
		 JOIN devices d ON d.owner = a.owner AND d.device = a.device
		 JOIN session_epochs e ON e.owner = a.owner AND e.device = a.device AND e.epoch = a.epoch
		 WHERE a.token_hash = ?`,
		HashSecret(rawToken),
	).Scan(&owner, &device, &tokEpoch, &tokExp, &tokRev, &devMode, &devEpoch, &devRev, &epochExp, &epochRev)
	if err != nil {
		return "", "", false
	}

	if tokRev.Valid || devRev.Valid || epochRev.Valid || devMode == "revoked" {
		return "", "", false
	}
	if tokEpoch != devEpoch {
		return "", "", false
	}
	if now >= tokExp || now >= epochExp {
		return "", "", false
	}
	return owner, device, true
}

// RefreshSession rotates a refresh token once; replaying an already-used token revokes the epoch.
func (s *Service) RefreshSession(ctx context.Context, rawRefresh string) (ApprovedSession, error) {
	var out ApprovedSession
	now := s.store.Clock().NowUnixMS()
	hash := HashSecret(rawRefresh)

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()

	var owner, device, familyID, devMode string
	var tokEpoch, devEpoch, expiresUTC int64
	var usedUTC, revUTC, devRev sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT r.owner, r.device, r.epoch, r.family_id, r.expires_utc, r.used_utc, r.revoked_utc,
		        d.mode, d.epoch, d.revoked_utc
		 FROM refresh_tokens r
		 JOIN devices d ON d.owner = r.owner AND d.device = r.device
		 WHERE r.token_hash = ?`,
		hash,
	).Scan(&owner, &device, &tokEpoch, &familyID, &expiresUTC, &usedUTC, &revUTC, &devMode, &devEpoch, &devRev)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrTokenExpired
	}
	if err != nil {
		return out, err
	}

	if devRev.Valid || devMode == "revoked" || revUTC.Valid || tokEpoch != devEpoch {
		return out, ErrDeviceRevoked
	}
	if usedUTC.Valid {
		// Refresh token reuse detected: revoke entire session family and epoch.
		_, _ = tx.ExecContext(ctx, `UPDATE refresh_tokens SET revoked_utc = ? WHERE owner = ? AND device = ? AND family_id = ?`, now, owner, device, familyID)
		_, _ = tx.ExecContext(ctx, `UPDATE access_sessions SET revoked_utc = ? WHERE owner = ? AND device = ? AND epoch = ?`, now, owner, device, tokEpoch)
		_, _ = tx.ExecContext(ctx, `UPDATE session_epochs SET revoked_utc = ? WHERE owner = ? AND device = ? AND epoch = ?`, now, owner, device, tokEpoch)
		_ = tx.Commit()
		return out, ErrTokenReused
	}
	if now >= expiresUTC {
		return out, ErrTokenExpired
	}

	res, err := tx.ExecContext(
		ctx,
		`UPDATE refresh_tokens SET used_utc = ? WHERE token_hash = ? AND used_utc IS NULL`,
		now,
		hash,
	)
	if err != nil {
		return out, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return out, ErrTokenReused
	}

	newAccess, err := RandomToken(32)
	if err != nil {
		return out, err
	}
	newRefresh, err := RandomToken(32)
	if err != nil {
		return out, err
	}
	accessExp := now + AccessTokenTTLMS
	refreshExp := now + RefreshTokenTTLMS

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO access_sessions(token_hash, owner, device, epoch, issued_utc, expires_utc, revoked_utc)
		 VALUES (?, ?, ?, ?, ?, ?, NULL)`,
		HashSecret(newAccess),
		owner,
		device,
		tokEpoch,
		now,
		accessExp,
	); err != nil {
		return out, err
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO refresh_tokens(token_hash, owner, device, epoch, family_id, issued_utc, expires_utc, used_utc, revoked_utc)
		 VALUES (?, ?, ?, ?, ?, ?, ?, NULL, NULL)`,
		HashSecret(newRefresh),
		owner,
		device,
		tokEpoch,
		familyID,
		now,
		refreshExp,
	); err != nil {
		return out, err
	}

	if err := tx.Commit(); err != nil {
		return out, err
	}
	return ApprovedSession{
		Owner:             owner,
		DeviceID:          device,
		Epoch:             tokEpoch,
		Mode:              devMode,
		AccessToken:       newAccess,
		RefreshToken:      newRefresh,
		AccessExpiresUTC:  accessExp,
		RefreshExpiresUTC: refreshExp,
	}, nil
}

// RevokeDevice invalidates a device's sessions, epochs, refresh tokens, grants, and queued device jobs.
func (s *Service) RevokeDevice(ctx context.Context, owner, deviceID, reason string) (RevokeReport, error) {
	var rep RevokeReport
	rep.Owner = owner
	rep.DeviceID = deviceID
	now := s.store.Clock().NowUnixMS()

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return rep, err
	}
	defer func() { _ = tx.Rollback() }()

	var currentEpoch int64
	err = tx.QueryRowContext(
		ctx,
		`SELECT epoch FROM devices WHERE owner = ? AND device = ?`,
		owner,
		deviceID,
	).Scan(&currentEpoch)
	if errors.Is(err, sql.ErrNoRows) {
		return rep, ErrDeviceNotFound
	}
	if err != nil {
		return rep, err
	}

	newEpoch := currentEpoch + 1
	rep.NewEpoch = newEpoch

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE devices SET mode = 'revoked', epoch = ?, revoked_utc = ? WHERE owner = ? AND device = ?`,
		newEpoch,
		now,
		owner,
		deviceID,
	); err != nil {
		return rep, err
	}

	_, _ = tx.ExecContext(
		ctx,
		`UPDATE session_epochs SET revoked_utc = ? WHERE owner = ? AND device = ? AND revoked_utc IS NULL`,
		now, owner, deviceID,
	)
	rAcc, err := tx.ExecContext(
		ctx,
		`UPDATE access_sessions SET revoked_utc = ? WHERE owner = ? AND device = ? AND revoked_utc IS NULL`,
		now, owner, deviceID,
	)
	if err == nil {
		rep.AccessSessionsRevoked, _ = rAcc.RowsAffected()
	}

	rRef, err := tx.ExecContext(
		ctx,
		`UPDATE refresh_tokens SET revoked_utc = ? WHERE owner = ? AND device = ? AND revoked_utc IS NULL`,
		now, owner, deviceID,
	)
	if err == nil {
		rep.RefreshTokensRevoked, _ = rRef.RowsAffected()
	}

	rGr, err := tx.ExecContext(
		ctx,
		`UPDATE grants SET revoked_utc = ? WHERE owner = ? AND device = ? AND revoked_utc IS NULL`,
		now, owner, deviceID,
	)
	if err == nil {
		rep.GrantsRevoked, _ = rGr.RowsAffected()
	}

	// Cancel unstarted queued tasks bound exclusively to the revoked device.
	cancelReason := "device_revoked"
	if strings.TrimSpace(reason) != "" {
		cancelReason = "device_revoked:" + strings.TrimSpace(reason)
	}
	rTask, err := tx.ExecContext(
		ctx,
		`UPDATE tasks SET state = 'cancelled', reason = ?, updated_utc = ?, version = version + 1
		 WHERE owner = ? AND target = ? AND state IN ('queued','waiting_device','waiting_approval')`,
		cancelReason, now, owner, deviceID,
	)
	if err == nil {
		rep.QueuedTasksCancelled, _ = rTask.RowsAffected()
	}
	_, _ = tx.ExecContext(
		ctx,
		`UPDATE steps SET step_state = 'cancelled', updated_utc = ?
		 WHERE owner = ? AND step_state = 'queued' AND task IN (SELECT task FROM tasks WHERE owner = ? AND target = ? AND state = 'cancelled')`,
		now, owner, owner, deviceID,
	)

	// Remove revoked device from artifact sharing audiences where directly addressed.
	_, _ = tx.ExecContext(
		ctx,
		`UPDATE artifacts SET audience = 'owner_only', version = version + 1 WHERE owner = ? AND audience = ?`,
		owner, deviceID,
	)

	if err := tx.Commit(); err != nil {
		return rep, err
	}
	return rep, nil
}

// IssueGrant creates a short-lived device- and action-scoped authorization grant.
func (s *Service) IssueGrant(ctx context.Context, in GrantInput) (GrantRecord, error) {
	var out GrantRecord
	if strings.TrimSpace(in.Device) == "" || strings.TrimSpace(in.Scope) == "" || strings.TrimSpace(in.Target) == "" || strings.TrimSpace(in.ActionDigest) == "" {
		return out, errors.New("device, scope, target, and action_digest are required")
	}

	var mode string
	var rev sql.NullInt64
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT mode, revoked_utc FROM devices WHERE owner = ? AND device = ?`,
		in.Owner, in.Device,
	).Scan(&mode, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrDeviceNotFound
	}
	if err != nil {
		return out, err
	}
	if rev.Valid || mode == "revoked" {
		return out, ErrDeviceRevoked
	}
	if mode == "wake_only" {
		return out, ErrWakeOnlyRestricted
	}

	ttl := in.TTLSeconds
	if ttl <= 0 {
		ttl = 300
	}
	now := s.store.Clock().NowUnixMS()
	expires := now + ttl*1000
	grantID := "GRT-" + uuid.NewString()[:12]
	singleInt := 0
	if in.SingleUse {
		singleInt = 1
	}

	if _, err := s.store.Writer().ExecContext(
		ctx,
		`INSERT INTO grants(owner, grant_id, device, scope, target, action_digest, bound_revision, single_use, used, expires_utc, revoked_utc, version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, NULL, 1)`,
		in.Owner, grantID, in.Device, in.Scope, in.Target, in.ActionDigest, in.BoundRevision, singleInt, expires,
	); err != nil {
		return out, fmt.Errorf("insert grant: %w", err)
	}

	return GrantRecord{
		GrantID:       grantID,
		Device:        in.Device,
		Scope:         in.Scope,
		Target:        in.Target,
		ActionDigest:  in.ActionDigest,
		BoundRevision: in.BoundRevision,
		ExpiresUTC:    expires,
	}, nil
}

// AuthorizeAndConsumeGrant rechecks device revocation, expiry, action digest, and revision before execution.
func (s *Service) AuthorizeAndConsumeGrant(
	ctx context.Context,
	owner, device, grantID, expectedActionDigest, expectedRevision string,
) error {
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var devMode string
	var devRev sql.NullInt64
	if err := tx.QueryRowContext(
		ctx,
		`SELECT mode, revoked_utc FROM devices WHERE owner = ? AND device = ?`,
		owner, device,
	).Scan(&devMode, &devRev); err != nil {
		return ErrGrantDenied
	}
	if devRev.Valid || devMode == "revoked" || devMode == "wake_only" {
		return ErrGrantDenied
	}

	var digest, rev string
	var singleUse, used int
	var expiresUTC int64
	var grantRev sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT action_digest, bound_revision, single_use, used, expires_utc, revoked_utc
		 FROM grants WHERE owner = ? AND grant_id = ? AND device = ?`,
		owner, grantID, device,
	).Scan(&digest, &rev, &singleUse, &used, &expiresUTC, &grantRev)
	if err != nil {
		return ErrGrantDenied
	}
	if grantRev.Valid || now > expiresUTC || (singleUse == 1 && used == 1) {
		return ErrGrantDenied
	}
	if !ConstantTimeEqual(digest, expectedActionDigest) || rev != expectedRevision {
		return ErrGrantDenied
	}

	if singleUse == 1 {
		res, err := tx.ExecContext(
			ctx,
			`UPDATE grants SET used = 1, version = version + 1 WHERE owner = ? AND grant_id = ? AND used = 0`,
			owner, grantID,
		)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrGrantDenied
		}
	}
	return tx.Commit()
}

// SubmitDecision records a single-use decision bound to action_digest and bound_revision.
func (s *Service) SubmitDecision(ctx context.Context, in DecisionInput) error {
	if strings.TrimSpace(in.DecisionID) == "" || strings.TrimSpace(in.ActionDigest) == "" {
		return errors.New("decision_id and action_digest are required")
	}
	ttl := in.TTLSeconds
	if ttl <= 0 {
		ttl = 300
	}
	now := s.store.Clock().NowUnixMS()
	approvedInt := 0
	if in.Approved {
		approvedInt = 1
	}

	_, err := s.store.Writer().ExecContext(
		ctx,
		`INSERT INTO decisions(owner, decision_id, device, action_digest, bound_revision, approved, expires_utc, used_utc, created_utc)
		 VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?)`,
		in.Owner, in.DecisionID, in.Device, in.ActionDigest, in.BoundRevision, approvedInt, now+ttl*1000, now,
	)
	if err != nil {
		return fmt.Errorf("record decision (duplicate or invalid device): %w", err)
	}
	return nil
}

// ConsumeDecision validates and marks a decision used atomically, rejecting expired or mismatched replays.
func (s *Service) ConsumeDecision(ctx context.Context, owner, decisionID, actionDigest, boundRevision string) (bool, error) {
	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var storedDigest, storedRev string
	var approved int
	var expiresUTC int64
	var usedUTC sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT action_digest, bound_revision, approved, expires_utc, used_utc
		 FROM decisions WHERE owner = ? AND decision_id = ?`,
		owner, decisionID,
	).Scan(&storedDigest, &storedRev, &approved, &expiresUTC, &usedUTC)
	if err != nil {
		return false, ErrDecisionConflict
	}
	if usedUTC.Valid || now > expiresUTC || !ConstantTimeEqual(storedDigest, actionDigest) || storedRev != boundRevision {
		return false, ErrDecisionConflict
	}

	res, err := tx.ExecContext(
		ctx,
		`UPDATE decisions SET used_utc = ? WHERE owner = ? AND decision_id = ? AND used_utc IS NULL`,
		now, owner, decisionID,
	)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return false, ErrDecisionConflict
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return approved == 1, nil
}
