package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
)

// Phase3DrillReport records the exact steps of the Phase 3 reproducible drill.
type Phase3DrillReport struct {
	Owner                  string `json:"owner"`
	ExpiredQRRejectedAt121 bool   `json:"expired_qr_rejected_at_121s"`
	SecondQRApproved       bool   `json:"second_qr_approved"`
	PairedDeviceID         string `json:"paired_device_id"`
	ActiveSessionValid     bool   `json:"active_session_valid"`
	RevokedNewEpoch        int64  `json:"revoked_new_epoch"`
	RevokedSessionRejected bool   `json:"revoked_session_rejected"`
}

// RunPhase3Drill runs the deterministic Phase 3 drill:
// QR at t=0 -> try at t=121 -> reject -> issue new QR -> approve once -> revoke -> old session rejected.
func RunPhase3Drill(ctx context.Context, st *store.Store, clk *clock.FakeClock) (Phase3DrillReport, error) {
	var rep Phase3DrillReport
	svc := NewService(st)
	clk.SetUnixMS(0)

	ownerPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return rep, err
	}
	ownerPEM, err := EncodeEd25519PublicKeyPEM(ownerPub)
	if err != nil {
		return rep, err
	}
	boot, err := svc.BootstrapOwner(ctx, "ajay-drill", "Ajay Drill", "pk-drill-1", ownerPEM, "passkey_ed25519")
	if err != nil {
		return rep, fmt.Errorf("bootstrap owner: %w", err)
	}
	rep.Owner = boot.Owner

	// 1. Issue first QR at t=0, try claiming at t=121s -> must reject without binding key.
	qr1, err := svc.CreatePairingChallenge(ctx, rep.Owner, "Android Drill")
	if err != nil {
		return rep, err
	}
	devPub, devPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return rep, err
	}
	devPEM, err := EncodeEd25519PublicKeyPEM(devPub)
	if err != nil {
		return rep, err
	}

	clk.AdvanceMS(121_000)
	sig1 := base64.RawURLEncoding.EncodeToString(ed25519.Sign(devPriv, []byte(qr1.PairingID+"|"+qr1.Challenge+"|Android Drill")))
	_, err = svc.ClaimPairing(ctx, ClaimPairingInput{
		PairingID:          qr1.PairingID,
		Challenge:          qr1.Challenge,
		DeviceName:         "Android Drill",
		Platform:           "android",
		PublicKeyPEM:       devPEM,
		ChallengeSignature: sig1,
	})
	if !errors.Is(err, ErrPairingExpired) {
		return rep, fmt.Errorf("expected ErrPairingExpired at 121s, got %v", err)
	}
	rep.ExpiredQRRejectedAt121 = true

	// 2. Issue a fresh QR and approve once.
	qr2, err := svc.CreatePairingChallenge(ctx, rep.Owner, "Android Drill")
	if err != nil {
		return rep, err
	}
	sig2 := base64.RawURLEncoding.EncodeToString(ed25519.Sign(devPriv, []byte(qr2.PairingID+"|"+qr2.Challenge+"|Android Drill")))
	if _, err := svc.ClaimPairing(ctx, ClaimPairingInput{
		PairingID:          qr2.PairingID,
		Challenge:          qr2.Challenge,
		DeviceName:         "Android Drill",
		Platform:           "android",
		PublicKeyPEM:       devPEM,
		ChallengeSignature: sig2,
		RequestedMode:      "active",
	}); err != nil {
		return rep, fmt.Errorf("claim qr2: %w", err)
	}

	sess, err := svc.ApprovePairing(ctx, ApprovePairingInput{
		Owner:     rep.Owner,
		PairingID: qr2.PairingID,
		ShortCode: qr2.ShortCode,
	})
	if err != nil {
		return rep, fmt.Errorf("approve qr2: %w", err)
	}
	rep.SecondQRApproved = true
	rep.PairedDeviceID = sess.DeviceID

	_, _, activeOK := svc.VerifyAccessToken(ctx, sess.AccessToken)
	rep.ActiveSessionValid = activeOK
	if !activeOK {
		return rep, errors.New("newly approved session token failed verification")
	}

	// 3. Revoke the device and confirm old session token fails immediately.
	revRep, err := svc.RevokeDevice(ctx, rep.Owner, sess.DeviceID, "drill-revoke")
	if err != nil {
		return rep, fmt.Errorf("revoke device: %w", err)
	}
	rep.RevokedNewEpoch = revRep.NewEpoch

	_, _, afterRevokeOK := svc.VerifyAccessToken(ctx, sess.AccessToken)
	rep.RevokedSessionRejected = !afterRevokeOK
	if afterRevokeOK {
		return rep, errors.New("revoked session token still accepted")
	}
	return rep, nil
}
