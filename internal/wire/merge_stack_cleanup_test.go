package wire

import (
	"context"
	"os"
	osexec "os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The cleanup after the merge of a GitHub stack (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 3.5): each layer's own, and none before every layer is in.

var layerBranch = []string{"feat/x", "feat/y", "feat/z"}

// treesFixture is a stack each layer of which is open in a worktree of its own.
type treesFixture struct {
	*stackFixture
	made  string // the commit of the merge of the lowest two on main
	trees []*gitfixture.Repo
}

func stackedTrees(t *testing.T) *treesFixture {
	t.Helper()
	f := &treesFixture{stackFixture: stacked(t)}
	f.made = strings.TrimSpace(f.repo.Git("commit-tree", "-p", "main", "-m", "merge", "feat/y^{tree}"))
	f.repo.Git("push", "-q", f.bare, f.made+":refs/heads/main")
	for i, b := range layerBranch {
		f.pulls.EditReview(i+1, func(r *fakegithub.ReviewData) { r.MergeCommit = f.made })
		dir := filepath.Join(realDir(t, f.repo.Dir), ".worktrees", strings.ReplaceAll(b, "/", "-"))
		f.repo.Git("worktree", "add", "-q", dir, b)
		gitrepo.RedirectRepoForTests(t, dir, originURL, f.bare)
		f.trees = append(f.trees, gitfixture.At(t, dir))
	}
	cs := f.openHere(t, f.repo.Dir, f.s)
	key := cs.HereKey()
	if err := cs.Here.Register(ctx, user, []app.RegisteredRepo{{Key: key, Name: "hello", GitHub: "octo/hello", Path: key}}); err != nil {
		t.Fatal(err)
	}
	if err := cs.Here.SetRepoWorktrees(ctx, user, key, []string{".worktrees"}); err != nil {
		t.Fatal(err)
	}
	f.opts = append(f.opts, WithCleanup(CleanupSetup{OpenAt: func(context.Context, string) bool { return false }}))
	f.s = f.open(t)
	return f
}

// approve approves the merge of the lowest n layers with all that may be cleaned up.
func (f *treesFixture) approve(t *testing.T, n int) readmodel.MergePreview {
	t.Helper()
	pv := f.screen(t, n)
	var err error
	if pv.Cleanup, err = f.s.Cleanup.Prepare(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	for _, l := range pv.Cleanup.Lines() {
		want := n
		if l.Step == review.CleanupBase {
			want = 1
		}
		if on, of := pv.Cleanup.LineOn(l); l.Step != review.CleanupFix && (on != want || of != want) {
			t.Fatalf("%s: %d of %d chosen, want %d: %+v", l.Step, on, of, want, pv.Cleanup.Items)
		}
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	return pv
}

// in asks for the merge of the lowest n and has GitHub make it.
func (f *treesFixture) in(t *testing.T, n int) readmodel.SendResult {
	t.Helper()
	f.approve(t, n)
	f.send(t)
	f.hub.Finish()
	r := f.send(t)
	if len(r.Merged) != n {
		t.Fatalf("send = %+v", r)
	}
	return r
}

// here is what of each layer is still on this computer: "tb" a worktree and a branch.
func (f *treesFixture) here(t *testing.T) string {
	t.Helper()
	out := make([]string, len(f.trees))
	for i, tr := range f.trees {
		out[i] = "-"
		if _, err := os.Lstat(tr.Dir); err == nil {
			out[i] = "t"
		}
		if osexec.Command("git", "-C", f.repo.Dir, "rev-parse", "-q", "--verify", "refs/heads/"+layerBranch[i]).Run() == nil {
			out[i] += "b"
		}
	}
	return strings.Join(out, " ")
}

// deleted are the branches GitHub was asked to delete.
func (f *treesFixture) deleted() []string {
	var out []string
	for _, d := range f.pulls.Deletions() {
		out = append(out, strings.TrimPrefix(d.Ref, "refs/heads/"))
	}
	return out
}

const allHere = "tb tb tb"

// Nothing goes before every layer is in. Then the lower layer goes whole; of the topmost
// that went in GitHub's branch waits for the pull request above it to be put on main, and the
// local one for its change to be.
func TestStackCleanupOfTwo(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.approve(t, 2)
	f.send(t)
	if r := run(t, f.s); len(r.Changes) != 0 || f.here(t) != allHere || len(f.deleted()) != 0 {
		t.Fatalf("before the merge: %+v, %q, deleted %v", r, f.here(t), f.deleted())
	}
	f.hub.Finish()
	if r := f.send(t); len(r.Merged) != 2 || len(r.Branches) != 1 || r.Stopped != "" {
		t.Fatalf("send = %+v", r)
	}
	if got := f.deleted(); !slices.Equal(got, []string{"feat/x"}) {
		t.Fatalf("deleted %v", got)
	}
	r := run(t, f.s)
	if !r.Left || len(r.Changes) != 2 || r.Changes[0].Number != 1 || r.Changes[1].Number != 2 || f.here(t) != "- -b tb" {
		t.Fatalf("%+v, %q", r, f.here(t))
	}
	if f.repo.OID("main") != f.made {
		t.Error("main did not move")
	}
	f.send(t)
	if n := len(f.deleted()); n != 1 {
		t.Fatalf("%d deletions before the base moved", n)
	}

	// GitHub put #3 on main: read, so its base's branch can go. Its change is on feat/y still.
	if _, err := f.s.Sync.SyncPR(ctx, user, f.ids[2], app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); len(r.Branches) != 1 || !slices.Equal(f.deleted(), []string{"feat/x", "feat/y"}) {
		t.Fatalf("%+v, deleted %v", r, f.deleted())
	}
	if run(t, f.s); f.here(t) != "- -b tb" {
		t.Fatalf("%q", f.here(t))
	}
	f.rewrite(t, `UPDATE changes SET base_branch = 'main' WHERE id = ?`, f.ids[2]) // (as b does)
	if r := run(t, f.s); r.Left || f.here(t) != "- - tb" {
		t.Errorf("%+v, %q", r, f.here(t))
	}
	f.send(t)
	if n := len(f.deleted()); n != 2 {
		t.Errorf("%d deletions", n)
	}
}

// The way on for the layer that stayed (b), after GitHub restacked it on the merge: with
// the commands the screen gives run, its diff is its own lines only, not the merged layers'.
func TestStackMergeThenAlign(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	for _, b := range layerBranch {
		f.repo.Git("update-ref", "refs/remotes/origin/"+b, f.repo.OID(b))
	}
	f.in(t, 2)
	run(t, f.s)
	restacked := strings.TrimSpace(f.repo.Git("commit-tree", "-p", f.made, "-m", "add feat/z", "feat/z^{tree}"))
	f.repo.Git("push", "-q", "-f", f.bare, restacked+":refs/heads/feat/z")
	f.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.HeadOID, r.BaseOID = restacked, f.made })
	f.trees[2].Write("mine.txt", "a\n") // not pushed
	f.trees[2].Commit("mine")

	pv, err := f.s.Publish.PrepareAlignBase(ctx, user, f.ids[2])
	if err != nil {
		t.Fatal(err)
	}
	if pv.To != "main" || len(pv.Commands) != 2 {
		t.Fatalf("%+v", pv)
	}
	for _, c := range pv.Commands {
		cmd := osexec.Command("sh", "-c", c)
		cmd.Dir = f.trees[2].Dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=url."+f.bare+".insteadOf", "GIT_CONFIG_VALUE_0="+originURL,
			"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", c, err, out)
		}
	}
	if pv, err = f.s.Publish.PrepareAlignBase(ctx, user, f.ids[2]); err != nil {
		t.Fatal(err)
	}
	if pv.Additions != 2 || pv.Deletions != 0 || pv.BaseOID != f.made {
		t.Fatalf("+%d -%d on %s, want +2 (feat/z's and mine) on %s", pv.Additions, pv.Deletions, pv.BaseOID, f.made)
	}
	if _, err := f.s.Publish.ApproveAlignBase(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	// Aligned, nothing is on feat/y any more: what waited goes.
	f.send(t)
	if r := run(t, f.s); r.Left || f.here(t) != "- - tb" || !slices.Equal(f.deleted(), []string{"feat/x", "feat/y"}) {
		t.Errorf("%+v, %q, deleted %v", r, f.here(t), f.deleted())
	}
}

// With no layer left above, everything goes at once.
func TestStackCleanupOfAll(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.in(t, 3)
	if got := f.deleted(); !slices.Equal(got, layerBranch) {
		t.Errorf("deleted %v", got)
	}
	if r := run(t, f.s); r.Left || len(r.Changes) != 3 || f.here(t) != "- - -" {
		t.Errorf("%+v, %q", r, f.here(t))
	}
}

// What the screen leaves out stays, and so does all of a layer taken out again.
func TestStackCleanupOnlyWhatWasChosen(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	pv := f.screen(t, 3)
	var err error
	if pv.Cleanup, err = f.s.Cleanup.Prepare(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	if !pv.SetMerging(2) || !pv.Cleanup.SetStep(review.CleanupGHBranch, false) || !pv.Cleanup.SetStep(review.CleanupBase, false) {
		t.Fatal("not set")
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	was := f.repo.OID("main")
	f.send(t)
	f.hub.Finish()
	f.send(t)
	run(t, f.s)
	if f.here(t) != "- -b tb" || len(f.deleted()) != 0 || f.repo.OID("main") != was {
		t.Errorf("%q, deleted %v", f.here(t), f.deleted())
	}
}

// A plan of other layers than those that go in is not approved.
func TestStackCleanupOfOtherLayersRefused(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	pv := f.screen(t, 3)
	var err error
	if pv.Cleanup, err = f.s.Cleanup.Prepare(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	pv.Stack.Merging = 1 // not by SetMerging
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err == nil {
		t.Error("approved")
	}
}

// A layer that went in at another head than the one approved keeps everything; the others go.
func TestStackCleanupOtherHead(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.approve(t, 2)
	f.send(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("d", 40) })
	f.hub.Finish()
	f.send(t)
	run(t, f.s)
	if f.here(t) != "tb -b tb" || len(f.deleted()) != 0 {
		t.Errorf("%q, deleted %v", f.here(t), f.deleted())
	}
}

// Work left in a layer's worktree keeps that layer, and undoes no merge.
func TestStackCleanupKeepsWork(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.approve(t, 2)
	f.send(t)
	f.trees[0].Write("notes.md", "x\n")
	f.hub.Finish()
	f.send(t)
	run(t, f.s)
	if f.here(t) != "tb -b tb" || f.layerStates(t) != twoIn {
		t.Errorf("%q, %s", f.here(t), f.layerStates(t))
	}
	f.wantOp(t, "done", "")
}

// Only a part went in, or none: nothing is cleaned up.
func TestStackCleanupNotOfAHalf(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.approve(t, 2)
	f.send(t)
	f.pulls.EditPull(1, func(p *fakegithub.PR) { p.State = "MERGED" })
	f.hub.FailMerge("boom")
	f.send(t)
	if got := f.layerStates(t); got != "closed,published,published" {
		t.Fatalf("changes = %s", got)
	}
	run(t, f.s)
	f.send(t)
	if f.here(t) != allHere || len(f.deleted()) != 0 {
		t.Errorf("%q, deleted %v", f.here(t), f.deleted())
	}
}

// Another process has only the store's word that the merge is done: it asks GitHub of every
// layer first, and one that is not in keeps them all.
func TestStackCleanupAsksOfEveryLayer(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.in(t, 2)
	f.s.Close()
	f.s = f.open(t)
	for n := 1; n <= 2; n++ {
		f.pulls.EditPull(n, func(p *fakegithub.PR) { p.State = "OPEN" })
		if r := run(t, f.s); !r.Left || f.here(t) != allHere {
			t.Fatalf("#%d not in: %+v, %q", n, r, f.here(t))
		}
		f.pulls.EditPull(n, func(p *fakegithub.PR) { p.State = "MERGED" })
	}
	if run(t, f.s); f.here(t) != "- -b tb" {
		t.Errorf("%q", f.here(t))
	}
}

// The pull request above is not in yugao: GitHub's own word that the branch is in use keeps
// its deletion waiting, till GitHub moved that one.
func TestStackCleanupUpperNotInYugao(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.approve(t, 2)
	f.rewrite(t, `UPDATE changes SET state = 'closed' WHERE id = ?`, f.ids[2])
	f.send(t)
	f.hub.Finish()
	f.pulls.EditPull(3, func(p *fakegithub.PR) { p.Base = "feat/y" })
	left := func(want bool) {
		t.Helper()
		if got, err := f.s.Publish.MergesLeft(ctx); err != nil || got != want {
			t.Errorf("left %v, %v", got, err)
		}
	}
	left(true)
	for range 2 {
		if r := f.send(t); !r.BranchWaits || r.Stopped != "" || !slices.Equal(f.deleted(), []string{"feat/x"}) {
			t.Fatalf("%+v, deleted %v", r, f.deleted())
		}
		left(true)
	}
	f.pulls.EditPull(3, func(p *fakegithub.PR) { p.Base = "main" })
	if r := f.send(t); r.BranchWaits || len(r.Branches) != 1 || !slices.Equal(f.deleted(), []string{"feat/x", "feat/y"}) {
		t.Errorf("%+v, deleted %v", r, f.deleted())
	}
	left(false)
}

// Aligned (b) more than 10 minutes after the merge: nothing goes by itself any more, and X
// removes the topmost branch.
func TestStackCleanupAlignedLate(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.in(t, 2)
	run(t, f.s)
	f.rewrite(t, `UPDATE outbox SET updated_at = ? WHERE kind = 'merge_pr'`, time.Now().Add(-11*time.Minute).UTC().Format("2006-01-02T15:04:05.000000000Z"))
	f.rewrite(t, `UPDATE changes SET base_branch = 'main' WHERE id = ?`, f.ids[2]) // (as b does)
	if run(t, f.s); f.here(t) != "- -b tb" {
		t.Fatalf("%q", f.here(t))
	}
	plan, err := f.s.Cleanup.PrepareRetry(ctx, user, f.ids[1])
	if err != nil {
		t.Fatal(err)
	}
	if r, err := f.s.Cleanup.RetryCleanup(ctx, user, plan); err != nil || f.here(t) != "- - tb" {
		t.Errorf("%+v, %v, %q", r, err, f.here(t))
	}
}

// GitHub never put the pull request above on main: after a day the branch is asked for once,
// found in use, and kept.
func TestStackCleanupUpperNeverMoved(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.in(t, 2)
	f.pulls.EditPull(3, func(p *fakegithub.PR) { p.Base = "feat/y" })
	f.rewrite(t, `UPDATE outbox SET updated_at = ? WHERE kind = 'merge_pr'`, time.Now().Add(-25*time.Hour).UTC().Format("2006-01-02T15:04:05.000000000Z"))
	r := f.send(t)
	if len(r.Branches) != 1 || r.Branches[0].Number != 2 || r.Branches[0].Steps[0].Reason != review.KeptOtherPR || !slices.Equal(f.deleted(), []string{"feat/x"}) {
		t.Errorf("%+v, deleted %v", r, f.deleted())
	}
	if r := f.send(t); len(r.Branches) != 0 {
		t.Errorf("sent again: %+v", r)
	}
}

// The deletion of one layer's branch refused does not keep the other's from going, and the
// approval thrown away leaves what is cleaned up here.
func TestStackCleanupDeletionRefused(t *testing.T) {
	t.Parallel()
	f := stackedTrees(t)
	f.approve(t, 3)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.Branch.Refusal = "no" })
	f.send(t)
	f.hub.Finish()
	if r := f.send(t); len(r.Branches) != 3 || !slices.Equal(f.deleted(), layerBranch) {
		t.Fatalf("%+v, deleted %v", r, f.deleted())
	}
	if err := f.s.Publish.Discard(ctx, user, f.ids[0]); err != nil {
		t.Fatal(err)
	}
	if run(t, f.s); f.here(t) != "- - -" {
		t.Errorf("%q", f.here(t))
	}
}

// A merge GitHub gives no reading of is held after a day, to be thrown away; it is not asked
// for again. One reading in between starts the day anew, and an hour is not enough.
func TestStackMergeNeverReadIsHeld(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	f.hub.Forget()
	ago := func(d time.Duration) {
		t.Helper()
		f.rewrite(t, `UPDATE outbox SET result = json_set(result, '$.unread_since', ?) WHERE state = 'waiting'`, time.Now().Add(-d).UTC().Format(time.RFC3339Nano))
	}
	f.fake.Fail("StackPulls", 502, "boom")
	f.send(t)
	f.wantOp(t, "waiting", "")
	ago(23 * time.Hour)
	f.send(t)
	f.wantOp(t, "waiting", "")
	f.fake.Clear("StackPulls")
	f.send(t) // read: not in, and GitHub may be at it still (goneGrace)
	f.fake.Fail("StackPulls", 502, "boom")
	f.send(t)
	f.wantOp(t, "waiting", "")
	ago(25 * time.Hour)
	f.send(t)
	f.wantOp(t, "held", "24 時間")
	if len(f.hub.Asks()) != 1 || f.layerStates(t) != noneIn {
		t.Errorf("asked %d times, %s", len(f.hub.Asks()), f.layerStates(t))
	}
	if err := f.s.Publish.Discard(ctx, user, f.ids[1]); err != nil {
		t.Fatal(err)
	}
	f.wantOp(t, "discarded", "")
}
