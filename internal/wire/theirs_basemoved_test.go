package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// #191: GitHub's baseRefOid is the base's oid when the pull request was last pushed to,
// not the base branch's head now. A pull request whose base moved after its last push is
// started and followed all the same, against the base branch's head now.

// moveBase makes a commit on GitHub's main (the bare repository) after the pull request's
// last push, and makes GitHub say so: baseRef's head is the new commit, baseRefOid the old
// one. It returns the old and the new heads of main.
func (w *theirsFixture) moveBase(t *testing.T) (old, now string) {
	t.Helper()
	old = gitRun(t, w.bare, "rev-parse", "refs/heads/main")
	now = gitRun(t, w.bare, "commit-tree", "-p", old, "-m", "Move main", old+"^{tree}")
	gitRun(t, w.bare, "update-ref", "refs/heads/main", now, old)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.BaseOID, r.BaseRefOID = now, old })
	return old, now
}

func TestStartTheirsAfterTheBaseMoved(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	old, now := w.moveBase(t)
	c := w.start(t)
	if got := w.ref(t, "refs/yugao/pr/2/base"); got != now {
		t.Errorf("refs/yugao/pr/2/base = %q, want the base branch's head now %q", got, now)
	}
	// The diff is against the merge-base of the base's head now and the head, as on
	// GitHub's page.
	if c.BaseOID != old || c.HeadOID != w.head {
		t.Errorf("change base %s head %s, want %s %s", c.BaseOID, c.HeadOID, old, w.head)
	}
	noMutation(t, w.fake)
}

func TestTheirsFollowsAPushAfterTheBaseMoved(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	next := w.commit(t, "b.go", "parser\nfixed\n", "Address review")
	w.answer(t, next)
	_, now := w.moveBase(t)
	res, err := w.s.Sync.SyncPR(ctx, user, "pr:2", app.SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) > 0 {
		t.Errorf("warnings: %v", res.Warnings)
	}
	cur, err := w.s.Query.Summary(ctx, user, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	if cur.HeadOID != next || w.ref(t, "refs/yugao/pr/2/head") != next || w.ref(t, "refs/yugao/pr/2/base") != now {
		t.Errorf("head = %s (ref %s, base ref %s), want %s (base %s)", cur.HeadOID, w.ref(t, "refs/yugao/pr/2/head"),
			w.ref(t, "refs/yugao/pr/2/base"), next, now)
	}
	noMutation(t, w.fake)
}
