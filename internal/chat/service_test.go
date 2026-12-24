package chat_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ajay/friday/internal/chat"
	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/store"
)

func setupChatTest(t *testing.T) (*store.Store, *chat.Service, *clock.FakeClock) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_590_000_000)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "chat.db"), clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "ajay", "Ajay"); err != nil {
		t.Fatalf("owner: %v", err)
	}
	return st, chat.NewService(st), clk
}

func TestIdempotentMessageRetryTombstoneAndSnapshotRecovery(t *testing.T) {
	ctx := context.Background()
	_, svc, clk := setupChatTest(t)

	// 1. Offline client retries same client_id twice -> one message committed.
	in := chat.PostMessageInput{
		Owner:        "ajay",
		SenderDevice: "android-1",
		ThreadID:     "thread-main",
		ClientID:     "client-msg-001",
		Body:         "BeUnwrapd mobile layout check karo",
	}
	m1, err := svc.PostMessage(ctx, in)
	if err != nil || m1.Deduplicated {
		t.Fatalf("first post: %+v (err=%v)", m1, err)
	}
	m2, err := svc.PostMessage(ctx, in)
	if err != nil || !m2.Deduplicated || m2.MessageID != m1.MessageID || m2.Seq != m1.Seq {
		t.Fatalf("retry should deduplicate: %+v (err=%v)", m2, err)
	}

	// 2. Edit then delete -> stale edit after deletion must be rejected (P07-02).
	clk.AdvanceMS(1_000)
	edited, err := svc.EditMessage(ctx, "ajay", m1.MessageID, "Updated body", 1)
	if err != nil || edited.Version != 2 {
		t.Fatalf("edit: %+v (err=%v)", edited, err)
	}
	clk.AdvanceMS(1_000)
	if _, err := svc.DeleteMessage(ctx, "ajay", m1.MessageID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.EditMessage(ctx, "ajay", m1.MessageID, "Zombie edit", 2); !errors.Is(err, chat.ErrMessageDeleted) {
		t.Fatalf("expected ErrMessageDeleted on edit after tombstone, got %v", err)
	}

	// 3. Snapshot preserves tombstone; cursor compaction forces snapshot_required.
	snap, err := svc.GetSnapshot(ctx, "ajay")
	if err != nil || len(snap.Messages) != 1 || snap.Messages[0].DeletedUTC == 0 {
		t.Fatalf("expected 1 tombstoned message in snapshot, got %+v (err=%v)", snap, err)
	}
	if err := svc.CompactBefore(ctx, "ajay", snap.Cursor+1); err != nil {
		t.Fatalf("compact: %v", err)
	}
	deltas, err := svc.ListSyncEvents(ctx, "ajay", 0, 25)
	if err != nil || !deltas.SnapshotRequired {
		t.Fatalf("expected snapshot_required=true after compaction, got %+v (err=%v)", deltas, err)
	}
}
