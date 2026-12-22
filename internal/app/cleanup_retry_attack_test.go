package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on X of the dashboard (#258): the store rewritten, two X at once, the clock.

// The store may be written by whoever wants another worktree or branch gone.
func TestAttackRetryRewrittenStore(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"the change's branch":  `UPDATE changes SET head_branch='feat/y'`,
		"the change's number":  `UPDATE changes SET pr_number=7`,
		"the change is theirs": `UPDATE changes SET role='theirs'`,
		"the merge's change":   `UPDATE outbox SET change_id='chg_other0000000000000000001' WHERE kind='merge_pr'`,
		"the signature":        `UPDATE outbox SET signature='x'`,
		"the branch in the payload": `UPDATE outbox SET payload=replace(payload,'"feat/x"','"feat/y"')
  WHERE kind='merge_pr'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _ := keptDirty(t)
			f.g.check.Reason = ""
			p := f.retryPlan(t)
			removed := f.g.gone()
			f.exec(t, q)
			_, _ = f.c.RetryCleanup(context.Background(), pubUser, p)
			if got := f.g.gone(); got != removed {
				t.Errorf("removed %q", got)
			}
		})
	}
}

// A plan is what was shown: one made up, or of no change, removes nothing.
func TestAttackRetryForgedPlan(t *testing.T) {
	t.Parallel()
	f, _ := keptDirty(t)
	f.g.check.Reason = ""
	good := f.retryPlan(t)
	other, none, unknown := good, good, good
	other.ApprovalID = "apv_other"
	none.Steps = nil
	unknown.ChangeID = "chg_nothere000000000000001"
	if _, err := f.c.RetryCleanup(context.Background(), pubUser, other); err == nil || f.g.gone() != "" {
		t.Errorf("another approval: %v, removed %q", err, f.g.gone())
	}
	if _, err := f.c.RetryCleanup(context.Background(), pubUser, unknown); err == nil || f.g.gone() != "" {
		t.Errorf("no such change: %v, removed %q", err, f.g.gone())
	}
	if _, err := f.c.RetryCleanup(context.Background(), pubUser, none); err != nil || f.g.gone() != "" {
		t.Errorf("no step: %v, removed %q", err, f.g.gone())
	}
	for _, by := range []actor.Actor{"", "agent:cli", "agent:mcp:claude", "User:tui", "user:tui "} {
		if _, err := f.c.PrepareRetry(context.Background(), by, f.change); err == nil {
			t.Errorf("%q prepared it", by)
		}
		if _, err := f.c.RetryCleanup(context.Background(), by, good); err == nil || f.g.gone() != "" {
			t.Errorf("%q: %v, removed %q", by, err, f.g.gone())
		}
	}
}

// A second X while the first removes: nothing is done twice. After the first's lease the
// second takes over, and the first does not overwrite what the second recorded.
func TestAttackRetryTwice(t *testing.T) {
	t.Parallel()
	for name, late := range map[string]time.Duration{"in the lease": 0, "after it": review.CleanupLease + time.Second} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _ := keptDirty(t)
			f.g.check.Reason = ""
			other := f.cleanup(t, f.proofs, CleanupOptions{})
			p := f.retryPlan(t)
			var second error
			once := false
			f.g.during = func() {
				if once {
					return
				}
				once = true
				// @f's worktree is being removed by the first.
				f.clock.add(late)
				_, second = other.RetryCleanup(context.Background(), pubUser, p)
			}
			if _, err := f.c.RetryCleanup(context.Background(), pubUser, p); err != nil {
				t.Fatal(err)
			}
			if second != nil {
				t.Errorf("second: %v", second)
			}
			// (the second may take the steps the first has not begun; a step the first
			// holds is not done again. Past its lease, git finds the path gone)
			if late == 0 {
				for _, what := range []string{cleanFix, cleanTree} {
					if n := strings.Count(f.g.gone()+" ", what+" "); n != 1 {
						t.Errorf("%s removed %d times: %q", what, n, f.g.gone())
					}
				}
			}
			for _, row := range strings.Fields(f.rows(t)) {
				if strings.Contains(row, "running") || strings.Contains(row, "pending") {
					t.Errorf("rows = %s", f.rows(t))
				}
			}
		})
	}
}

// At CleanupAuto exactly it is still done by itself, and not yet the user's; a nanosecond
// more and it is the other way about.
func TestAttackRetryBoundary(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	f.clock.add(review.CleanupAuto - time.Minute)
	if _, err := f.c.PrepareRetry(context.Background(), pubUser, f.change); err == nil {
		t.Error("offered a minute before")
	}
	f.clock.add(2 * time.Minute)
	f.run(t, f.c)
	if f.g.gone() != "" {
		t.Errorf("done by itself after the limit: %q", f.g.gone())
	}
	if _, err := f.c.PrepareRetry(context.Background(), pubUser, f.change); err != nil {
		t.Error(err)
	}
}
