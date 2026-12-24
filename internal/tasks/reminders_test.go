package tasks_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
)

func openReminderTestStore(t *testing.T, clk *clock.FakeClock) *store.Store {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "rem.db"), clk, store.DefaultBudgetPolicy())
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
	return st
}

func TestP08_02_ApprovedCalendarChangeReplacesOldReminderAndDeduplicates(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewFakeClock(0)
	st := openReminderTestStore(t, clk)

	rep, err := tasks.RunPhase8Drill(ctx, st, clk, "ajay")
	if err != nil {
		t.Fatalf("drill: %v", err)
	}
	if rep.DeliveriesAfter1230 != 0 || rep.DeliveriesAfter1330 != 1 || rep.DeliveriesOnReplay != 0 {
		t.Fatalf("expected 0 / 1 / 0 deliveries around shift & replay, got %+v", rep)
	}
	if rep.OldOccurrenceCancelled == "" || rep.OldOccurrenceCancelled == rep.NewOccurrenceID {
		t.Fatalf("expected replaced occurrence id, got old=%q new=%q", rep.OldOccurrenceCancelled, rep.NewOccurrenceID)
	}
}

func TestP08_03_AmbiguousCommitmentShiftAsksBeforeModifyingEither(t *testing.T) {
	ctx := context.Background()
	loc, _ := time.LoadLocation(tasks.DefaultOwnerZone)
	clk := clock.NewFakeClock(time.Date(2026, 12, 24, 10, 0, 0, 0, loc).UTC().UnixMilli())
	st := openReminderTestStore(t, clk)
	svc := tasks.NewReminderService(st)

	_, err := svc.CreateReminder(ctx, tasks.CreateReminderInput{
		Owner:     "ajay",
		Title:     "Presentation Rehearsal",
		LocalTime: "2026-12-25 13:00",
	})
	if err != nil {
		t.Fatalf("create 1: %v", err)
	}
	_, err = svc.CreateReminder(ctx, tasks.CreateReminderInput{
		Owner:     "ajay",
		Title:     "Client Demo Presentation",
		LocalTime: "2026-12-25 16:00",
	})
	if err != nil {
		t.Fatalf("create 2: %v", err)
	}

	shiftRes, err := svc.ShiftReminder(ctx, tasks.ShiftReminderInput{
		Owner:          "ajay",
		TargetHint:     "it",
		NewHourLocal:   14,
		NewMinuteLocal: 0,
		HasHourMinute:  true,
	})
	if err != nil {
		t.Fatalf("shift ambiguous: %v", err)
	}
	if shiftRes.Updated || !shiftRes.Ambiguous || len(shiftRes.Candidates) != 2 || shiftRes.ClarificationQuestion == "" {
		t.Fatalf("expected clarification prompt without modification, got %+v", shiftRes)
	}

	active, err := svc.ListReminders(ctx, "ajay", "active")
	if err != nil || len(active) != 2 {
		t.Fatalf("list reminders: %v len=%d", err, len(active))
	}
	for _, r := range active {
		if r.Version != 1 {
			t.Fatalf("neither ambiguous schedule may be mutated, got version=%d", r.Version)
		}
	}
}

func TestRelativeKalDatePreviewResolvesInAsiaKolkata(t *testing.T) {
	ctx := context.Background()
	loc, _ := time.LoadLocation(tasks.DefaultOwnerZone)
	// 2026-12-24 23:30 IST -> "kal 14:00" resolves cleanly to 2026-12-25 14:00 IST.
	clk := clock.NewFakeClock(time.Date(2026, 12, 24, 23, 30, 0, 0, loc).UTC().UnixMilli())
	st := openReminderTestStore(t, clk)
	svc := tasks.NewReminderService(st)

	unconfirmed, err := svc.CreateReminder(ctx, tasks.CreateReminderInput{
		Owner:          "ajay",
		Title:          "Submit Project",
		RelativePhrase: "kal 14:00",
	})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if !unconfirmed.NeedsPreviewConfirmation || unconfirmed.Preview.ResolvedDateISO != "2026-12-25" {
		t.Fatalf("expected date preview for kal=2026-12-25, got %+v", unconfirmed)
	}

	confirmed, err := svc.CreateReminder(ctx, tasks.CreateReminderInput{
		Owner:           "ajay",
		Title:           "Submit Project",
		RelativePhrase:  "kal 14:00",
		ConfirmRelative: true,
	})
	if err != nil || confirmed.Schedule == nil || confirmed.Schedule.LocalTime != "2026-12-25 14:00" {
		t.Fatalf("expected confirmed 2026-12-25 14:00 reminder, got err=%v res=%+v", err, confirmed)
	}
}
