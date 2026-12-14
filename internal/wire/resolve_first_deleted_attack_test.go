package wire

import (
	"database/sql"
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
	t.Parallel()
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
	t.Parallel()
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
	if len(ops) != 1 || ops[0].State != "failed" || string(ops[0].Message) != review.ErrStarterUnknown.Error() {
		t.Fatalf("ops = %+v", ops)
	}
}

// The viewer's own thread, its first comment the recorded one, is resolved as before.
func TestResolveThreadWhoseFirstCommentIsRecorded(t *testing.T) {
	t.Parallel()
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

// deleteFirst deletes the first comment of the line thread of pull request #1 on GitHub.
func (f *pubFixture) deleteFirst() {
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads[0].Comments = r.Threads[0].Comments[1:]
	})
}

// On one's own pull request (the screen to respond): rev's thread the viewer answered, rev's
// comment deleted, is not offered to resolve, and says why.
func TestAttackRespondResolveFirstCommentDeleted(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	f := handOffWith(t, func(rev fakegithub.Comment) []fakegithub.Comment {
		return []fakegithub.Comment{rev, {Author: "me", Body: "直しました", CreatedAt: at.Add(time.Hour)}}
	})
	f.deleteFirst()
	pv, n := f.resolveAlone(t)
	if n != 0 {
		t.Fatalf("rev's thread was resolved %d times: %+v", n, f.pulls.Writes())
	}
	found := false
	for _, r := range pv.Resolves {
		if r.NodeID != "" {
			found = true
			if r.Selected || r.CanSend || r.Mine || r.Why != review.ErrStarterUnknown.Error() {
				t.Errorf("resolve item = %+v", r)
			}
		}
	}
	if !found {
		t.Fatalf("resolves = %+v", pv.Resolves)
	}
}

// Approved on the viewer's thread, its first comment deleted before it is sent (a later
// one of the viewer's heads it now): the resolve is refused with the reason.
func TestAttackRespondResolveRefusedWhenFirstCommentDeletedBeforeSend(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	f := handOffWith(t, func(rev fakegithub.Comment) []fakegithub.Comment {
		return []fakegithub.Comment{{Author: "me", Body: "メモ", CreatedAt: at}, {Author: "me", Body: "追記", CreatedAt: at.Add(time.Minute)}, rev}
	})
	if _, err := f.rawDB(t).Exec(`UPDATE threads SET resolve_on_send = 1`); err != nil {
		t.Fatal(err)
	}
	pv := f.prepareRespond(t)
	if len(pv.Resolves) == 0 || pv.Resolves[0].NodeID == "" || !pv.Resolves[0].Selected {
		t.Fatalf("resolves = %+v", pv.Resolves)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	f.deleteFirst()
	f.send(t)
	if n := countWrites(f, "ResolveThread"); n != 0 {
		t.Fatalf("resolved %d times: %+v", n, f.pulls.Writes())
	}
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	refused := false
	for _, o := range ov.Outbox {
		refused = refused || o.Kind == "resolve_thread" && o.State == "failed" && string(o.Message) == review.ErrStarterUnknown.Error()
	}
	if !refused {
		t.Fatalf("outbox = %+v", ov.Outbox)
	}
}

// A thread copied before its first comment was recorded, whose first comment GitHub has now
// is another writer's than the one who started it as first copied, gets no record: it is
// not resolved.
func TestAttackRecordNotTakenFromAnotherWriter(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	f := handOffWith(t, func(rev fakegithub.Comment) []fakegithub.Comment {
		return []fakegithub.Comment{rev, {Author: "me", Body: "直しました", CreatedAt: at.Add(time.Hour)}}
	})
	// As a store migrated with no record for it (rev's comment gone before).
	if _, err := f.rawDB(t).Exec(`UPDATE threads SET gh_first_comment = NULL`); err != nil {
		t.Fatal(err)
	}
	f.deleteFirst()
	time.Sleep(1100 * time.Millisecond) // GitHub's time is known to the second
	if res := f.sync(t); !res.Fresh {
		t.Fatalf("sync = %+v", res)
	}
	if _, n := f.resolveAlone(t); n != 0 {
		t.Fatalf("rev's thread was resolved %d times: %+v", n, f.pulls.Writes())
	}
	var first sql.NullString
	if err := f.rawDB(t).QueryRow(`SELECT gh_first_comment FROM threads WHERE gh_node_id IS NOT NULL AND gh_subject = 'line'`).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if first.Valid {
		t.Errorf("recorded %q", first.String)
	}
}
