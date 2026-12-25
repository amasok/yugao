package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// Putting an artifact under what happens at the same time, after a change is closed, and
// for the writers who may not (#387, openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4〜7 章).

// artHook is the hub with something done while an artifact is looked for, or put.
type artHook struct {
	*fakeHub
	onLook, onPut func()
}

func (h *artHook) LookArtifact(ctx context.Context, v outbox.Verified) outbox.ArtifactSeen {
	s := h.fakeHub.LookArtifact(ctx, v)
	if fn := h.onLook; fn != nil {
		h.onLook = nil
		fn()
	}
	return s
}

func (h *artHook) PutArtifact(ctx context.Context, v outbox.Verified) outbox.Report {
	if fn := h.onPut; fn != nil {
		h.onPut = nil
		fn()
	}
	return h.fakeHub.PutArtifact(ctx, v)
}

func (f *sendFix) hookArt() *artHook {
	h := &artHook{fakeHub: f.hub}
	f.publish.out.remote = h
	return h
}

func approvedArt(t *testing.T, arts ...review.Artifact) *sendFix {
	t.Helper()
	f := artable(t, arts...)
	f.proposeArt(t, pubAgent, "report", artBody)
	f.approveArt(t, "report")
	return f
}

// The same screen approved twice at once makes one operation and one put.
func TestArtifactAttackApprovedTwiceAtOnce(t *testing.T) {
	t.Parallel()
	f := artable(t)
	f.proposeArt(t, pubAgent, "report", artBody)
	pv := f.prepareArt(t, "report")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, errs[i] = f.publish.ApproveArtifact(context.Background(), pubUser, pv) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Errorf("approvals = %v, %v: want one of them", errs[0], errs[1])
	}
	if got := f.artifactOps(t); got != "pending" {
		t.Fatalf("operations %q", got)
	}
	for i := range errs {
		wg.Go(func() { _, errs[i] = f.publish.Send(context.Background()) })
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("send: %v, %v", errs[0], errs[1])
	}
	if n := len(f.hub.artPuts()); n != 1 || f.artifactOps(t) != "done" {
		t.Errorf("%d puts, state %s", n, f.artifactOps(t))
	}
}

// Another send while the first is putting does nothing.
func TestArtifactAttackSendWhileSending(t *testing.T) {
	t.Parallel()
	f := approvedArt(t)
	h := f.hookArt()
	busy := false
	h.onPut = func() {
		res, err := f.publish.Send(context.Background())
		if err != nil {
			t.Error(err)
		}
		busy = res.Busy
	}
	f.send(t)
	if n := len(f.hub.artPuts()); !busy || n != 1 || f.artifactOps(t) != "done" {
		t.Errorf("busy %v, %d puts, state %s", busy, n, f.artifactOps(t))
	}
}

// Thrown away while GitHub is being read again: nothing is put.
func TestArtifactAttackDiscardedWhileLooked(t *testing.T) {
	t.Parallel()
	f := approvedArt(t)
	mark := f.artMark(t, "report")
	f.hookArt().onLook = func() {
		if err := f.publish.DiscardArtifact(context.Background(), pubUser, ArtifactDrop{Change: f.change, Name: "report", Seen: mark}); err != nil {
			t.Error(err)
		}
	}
	f.send(t)
	if n := len(f.hub.artPuts()); n != 0 || f.artifactOps(t) != "discarded" {
		t.Errorf("%d puts, state %s", n, f.artifactOps(t))
	}
}

// An agent writes the proposal again while the approved one is being sent: what was
// approved is sent, and the new proposal stays to be approved.
func TestArtifactAttackProposedAgainWhileSending(t *testing.T) {
	t.Parallel()
	for _, at := range []string{"look", "put"} {
		t.Run(at, func(t *testing.T) {
			t.Parallel()
			f := approvedArt(t)
			h := f.hookArt()
			again := func() { f.proposeArt(t, pubAgent, "report", "not approved\n") }
			if at == "look" {
				h.onLook = again
			} else {
				h.onPut = again
			}
			f.send(t)
			puts := f.hub.artPuts()
			if len(puts) != 1 || puts[0].body != artBody {
				t.Fatalf("puts = %+v", puts)
			}
			l := f.artList(t)
			if len(l.Drafts) != 1 || f.artifactOps(t) != "done" {
				t.Fatalf("the new proposal is gone: %+v", l)
			}
			f.send(t)
			if n := len(f.hub.artPuts()); n != 1 {
				t.Errorf("%d puts: the new proposal was sent unapproved", n)
			}
		})
	}
}

// The change linked to another pull request after the approval, the new link signed like
// any: what was approved for one is held, and put on neither.
func TestArtifactAttackLinkedElsewhere(t *testing.T) {
	t.Parallel()
	f := approvedArt(t)
	f.exec(t, `UPDATE changes SET pr_node_id = 'PR_other' WHERE id = '`+f.change+`'`)
	var msg []byte
	err := f.st.View(context.Background(), func(tx *store.Tx) error {
		c, err := tx.Change(review.ChangeID(f.change))
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		msg = review.LinkOf(c, m).Message()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sig, err := fakeLinks{}.SignLink(msg)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE changes SET pr_link_sig = '`+sig+`' WHERE id = '`+f.change+`'`)
	f.send(t)
	if n := len(f.hub.artPuts()); n != 0 || f.artifactOps(t) != "held" {
		t.Errorf("%d puts, state %s", n, f.artifactOps(t))
	}
}

// A screen is not approved once the store no longer has what it was read for: the change
// linked otherwise, or the proposal made on another version of GitHub's than shown.
func TestArtifactAttackApproveStaleScreen(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"the link":         `UPDATE changes SET pr_node_id = 'PR_other'`,
		"the version seen": `UPDATE artifact_drafts SET seen_number = 3, seen_sha = '` + strings.Repeat("a", 64) + `'`} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := artable(t)
			f.proposeArt(t, pubAgent, "report", artBody)
			pv := f.prepareArt(t, "report")
			f.exec(t, q)
			if _, err := f.publish.ApproveArtifact(context.Background(), pubUser, pv); !errors.Is(err, ErrChanged) {
				t.Errorf("approve = %v", err)
			}
			if got := f.artifactOps(t); got != "" {
				t.Errorf("operations %s", got)
			}
		})
	}
}

// Neither an agent nor the browser nor Chrome sends again or throws away.
func TestArtifactAttackWritersRetryAndDiscard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := artable(t)
	f.proposeArt(t, pubAgent, "report", artBody)
	f.hub.fail("PutArtifact", &outbox.Report{Outcome: outbox.Refused, Message: "GitHub: 404"})
	f.approveArt(t, "report")
	f.send(t)
	mark := f.artMark(t, "report")
	for _, by := range []actor.Actor{pubAgent, pubMCP, actor.UserWeb, actor.UserChrome, actor.UserAuto} {
		if err := f.publish.RetryArtifact(ctx, by, f.change, "report"); err == nil {
			t.Errorf("%s sent again", by)
		}
		if err := f.publish.DiscardArtifact(ctx, by, ArtifactDrop{Change: f.change, Name: "report", Seen: mark}); err == nil {
			t.Errorf("%s threw away", by)
		}
	}
	if got := f.artifactOps(t); got != "failed" || len(f.artList(t).Drafts) != 1 {
		t.Errorf("state %s", got)
	}
}

// A change no longer published: the screen does not open, one opened before is not
// approved, and what waits is held without GitHub being read. What is left can be thrown
// away, proposal and all.
func TestArtifactAttackChangeClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	shut := func(t *testing.T, f *sendFix) {
		t.Helper()
		f.exec(t, `UPDATE changes SET state = 'closed', closed_by = 'user' WHERE id = '`+f.change+`'`)
	}
	f := artable(t)
	f.proposeArt(t, pubAgent, "report", artBody)
	pv := f.prepareArt(t, "report")
	shut(t, f)
	if _, err := f.publish.ApproveArtifact(ctx, pubUser, pv); !errors.Is(err, review.ErrChangeClosed) {
		t.Errorf("approved: %v", err)
	}
	if _, err := f.publish.PrepareArtifact(ctx, pubUser, f.change, "report"); !errors.Is(err, review.ErrChangeClosed) {
		t.Errorf("prepared: %v", err)
	}
	if got := f.artifactOps(t); got != "" {
		t.Fatalf("operations %s", got)
	}

	f = approvedArt(t)
	shut(t, f)
	// Read, this would leave it waiting.
	f.hub.failRead("LookArtifact", &outbox.Report{Outcome: outbox.NotSent, Message: "read"})
	f.send(t)
	if n := len(f.hub.artPuts()); n != 0 || f.artifactOps(t) != "held" {
		t.Fatalf("%d puts, state %s", n, f.artifactOps(t))
	}
	if err := f.publish.DiscardArtifact(ctx, pubUser, ArtifactDrop{Change: f.change, Name: "report", Seen: f.artMark(t, "report")}); err != nil {
		t.Fatal(err)
	}
	if l := f.artList(t); len(l.Drafts) != 0 || len(l.Left) != 0 || f.artifactOps(t) != "discarded" {
		t.Errorf("still there: %+v", l)
	}
}

// What GitHub said of a refusal, and who it says changed the artifact last, reach the
// screen and the list without what would drive the terminal.
func TestArtifactAttackTerminalTextsFromGitHub(t *testing.T) {
	t.Parallel()
	const evil = "\x1b]52;c;aGk=\x07\x1b[2J\u202e"
	a := ghArt(1, 1, "report", "old\n", artViewer)
	a.Updater, a.UpdaterID = "han"+evil+"ako", 9
	f := artable(t, a)
	f.proposeArt(t, pubAgent, "report", artBody)
	f.hub.fail("PutArtifact", &outbox.Report{Outcome: outbox.Refused, Message: "bad " + evil + " name"})
	f.approveArt(t, "report")
	f.send(t)
	pv := f.prepareArt(t, "report")
	l := f.artList(t)
	if pv.Confirm.Before == nil || len(pv.Confirm.Earlier) != 1 || len(l.Drafts) != 1 || l.Drafts[0].Op == nil {
		t.Fatalf("the screen = %+v, the list = %+v", pv.Confirm, l)
	}
	for name, s := range map[string]string{"by": pv.Confirm.Before.By.String(), "earlier": pv.Confirm.Earlier[0].String(),
		"reason": l.Drafts[0].Op.Reason.String()} {
		if strings.ContainsAny(s, "\x1b\x07\u202e") {
			t.Errorf("%s = %q", name, s)
		}
	}
}
