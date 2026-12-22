package wire

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// What a cleanup left, on the dashboard and removed again by X (#258,
// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 5.3), through the real git and the store.

// merged is the change's row as the dashboard reads it.
func (f *treeFixture) merged(t *testing.T) *readmodel.MergedRow {
	t.Helper()
	cs := f.openHere(t, f.repo.Dir, f.s)
	cr := cs.Cross.Peek(ctx, cs.HereKey())
	if cr.Status != readmodel.CrossOK || len(cr.Merged) != 1 {
		t.Fatalf("read %+v", cr)
	}
	return &cr.Merged[0]
}

func TestRetryCleanupOfTheWorktree(t *testing.T) {
	t.Parallel()
	f := cleanableTree(t, true)
	s := f.openIn(t, f.repo.Dir)
	f.merge(t, s)
	f.tree.Write("notes.md", "x\n")
	run(t, s)
	now := time.Now()
	if m := f.merged(t); len(m.Left(now)) != 2 || !m.Recent(now) || m.Left(now)[0].Reason != review.KeptDirty {
		t.Fatalf("left %+v", m)
	}
	plan, err := s.Cleanup.PrepareRetry(ctx, user, f.change)
	if err != nil || len(plan.Steps) != 2 {
		t.Fatalf("plan %+v, %v", plan, err)
	}
	// Still there: nothing removed, with the file's name.
	r, err := s.Cleanup.RetryCleanup(ctx, user, plan)
	if err != nil || f.left(t) != "worktree branch" || len(r.Changes) != 1 || len(r.Changes[0].Steps) != 2 ||
		r.Changes[0].Steps[0].State != review.CleanupKept || !strings.Contains(r.Changes[0].Steps[0].Why.String(), "notes.md") {
		t.Fatalf("dirty: %+v, %v, left %q", r, err, f.left(t))
	}
	if err := os.Remove(filepath.Join(f.tree.Dir, "notes.md")); err != nil {
		t.Fatal(err)
	}
	if r, err = s.Cleanup.RetryCleanup(ctx, user, plan); err != nil || f.left(t) != "" || r.Left {
		t.Fatalf("clean: %+v, %v, left %q", r, err, f.left(t))
	}
	if m := f.merged(t); len(m.Left(now)) != 0 {
		t.Errorf("a row after: %+v", m.Left(now))
	}
}

// Removed by hand: the row goes at the reading, before anything is written.
func TestMergedRowsGoneByHand(t *testing.T) {
	t.Parallel()
	f := cleanableTree(t, true)
	s := f.openIn(t, f.repo.Dir)
	f.merge(t, s)
	f.tree.Write("notes.md", "x\n")
	run(t, s)
	now := time.Now()
	f.repo.Git("worktree", "remove", "--force", f.tree.Dir)
	if l := f.merged(t).Left(now); len(l) != 1 || l[0].Step != review.CleanupBranch {
		t.Fatalf("without the worktree: %+v", l)
	}
	f.repo.Git("pack-refs", "--all")
	if l := f.merged(t).Left(now); len(l) != 1 {
		t.Fatalf("a packed branch is taken as gone: %+v", l)
	}
	f.repo.Git("branch", "-D", "feat/x")
	if l := f.merged(t).Left(now); len(l) != 0 {
		t.Errorf("without the branch: %+v", l)
	}
}

func TestPackedRefsGone(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	common := filepath.Join(r.Dir, ".git")
	for branch, want := range map[string]bool{"main": false, "none": true, "../../config": false, "": false, "ma": true} {
		if got := (&packedRefs{common: common}).gone(branch); got != want {
			t.Errorf("%q gone: %v", branch, got)
		}
	}
	if err := os.Mkdir(filepath.Join(common, "reftable"), 0o700); err != nil {
		t.Fatal(err)
	}
	if (&packedRefs{common: common}).gone("none") {
		t.Error("gone with reftable, whose branches are not read")
	}
	if pathGone("") || pathGone("relative") || pathGone(r.Dir) || !pathGone(filepath.Join(r.Dir, "none")) {
		t.Error("pathGone")
	}
}
