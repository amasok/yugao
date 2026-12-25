package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The viewer's own threads on another person's pull request (openspec/changes/archive/2026-12-06-review-others
// design-review.md 4 章, tasks 4.1〜4.5) on the ports' fakes: someone's answer marks them,
// the author's push after them is shown as the diff of the thread's file since, and the
// user replies and resolves them from the confirmation screen to review, only the threads
// GitHub says the viewer started.

// threadsFix is a started theirs change with two GitHub threads on b.go: "PRRT_mine" the
// viewer (me) started on the first head, and "PRRT_alice" alice started; the author
// answered both, then pushed a commit changing b.go and adding c.go, which the sync read.
type threadsFix struct {
	*theirsFix
	id    string
	first string // the head the threads were made on
}

// hubCommentOf is comment id of login's on pull request #2, made at at.
func hubCommentOf(id, login, assoc, body string, at time.Time) hubComment {
	return hubComment{id: id, url: "https://github.com/octo/hello/pull/2#discussion_" + id, body: body, login: login,
		userID: "U_" + login, association: assoc, at: at}
}

func newThreadsFix(t *testing.T) *threadsFix {
	t.Helper()
	w := newTheirsFix(t)
	id := w.start(t)
	first := w.head
	at := w.clock.Now().Add(-2 * time.Hour)
	w.hub.edit(2, func(p *hubPR) {
		p.threads = append(p.threads,
			&hubThread{id: "PRRT_mine", path: "b.go", line: 1, commit: first, comments: []hubComment{
				hubCommentOf("PRRC_m1", "me", "OWNER", "ここを直してください", at),
				hubCommentOf("PRRC_m2", "octocat", "CONTRIBUTOR", "直しました", at.Add(time.Hour)),
			}},
			&hubThread{id: "PRRT_alice", path: "b.go", line: 1, commit: first, comments: []hubComment{
				hubCommentOf("PRRC_a1", "alice", "MEMBER", "ここも", at),
				hubCommentOf("PRRC_a2", "octocat", "CONTRIBUTOR", "はい", at.Add(time.Hour)),
			}})
	})
	w.push(changedLine("b.go"), addedFile("c.go", 1))
	w.syncTheirs(t, id)
	return &threadsFix{theirsFix: w, id: id, first: first}
}

// syncTheirs syncs change id as the user, forced, a while after the last reading.
func (w *theirsFix) syncTheirs(t *testing.T, id string) {
	t.Helper()
	w.clock.add(2 * time.Second)
	if _, err := w.sync.SyncPR(context.Background(), pubUser, id, SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
}

// thread is the change's GitHub thread of GitHub's node id node, as the user sees it.
func (w *threadsFix) thread(t *testing.T, node string) readmodel.Thread {
	t.Helper()
	ths, err := w.query.Threads(context.Background(), pubUser, w.id, ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.GitHub == nil || th.Anchor == nil {
			continue
		}
		for _, c := range th.Comments {
			if c.Author == "github:me" && node == "PRRT_mine" || c.Author == "github:alice" && node == "PRRT_alice" {
				return th
			}
		}
	}
	t.Fatalf("no thread %s in %+v", node, ths)
	return readmodel.Thread{}
}

// writesTo are the writes op asked of the hub.
func (w *threadsFix) writesTo(op string) []hubWrite {
	var out []hubWrite
	for _, x := range w.hub.writesOf() {
		if x.op == op {
			out = append(out, x)
		}
	}
	return out
}

// Someone's answer to the viewer's thread marks it 返事あり, with the author's push after it;
// alice's thread answered is not the viewer's to wait on. The overview counts the viewer's.
func TestTheirsAwaitingOnlyTheViewersThreads(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	mine := w.thread(t, "PRRT_mine")
	if !mine.GitHub.Awaiting || !mine.GitHub.Mine || !mine.GitHub.NewPush {
		t.Errorf("the viewer's thread = %+v", mine.GitHub)
	}
	alice := w.thread(t, "PRRT_alice")
	if alice.GitHub.Awaiting || alice.GitHub.Mine {
		t.Errorf("alice's thread = %+v", alice.GitHub)
	}
	ov, err := w.query.Overview(context.Background(), pubUser, w.id)
	if err != nil {
		t.Fatal(err)
	}
	if ov.GH == nil || ov.GH.Awaiting != 1 {
		t.Fatalf("overview's GitHub = %+v", ov.GH)
	}
}

// A thread the user held back is not counted 返事あり in the overview, as the cross-repo
// screen leaves it out (#230); handing it again counts it again.
func TestTheirsAwaitingSkipsHeld(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newThreadsFix(t)
	mine := w.thread(t, "PRRT_mine")
	awaiting := func() int {
		t.Helper()
		ov, err := w.query.Overview(ctx, pubUser, w.id)
		if err != nil {
			t.Fatal(err)
		}
		if ov.GH == nil {
			t.Fatal("no GitHub in the overview")
		}
		return ov.GH.Awaiting
	}
	if _, err := w.review.SetHold(ctx, pubUser, mine.ID, review.HoldHold); err != nil {
		t.Fatal(err)
	}
	if got := awaiting(); got != 0 {
		t.Errorf("held: awaiting = %d, want 0", got)
	}
	if _, err := w.review.SetHold(ctx, pubUser, mine.ID, review.HoldAuto); err != nil {
		t.Fatal(err)
	}
	if got := awaiting(); got != 1 {
		t.Errorf("auto again: awaiting = %d, want 1", got)
	}
}

// The diff of the viewer's thread is from the commit it was made on to the head, of its file
// only (c.go changed too and is not in it).
func TestTheirsDiffSinceThread(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	mine := w.thread(t, "PRRT_mine")
	d, err := w.query.DiffRange(context.Background(), pubUser, DiffInput{Change: w.id, Range: RangeThread, Thread: mine.ID})
	if err != nil {
		t.Fatal(err)
	}
	if d.BaseOID != w.first || d.HeadOID != w.head || len(d.Files) != 1 || d.Files[0].Path != "b.go" {
		t.Fatalf("diff = base %s head %s files %+v note %q", d.BaseOID, d.HeadOID, d.Files, d.Note)
	}
}

// A reply to the viewer's thread and its resolve go without a review (a comment with nothing
// written): GitHub gets the reply and the resolve, and no review.
func TestTheirsReplyAndResolveWithoutReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newThreadsFix(t)
	mine := w.thread(t, "PRRT_mine")
	alice := w.thread(t, "PRRT_alice")
	if _, err := w.review.SetResolveOnSend(ctx, pubUser, alice.ID, true); !errors.Is(err, review.ErrNotStarter) {
		t.Fatalf("resolve alice's thread: %v", err)
	}
	if _, err := w.review.DraftReply(ctx, pubUser, mine.ID, "確認しました"); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, err := w.review.PickReply(ctx, pubUser, mine.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	if _, err := w.review.SetResolveOnSend(ctx, pubUser, mine.ID, true); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	pv := w.prepareReview(t, w.id)
	if len(pv.Replies) != 1 || !pv.Replies[0].Selected || !pv.Replies[0].Resolve || !pv.Replies[0].Mine ||
		pv.Replies[0].NodeID != "PRRT_mine" || len(pv.Lines) != 0 {
		t.Fatalf("replies = %+v", pv.Replies)
	}
	ops, err := w.publish.ApproveReview(ctx, pubUser, pv)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if len(ops) != 2 || ops[0].Kind != outbox.KindReply || ops[1].Kind != outbox.KindResolve {
		t.Fatalf("ops = %+v", ops)
	}
	res := w.send(t)
	// Told as replies sent, not as a review (#42).
	if len(res.Responded) != 1 || len(res.Reviewed) != 0 || res.Stacked {
		t.Fatalf("send = %+v (%+v)", res, w.reviewOps(t, w.id))
	}
	if n := len(w.hub.reviewWrites()); n != 0 {
		t.Errorf("a review was made: %s", w.hub.opsOf())
	}
	ws := w.hub.writesOf()
	if len(ws) != 2 || ws[0].op != "AddThreadReply" || ws[0].target != "PRRT_mine" || ws[1].op != "ResolveThread" ||
		ws[1].target != "PRRT_mine" {
		t.Fatalf("writes = %+v", ws)
	}
	ov, err := w.query.Overview(ctx, pubUser, w.id)
	if err != nil {
		t.Fatal(err)
	}
	if ov.ReviewedOID != "" && ov.ReviewedOID == w.head {
		t.Errorf("replies alone marked the head reviewed: %s", ov.ReviewedOID)
	}
}

// A reply GitHub will not take (the thread cannot be replied to now) is shown unsent, and the
// thread's resolve chosen with it is not hidden on that row: it is a resolve row of its own,
// shown, not selected at first (Issue #399: it would go with nothing said), and sent on its
// own when the user selects it.
func TestTheirsUnsendableReplyKeepsResolveVisible(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newThreadsFix(t)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.review.DraftReply(ctx, pubUser, mine.ID, "確認しました"); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, err := w.review.PickReply(ctx, pubUser, mine.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	if _, err := w.review.SetResolveOnSend(ctx, pubUser, mine.ID, true); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	w.hub.editThread(2, "PRRT_mine", func(th *hubThread) { th.cannotReply = true })
	pv := w.prepareReview(t, w.id)
	if len(pv.Replies) != 1 || pv.Replies[0].CanSend || pv.Replies[0].Selected || pv.Replies[0].Resolve {
		t.Fatalf("replies = %+v", pv.Replies)
	}
	if len(pv.Resolves) != 1 || !pv.Resolves[0].CanSend || pv.Resolves[0].Selected || pv.Resolves[0].NodeID != "PRRT_mine" {
		t.Fatalf("resolves = %+v", pv.Resolves)
	}
	pv.Resolves[0].Selected = true // the user's space on the row
	ops, err := w.publish.ApproveReview(ctx, pubUser, pv)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if len(ops) != 1 || ops[0].Kind != outbox.KindResolve {
		t.Fatalf("ops = %+v", ops)
	}
	w.send(t)
	ws := w.hub.writesOf()
	if len(ws) != 1 || ws[0].op != "ResolveThread" || ws[0].target != "PRRT_mine" {
		t.Fatalf("writes = %+v", ws)
	}
}

// A resolve of alice's thread slipped into the screen (as a process that writes the screen's
// values could) is not sent: GitHub says the viewer did not start it.
func TestTheirsResolveOthersThreadNotSent(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	alice := w.thread(t, "PRRT_alice")
	pv := w.prepareReview(t, w.id)
	pv.Resolves = append(pv.Resolves, readmodel.RespondItem{ThreadID: alice.ID, NodeID: "PRRT_alice", Kind: "resolve_thread",
		CanSend: true, CanResolve: true, Mine: true, Selected: true})
	if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	w.send(t)
	if x := w.writesTo("ResolveThread"); len(x) != 0 {
		t.Fatalf("alice's thread was resolved: %+v", x)
	}
	ops := w.reviewOps(t, w.id)
	if len(ops) != 1 || ops[0].State != "failed" {
		t.Fatalf("ops = %+v", ops)
	}
}

// pathFix is newThreadsFix's shape with a thread on file p (made on the first head), then a
// push by the author that changes p and adds c.go; with q, that push renames p to q.
func pathFix(t *testing.T, p, q string) (*theirsFix, string, string) {
	t.Helper()
	w := newTheirsFix(t, addedFile(p, 2))
	first := w.head
	id := w.start(t)
	at := w.clock.Now().Add(-2 * time.Hour)
	w.hub.edit(2, func(pr *hubPR) {
		pr.threads = append(pr.threads, &hubThread{id: "PRRT_mine", path: p, line: 1, commit: first, comments: []hubComment{
			hubCommentOf("PRRC_m1", "me", "OWNER", "x", at),
			hubCommentOf("PRRC_m2", "octocat", "CONTRIBUTOR", "y", at.Add(time.Hour)),
		}})
	})
	changed := changedLine(p)
	if q != "" {
		changed.Path, changed.OldPath, changed.Status = q, p, anchor.Renamed
	}
	w.push(changed, addedFile("c.go", 1))
	w.syncTheirs(t, id)
	return w, id, first
}

// sinceThread is the diff of change id's GitHub thread since it was made.
func (w *theirsFix) sinceThread(t *testing.T, id string) (readmodel.Diff, error) {
	t.Helper()
	ths, err := w.query.Threads(context.Background(), pubUser, id, ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.GitHub != nil && th.GitHub.Subject != string(review.SubjectConversation) {
			return w.query.DiffRange(context.Background(), pubUser, DiffInput{Change: id, Range: RangeThread, Thread: th.ID})
		}
	}
	t.Fatal("no GitHub thread")
	return readmodel.Diff{}, nil
}
