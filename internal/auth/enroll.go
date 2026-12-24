package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/ajay/friday/internal/store"
)

var (
	ErrBootstrapCompleted = errors.New("owner bootstrap already completed; public bootstrap disabled")
	ErrRecoveryRequired   = errors.New("separate recovery method must be configured before pairing additional devices")
	ErrInvalidCredential  = errors.New("invalid owner passkey or recovery credential")
)

// BootstrapResult reports initial local VPS owner enrollment and recovery provisioning.
type BootstrapResult struct {
	Owner        string `json:"owner"`
	CredentialID string `json:"credential_id"`
	RecoveryCode string `json:"recovery_code"`
}

// Service manages owner enrollment, QR pairing, sessions, scopes, and revocation.
type Service struct {
	store *store.Store
}

// NewService creates an auth Service backed by st.
func NewService(st *store.Store) *Service {
	return &Service{store: st}
}

// BootstrapOwner enrolls the first owner via a trusted local VPS administration session.
// Once bootstrap_completed = 1, calling this again fails closed.
func (s *Service) BootstrapOwner(
	ctx context.Context,
	owner, displayName, passkeyCredID, passkeyPEM, passkeyKind string,
) (BootstrapResult, error) {
	var res BootstrapResult
	owner = strings.TrimSpace(owner)
	if owner == "" || strings.TrimSpace(passkeyCredID) == "" || strings.TrimSpace(passkeyPEM) == "" {
		return res, errors.New("owner, passkey credential_id, and public key PEM are required")
	}
	if passkeyKind != "passkey_p256" && passkeyKind != "passkey_ed25519" {
		return res, fmt.Errorf("unsupported passkey kind %q", passkeyKind)
	}

	rawRecovery, err := RandomToken(24)
	if err != nil {
		return res, err
	}
	salt, err := RandomToken(16)
	if err != nil {
		return res, err
	}
	recHash := saltedHash(salt, rawRecovery)
	now := s.store.Clock().NowUnixMS()

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT count(*) FROM owners WHERE bootstrap_completed = 1`,
	).Scan(&count); err != nil {
		return res, err
	}
	if count > 0 {
		return res, ErrBootstrapCompleted
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO owners(owner, display_name, bootstrap_completed, recovery_configured, created_utc, updated_utc, version)
		 VALUES (?, ?, 1, 1, ?, ?, 1)`,
		owner,
		displayName,
		now,
		now,
	); err != nil {
		return res, fmt.Errorf("insert owner: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO owner_credentials(owner, credential_id, kind, public_key_pem, secret_hash, sign_count, created_utc)
		 VALUES (?, ?, ?, ?, '', 0, ?)`,
		owner,
		passkeyCredID,
		passkeyKind,
		passkeyPEM,
		now,
	); err != nil {
		return res, fmt.Errorf("insert passkey credential: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO owner_credentials(owner, credential_id, kind, public_key_pem, secret_hash, sign_count, created_utc)
		 VALUES (?, 'recovery-primary', 'recovery_secret', ?, ?, 0, ?)`,
		owner,
		salt,
		recHash,
		now,
	); err != nil {
		return res, fmt.Errorf("insert recovery credential: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return res, err
	}
	return BootstrapResult{
		Owner:        owner,
		CredentialID: passkeyCredID,
		RecoveryCode: rawRecovery,
	}, nil
}

// RecoverOwnerAccess verifies the one-time recovery secret, rotates recovery, and registers
// a replacement passkey credential (e.g. from a separate browser during recovery testing).
func (s *Service) RecoverOwnerAccess(
	ctx context.Context,
	owner, presentedRecovery, newPasskeyCredID, newPasskeyPEM, newPasskeyKind string,
) (string, error) {
	if newPasskeyKind != "passkey_p256" && newPasskeyKind != "passkey_ed25519" {
		return "", fmt.Errorf("unsupported passkey kind %q", newPasskeyKind)
	}

	tx, err := s.store.Writer().BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	var salt, expectedHash string
	err = tx.QueryRowContext(
		ctx,
		`SELECT public_key_pem, secret_hash FROM owner_credentials
		 WHERE owner = ? AND credential_id = 'recovery-primary' AND kind = 'recovery_secret' AND revoked_utc IS NULL`,
		owner,
	).Scan(&salt, &expectedHash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrInvalidCredential
	}
	if err != nil {
		return "", err
	}

	if !ConstantTimeEqual(saltedHash(salt, presentedRecovery), expectedHash) {
		return "", ErrInvalidCredential
	}

	now := s.store.Clock().NowUnixMS()
	newRecovery, err := RandomToken(24)
	if err != nil {
		return "", err
	}
	newSalt, err := RandomToken(16)
	if err != nil {
		return "", err
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE owner_credentials SET public_key_pem = ?, secret_hash = ?, sign_count = sign_count + 1
		 WHERE owner = ? AND credential_id = 'recovery-primary'`,
		newSalt,
		saltedHash(newSalt, newRecovery),
		owner,
	); err != nil {
		return "", err
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO owner_credentials(owner, credential_id, kind, public_key_pem, secret_hash, sign_count, created_utc)
		 VALUES (?, ?, ?, ?, '', 0, ?)`,
		owner,
		newPasskeyCredID,
		newPasskeyKind,
		newPasskeyPEM,
		now,
	); err != nil {
		return "", err
	}

	if err := tx.Commit(); err != nil {
		return "", err
	}
	return newRecovery, nil
}

// VerifyPasskeyAssertion checks an owner's signed assertion against a registered passkey credential.
func (s *Service) VerifyPasskeyAssertion(ctx context.Context, owner, credID string, challenge []byte, sigB64 string) bool {
	var kind, pemStr string
	err := s.store.Reader().QueryRowContext(
		ctx,
		`SELECT kind, public_key_pem FROM owner_credentials
		 WHERE owner = ? AND credential_id = ? AND revoked_utc IS NULL`,
		owner,
		credID,
	).Scan(&kind, &pemStr)
	if err != nil {
		return false
	}

	switch kind {
	case "passkey_p256":
		return VerifyECDSAAssertion(pemStr, challenge, sigB64)
	case "passkey_ed25519":
		pub, err := ParseEd25519PublicKeyPEM(pemStr)
		if err != nil {
			return false
		}
		return VerifyEd25519Signature(pub, challenge, sigB64)
	default:
		return false
	}
}

func saltedHash(salt, secret string) string {
	sum := sha256.Sum256([]byte(salt + ":" + secret))
	return hex.EncodeToString(sum[:])
}
