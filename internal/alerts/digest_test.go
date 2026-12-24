package alerts_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ajay/friday/internal/alerts"
	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
)

func openTestAlertsService(t *testing.T, initialMS int64) (*alerts.Service, *clock.FakeClock, context.Context) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(initialMS)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "alerts.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "ajay", "Ajay"); err != nil {
		t.Fatalf("ensure owner: %v", err)
	}
	return alerts.NewService(st), clk, ctx
}

func TestP14_03DuplicateMorningTriggerProducesOneDigestWithSourceLinksAndControls(t *testing.T) {
	// 2026-12-25 09:00:00 IST (outside 23:00..07:00 quiet hours) -> 2026-12-25T03:30:00Z
	svc, clk, ctx := openTestAlertsService(t, 1_798_169_400_000)

	// Group a repeated health alert before morning digest.
	for i := 0; i < 3; i++ {
		if _, err := svc.IngestSignal(ctx, alerts.SignalInput{
			Owner:    "ajay",
			DedupKey: "disk-pressure-vps",
			Source:   "monitor",
			Severity: "warning",
			Summary:  "Worker cache reached 78%",
		}); err != nil {
			t.Fatalf("IngestSignal: %v", err)
		}
	}

	req := alerts.DigestRequest{
		Owner:           "ajay",
		TriggerKey:      "morning-2026-12-25",
		DigestKind:      "morning_brief",
		VerifiedChanges: []string{"Phase 13 pushed to origin/main (95f428b)"},
		Blockers:        []string{"Awaiting owner review on Recipe v2"},
		SourceLinks: []alerts.DigestSourceLink{
			{Label: "Phase 13 Commit", URI: "https://github.com/ajaypratap9/Friday/commit/95f428b", Kind: "commit"},
		},
	}

	d1, err := svc.GenerateAndDeliverDigest(ctx, req)
	if err != nil {
		t.Fatalf("first GenerateAndDeliverDigest: %v", err)
	}
	if d1.DuplicateSuppressed || d1.DeliveredUTC == 0 {
		t.Fatalf("expected initial morning digest delivered, got %+v", d1)
	}
	if len(d1.SourceLinks) < 2 || d1.GroupedAlertsCount != 3 {
		t.Fatalf("expected source links + 3 grouped alerts, got %+v", d1)
	}
	if d1.MuteAction == "" || d1.SnoozeAction == "" || d1.WhySeeingThis == "" {
		t.Fatalf("expected mute/snooze/why metadata, got %+v", d1)
	}

	// P14-03: Duplicate morning trigger emits zero second notification and returns deduped digest.
	clk.AdvanceMS(30_000)
	d2, err := svc.GenerateAndDeliverDigest(ctx, req)
	if err != nil {
		t.Fatalf("second GenerateAndDeliverDigest: %v", err)
	}
	if !d2.DuplicateSuppressed || d2.DigestID != d1.DigestID {
		t.Fatalf("expected duplicate trigger deduped to %s, got %+v", d1.DigestID, d2)
	}

	list, err := svc.ListDigests(ctx, "ajay")
	if err != nil || len(list) != 1 {
		t.Fatalf("expected exactly 1 morning digest stored, got %d err=%v", len(list), err)
	}

	// Mute & Snooze controls cleanly suppress subsequent triggers.
	if _, err := svc.SetDigestMute(ctx, "ajay", true, 4); err != nil {
		t.Fatalf("SetDigestMute: %v", err)
	}
	mutedRes, err := svc.GenerateAndDeliverDigest(ctx, alerts.DigestRequest{
		Owner:      "ajay",
		TriggerKey: "since-wake-2",
		DigestKind: "since_last_wake",
	})
	if err != nil || mutedRes.SuppressedReason != "muted_by_owner" {
		t.Fatalf("expected muted suppression, got %+v err=%v", mutedRes, err)
	}
}
