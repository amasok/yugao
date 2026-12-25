package wire

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the cleanup after the merge of a GitHub stack: what another pull request,
// another change or the user's later work is on stays.

// A pull request yugao does not know of is on a lower layer's branch: GitHub's branch
// stays, whatever the screen offered.
func TestAttackStackCleanupBranchOfAPullRequestNotHere(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.pulls.Add(fakegithub.PR{Number: 4, Head: "feat/other", Base: "feat/x", Title: "someone's"})
	f.approve(t, 3)
	f.send(t)
	f.hub.Finish()
	r := f.send(t)
	if got := f.deleted(); !slices.Equal(got, []string{"feat/y", "feat/z"}) {
		t.Fatalf("deleted %v (%+v)", got, r.Branches)
	}
	run(t, f.s)
	f.send(t)
	if slices.Contains(f.deleted(), "feat/x") {
		t.Errorf("deleted %v", f.deleted())
	}
}

// Another change of the user's, not in the stack, is on a lower layer's branch: the local
// branch stays.
func TestAttackStackCleanupBaseOfAnotherChange(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	side := f.repo.Git("commit-tree", "-p", "feat/x", "-m", "side", "feat/x^{tree}")
	f.repo.Git("update-ref", "refs/heads/side", strings.TrimSpace(side))
	if _, err := f.s.Review.StartReview(ctx, agent, app.StartInput{Head: "side", Base: "feat/x", Title: "side"}); err != nil {
		t.Fatal(err)
	}
	// (not f.approve: the screen does not offer the branch that is a base)
	pv := f.screen(t, 3)
	var err error
	if pv.Cleanup, err = f.s.Cleanup.Prepare(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	f.hub.Finish()
	f.send(t)
	run(t, f.s)
	if got := f.here(t); got != "-b - -" {
		t.Errorf("%q", got)
	}
}

// What the user did in a layer's worktree after the approval keeps that layer: an ignored
// file the screen did not show, or a commit.
func TestAttackStackCleanupWorkAfterApproval(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		work func(f *treesFixture)
		want string
	}{
		"an ignored file": {func(f *treesFixture) {
			f.repo.Write(".git/info/exclude", ".env\n")
			f.trees[1].Write(".env", "SECRET=1\n")
		}, "- tb tb"},
		"a commit": {func(f *treesFixture) {
			f.trees[0].Write("late.txt", "a\n")
			f.trees[0].Commit("late")
		}, "tb -b tb"},
		"a changed file": {func(f *treesFixture) { f.trees[0].Write("a.go", "changed\n") }, "tb -b tb"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := stackedTrees(t)
			f.approve(t, 2)
			f.send(t)
			c.work(f)
			f.hub.Finish()
			if r := f.send(t); len(r.Merged) != 2 {
				t.Fatalf("%+v", r)
			}
			run(t, f.s)
			if got := f.here(t); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

// Two yugao clean up the same stack's merge at once: each step is done once, and nothing
// fails.
func TestAttackStackCleanupTwoProcesses(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.in(t, 3)
	other := f.open(t)
	var wg sync.WaitGroup
	res := make([]readmodel.CleanupResult, 2)
	errs := make([]error, 2)
	for i, s := range []*Services{f.s, other} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i], errs[i] = s.Cleanup.Run(ctx, user)
		}()
	}
	wg.Wait()
	seen := map[string]int{}
	for i, r := range res {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		for _, c := range r.Changes {
			for _, s := range c.Steps {
				if s.State == review.CleanupFailed {
					t.Errorf("failed: %+v", s)
				}
				seen[string(c.ChangeID)+" "+string(s.Step)]++
			}
		}
	}
	for k, n := range seen {
		if n != 1 {
			t.Errorf("%s done %d times", k, n)
		}
	}
	run(t, f.s)
	if f.here(t) != "- - -" || len(f.deleted()) != 3 {
		t.Errorf("%q, deleted %v", f.here(t), f.deleted())
	}
}
