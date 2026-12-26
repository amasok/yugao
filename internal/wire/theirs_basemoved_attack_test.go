package wire

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// #191 attack: baseRefOid and the base branch's head apart, and the base branch really
// moving after GitHub was read.

func (w *theirsFixture) prRefs(t *testing.T) string {
	t.Helper()
	return gitRun(t, w.repo.Dir, "for-each-ref", "refs/yugao/pr/")
}

func isRemoteMoved(err error) bool {
	var fs *app.FetchStopError
	return errors.As(err, &fs) && fs.Reason == outbox.FFRemoteMoved
}

// GitHub names a tip that is not what the base branch is (the base moved after GitHub was
// read): starting stops with FFRemoteMoved and writes no ref, even though baseRefOid is
// the base the fetch finds.
func TestAttackStartStopsWhenTheBaseMovedAfterTheRead(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	old, _ := w.moveBase(t)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.BaseOID, r.BaseRefOID = old, old })
	if _, _, err := w.s.Sync.StartTheirs(ctx, user, "", 2, nil); !isRemoteMoved(err) {
		t.Errorf("start err = %v, want FFRemoteMoved", err)
	}
	if got := w.prRefs(t); got != "" {
		t.Errorf("refs written: %s", got)
	}
	noMutation(t, w.fake)
}

// baseRefOid being the fetched tip does not excuse a baseRef that says another one.
func TestAttackStartIgnoresBaseRefOidWhenTheTipDiffers(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	_, now := w.moveBase(t)
	other := strings.Repeat("c", 40)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.BaseOID, r.BaseRefOID = other, now })
	if _, _, err := w.s.Sync.StartTheirs(ctx, user, "", 2, nil); !isRemoteMoved(err) {
		t.Errorf("start err = %v, want FFRemoteMoved", err)
	}
	if got := w.prRefs(t); got != "" {
		t.Errorf("refs written: %s", got)
	}
}

// BaseHeadOID that is not an oid is refused, whatever baseRefOid says.
func TestAttackStartRefusesABaseTipThatIsNotAnOID(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	for _, bad := range []string{"main", "--upload-pack=x", strings.Repeat("A", 40), strings.Repeat("a", 39),
		strings.Repeat("a", 41), strings.Repeat("g", 40), " " + strings.Repeat("a", 39), strings.Repeat("a", 40) + "\n"} {
		t.Run(fmt.Sprintf("%q", bad), func(t *testing.T) {
			w.refusedStart(t, func(r *fakegithub.ReviewData) { r.BaseOID, r.BaseRefOID = bad, w.repo.OID("main") })
		})
	}
	w.startsAsMade(t)
}

// The base moved for real between the read and the fetch while following a push: the head
// stays, the refs are not written, and a warning says so.
func TestAttackFollowStopsWhenTheBaseMovedAfterTheRead(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	before := w.prRefs(t)
	next := w.commit(t, "b.go", "parser\nfixed\n", "Address review")
	w.answer(t, next)
	old, _ := w.moveBase(t)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.BaseOID, r.BaseRefOID = old, old })
	res, err := w.s.Sync.SyncPR(ctx, user, "pr:2", app.SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) == 0 {
		t.Error("no warning though the fetch stopped")
	}
	cur, err := w.s.Query.Summary(ctx, user, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	if cur.HeadOID != w.head {
		t.Errorf("head moved to %s", cur.HeadOID)
	}
	if got := w.prRefs(t); got != before {
		t.Errorf("refs changed:\n%s\nwas\n%s", got, before)
	}
	noMutation(t, w.fake)
}

// F (unconfirmed) with the base moved for real stops with FFRemoteMoved and writes no ref.
func TestAttackFetchTheirsStopsWhenTheBaseMovedAfterTheRead(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	before := w.prRefs(t)
	next := w.commit(t, "b.go", "parser\nfixed\n", "Address review")
	w.answer(t, next)
	old, _ := w.moveBase(t)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.BaseOID, r.BaseRefOID = old, old })
	if _, err := w.s.Sync.FetchTheirs(ctx, user, string(c.ID), nil); !isRemoteMoved(err) {
		t.Errorf("F err = %v, want FFRemoteMoved", err)
	}
	if got := w.prRefs(t); got != before {
		t.Errorf("refs changed:\n%s\nwas\n%s", got, before)
	}
	noMutation(t, w.fake)
}

// F with a confirmed setting and baseRefOid apart from the tip: the follow takes what F
// fetched (stillFetched compares the tip, not baseRefOid), with no second fetch and so no
// warning, and the base ref is the tip.
func TestAttackConfirmedFetchWithTheBaseMoved(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	w.repo.Git("config", "core.sshCommand", "ssh -i other")
	next := w.commit(t, "b.go", "parser\nmore\n", "More")
	w.answer(t, next)
	_, now := w.moveBase(t)
	_, runs, err := w.s.Sync.TheirsSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.s.Sync.FetchTheirs(ctx, user, string(c.ID), &app.TheirsConfirm{Runs: runs})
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
		t.Errorf("head %s (ref %s, base ref %s), want %s (base %s)", cur.HeadOID,
			w.ref(t, "refs/yugao/pr/2/head"), w.ref(t, "refs/yugao/pr/2/base"), next, now)
	}
	noMutation(t, w.fake)
}

// The branch is gone (baseRef null): baseRefOid is taken, and the fetch of refs/heads/<base>
// (which GitHub still serves here) must equal it.
func TestAttackStartWithNoBaseRefUsesBaseRefOid(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	_, now := w.moveBase(t)
	// baseRef null, baseRefOid = the tip the fetch finds: starts.
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.BaseOID, r.BaseRefOID = "", now })
	if c, _, err := w.s.Sync.StartTheirs(ctx, user, "", 2, nil); err != nil || c.HeadOID != w.head {
		t.Errorf("start = %+v, %v", c, err)
	}
}

// baseRef null and a baseRefOid that is stale: the fetch finds another tip and stops.
func TestAttackStartWithNoBaseRefAndAStaleBaseRefOidStops(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	old, _ := w.moveBase(t)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.BaseOID, r.BaseRefOID = "", old })
	if _, _, err := w.s.Sync.StartTheirs(ctx, user, "", 2, nil); !isRemoteMoved(err) {
		t.Errorf("start err = %v, want FFRemoteMoved", err)
	}
	if got := w.prRefs(t); got != "" {
		t.Errorf("refs written: %s", got)
	}
}
