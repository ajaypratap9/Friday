package tasks_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/ajay/friday/internal/store"
	"github.com/ajay/friday/internal/tasks"
)

func TestLiveCrashAndRecovery(t *testing.T) {
	ctx := context.Background()
	const owner = "test-owner"
	st, svc, clk, path := setupTaskTest(t, store.DefaultBudgetPolicy())
	makeTask := func(key string) string {
		in := tasks.CreateTaskInput{Owner: owner, RequestKey: key, Operation: "browser.vision_agent", Target: "cloud-worker-01", InputRevision: "v1", TTLSeconds: 86400, Live: &tasks.LivePlan{Goal: "35 actions", Thread: "original"}}
		r, e := svc.CreateTask(ctx, in)
		if e != nil {
			t.Fatal(e)
		}
		dup, e := svc.CreateTask(ctx, in)
		if e != nil || !dup.Deduplicated || dup.TaskID != r.TaskID {
			t.Fatal("duplicate", dup, e)
		}
		return r.TaskID
	}
	id := makeTask("long")
	var worker string
	var gen int64
	claim := func() {
		l, e := svc.ClaimNextStep(ctx, tasks.ClaimInput{Owner: owner, Worker: fmt.Sprint("worker-", gen+1), TaskID: id})
		if e != nil {
			t.Fatal(e)
		}
		worker, gen = l.Worker, l.Generation
	}
	advance := func(op string, i int) tasks.Progress {
		p, e := svc.Checkpoint(ctx, owner, id, tasks.Checkpoint{Worker: worker, Generation: gen, Op: op, Index: i, Action: "click", Evidence: fmt.Sprintf("fixture-%d", i), Receipt: "fixture verified"})
		if e != nil {
			t.Fatal(op, i, e)
		}
		return p
	}
	claim()
	effects := map[int]int{}
	for i := 1; i <= 35; i++ {
		if i == 13 || i == 27 {
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			clk.AdvanceMS(121000)
			var e error
			st, e = store.Open(ctx, path, clk, store.DefaultBudgetPolicy())
			if e != nil {
				t.Fatal(e)
			}
			if e = st.Migrate(ctx); e != nil {
				t.Fatal(e)
			}
			svc = tasks.NewService(st)
			old := tasks.Checkpoint{Worker: worker, Generation: gen, Op: "begin", Index: i, Action: "duplicate"}
			claim()
			if _, e = svc.Checkpoint(ctx, owner, id, old); !errors.Is(e, tasks.ErrStaleLease) {
				t.Fatal("stale", e)
			}
			if p := advance("read", 0); p.Cursor != i-1 || len(p.History) != i-1 {
				t.Fatal(p)
			}
		}
		if p := advance("begin", i); p.State != "running" {
			t.Fatal(p)
		}
		effects[i]++
		if p := advance("commit", i); p.Cursor != i {
			t.Fatal(p)
		}
		if _, e := svc.Checkpoint(ctx, owner, id, tasks.Checkpoint{Worker: worker, Generation: gen, Op: "begin", Index: i, Action: "click"}); e == nil {
			t.Fatal("replay")
		}
	}
	defer st.Close()
	if len(effects) != 35 {
		t.Fatal(effects)
	}
	if _, e := svc.Checkpoint(ctx, owner, id, tasks.Checkpoint{Op: "succeeded", Worker: worker, Generation: gen, Receipt: "page loaded"}); e == nil {
		t.Fatal("false completion")
	}
	advance("succeeded", 35)
	q, e := svc.LiveQueue(ctx)
	if e != nil || len(q) != 1 || q[0].Thread != "original" || q[0].State != "succeeded" {
		t.Fatal(q, e)
	}
	if e = svc.AckReport(ctx, q[0]); e != nil {
		t.Fatal(e)
	}
	id = makeTask("uncertain")
	claim()
	advance("begin", 1)
	clk.AdvanceMS(121000)
	claim()
	if p := advance("read", 0); p.State != "uncertain" {
		t.Fatal(p)
	}
	if _, e = svc.ResumeLive(ctx, owner, id, tasks.Checkpoint{Generation: gen, Op: "resume"}); e == nil {
		t.Fatal("unreviewed resume")
	}
	if p, e := svc.ResumeLive(ctx, owner, id, tasks.Checkpoint{Generation: gen, Op: "applied", Evidence: "checked"}); e != nil || p.Cursor != 1 {
		t.Fatal(p, e)
	}
	claim()
	for i := 0; i < 64; i++ {
		advance("think", 0)
	}
	if p := advance("think", 0); p.State != "waiting_approval" || p.Reason != "BUDGET" {
		t.Fatal(p)
	}
	if _, e = svc.ResumeLive(ctx, owner, id, tasks.Checkpoint{Generation: gen, Index: 1, Op: "resume"}); e != nil {
		t.Fatal(e)
	}
	claim()
	if _, e = svc.CancelTask(ctx, owner, id, "stop"); e != nil {
		t.Fatal(e)
	}
	if _, e = svc.Checkpoint(ctx, owner, id, tasks.Checkpoint{Worker: worker, Generation: gen, Op: "begin", Index: 2, Action: "click"}); !errors.Is(e, tasks.ErrStaleLease) {
		t.Fatal(e)
	}
}

// Same scripted widths and revision on both paths. Cold includes opening,
// migrating and provisioning a fresh DB. No browser or network is timed.
func TestLiveCoordinatorTimings(t *testing.T) {
	if os.Getenv("FRIDAY_TIMINGS") != "1" {
		t.Skip("opt-in timing fixture")
	}
	const owner = "test-owner"
	ctx := t.Context()
	for _, cold := range []bool{true, false} {
		var samples []time.Duration
		_, svc, _, _ := setupTaskTest(t, store.DefaultBudgetPolicy())
		for i := 0; i < 30; i++ {
			start := time.Now()
			if cold {
				st, fresh, _, _ := setupTaskTest(t, store.DefaultBudgetPolicy())
				svc = fresh
				defer st.Close()
			}
			in := tasks.CreateTaskInput{Owner: owner, RequestKey: fmt.Sprint("timing-", i), Operation: "browser.vision_agent", Target: "cloud-worker-01", InputRevision: "v1", Live: &tasks.LivePlan{Thread: "thread", Goal: "layout"}}
			r, e := svc.CreateTask(ctx, in)
			if e != nil {
				t.Fatal(e)
			}
			l, e := svc.ClaimNextStep(ctx, tasks.ClaimInput{TaskID: r.TaskID, Owner: owner, Worker: in.Target})
			if e != nil {
				t.Fatal(e)
			}
			c := tasks.Checkpoint{Worker: l.Worker, Generation: l.Generation, Op: "measure", Action: "viewport"}
			for j, w := range []int{360, 390, 390, 1440} {
				c.Index = j + 1
				c.Evidence = fmt.Sprintf(`{"widthPx":%d,"innerWidth":%d,"scrollWidth":%d,"overflowPx":0}`, w, w, w)
				if _, e = svc.Checkpoint(ctx, owner, r.TaskID, c); e != nil {
					t.Fatal(e)
				}
			}
			c.Op, c.Receipt = "succeeded", "measurements"
			if _, e = svc.Checkpoint(ctx, owner, r.TaskID, c); e != nil {
				t.Fatal(e)
			}
			samples = append(samples, time.Since(start))
		}
		slices.Sort(samples)
		t.Logf("cold=%v n=%d p50=%s p95=%s max=%s", cold, len(samples), samples[14], samples[28], samples[29])
	}
}
