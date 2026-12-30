package httpapi

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
)

func TestVoiceDispatchReplayAndDelivery(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "voice.db"), clock.NewFakeClock(1766590000000), store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(db, nil, nil)
	var launched []TaskLaunchRequest
	srv.SetTaskLauncher(func(r TaskLaunchRequest) { launched = append(launched, r) })
	invoke := func(text string) {
		turn := voiceTurn{Text: text, Thread: "actual-thread", Project: "sample"}
		voice := context.WithValue(ctx, turnKey{}, turn)
		srv.executeLiveToolCalls(voice, "owner", "admin", "desk/one", nil, DefaultScopesForRole("admin"), []any{map[string]any{"id": "abc", "name": "run_browser_task", "args": map[string]any{"goal": "open browser"}}})
	}
	invoke("browser mat kholo")
	if len(launched) != 0 {
		t.Fatal("negated transcript launched")
	}
	invoke("open browser")
	invoke("open browser")
	if len(launched) != 1 {
		t.Fatal("duplicate", launched)
	}
	lease, e := srv.LeaseLaunch(ctx, launched[0])
	if e != nil {
		t.Fatal(e)
	}
	_, e = srv.tasks.Checkpoint(ctx, "owner", lease.TaskID, tasks.Checkpoint{Op: "succeeded", Generation: lease.Generation, Worker: lease.Worker, Evidence: "Sample page heading", Receipt: "Visible heading"})
	if e != nil {
		t.Fatal(e)
	}
	for range 2 {
		// Lost delivery ack after the original chat insert.
		if _, e = db.Writer().Exec("UPDATE live_runs SET report='Visible heading'"); e != nil {
			t.Fatal(e)
		}
		srv.flushLive(ctx)
	}
	messages, e := srv.chatSvc.ListThreadMessages(ctx, "owner", "actual-thread", 10)
	if e != nil || len(messages) != 1 {
		t.Fatal(messages, e)
	}
	others, e := srv.chatSvc.ListThreadMessages(ctx, "owner", "thread-proactive", 10)
	if e != nil || len(others) != 0 {
		t.Fatal(others, e)
	}
}
func TestReminderCallRequiresExplicitTrigger(t *testing.T) {
	for _, tc := range []struct {
		hour            int
		explicit, allow bool
	}{{7, true, false}, {8, true, true}, {10, false, false}, {21, true, true}, {22, true, false}} {
		ms := time.Date(2026, 12, 29, tc.hour, 0, 0, 0, time.UTC).UnixMilli()
		if reminderCall(tc.explicit, "Reminder: urgent meeting", "UTC", ms) != tc.allow {
			t.Fatal(tc)
		}
	}
}
