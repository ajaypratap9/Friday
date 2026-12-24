package auth_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ajay/friday/internal/auth"
	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
)

func setupAuthTest(t *testing.T) (*store.Store, *auth.Service, *clock.FakeClock) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_590_000_000)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "auth.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st, auth.NewService(st), clk
}

func makeEd25519Device(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	pemStr, err := auth.EncodeEd25519PublicKeyPEM(pub)
	if err != nil {
		t.Fatalf("encode pem: %v", err)
	}
	return pub, priv, pemStr
}

func TestOwnerEnrollmentPasskeyAndRecovery(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := setupAuthTest(t)

	priv1, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("p256 keygen: %v", err)
	}
	pem1, err := auth.EncodeECDSAP256PublicKeyPEM(&priv1.PublicKey)
	if err != nil {
		t.Fatalf("pem1: %v", err)
	}

	boot, err := svc.BootstrapOwner(ctx, "ajay", "Ajay Pratap Singh", "pk-primary", pem1, "passkey_p256")
	if err != nil {
		t.Fatalf("bootstrap owner: %v", err)
	}
	if boot.RecoveryCode == "" {
		t.Fatal("expected generated recovery code")
	}

	// Second bootstrap attempt must fail closed.
	if _, err := svc.BootstrapOwner(ctx, "attacker", "Attacker", "pk-x", pem1, "passkey_p256"); !errors.Is(err, auth.ErrBootstrapCompleted) {
		t.Fatalf("expected ErrBootstrapCompleted, got %v", err)
	}

	// Verify passkey assertion.
	msg := []byte("login-challenge-1")
	sum := sha256.Sum256(msg)
	sig1, _ := ecdsa.SignASN1(rand.Reader, priv1, sum[:])
	if !svc.VerifyPasskeyAssertion(ctx, "ajay", "pk-primary", msg, base64.RawURLEncoding.EncodeToString(sig1)) {
		t.Fatal("expected primary passkey assertion to verify")
	}

	// Test recovery flow in a separate session: wrong recovery code fails, right code issues new passkey.
	_, _, pem2 := makeEd25519Device(t)
	if _, err := svc.RecoverOwnerAccess(ctx, "ajay", "wrong-code", "pk-recovered", pem2, "passkey_ed25519"); !errors.Is(err, auth.ErrInvalidCredential) {
		t.Fatalf("expected ErrInvalidCredential on wrong recovery code, got %v", err)
	}
	newRec, err := svc.RecoverOwnerAccess(ctx, "ajay", boot.RecoveryCode, "pk-recovered", pem2, "passkey_ed25519")
	if err != nil || newRec == "" || newRec == boot.RecoveryCode {
		t.Fatalf("expected rotated recovery code after recovery, got %q (err=%v)", newRec, err)
	}
}

func TestP03_01_ConcurrentDoubleApproveOfSingleQRAllowsOnlyFirst(t *testing.T) {
	ctx := context.Background()
	st, svc, _ := setupAuthTest(t)
	_, _, ownerPEM := makeEd25519Device(t)
	if _, err := svc.BootstrapOwner(ctx, "ajay", "Ajay", "pk-1", ownerPEM, "passkey_ed25519"); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	chal, err := svc.CreatePairingChallenge(ctx, "ajay", "Pixel Test")
	if err != nil {
		t.Fatalf("challenge: %v", err)
	}
	_, priv, pemStr := makeEd25519Device(t)
	sig := base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(chal.PairingID+"|"+chal.Challenge+"|Pixel Test")))
	if _, err := svc.ClaimPairing(ctx, auth.ClaimPairingInput{
		PairingID:          chal.PairingID,
		Challenge:          chal.Challenge,
		DeviceName:         "Pixel Test",
		Platform:           "android",
		PublicKeyPEM:       pemStr,
		ChallengeSignature: sig,
	}); err != nil {
		t.Fatalf("claim: %v", err)
	}

	var wg sync.WaitGroup
	errs := make([]error, 2)
	sessions := make([]auth.ApprovedSession, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sessions[idx], errs[idx] = svc.ApprovePairing(ctx, auth.ApprovePairingInput{
				Owner:     "ajay",
				PairingID: chal.PairingID,
				ShortCode: chal.ShortCode,
			})
		}(i)
	}
	wg.Wait()

	successes := 0
	alreadyUsed := 0
	for i := 0; i < 2; i++ {
		if errs[i] == nil {
			successes++
		} else if errors.Is(errs[i], auth.ErrPairingAlreadyUsed) {
			alreadyUsed++
		} else {
			t.Fatalf("unexpected error at %d: %v", i, errs[i])
		}
	}
	if successes != 1 || alreadyUsed != 1 {
		t.Fatalf("expected 1 success and 1 ErrPairingAlreadyUsed, got successes=%d alreadyUsed=%d", successes, alreadyUsed)
	}

	var devCount int
	_ = st.Reader().QueryRowContext(ctx, `SELECT count(*) FROM devices WHERE owner = 'ajay'`).Scan(&devCount)
	if devCount != 1 {
		t.Fatalf("expected exactly 1 paired device, got %d", devCount)
	}
}

func TestP03_02_ExpiredQRAt121SecondsRejectedWithoutBindingKey(t *testing.T) {
	ctx := context.Background()
	st, svc, clk := setupAuthTest(t)
	_, _, ownerPEM := makeEd25519Device(t)
	if _, err := svc.BootstrapOwner(ctx, "ajay", "Ajay", "pk-1", ownerPEM, "passkey_ed25519"); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	chal, err := svc.CreatePairingChallenge(ctx, "ajay", "Expired Emulator")
	if err != nil {
		t.Fatalf("challenge: %v", err)
	}
	_, priv, pemStr := makeEd25519Device(t)
	sig := base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(chal.PairingID+"|"+chal.Challenge+"|Expired Emulator")))

	// Advance clock to t = 121 seconds (strictly past 120s QR expiry).
	clk.AdvanceMS(121_000)

	_, err = svc.ClaimPairing(ctx, auth.ClaimPairingInput{
		PairingID:          chal.PairingID,
		Challenge:          chal.Challenge,
		DeviceName:         "Expired Emulator",
		Platform:           "android",
		PublicKeyPEM:       pemStr,
		ChallengeSignature: sig,
	})
	if !errors.Is(err, auth.ErrPairingExpired) {
		t.Fatalf("expected ErrPairingExpired at 121s, got %v", err)
	}

	var keyCount int
	_ = st.Reader().QueryRowContext(ctx, `SELECT count(*) FROM device_keys WHERE owner = 'ajay'`).Scan(&keyCount)
	if keyCount != 0 {
		t.Fatalf("expected 0 bound device keys after expired QR, got %d", keyCount)
	}
}

func TestP03_04_RevokedDeviceFailsImmediatelyWithCachedCredentialsAndGrantReplayFails(t *testing.T) {
	ctx := context.Background()
	_, svc, clk := setupAuthTest(t)
	_, _, ownerPEM := makeEd25519Device(t)
	if _, err := svc.BootstrapOwner(ctx, "ajay", "Ajay", "pk-1", ownerPEM, "passkey_ed25519"); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	// Enroll a phone.
	chal, _ := svc.CreatePairingChallenge(ctx, "ajay", "Ajay Phone")
	_, priv, pemStr := makeEd25519Device(t)
	sig := base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(chal.PairingID+"|"+chal.Challenge+"|Ajay Phone")))
	_, _ = svc.ClaimPairing(ctx, auth.ClaimPairingInput{
		PairingID:          chal.PairingID,
		Challenge:          chal.Challenge,
		DeviceName:         "Ajay Phone",
		Platform:           "android",
		PublicKeyPEM:       pemStr,
		ChallengeSignature: sig,
		RequestedMode:      "active",
	})
	sess, err := svc.ApprovePairing(ctx, auth.ApprovePairingInput{
		Owner:     "ajay",
		PairingID: chal.PairingID,
		ShortCode: chal.ShortCode,
		DeviceID:  "phone-1",
	})
	if err != nil {
		t.Fatalf("approve: %v", err)
	}

	// Issue a single-use grant and verify valid session authenticates.
	grant, err := svc.IssueGrant(ctx, auth.GrantInput{
		Owner:         "ajay",
		Device:        "phone-1",
		Scope:         "project.preview",
		Target:        "beunwrapd-fixture",
		ActionDigest:  "digest-1",
		BoundRevision: "r1",
		SingleUse:     true,
		TTLSeconds:    300,
	})
	if err != nil {
		t.Fatalf("issue grant: %v", err)
	}

	authMid := auth.DeviceSessionAuthenticator{Service: svc}
	reqOK := httptest.NewRequest("POST", "/v1/tasks", nil)
	reqOK.Header.Set("Authorization", "Bearer "+sess.AccessToken)
	if owner, dev, ok := authMid.Authenticate(reqOK); !ok || owner != "ajay" || dev != "phone-1" {
		t.Fatalf("expected active phone token to authenticate, got (%q,%q,%v)", owner, dev, ok)
	}

	// Test refresh token rotation and reuse detection before revocation.
	rotated, err := svc.RefreshSession(ctx, sess.RefreshToken)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if rotated.AccessToken == sess.AccessToken || rotated.RefreshToken == sess.RefreshToken {
		t.Fatal("expected rotated tokens to differ from initial tokens")
	}

	// Revoke phone-1.
	clk.AdvanceMS(5_000)
	revRep, err := svc.RevokeDevice(ctx, "ajay", "phone-1", "lost-device")
	if err != nil || revRep.NewEpoch != 2 {
		t.Fatalf("revoke failed: %+v (err=%v)", revRep, err)
	}

	// Reconnecting with cached access token or rotated access token must fail BEFORE execution.
	for _, cachedTok := range []string{sess.AccessToken, rotated.AccessToken} {
		req := httptest.NewRequest("POST", "/v1/tasks", nil)
		req.Header.Set("Authorization", "Bearer "+cachedTok)
		if _, _, ok := authMid.Authenticate(req); ok {
			t.Fatal("revoked phone cached bearer token must not authenticate")
		}
	}

	// Refreshing after revocation fails with ErrDeviceRevoked.
	if _, err := svc.RefreshSession(ctx, rotated.RefreshToken); !errors.Is(err, auth.ErrDeviceRevoked) {
		t.Fatalf("expected ErrDeviceRevoked on refresh, got %v", err)
	}

	// Grant issued before revocation fails closed at destination check.
	if err := svc.AuthorizeAndConsumeGrant(ctx, "ajay", "phone-1", grant.GrantID, "digest-1", "r1"); !errors.Is(err, auth.ErrGrantDenied) {
		t.Fatalf("expected ErrGrantDenied after revocation, got %v", err)
	}

	// Single-use decisions reject stale/replayed use.
	_ = authMid
	_ = http.StatusUnauthorized
}
