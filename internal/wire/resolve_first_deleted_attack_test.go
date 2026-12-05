package wire

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A thread alice started, which the viewer answered, is not the viewer's to resolve when
// alice's first comment is deleted on GitHub and the viewer's reply heads it now: its first
// comment is not the one yugao recorded as the thread's start.

// meAnswersAlice makes the viewer's reply the second comment of alice's thread (and
// octocat's answer gone), synced so that alice's comment is recorded as its start.
func meAnswersAlice(t *testing.T) *threadsFixture {
	t.Helper()
	w := newThreadsFixture(t)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		for i := range r.Threads {
			if r.Threads[i].ID == "PRRT_alice" {
				first := r.Threads[i].Comments[0]
				r.Threads[i].Comments = []fakegithub.Comment{first,
					{Author: "me", Association: "OWNER", Body: "同意です", Commit: w.first, CreatedAt: first.CreatedAt.Add(time.Minute)}}
			}
		}
	})
	if _, err := w.s.Sync.SyncPR(ctx, user, w.id, app.SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	return w
}

// deleteAlicesFirst deletes alice's first comment on GitHub: the viewer's reply heads her
// thread now.
func (w *threadsFixture) deleteAlicesFirst() {
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		for i := range r.Threads {
			if r.Threads[i].ID == "PRRT_alice" {
				r.Threads[i].Comments = r.Threads[i].Comments[1:]
			}
		}
	})
}

// threadIDs are the store's ids of the viewer's thread and of alice's (read before her
// comment is deleted: the one with a comment of alice).
func (w *threadsFixture) threadIDs(t *testing.T) (mine, alice string) {
	t.Helper()
	ths, err := w.s.Query.Threads(ctx, user, w.id, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.GitHub == nil || th.Anchor == nil {
			continue
		}
		hers := false
		for _, c := range th.Comments {
			hers = hers || c.Author == "github:alice"
		}
		if hers {
			alice = th.ID
		} else {
			mine = th.ID
		}
	}
	if mine == "" || alice == "" {
		t.Fatalf("threads: mine %q, alice %q", mine, alice)
	}
	return mine, alice
}

// Deleted, then read again: the screen does not offer to resolve it (and says why), even with
// the choice written into the store; one slipped into the screen's values is not sent.
func TestAttackResolveThreadWhoseFirstCommentWasDeleted(t *testing.T) {
	w := meAnswersAlice(t)
	_, alice := w.threadIDs(t)
	w.deleteAlicesFirst()
	time.Sleep(1100 * time.Millisecond) // GitHub's time is known to the second
	if _, err := w.s.Sync.SyncPR(ctx, user, w.id, app.SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if _, err := w.rawDB(t).Exec(`UPDATE threads SET resolve_on_send = 1 WHERE id = ?`, alice); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, w.id)
	found := false
	for _, r := range append(append([]readmodel.RespondItem{}, pv.Replies...), pv.Resolves...) {
		if r.ThreadID != alice {
			continue
		}
		found = true
		if r.CanResolve || r.Resolve || r.Mine || r.CanSend || r.Selected || r.Why != review.ErrStarterUnknown.Error() {
			t.Errorf("offered to resolve alice's thread: %+v", r)
		}
	}
	if !found {
		t.Fatalf("alice's thread is not on the screen: %+v", pv.Resolves)
	}
	pv.Resolves = []readmodel.RespondItem{{ThreadID: alice, NodeID: "PRRT_alice", Kind: "resolve_thread",
		CanSend: true, CanResolve: true, Mine: true, Selected: true}}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	w.send(t)
	for _, x := range w.pulls.Writes() {
		if x.Op == "ResolveThread" {
			t.Fatalf("alice's thread was resolved: %+v", x)
		}
	}
}

// Approved while alice's comment was there, deleted before it is sent: GitHub says the
// viewer heads the thread now, but its first comment is not the recorded one, so the resolve
// is refused with the reason.
func TestAttackResolveRefusedWhenFirstCommentDeletedBeforeSend(t *testing.T) {
	w := meAnswersAlice(t)
	_, alice := w.threadIDs(t)
	pv := w.prepareReview(t, w.id)
	pv.Resolves = append(pv.Resolves, readmodel.RespondItem{ThreadID: alice, NodeID: "PRRT_alice", Kind: "resolve_thread",
		CanSend: true, CanResolve: true, Mine: true, Selected: true})
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	w.deleteAlicesFirst()
	w.send(t)
	for _, x := range w.pulls.Writes() {
		if x.Op == "ResolveThread" {
			t.Fatalf("alice's thread was resolved: %+v", x)
		}
	}
	ops := w.reviewOps(t, w.id)
	if len(ops) != 1 || ops[0].State != "failed" || ops[0].Message != review.ErrStarterUnknown.Error() {
		t.Fatalf("ops = %+v", ops)
	}
}

// The viewer's own thread, its first comment the recorded one, is resolved as before.
func TestResolveThreadWhoseFirstCommentIsRecorded(t *testing.T) {
	w := meAnswersAlice(t)
	mine, _ := w.threadIDs(t)
	if _, err := w.s.Review.SetResolveOnSend(ctx, user, mine, true); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	pv := w.prepareReview(t, w.id)
	if len(pv.Resolves) != 1 || !pv.Resolves[0].Selected || !pv.Resolves[0].CanSend || pv.Resolves[0].NodeID != "PRRT_mine" {
		t.Fatalf("resolves = %+v", pv.Resolves)
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	w.send(t)
	ws := w.pulls.Writes()
	if len(ws) != 1 || ws[0].Op != "ResolveThread" || ws[0].Target != "PRRT_mine" {
		t.Fatalf("writes = %+v", ws)
	}
}
