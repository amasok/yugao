package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// #162: GitHub's OIDs and base branches that git itself would take. The commits are in the
// local repository and the branches exist, so that only yugao's own checks refuse them.

// realOther pushes branch release to GitHub, at a commit of its own that the local
// repository has too, and returns that commit.
func (f *pubFixture) realOther(t *testing.T) string {
	t.Helper()
	main := f.repo.OID("main")
	oid := gitRun(t, f.repo.Dir, "commit-tree", "-p", main, "-m", "Release", main+"^{tree}")
	gitRun(t, f.repo.Dir, "push", "-q", f.bare, oid+":refs/heads/release")
	return oid
}

// GitHub names a head, a base or a base branch that is there but is not the pull request's:
// the fetch finds another one, and starting stops with no ref written.
func TestAttackStartStopsAtRealOtherCommits(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	other := w.realOther(t)
	for name, edit := range map[string]func(r *fakegithub.ReviewData){
		"head another branch's": func(r *fakegithub.ReviewData) { r.HeadOID = other },
		"head the user's own":   func(r *fakegithub.ReviewData) { r.HeadOID = w.repo.OID("feat/x") },
		"base another branch's": func(r *fakegithub.ReviewData) { r.BaseOID, r.BaseRefOID = other, other },
		"base branch another":   func(r *fakegithub.ReviewData) { r.BaseRef = "release" },
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := w.refusedStart(t, edit); !isRemoteMoved(err) {
				t.Errorf("start err = %v, want FFRemoteMoved", err)
			}
		})
	}
	w.startsAsMade(t)
}

// Values not of their form are refused as they are read, before the fetch (whose own check
// of what it is given, gitrepo.ErrInvalid, would stop them too). The OIDs are real commits
// written as git takes them, not as GitHub does.
func TestAttackStartRefusesBadFormsAsRead(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	for name, edit := range map[string]func(r *fakegithub.ReviewData){
		"head upper":          func(r *fakegithub.ReviewData) { r.HeadOID = strings.ToUpper(r.HeadOID) },
		"head short":          func(r *fakegithub.ReviewData) { r.HeadOID = r.HeadOID[:12] },
		"base upper":          func(r *fakegithub.ReviewData) { r.BaseOID = strings.ToUpper(r.BaseOID) },
		"base a branch":       func(r *fakegithub.ReviewData) { r.BaseOID = "main" },
		"base branch option":  func(r *fakegithub.ReviewData) { r.BaseRef = "--upload-pack=x" },
		"base branch control": func(r *fakegithub.ReviewData) { r.BaseRef = "main\x1b[2J" },
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := w.refusedStart(t, edit); errors.Is(err, gitrepo.ErrInvalid) {
				t.Errorf("only the fetch refused it: %v", err)
			}
		})
	}
	w.startsAsMade(t)
}

// Following a push, a head that is a real commit but not the pull request's is not taken:
// the change and the refs stay. A base branch changed on GitHub does not stop the sync
// (#367): it is said, and the change and the refs stay.
func TestAttackFollowStopsAtRealOtherCommits(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	other := w.realOther(t)
	c := w.start(t)
	refs := w.prRefs(t)
	same := func(t *testing.T) {
		t.Helper()
		if cur, err := w.s.Query.Summary(ctx, user, string(c.ID)); err != nil || cur.HeadOID != w.head {
			t.Errorf("head = %s, %v", cur.HeadOID, err)
		}
		if got := w.prRefs(t); got != refs {
			t.Errorf("refs changed:\n%s\nwas\n%s", got, refs)
		}
	}
	made := w.pulls.ReviewOf(2)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.HeadOID = other })
	res, err := w.s.Sync.SyncPR(ctx, user, string(c.ID), app.SyncOptions{Force: true})
	if err != nil || len(res.Warnings) == 0 {
		t.Errorf("sync = %q, %v, want a warning", res.Warnings, err)
	}
	same(t)

	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { *r = made; r.BaseRef = "release" })
	wantBaseMoved(t, w.pubFixture, string(c.ID), "release")
	same(t)
}

// wantBaseMoved syncs change, whose pull request GitHub has on base to now: the sync goes
// on and says the base moved (#367), and so does the change, whose own base stays.
func wantBaseMoved(t *testing.T, f *pubFixture, change, to string) {
	t.Helper()
	res, err := f.s.Sync.SyncPR(ctx, user, change, app.SyncOptions{Force: true})
	if err != nil || res.BaseMoved == nil || res.BaseMoved.To.String() != to {
		t.Errorf("sync = %+v, %v, want the base moved to %s", res.BaseMoved, err, to)
	}
	sum, err := f.s.Query.Summary(ctx, user, change)
	if err != nil || sum.BaseMoved == nil || sum.BaseMoved.To.String() != to || sum.Base.String() == to {
		t.Errorf("summary = %+v (base %s), %v", sum.BaseMoved, sum.Base, err)
	}
}

// One's own pull request is synced without git: nothing after the read checks its head. A
// base branch GitHub changed is read and said (#367), and is as before once put back.
func TestAttackSyncOwnRefusesHeadAndBase(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.realOther(t)
	made := f.pulls.ReviewOf(1)
	for _, bad := range []string{strings.ToUpper(made.HeadOID), made.HeadOID[:12], "feat/x"} {
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = bad })
		if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true}); err == nil {
			t.Errorf("synced with the head %q", bad)
		}
	}
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { *r = made; r.BaseRef = "release" })
	wantBaseMoved(t, f, f.change, "release")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { *r = made })
	if res, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true}); err != nil || res.BaseMoved != nil {
		t.Errorf("sync as made: %+v, %v", res.BaseMoved, err)
	}
}

// An approved merge is not sent when GitHub's head is another real commit (held) or its
// base another real branch (thrown away with why, #367: a held one would keep the change
// from being closed).
func TestAttackMergeStopsAtRealOtherCommits(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(r *fakegithub.ReviewData, other string){
		"head": func(r *fakegithub.ReviewData, other string) { r.HeadOID = other },
		"base": func(r *fakegithub.ReviewData, _ string) { r.BaseRef = "release" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mergeable(t)
			other := f.realOther(t)
			f.approveMerge(t, "")
			f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { edit(r, other) })
			f.send(t)
			if n := len(f.pulls.Merges()); n != 0 {
				t.Errorf("%d merges sent", n)
			}
			want := map[string]string{"head": "held", "base": "discarded"}[name]
			if s, m := f.held(t); s != want || m == "" {
				t.Errorf("ops = %s (%q), want it %s with why", s, m, want)
			}
		})
	}
}
