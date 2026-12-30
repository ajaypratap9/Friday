package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/ajay/friday/internal/companion"
	"github.com/google/uuid"
)

const (
	// PairingTTLMS is the strict 120-second QR challenge lifetime (phase3.md, reference/api.md).
	PairingTTLMS int64 = 120 * 1000
	// AccessTokenTTLMS is the short-lived session token lifetime (15 minutes).
	AccessTokenTTLMS int64 = 15 * 60 * 1000
	// RefreshTokenTTLMS is the rotating refresh credential lifetime (30 days).
	RefreshTokenTTLMS int64 = 30 * 24 * 60 * 60 * 1000
)

var (
	ErrPairingNotFound    = errors.New("pairing challenge not found")
	ErrPairingExpired     = errors.New("pairing challenge expired")
	ErrPairingAlreadyUsed = errors.New("pairing challenge already claimed or approved")
	ErrInvalidProof       = errors.New("invalid device key or challenge signature")
	ErrInvalidShortCode   = errors.New("short code mismatch")
)

// PairingChallenge is returned to a trusted device to display as a one-time QR payload.
type PairingChallenge struct {
	PairingID  string `json:"pairing_id"`
	Challenge  string `json:"challenge"`
	ShortCode  string `json:"short_code"`
	ExpiresUTC int64  `json:"expires_utc"`
}

// ClaimPairingInput contains the new client's key proof and display metadata.
type ClaimPairingInput struct {
	PairingID          string `json:"-"`
	Challenge          string `json:"challenge"`
	DeviceName         string `json:"device_name"`
	Platform           string `json:"platform"`
	PublicKeyPEM       string `json:"public_key_pem"`
	ChallengeSignature string `json:"challenge_signature"`
	RequestedMode      string `json:"requested_mode,omitempty"`
}

// ClaimPairingResult confirms a claimed challenge awaiting trusted owner approval.
type ClaimPairingResult struct {
	PairingID  string `json:"pairing_id"`
	State      string `json:"state"`
	ShortCode  string `json:"short_code"`
	DeviceName string `json:"device_name"`
}

// ApprovePairingInput is sent by an existing trusted owner session to finalize enrollment.
type ApprovePairingInput struct {
	Volunteer    bool   `json:"volunteer"`
	Owner        string `json:"-"`
	PairingID    string `json:"-"`
	ShortCode    string `json:"short_code"`
	DeviceID     string `json:"device_id,omitempty"`
	ApprovedMode string `json:"approved_mode,omitempty"`
}

// ApprovedSession returns the bound device identity and rotating session tokens.
type ApprovedSession struct {
	Owner             string `json:"owner"`
	DeviceID          string `json:"device_id"`
	Epoch             int64  `json:"epoch"`
	Mode              string `json:"mode"`
	AccessToken       string `json:"access_token"`
	RefreshToken      string `json:"refresh_token"`
	AccessExpiresUTC  int64  `json:"access_expires_utc"`
	RefreshExpiresUTC int64  `json:"refresh_expires_utc"`
}

// CreatePairingChallenge generates a single-use 120-second pairing challenge for owner.
func (s *Service) CreatePairingChallenge(ctx context.Context, owner, proposedName string) (PairingChallenge, error) {
	var out PairingChallenge
	now := s.store.Clock().NowUnixMS()

	var recoveryConfigured, existingDevices int
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT recovery_configured FROM owners WHERE owner = ?`,
		owner,
	).Scan(&recoveryConfigured)
	if errors.Is(err, sql.ErrNoRows) {
		return out, errors.New("owner not enrolled")
	}
	if err != nil {
		return out, err
	}

	_ = s.store.Reader().QueryRowContext(
		ctx,
		`SELECT count(*) FROM devices WHERE owner = ? AND mode != 'revoked'`,
		owner,
	).Scan(&existingDevices)
	if existingDevices >= 1 && recoveryConfigured != 1 {
		return out, ErrRecoveryRequired
	}

	rawChallenge, err := RandomToken(32)
	if err != nil {
		return out, err
	}
	shortCode, err := RandomShortCode()
	if err != nil {
		return out, err
	}
	pairingID := "PAIR-" + uuid.NewString()[:12]
	expires := now + PairingTTLMS

	if _, err := s.store.Writer().ExecContext(
		ctx,
		`INSERT INTO pairings(owner, pairing_id, challenge_hash, short_code, proposed_device_name, state, expires_utc, created_utc, version)
		 VALUES (?, ?, ?, ?, ?, 'pending', ?, ?, 1)`,
		owner,
		pairingID,
		HashSecret(rawChallenge),
		shortCode,
		strings.TrimSpace(proposedName),
		expires,
		now,
	); err != nil {
		return out, fmt.Errorf("insert pairing challenge: %w", err)
	}

	return PairingChallenge{
		PairingID:  pairingID,
		Challenge:  rawChallenge,
		ShortCode:  shortCode,
		ExpiresUTC: expires,
	}, nil
}

// ClaimPairing verifies the new device's non-exportable Ed25519 key proof within 120 seconds.
func (s *Service) ClaimPairing(ctx context.Context, in ClaimPairingInput) (ClaimPairingResult, error) {
	var out ClaimPairingResult
	if strings.TrimSpace(in.PairingID) == "" || strings.TrimSpace(in.Challenge) == "" || strings.TrimSpace(in.DeviceName) == "" {
		return out, ErrInvalidProof
	}
	pub, err := ParseEd25519PublicKeyPEM(in.PublicKeyPEM)
	if err != nil {
		return out, fmt.Errorf("%w: %v", ErrInvalidProof, err)
	}

	signedPayload := []byte(in.PairingID + "|" + in.Challenge + "|" + strings.TrimSpace(in.DeviceName))
	if !VerifyEd25519Signature(pub, signedPayload, in.ChallengeSignature) {
		return out, ErrInvalidProof
	}

	mode := normalizeMode(in.RequestedMode)
	platform := strings.TrimSpace(in.Platform)
	if platform == "" {
		platform = "unknown"
	}

	now := s.store.Clock().NowUnixMS()
	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()

	var owner, challengeHash, shortCode, state string
	var expiresUTC int64
	err = tx.QueryRowContext(
		ctx,
		`SELECT owner, challenge_hash, short_code, state, expires_utc
		 FROM pairings WHERE pairing_id = ?`,
		in.PairingID,
	).Scan(&owner, &challengeHash, &shortCode, &state, &expiresUTC)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrPairingNotFound
	}
	if err != nil {
		return out, err
	}

	if !ConstantTimeEqual(HashSecret(in.Challenge), challengeHash) {
		return out, ErrInvalidProof
	}
	if now > expiresUTC {
		_, _ = tx.ExecContext(ctx, `UPDATE pairings SET state = 'expired' WHERE owner = ? AND pairing_id = ? AND state = 'pending'`, owner, in.PairingID)
		_ = tx.Commit()
		return out, ErrPairingExpired
	}
	if state != "pending" {
		return out, ErrPairingAlreadyUsed
	}

	res, err := tx.ExecContext(
		ctx,
		`UPDATE pairings
		 SET state = 'claimed', proposed_device_name = ?, claimed_public_key_pem = ?, claimed_platform = ?, claimed_mode = ?, version = version + 1
		 WHERE owner = ? AND pairing_id = ? AND state = 'pending' AND expires_utc >= ?`,
		strings.TrimSpace(in.DeviceName),
		in.PublicKeyPEM,
		platform,
		mode,
		owner,
		in.PairingID,
		now,
	)
	if err != nil {
		return out, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return out, ErrPairingAlreadyUsed
	}

	if err := tx.Commit(); err != nil {
		return out, err
	}
	return ClaimPairingResult{
		PairingID:  in.PairingID,
		State:      "claimed",
		ShortCode:  shortCode,
		DeviceName: strings.TrimSpace(in.DeviceName),
	}, nil
}

// ApprovePairing atomically binds the claimed device key once and issues rotating session credentials.
// Concurrent or duplicate approval attempts fail closed without binding a second device.
func (s *Service) ApprovePairing(ctx context.Context, in ApprovePairingInput) (ApprovedSession, error) {
	var out ApprovedSession
	now := s.store.Clock().NowUnixMS()

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()

	var shortCode, devName, pubPEM, platform, claimedMode, state string
	var expiresUTC int64
	err = tx.QueryRowContext(
		ctx,
		`SELECT short_code, proposed_device_name, claimed_public_key_pem, claimed_platform, claimed_mode, state, expires_utc
		 FROM pairings WHERE owner = ? AND pairing_id = ?`,
		in.Owner,
		in.PairingID,
	).Scan(&shortCode, &devName, &pubPEM, &platform, &claimedMode, &state, &expiresUTC)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrPairingNotFound
	}
	if err != nil {
		return out, err
	}

	if now > expiresUTC {
		_, _ = tx.ExecContext(ctx, `UPDATE pairings SET state = 'expired' WHERE owner = ? AND pairing_id = ? AND state IN ('pending','claimed')`, in.Owner, in.PairingID)
		_ = tx.Commit()
		return out, ErrPairingExpired
	}
	if state != "claimed" {
		return out, ErrPairingAlreadyUsed
	}
	if !ConstantTimeEqual(strings.TrimSpace(in.ShortCode), shortCode) {
		return out, ErrInvalidShortCode
	}

	res, err := tx.ExecContext(
		ctx,
		`UPDATE pairings SET state = 'approved', version = version + 1
		 WHERE owner = ? AND pairing_id = ? AND state = 'claimed' AND expires_utc >= ?`,
		in.Owner,
		in.PairingID,
		now,
	)
	if err != nil {
		return out, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return out, ErrPairingAlreadyUsed
	}

	deviceID := strings.TrimSpace(in.DeviceID)
	if deviceID == "" {
		deviceID = "dev-" + uuid.NewString()[:10]
	}
	mode := claimedMode
	if strings.TrimSpace(in.ApprovedMode) != "" {
		mode = normalizeMode(in.ApprovedMode)
	}
	if in.Volunteer {
		if platform != "linux" && platform != "windows" && platform != "darwin" {
			return out, ErrInvalidProof
		}
		mode = "wake_only"
		deviceID = companion.ID(pubPEM)
	}
	dormant := 0
	if platform == "android" && mode == "wake_only" {
		dormant = 1
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO devices(owner, device, epoch, mode, display_name, platform, last_seen_utc, dormant, revoked_utc)
		 VALUES (?, ?, 1, ?, ?, ?, ?, ?, NULL)`,
		in.Owner,
		deviceID,
		mode,
		devName,
		platform,
		now,
		dormant,
	); err != nil {
		return out, fmt.Errorf("insert paired device: %w", err)
	}

	keyID := "key-" + uuid.NewString()[:10]
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO device_keys(owner, device, key_id, public_key_pem, capability_revision, capabilities_json, last_seen_utc)
		 VALUES (?, ?, ?, ?, 1, '[]', ?)`,
		in.Owner,
		deviceID,
		keyID,
		pubPEM,
		now,
	); err != nil {
		return out, fmt.Errorf("insert device key: %w", err)
	}

	if in.Volunteer {
		exp := now + 15*60_000
		if _, err := tx.ExecContext(ctx, "INSERT INTO volunteer_sessions(owner,device,expires) VALUES(?,?,?)", in.Owner, deviceID, exp); err != nil {
			return out, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE device_keys SET capabilities_json='["render_preview"]' WHERE owner=? AND device=?`, in.Owner, deviceID); err != nil {
			return out, err
		}
		if err := tx.Commit(); err != nil {
			return out, err
		}
		return ApprovedSession{Owner: in.Owner, DeviceID: deviceID, Epoch: 1, Mode: mode, AccessExpiresUTC: exp}, nil
	}
	accessTok, err := RandomToken(32)
	if err != nil {
		return out, err
	}
	refreshTok, err := RandomToken(32)
	if err != nil {
		return out, err
	}
	accessExp := now + AccessTokenTTLMS
	refreshExp := now + RefreshTokenTTLMS
	familyID := "fam-" + uuid.NewString()[:10]

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO session_epochs(owner, device, epoch, issued_utc, expires_utc, revoked_utc)
		 VALUES (?, ?, 1, ?, ?, NULL)`,
		in.Owner,
		deviceID,
		now,
		refreshExp,
	); err != nil {
		return out, fmt.Errorf("insert session epoch: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO access_sessions(token_hash, owner, device, epoch, issued_utc, expires_utc, revoked_utc)
		 VALUES (?, ?, ?, 1, ?, ?, NULL)`,
		HashSecret(accessTok),
		in.Owner,
		deviceID,
		now,
		accessExp,
	); err != nil {
		return out, fmt.Errorf("insert access session: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO refresh_tokens(token_hash, owner, device, epoch, family_id, issued_utc, expires_utc, used_utc, revoked_utc)
		 VALUES (?, ?, ?, 1, ?, ?, ?, NULL, NULL)`,
		HashSecret(refreshTok),
		in.Owner,
		deviceID,
		familyID,
		now,
		refreshExp,
	); err != nil {
		return out, fmt.Errorf("insert refresh token: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return out, err
	}
	return ApprovedSession{
		Owner:             in.Owner,
		DeviceID:          deviceID,
		Epoch:             1,
		Mode:              mode,
		AccessToken:       accessTok,
		RefreshToken:      refreshTok,
		AccessExpiresUTC:  accessExp,
		RefreshExpiresUTC: refreshExp,
	}, nil
}

func normalizeMode(raw string) string {
	switch strings.TrimSpace(raw) {
	case "wake_only", "remote_ready", "active":
		return strings.TrimSpace(raw)
	default:
		return "active"
	}
}
