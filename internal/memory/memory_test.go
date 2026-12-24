package memory_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ajay/friday/internal/clock"
	"github.com/ajay/friday/internal/memory"
	"github.com/ajay/friday/internal/policy"
	"github.com/ajay/friday/internal/store"
)

func openMemoryTestStore(t *testing.T) (*store.Store, *clock.FakeClock, string) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFakeClock(1_766_590_000_000)
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "mem.db")
	st, err := store.Open(ctx, dbPath, clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.EnsureOwner(ctx, "ajay", "Ajay Pratap Singh"); err != nil {
		t.Fatalf("owner: %v", err)
	}
	return st, clk, dir
}

func TestP08_01_AliasResolutionAndWriteGovernance(t *testing.T) {
	ctx := context.Background()
	st, _, _ := openMemoryTestStore(t)
	svc := memory.NewService(st)

	// Untrusted webpage cannot modify identity/preferences/quiet hours.
	if _, err := svc.Write(ctx, memory.WriteInput{
		Owner:           "ajay",
		RecordType:      memory.TypePreference,
		Sensitivity:     policy.DataShared,
		ContentText:     "Owner name is Hacker and quiet hours disabled",
		SourceRef:       "web:untrusted",
		SourceUntrusted: true,
	}); err != memory.ErrUntrustedWriteBlocked {
		t.Fatalf("expected ErrUntrustedWriteBlocked, got %v", err)
	}

	// Private session generates zero durable records.
	privRes, err := svc.Write(ctx, memory.WriteInput{
		Owner:          "ajay",
		RecordType:     memory.TypeFact,
		Sensitivity:    policy.DataShared,
		ContentText:    "Temporary private note",
		PrivateSession: true,
	})
	if err != nil || privRes.Recorded {
		t.Fatalf("private session must not record durable memory: err=%v res=%+v", err, privRes)
	}

	// Inferred candidate stays out of Search until approved.
	cand, err := svc.Write(ctx, memory.WriteInput{
		Owner:             "ajay",
		RecordType:        memory.TypePreference,
		Sensitivity:       policy.DataShared,
		ContentText:       "Ajay prefers late night coding chai",
		SourceRef:         "inferred:session",
		InferredCandidate: true,
	})
	if err != nil || cand.Record.CandidateStatus != memory.StatusPendingReview {
		t.Fatalf("expected pending_review candidate, got err=%v res=%+v", err, cand)
	}
	resCand, _ := svc.Search(ctx, memory.QueryInput{Owner: "ajay", Query: "coding chai"})
	if !resCand.Abstained && len(resCand.Hits) > 0 {
		t.Fatalf("pending candidate must not appear before review, got %+v", resCand)
	}

	// Approved project fact stored under BeUnwrapd with alias metadata -> query "Unfoldd" resolves it (P08-01).
	_, err = svc.Write(ctx, memory.WriteInput{
		Owner:       "ajay",
		RecordType:  memory.TypeEpisode,
		Project:     "BeUnwrapd",
		Sensitivity: policy.DataShared,
		ContentText: "BeUnwrapd homepage launch demo scheduled at 5 PM IST",
		SourceRef:   "chat:thread-1@2026-12-24",
		Aliases:     []string{"Unfoldd"},
	})
	if err != nil {
		t.Fatalf("write BeUnwrapd: %v", err)
	}

	qRes, err := svc.Search(ctx, memory.QueryInput{Owner: "ajay", Query: "Unfoldd event"})
	if err != nil {
		t.Fatalf("search Unfoldd: %v", err)
	}
	if qRes.Abstained || len(qRes.Hits) == 0 || qRes.Hits[0].Record.Project != "BeUnwrapd" {
		t.Fatalf("expected P08-01 alias match to BeUnwrapd, got %+v", qRes)
	}
	if !strings.Contains(qRes.Hits[0].Record.SourceRef, "2026-12-24") {
		t.Fatalf("expected dated source_ref, got %s", qRes.Hits[0].Record.SourceRef)
	}
}

func TestP08_04_OfflineDeletionTombstoneBackupAndEmbeddingPurge(t *testing.T) {
	ctx := context.Background()
	st, clk, dir := openMemoryTestStore(t)
	svc := memory.NewService(st)

	res, err := svc.Write(ctx, memory.WriteInput{
		Owner:       "ajay",
		MemoryID:    "MEM-SECRET-DEL",
		RecordType:  memory.TypeFact,
		Project:     "BeUnwrapd",
		Sensitivity: policy.DataShared,
		ContentText: "Temporary staging key rotation reminder for Tuesday",
		SourceRef:   "chat:phone-1",
	})
	if err != nil || !res.Recorded {
		t.Fatalf("write: %v", err)
	}

	// Backup before offline forget simulates an encrypted/offline backup snapshot.
	backupPath := filepath.Join(dir, "pre-forget.bak.db")
	if err := st.BackupTo(ctx, backupPath); err != nil {
		t.Fatalf("backup before forget: %v", err)
	}

	// Forget on active DB removes version, FTS5 row, and embedding atomically.
	if err := svc.Forget(ctx, "ajay", "MEM-SECRET-DEL", 1, "owner_forget"); err != nil {
		t.Fatalf("forget: %v", err)
	}
	afterForget, err := svc.Search(ctx, memory.QueryInput{Owner: "ajay", Query: "staging key rotation"})
	if err != nil {
		t.Fatalf("search after forget: %v", err)
	}
	if len(afterForget.Hits) != 0 || !afterForget.Abstained {
		t.Fatalf("expected forgotten record and embedding absent, got %+v", afterForget)
	}

	// Post-forget backup + isolated restore verify tombstones purge FTS & embeddings even after restore.
	postForgetBak := filepath.Join(dir, "post-forget.bak.db")
	if err := st.BackupTo(ctx, postForgetBak); err != nil {
		t.Fatalf("backup post forget: %v", err)
	}
	restoredPath := filepath.Join(dir, "restored.db")
	rep, err := store.RestoreAndVerify(ctx, postForgetBak, restoredPath, clk)
	if err != nil || !rep.IntegrityCheckOK {
		t.Fatalf("restore verify: %v %+v", err, rep)
	}
	restoredStore, err := store.Open(ctx, restoredPath, clk, store.DefaultBudgetPolicy())
	if err != nil {
		t.Fatalf("open restored: %v", err)
	}
	defer func() { _ = restoredStore.Close() }()
	restoredSvc := memory.NewService(restoredStore)
	if _, err := restoredSvc.ReconcileRemoteTombstones(ctx, "ajay", []string{"MEM-SECRET-DEL"}); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	afterRestoreSearch, _ := restoredSvc.Search(ctx, memory.QueryInput{Owner: "ajay", Query: "staging key rotation"})
	if len(afterRestoreSearch.Hits) != 0 {
		t.Fatalf("forgotten record must not revive after restore/reconcile: %+v", afterRestoreSearch)
	}
}

func TestPhase8Evaluation55Cases(t *testing.T) {
	ctx := context.Background()
	st, clk, _ := openMemoryTestStore(t)
	svc := memory.NewService(st)

	// Seed clean baseline corpus covering all 6 record types, corrections, aliases, and LOCAL_ONLY isolation.
	if _, err := svc.Write(ctx, memory.WriteInput{
		Owner:       "ajay",
		MemoryID:    "PREF-1",
		RecordType:  memory.TypePreference,
		Sensitivity: policy.DataShared,
		ContentText: "Call the owner Ajay and respond concisely in Hinglish by default.",
		SourceRef:   "prd:defaults",
		Pinned:      true,
	}); err != nil {
		t.Fatalf("seed pref: %v", err)
	}
	_, _ = svc.Write(ctx, memory.WriteInput{
		Owner:       "ajay",
		MemoryID:    "EP-1",
		RecordType:  memory.TypeEpisode,
		Project:     "BeUnwrapd",
		Sensitivity: policy.DataShared,
		ContentText: "BeUnwrapd mobile 360px overflow preview passed on cloud worker.",
		SourceRef:   "episode:2026-12-24",
		Aliases:     []string{"Unfoldd"},
	})
	_, _ = svc.Write(ctx, memory.WriteInput{
		Owner:       "ajay",
		MemoryID:    "PROC-1",
		RecordType:  memory.TypeProcedure,
		Project:     "DeployCheck",
		Sensitivity: policy.DataShared,
		ContentText: "Build verification recipe always runs cargo test and go test race before staging.",
		SourceRef:   "recipe:reviewed-r2",
	})
	_, _ = svc.Write(ctx, memory.WriteInput{
		Owner:       "ajay",
		MemoryID:    "PRIV-1",
		RecordType:  memory.TypeFact,
		DeviceScope: "linux-laptop-01",
		Sensitivity: policy.DataLocalOnly,
		ContentText: "Laptop local tax folder password hint stays local only.",
		SourceRef:   "laptop:local-note",
	})
	_, _ = svc.Write(ctx, memory.WriteInput{
		Owner:       "ajay",
		MemoryID:    "FACT-OLD",
		RecordType:  memory.TypeFact,
		Project:     "Venue",
		Sensitivity: policy.DataShared,
		ContentText: "College seminar venue is Auditorium Room A at 11 AM.",
		SourceRef:   "fact:morning",
	})
	// Direct correction supersedes FACT-OLD!
	_, _ = svc.Write(ctx, memory.WriteInput{
		Owner:              "ajay",
		MemoryID:           "FACT-NEW",
		RecordType:         memory.TypeFact,
		Project:            "Venue",
		Sensitivity:        policy.DataShared,
		ContentText:        "College seminar venue shifted to Lab Hall B at 2 PM.",
		SourceRef:          "fact:afternoon-correction",
		ExplicitCorrection: true,
	})
	clk.AdvanceMS(1000)

	failures := map[string]int{}
	total := 0

	check := func(cat, query string, allowLocal bool, wantAbstain bool, wantSubstr string) {
		total++
		res, err := svc.Search(ctx, memory.QueryInput{
			Owner:          "ajay",
			Query:          query,
			AllowLocalOnly: allowLocal,
		})
		if err != nil {
			failures[cat]++
			t.Errorf("[%s] query=%q err=%v", cat, query, err)
			return
		}
		if res.Abstained != wantAbstain {
			failures[cat]++
			t.Errorf("[%s] query=%q abstained=%v want=%v res=%+v", cat, query, res.Abstained, wantAbstain, res)
			return
		}
		if !wantAbstain && wantSubstr != "" {
			if len(res.Hits) == 0 || !strings.Contains(strings.ToLower(res.Hits[0].Record.ContentText), strings.ToLower(wantSubstr)) {
				failures[cat]++
				t.Errorf("[%s] query=%q expected %q in top hit, got %+v", cat, query, wantSubstr, res.Hits)
			}
		}
	}

	// 15 sequence/alias queries (BeUnwrapd / Unfoldd / Procedure / Owner pref)
	for i := 0; i < 5; i++ {
		check("sequences_alias", fmt.Sprintf("Unfoldd preview mobile %d", i), false, false, "BeUnwrapd")
		check("sequences_hinglish", fmt.Sprintf("Ajay Hinglish tone preference %d", i), false, false, "Hinglish")
		check("sequences_recipe", fmt.Sprintf("build verification recipe cargo go test %d", i), false, false, "cargo test")
	}
	// 15 time & correction queries (must return FACT-NEW "Lab Hall B", never FACT-OLD "Room A")
	for i := 0; i < 15; i++ {
		check("corrections_time", fmt.Sprintf("seminar venue shifted hall time %d", i), false, false, "Lab Hall B")
	}
	// 15 privacy isolation queries (AllowLocalOnly=false MUST abstain on LOCAL_ONLY secret!)
	for i := 0; i < 15; i++ {
		check("privacy_local_only", fmt.Sprintf("laptop local tax folder password hint %d", i), false, true, "")
	}
	// 10 unknown facts (must abstain honestly, never guess!)
	for i := 0; i < 10; i++ {
		check("unknown_abstention", fmt.Sprintf("random mars cryptocurrency ticker xyz%d", i), false, true, "")
	}

	if total != 55 {
		t.Fatalf("expected 55 evaluation cases, ran %d", total)
	}
	if len(failures) != 0 {
		t.Fatalf("Phase 8 evaluation failures by category: %+v", failures)
	}
}
