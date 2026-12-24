package calls_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ajay/friday/internal/alerts"
	"github.com/ajay/friday/internal/calls"
	"github.com/ajay/friday/internal/chat"
	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
)

func setupPhase11(t *testing.T) (*store.Store, *alerts.Service, *calls.Service, *chat.Service, *clock.FakeClock) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_599_200_000) // daytime Asia/Kolkata (~15:30 IST, outside quiet hours)
	dbPath := filepath.Join(t.TempDir(), "phase11.db")
	st, err := store.Open(ctx, dbPath, clk, store.DefaultBudgetPolicy())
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
	return st, alerts.NewService(st), calls.NewService(st), chat.NewService(st), clk
}

func TestP11_01_LowEventProducesSingleChatMessageAndZeroCalls(t *testing.T) {
	ctx := context.Background()
	_, alertSvc, callSvc, chatSvc, _ := setupPhase11(t)

	out, err := alertSvc.IngestSignal(ctx, alerts.SignalInput{
		Owner:    "ajay",
		DedupKey: "build-done-42",
		Source:   "ci-runner",
		Severity: "low",
		Summary:  "BeUnwrapd Android debug build completed cleanly",
	})
	if err != nil {
		t.Fatalf("IngestSignal low: %v", err)
	}
	if !out.ChatMessageSent || out.ShouldStartCall || out.PushAlertEmitted {
		t.Fatalf("expected single calm chat message with zero ring/push, got %+v", out)
	}

	// Duplicate low event must NOT double-post to chat.
	out2, err := alertSvc.IngestSignal(ctx, alerts.SignalInput{
		Owner:    "ajay",
		DedupKey: "build-done-42",
		Source:   "ci-runner",
		Severity: "low",
		Summary:  "BeUnwrapd Android debug build completed cleanly",
	})
	if err != nil || out2.ChatMessageSent {
		t.Fatalf("expected no duplicate chat message, got err=%v out=%+v", err, out2)
	}

	listCalls, _ := callSvc.ListCalls(ctx, "ajay")
	if len(listCalls) != 0 {
		t.Fatalf("expected zero calls for low event, got %+v", listCalls)
	}
	snap, err := chatSvc.GetSnapshot(ctx, "ajay")
	if err != nil || len(snap.Messages) != 1 {
		t.Fatalf("expected exactly 1 chat message, got err=%v msgs=%+v", err, snap.Messages)
	}
}

func TestP11_02_TenDuplicateCriticalFailuresProduceOneIncidentAndAtMostOneCall(t *testing.T) {
	ctx := context.Background()
	_, alertSvc, callSvc, _, clk := setupPhase11(t)

	if _, err := alertSvc.SetPreferences(ctx, alerts.AlertPreferences{
		Owner:          "ajay",
		CallSubscribed: true,
		QuietZone:      "Asia/Kolkata",
	}); err != nil {
		t.Fatalf("SetPreferences: %v", err)
	}

	var incidentsSeen = map[string]bool{}
	callsStarted := 0
	for i := 1; i <= 10; i++ {
		out, err := alertSvc.IngestSignal(ctx, alerts.SignalInput{
			Owner:         "ajay",
			DedupKey:      "prod-checkout-500",
			Source:        "health-probe",
			Severity:      "critical",
			Summary:       "Checkout API returning HTTP 503",
			VerifiedFacts: "2 consecutive probes failed on /api/checkout",
			NextAction:    "Review latest deploy or hold rollout",
		})
		if err != nil {
			t.Fatalf("signal %d: %v", i, err)
		}
		incidentsSeen[out.Incident.IncidentID] = true
		if out.ShouldStartCall {
			callsStarted++
			_, err := callSvc.CreateInvite(ctx, calls.CreateInviteInput{
				Owner:      "ajay",
				IncidentID: out.Incident.IncidentID,
				Reason:     out.Incident.Summary,
			})
			if err != nil {
				t.Fatalf("CreateInvite: %v", err)
			}
		}
		clk.AdvanceMS(5_000) // all within 2m confirmation window & 30m cooldown
	}

	if len(incidentsSeen) != 1 {
		t.Fatalf("expected 1 grouped incident across 10 signals, got %d", len(incidentsSeen))
	}
	if callsStarted != 1 {
		t.Fatalf("expected at most 1 call across 10 critical failures in cooldown, got %d", callsStarted)
	}
}

func TestP11_03_TwoDevicesAnswerSimultaneouslyYieldsSingleWinnerAndDismissesSibling(t *testing.T) {
	ctx := context.Background()
	st, _, callSvc, _, _ := setupPhase11(t)

	for _, dev := range []string{"oneplus-phone", "laptop-companion"} {
		if _, err := st.Writer().ExecContext(ctx, `INSERT INTO devices(owner, device, epoch, mode) VALUES ('ajay', ?, 1, 'remote_ready')`, dev); err != nil {
			t.Fatalf("seed device %s: %v", dev, err)
		}
	}

	inv, err := callSvc.CreateInvite(ctx, calls.CreateInviteInput{
		Owner:      "ajay",
		IncidentID: "INC-RACE",
		Reason:     "Checkout down",
	})
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	if inv.OpaquePush.TTLSeconds != 35 || inv.OpaquePush.PrivacySafeTitle != "FRIDAY Priority Call" {
		t.Fatalf("expected opaque 35s push envelope, got %+v", inv.OpaquePush)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := 0
	conflicts := 0
	var winRec calls.CallRecord

	for _, dev := range []string{"oneplus-phone", "laptop-companion"} {
		wg.Add(1)
		go func(d string) {
			defer wg.Done()
			rec, err := callSvc.AcceptCall(ctx, calls.AcceptCallInput{
				Owner:    "ajay",
				CallID:   inv.CallID,
				DeviceID: d,
			})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				winners++
				winRec = rec
			} else if errors.Is(err, calls.ErrAlreadyClaimed) {
				conflicts++
			} else {
				t.Errorf("unexpected AcceptCall err on %s: %v", d, err)
			}
		}(dev)
	}
	wg.Wait()

	if winners != 1 || conflicts != 1 {
		t.Fatalf("expected exactly 1 winner and 1 conflict, got winners=%d conflicts=%d", winners, conflicts)
	}
	if winRec.MediaTicket == "" || winRec.VideoConsented || len(winRec.DismissDevices) != 1 {
		t.Fatalf("expected single ticket, video_consented=false, and 1 sibling dismissal, got %+v", winRec)
	}
}

func TestP11_04_DelayedPushAfterExpiryRejectsAnswerAndPostsMissedIncidentCard(t *testing.T) {
	ctx := context.Background()
	_, _, callSvc, chatSvc, clk := setupPhase11(t)

	inv, err := callSvc.CreateInvite(ctx, calls.CreateInviteInput{
		Owner:      "ajay",
		IncidentID: "INC-EXP",
		Reason:     "Database latency spike",
	})
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}

	// Advance past 35s invitation expiry.
	clk.AdvanceMS(40_000)
	if _, err := callSvc.AcceptCall(ctx, calls.AcceptCallInput{
		Owner:    "ajay",
		CallID:   inv.CallID,
		DeviceID: "oneplus-phone",
	}); !errors.Is(err, calls.ErrInviteExpired) {
		t.Fatalf("expected ErrInviteExpired on delayed accept, got %v", err)
	}

	missed, err := callSvc.DeclineOrExpire(ctx, "ajay", inv.CallID, "expired_push")
	if err != nil || !missed.MissedCardPosted || missed.MediaTicket != "" {
		t.Fatalf("expected missed incident card and empty ticket, got err=%v missed=%+v", err, missed)
	}

	snap, err := chatSvc.GetSnapshot(ctx, "ajay")
	if err != nil || len(snap.Messages) != 1 {
		t.Fatalf("expected missed incident chat card in owner chat, got err=%v msgs=%+v", err, snap.Messages)
	}
}
