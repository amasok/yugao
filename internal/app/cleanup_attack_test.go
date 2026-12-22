package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on the cleanup after a merge (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md
// 3 章).

// The store says the change is another one than the payload merged (another repository,
// pull request or branch): nothing of the approval is done on it.
func TestAttackCleanupOfAnotherChangesApproval(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"another repository":   `UPDATE repo_meta SET name = 'other'`,
		"another pull request": `UPDATE changes SET pr_number = 99`,
		"another branch":       `UPDATE changes SET head_branch = 'feat/y'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := cleanable(t)
			f.merged(t)
			f.exec(t, q)
			f.run(t, f.c)
			if g := f.g.gone(); g != "" {
				t.Errorf("removed %s", g)
			}
		})
	}
}

// The revocation of a merge's cleanup is the approval's own: that of another approval
// keeps nothing, and its own keeps everything though the merge was made by this process.
func TestAttackCleanupRevocationIsTheApprovals(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	id := f.merged(t)
	if err := f.signer.Revoke(id + "x#cleanup"); err != nil {
		t.Fatal(err)
	}
	g := cleanable(t)
	gid := g.merged(t)
	if err := g.signer.Revoke(gid + "#cleanup"); err != nil {
		t.Fatal(err)
	}
	f.run(t, f.c)
	g.run(t, g.c)
	if f.g.gone() != allGone || g.g.gone() != "" {
		t.Errorf("another's: removed %q; its own: removed %q", f.g.gone(), g.g.gone())
	}
}

// Merged at another head than the one approved: the steps are kept as soon as the merge is
// recorded, so no later run has anything to do, readable GitHub or not.
func TestAttackCleanupOtherHeadKeptAtOnce(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.approveClean(t)
	f.hub.edit(1, func(p *hubPR) { p.headOID, p.state = strings.Repeat("c", 40), review.PRMerged })
	f.send(t)
	if got := f.rows(t); got != "fix:kept/moved worktree:kept/moved branch:kept/moved" {
		t.Errorf("rows = %s", got)
	}
}

// git takes longer than the lease and another process takes the step over: what the slow
// one says at the end does not overwrite it, and nothing is removed twice.
func TestAttackCleanupLeaseOvertaken(t *testing.T) {
	t.Parallel()
	f := cleanable(t)
	f.merged(t)
	other := f.cleanup(t, f.proofs, CleanupOptions{})
	once := false
	f.g.during = func() {
		if once {
			return
		}
		once = true
		f.clock.add(review.CleanupLease + time.Second)
		if _, err := other.Run(context.Background(), pubUser); err != nil {
			t.Error(err)
		}
	}
	f.run(t, f.c)
	f.run(t, f.c)
	if got := f.rows(t); got != allDone {
		t.Errorf("rows = %s", got)
	}
	for _, x := range []string{cleanFix, cleanTree, "feat/x"} {
		n := 0
		for _, r := range f.g.removed {
			if r == x {
				n++
			}
		}
		if n > 1 {
			t.Errorf("%s removed %d times: %s", x, n, strings.Join(f.g.removed, " "))
		}
	}
}
