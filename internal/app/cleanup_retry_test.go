package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// X on the dashboard (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 5.3): what a
// cleanup left is tried again on the user's word, with every check made again.

// keptDirty is a merge whose worktree had work in it: @f's went, the rest stays.
func keptDirty(t *testing.T) (f *cleanFixt, approval string) {
	t.Helper()
	f = cleanable(t)
	approval = f.merged(t)
	f.g.check.Reason = review.KeptDirty
	f.run(t, f.c)
	if got := f.rows(t); got != "fix:kept/dirty worktree:kept/dirty branch:kept/dirty" {
		t.Fatalf("rows = %s", got)
	}
	f.clock.add(48 * time.Hour) // no limit of time for the user's word
	return f, approval
}

func (f *cleanFixt) retryPlan(t *testing.T) readmodel.RetryPlan {
	t.Helper()
	p, err := f.c.PrepareRetry(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRetryCleanup(t *testing.T) {
	t.Parallel()
	f, id := keptDirty(t)
	p := f.retryPlan(t)
	if p.ApprovalID != id || len(p.Steps) != 3 || p.Steps[1].Shown != cleanTree || p.Steps[2].Shown != "feat/x" {
		t.Fatalf("plan = %+v", p)
	}
	// Still dirty: nothing goes, and the same reason is kept.
	r, err := f.c.RetryCleanup(context.Background(), pubUser, p)
	if err != nil || f.g.gone() != "" || len(r.Changes) != 1 || r.Changes[0].Steps[1].Reason != review.KeptDirty {
		t.Fatalf("dirty: %+v, %v, removed %q", r, err, f.g.gone())
	}
	f.g.check.Reason = ""
	if _, err = f.c.RetryCleanup(context.Background(), pubUser, p); err != nil || f.g.gone() != allGone || f.rows(t) != allDone {
		t.Fatalf("clean: %v, removed %q, rows %s", err, f.g.gone(), f.rows(t))
	}
	if _, err := f.c.PrepareRetry(context.Background(), pubUser, f.change); err == nil {
		t.Error("done, and offered again")
	}
}

// Another process asks GitHub first; nothing is taken while it does not say merged.
func TestRetryCleanupAsksGitHub(t *testing.T) {
	t.Parallel()
	f, _ := keptDirty(t)
	f.g.check.Reason = ""
	was := f.rows(t)
	f.c = f.cleanup(t, &MergeProofs{}, CleanupOptions{})
	p := f.retryPlan(t)
	f.hub.hmu.Lock()
	f.hub.readErr = outbox.ErrOffline
	f.hub.hmu.Unlock()
	if _, err := f.c.RetryCleanup(context.Background(), pubUser, p); err == nil || f.g.gone() != "" || f.rows(t) != was {
		t.Fatalf("offline: %v, removed %q, rows %s", err, f.g.gone(), f.rows(t))
	}
	f.hub.hmu.Lock()
	f.hub.readErr = nil
	f.hub.hmu.Unlock()
	f.hub.edit(1, func(p *hubPR) { p.state = review.PROpen })
	if _, err := f.c.RetryCleanup(context.Background(), pubUser, p); err == nil || f.g.gone() != "" || f.rows(t) != was {
		t.Fatalf("open: %v, removed %q, rows %s", err, f.g.gone(), f.rows(t))
	}
	f.hub.edit(1, func(p *hubPR) { p.state = review.PRMerged; p.headOID = strings.Repeat("c", 40) })
	if _, err := f.c.RetryCleanup(context.Background(), pubUser, p); err != nil || f.g.gone() != "" ||
		f.rows(t) != "fix:kept/moved worktree:kept/moved branch:kept/moved" {
		t.Fatalf("another head: %v, removed %q, rows %s", err, f.g.gone(), f.rows(t))
	}
}

// Only what the approval signed goes, whatever the store says since; and only by the user.
func TestRetryCleanupRefuses(t *testing.T) {
	t.Parallel()
	for name, do := range map[string]func(*testing.T, *cleanFixt, string){
		"payload rewritten": func(t *testing.T, f *cleanFixt, id string) {
			f.exec(t, `UPDATE outbox SET payload=replace(payload,'feat-x','feat-y') WHERE approval_id='`+id+`'`)
		},
		"another approval's rows": func(t *testing.T, f *cleanFixt, _ string) {
			f.exec(t, `UPDATE merge_cleanups SET approval_id='apv_other'`)
		},
		"cleanup revoked": func(t *testing.T, f *cleanFixt, id string) {
			if err := f.signer.Revoke(outbox.RevokeCleanupID(id)); err != nil {
				t.Fatal(err)
			}
		},
		"merge not done": func(t *testing.T, f *cleanFixt, id string) {
			f.exec(t, `UPDATE outbox SET state='held' WHERE approval_id='`+id+`'`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, id := keptDirty(t)
			f.g.check.Reason = ""
			p := f.retryPlan(t)
			do(t, f, id)
			if _, err := f.c.PrepareRetry(context.Background(), pubUser, f.change); err == nil {
				t.Error("offered")
			}
			if _, err := f.c.RetryCleanup(context.Background(), pubUser, p); err == nil || f.g.gone() != "" {
				t.Errorf("err %v, removed %q", err, f.g.gone())
			}
		})
	}
	f, _ := keptDirty(t)
	f.g.check.Reason = ""
	p := f.retryPlan(t)
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		if _, err := f.c.PrepareRetry(context.Background(), by, f.change); err == nil {
			t.Errorf("%s prepared it", by)
		}
		if _, err := f.c.RetryCleanup(context.Background(), by, p); err == nil || f.g.gone() != "" {
			t.Errorf("%s: %v, removed %q", by, err, f.g.gone())
		}
	}
	// What was not shown is not done.
	p.Steps = p.Steps[:1]
	if _, err := f.c.RetryCleanup(context.Background(), pubUser, p); err != nil || strings.Contains(f.g.gone(), "feat") {
		t.Errorf("only @f's was shown: %v, removed %q", err, f.g.gone())
	}
}

// In use since: kept as busy. Stopped: as it was, not to be done by itself.
func TestRetryCleanupKeeps(t *testing.T) {
	t.Parallel()
	f, _ := keptDirty(t)
	f.g.check.Reason = ""
	f.open[cleanTree] = true
	if _, err := f.c.RetryCleanup(context.Background(), pubUser, f.retryPlan(t)); err != nil || strings.Contains(f.g.gone(), "feat") {
		t.Fatalf("open: %v, removed %q", err, f.g.gone())
	}
	if got := f.rows(t); got != "fix:done worktree:kept/busy branch:kept/busy" {
		t.Fatalf("rows = %s", got)
	}
	f.open[cleanTree] = false
	ctx, cancel := context.WithCancel(context.Background())
	f.g.failing, f.g.during = context.Canceled, cancel
	_, _ = f.c.RetryCleanup(ctx, pubUser, f.retryPlan(t))
	if got := f.rows(t); got != "fix:done worktree:kept/busy branch:kept/busy" {
		t.Errorf("stopped: rows = %s", got)
	}
}

// From the TUI in the very worktree: kept for what is in it, not as in use; once it is
// clean, the TUI is to leave it first (design-merge.md 3.8), and nothing goes till then.
func TestRetryCleanupLeavesFirst(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	f.exec(t, `UPDATE merge_cleanups SET state='done' WHERE step='fix'`)
	f.g.check.Reason = review.KeptDirty
	c := f.cleanup(t, f.proofs, CleanupOptions{Here: cleanTree, CanMove: true})
	f.run(t, c)
	if got := f.rows(t); got != "fix:done worktree:kept/dirty branch:kept/dirty" {
		t.Fatalf("rows = %s", got)
	}
	plan := f.retryPlan(t)
	if r, err := c.RetryCleanup(context.Background(), pubUser, plan); err != nil || r.Move || f.g.gone() != "" {
		t.Fatalf("dirty: %+v, %v, removed %q", r, err, f.g.gone())
	}
	f.g.check.Reason = ""
	r, err := c.RetryCleanup(context.Background(), pubUser, plan)
	if err != nil || !r.Move || f.g.gone() != "" || f.rows(t) != "fix:done worktree:kept/dirty branch:kept/dirty" {
		t.Fatalf("clean: %+v, %v, removed %q, rows %s", r, err, f.g.gone(), f.rows(t))
	}
	c.Left()
	if r, err := c.RetryCleanup(context.Background(), pubUser, plan); err != nil || r.Move || f.g.gone() != cleanTree+" feat/x" {
		t.Errorf("after it left: %+v, %v, removed %q", r, err, f.g.gone())
	}
}

// A step pending is the user's once nothing does it by itself any more.
func TestRetryCleanupPending(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	if _, err := f.c.PrepareRetry(context.Background(), pubUser, f.change); err == nil {
		t.Error("offered while it is done by itself")
	}
	f.clock.add(review.CleanupAuto + time.Minute)
	if _, err := f.c.RetryCleanup(context.Background(), pubUser, f.retryPlan(t)); err != nil || f.g.gone() != allGone {
		t.Errorf("%v, removed %q", err, f.g.gone())
	}
}

// What the user removed by hand is recorded as done by the next run.
func TestCleanupSettles(t *testing.T) {
	t.Parallel()
	f, id := keptDirty(t)
	f.g.lost = map[string]bool{cleanTree: true}
	f.run(t, f.c)
	if got := f.rows(t); got != "fix:kept/dirty worktree:done branch:kept/dirty" {
		t.Errorf("rows = %s", got)
	}
	f.g.lost["feat/x"] = true
	f.exec(t, `UPDATE outbox SET signature='x' WHERE approval_id='`+id+`'`)
	f.run(t, f.c)
	if got := f.rows(t); got != "fix:kept/dirty worktree:done branch:kept/dirty" {
		t.Errorf("not signed: rows = %s", got)
	}
}

// get_review's merge: how, when and what was cleaned up, with no path and no branch.
func TestDetailMerge(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	if d, err := f.query.Detail(context.Background(), pubAgent, f.change); err != nil || d.Merge != nil {
		t.Fatalf("not merged: %+v, %v", d.Merge, err)
	}
	f.merged(t)
	f.g.check = review.WorktreeCheck{Reason: review.KeptDirty, Names: []string{"notes.md"}, Count: 1}
	f.run(t, f.c)
	f.exec(t, `UPDATE pr_snapshots SET state='MERGED'`)
	d, err := f.query.Detail(context.Background(), pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(d.Merge)
	m := d.Merge
	if m == nil || m.State != "merged" || !m.ByYugao || m.Method == "" || m.MergedAt.IsZero() || len(m.Cleanup) != 3 ||
		m.Cleanup[1] != (readmodel.MergedStep{Step: review.CleanupWorktree, State: review.CleanupKept, Reason: review.KeptDirty}) {
		t.Errorf("merge = %s", b)
	}
	for _, s := range []string{"/src", "feat", "notes"} {
		if strings.Contains(string(b), s) {
			t.Errorf("%q is in %s", s, b)
		}
	}
	// Merged on GitHub by someone else: not yugao's, with no method.
	f.exec(t, `DELETE FROM outbox`)
	f.exec(t, `DELETE FROM merge_cleanups`)
	if d, err = f.query.Detail(context.Background(), pubAgent, f.change); err != nil || d.Merge == nil || d.Merge.ByYugao || d.Merge.Method != "" || d.Merge.MergedAt.IsZero() {
		t.Errorf("outside: %+v, %v", d.Merge, errors.Join(err))
	}
}
