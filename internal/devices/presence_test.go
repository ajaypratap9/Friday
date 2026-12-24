package devices_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ajay/friday/internal/auth"
	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/devices"
	"github.com/ajay/friday/internal/store"
)

func setupPairedDevice(t *testing.T, mode string) (*store.Store, *auth.Service, *devices.Service, *clock.FakeClock, auth.ApprovedSession) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_590_000_000)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "dev.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	authSvc := auth.NewService(st)
	devSvc := devices.NewService(st)

	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	pemStr, _ := auth.EncodeEd25519PublicKeyPEM(pub)
	if _, err := authSvc.BootstrapOwner(ctx, "ajay", "Ajay", "cred-1", pemStr, "passkey_ed25519"); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	chal, err := authSvc.CreatePairingChallenge(ctx, "ajay", "Ajay Laptop")
	if err != nil {
		t.Fatalf("create challenge: %v", err)
	}
	devPub, devPriv, _ := ed25519.GenerateKey(rand.Reader)
	devPEM, _ := auth.EncodeEd25519PublicKeyPEM(devPub)
	sig := base64.RawURLEncoding.EncodeToString(ed25519.Sign(devPriv, []byte(chal.PairingID+"|"+chal.Challenge+"|Ajay Laptop")))

	if _, err := authSvc.ClaimPairing(ctx, auth.ClaimPairingInput{
		PairingID:          chal.PairingID,
		Challenge:          chal.Challenge,
		DeviceName:         "Ajay Laptop",
		Platform:           "linux",
		PublicKeyPEM:       devPEM,
		ChallengeSignature: sig,
		RequestedMode:      mode,
	}); err != nil {
		t.Fatalf("claim: %v", err)
	}
	sess, err := authSvc.ApprovePairing(ctx, auth.ApprovePairingInput{
		Owner:        "ajay",
		PairingID:    chal.PairingID,
		ShortCode:    chal.ShortCode,
		DeviceID:     "laptop-1",
		ApprovedMode: mode,
	})
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	return st, authSvc, devSvc, clk, sess
}

func TestP03_03_DisconnectedLaptopTransitionsConnectedToLastSeenAfterHeartbeatExpiry(t *testing.T) {
	ctx := context.Background()
	_, _, devSvc, clk, sess := setupPairedDevice(t, "remote_ready")

	// At t=0, newly paired device with fresh heartbeat is connected & remote_ready.
	d0, err := devSvc.GetDevice(ctx, "ajay", sess.DeviceID)
	if err != nil {
		t.Fatalf("get device: %v", err)
	}
	if d0.PresenceStatus != "connected" || !d0.RemoteReady {
		t.Fatalf("expected connected + remote_ready at t=0, got %+v", d0)
	}

	// Within 90s (e.g. 60s), device remains connected.
	clk.AdvanceMS(60_000)
	d60, _ := devSvc.GetDevice(ctx, "ajay", sess.DeviceID)
	if d60.PresenceStatus != "connected" {
		t.Fatalf("expected connected at 60s, got %s", d60.PresenceStatus)
	}

	// Advance past 90s heartbeat expiry (e.g. +31s -> 91s total): status becomes last_seen.
	clk.AdvanceMS(31_000)
	d91, _ := devSvc.GetDevice(ctx, "ajay", sess.DeviceID)
	if d91.PresenceStatus != "last_seen" || d91.RemoteReady {
		t.Fatalf("expected last_seen and remote_ready=false past 90s expiry, got %+v", d91)
	}

	readiness, err := devSvc.CheckDispatchAvailability(ctx, "ajay", sess.DeviceID)
	if err != nil || readiness.Available || readiness.Reason != "DEVICE_OFFLINE_OR_STALE" {
		t.Fatalf("expected DEVICE_OFFLINE_OR_STALE, got %+v (err=%v)", readiness, err)
	}

	// Fresh heartbeat restores connected status using server timestamp.
	dPing, err := devSvc.RecordHeartbeat(ctx, "ajay", sess.DeviceID)
	if err != nil || dPing.PresenceStatus != "connected" {
		t.Fatalf("expected connected after heartbeat, got %+v (err=%v)", dPing, err)
	}
}

func TestCapabilityRevisionMonotonicityAndWakeOnlyRestriction(t *testing.T) {
	ctx := context.Background()
	_, authSvc, devSvc, _, sess := setupPairedDevice(t, "wake_only")

	// Wake-only laptop has no background control connection and cannot accept control grants.
	d, _ := devSvc.GetDevice(ctx, "ajay", sess.DeviceID)
	if d.PresenceStatus != "wake_only" || d.RemoteReady {
		t.Fatalf("expected wake_only presence, got %+v", d)
	}
	readiness, _ := devSvc.CheckDispatchAvailability(ctx, "ajay", sess.DeviceID)
	if readiness.Available || readiness.Reason != "DEVICE_WAKE_ONLY" {
		t.Fatalf("expected DEVICE_WAKE_ONLY, got %+v", readiness)
	}
	if _, err := authSvc.IssueGrant(ctx, auth.GrantInput{
		Owner:        "ajay",
		Device:       sess.DeviceID,
		Scope:        "desktop.assist",
		Target:       "notes",
		ActionDigest: "abc",
	}); !errors.Is(err, auth.ErrWakeOnlyRestricted) {
		t.Fatalf("expected ErrWakeOnlyRestricted, got %v", err)
	}

	// Revision 2 succeeds; stale/equal revision 2 or 1 must fail with ErrStaleRevision.
	updated, err := devSvc.UpdateCapabilities(ctx, "ajay", sess.DeviceID, devices.CapabilitiesInput{
		Revision:     2,
		Mode:         "remote_ready",
		Capabilities: []string{"open_sample", "portal_screencast"},
	})
	if err != nil || updated.AccessRevision != 2 || !updated.RemoteReady {
		t.Fatalf("expected revision 2 update to succeed, got %+v (err=%v)", updated, err)
	}
	if _, err := devSvc.UpdateCapabilities(ctx, "ajay", sess.DeviceID, devices.CapabilitiesInput{
		Revision:     2,
		Mode:         "wake_only",
		Capabilities: []string{},
	}); !errors.Is(err, devices.ErrStaleRevision) {
		t.Fatalf("expected ErrStaleRevision on equal revision, got %v", err)
	}
}

func TestPhase12CapabilityRevocationUpdatesManifestAndBlocksStaleRevision(t *testing.T) {
	ctx := context.Background()
	_, _, devSvc, _, sess := setupPairedDevice(t, "remote_ready")

	rev2, err := devSvc.UpdateCapabilities(ctx, "ajay", sess.DeviceID, devices.CapabilitiesInput{
		Revision:     2,
		Mode:         "remote_ready",
		Capabilities: []string{"mic:granted", "contacts:granted", "wifi:system_panel"},
	})
	if err != nil || rev2.AccessRevision != 2 || len(rev2.Capabilities) != 3 {
		t.Fatalf("expected rev2 capabilities, got %+v (err=%v)", rev2, err)
	}

	// Simulate local revocation of mic & contacts on handset -> fresh manifest rev 3 removes granted grants.
	rev3, err := devSvc.UpdateCapabilities(ctx, "ajay", sess.DeviceID, devices.CapabilitiesInput{
		Revision:     3,
		Mode:         "remote_ready",
		Capabilities: []string{"mic:revoked", "contacts:picker_only", "wifi:system_panel"},
	})
	if err != nil || rev3.AccessRevision != 3 || rev3.Capabilities[0] != "mic:revoked" {
		t.Fatalf("expected rev3 mic:revoked manifest, got %+v (err=%v)", rev3, err)
	}

	// Stale revision 2 replay MUST be rejected cleanly.
	if _, err := devSvc.UpdateCapabilities(ctx, "ajay", sess.DeviceID, devices.CapabilitiesInput{
		Revision:     2,
		Mode:         "remote_ready",
		Capabilities: []string{"mic:granted"},
	}); !errors.Is(err, devices.ErrStaleRevision) {
		t.Fatalf("expected ErrStaleRevision on old rev 2, got %v", err)
	}
}
