package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The review's body on another person's pull request with nothing yet in its conversation
// (#41) on the ports' fakes: the conversation's thread is there from the start, the agent
// and the user draft the body on it, and a review of only a body goes. And the review the
// user sent comes back on the next sync as the viewer's own comments (#88).

// convOf is the conversation's thread of change id, failing when there is none or more.
func (w *theirsFix) convOf(t *testing.T, id string) readmodel.Thread {
	t.Helper()
	ths, err := w.query.Threads(context.Background(), pubUser, id, ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	var conv []readmodel.Thread
	for _, th := range ths {
		if th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation) {
			conv = append(conv, th)
		}
	}
	if len(conv) != 1 {
		t.Fatalf("conversation threads = %d (threads %+v)", len(conv), ths)
	}
	return conv[0]
}

// convCountOf is the number of conversation threads of change id q lists.
func convCountOf(t *testing.T, q *Query, id string) int {
	t.Helper()
	ths, err := q.Threads(context.Background(), pubUser, id, ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, th := range ths {
		if th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation) {
			n++
		}
	}
	return n
}

// bodyDrafted drafts text as the review's body on change id's conversation, picked by the
// user.
func (w *theirsFix) bodyDrafted(t *testing.T, id, text string) {
	t.Helper()
	ctx := context.Background()
	conv := w.convOf(t, id)
	if _, err := w.review.DraftReply(ctx, pubUser, conv.ID, text); err != nil {
		t.Fatal(err)
	}
	if _, err := w.review.PickReply(ctx, pubUser, conv.ID, true); err != nil {
		t.Fatal(err)
	}
}

func TestReviewBodyWithoutConversation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		by    actor.Actor // who drafts the body
		event string
	}{
		{"agent drafts, approve", pubAgent, readmodel.ReviewApprove},
		{"user drafts, request changes", pubUser, readmodel.ReviewRequestChanges},
		{"user drafts, comment", pubUser, readmodel.ReviewComment},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			w := newTheirsFix(t)
			id := w.start(t)
			conv := w.convOf(t, id)
			if len(conv.Comments) != 0 {
				t.Fatalf("comments = %+v", conv.Comments)
			}
			// The empty conversation is not counted among the list's GitHub threads.
			if ov, err := w.query.Overview(ctx, pubUser, id); err != nil {
				t.Fatal(err)
			} else if ov.GH == nil || ov.GH.Threads != 0 {
				t.Errorf("github threads = %+v", ov.GH)
			}
			// Synced again: still one.
			w.syncTheirs(t, id)
			conv = w.convOf(t, id)
			if _, err := w.review.DraftReply(ctx, tc.by, conv.ID, "全体として良いと思います"); err != nil {
				t.Fatalf("draft the body: %v", err)
			}
			pv := w.prepareReview(t, id)
			if pv.Body == nil || !pv.Body.CanSend || pv.Body.ThreadID != conv.ID || len(pv.Lines) != 0 {
				t.Fatalf("body = %+v, lines = %+v", pv.Body, pv.Lines)
			}
			pv.Body.Selected = true
			pv.Event = tc.event
			if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
				t.Fatalf("approve: %v", err)
			}
			if res := w.send(t); len(res.Reviewed) != 1 {
				t.Fatalf("send = %+v (%+v)", res, w.reviewOps(t, id))
			}
			ws := w.hub.reviewWrites()
			if len(ws) != 1 || ws[0].op != "SubmitReview" {
				t.Fatalf("writes = %s", w.hub.opsOf())
			}
			if got := ws[0]; got.event != tc.event || len(got.lines) != 0 || !strings.Contains(got.body, "全体として良いと思います") {
				t.Errorf("review = %+v", got)
			}
		})
	}
}

// With neither a body nor a line comment, a comment and a request for changes are refused
// here (GitHub refuses them as UNPROCESSABLE); an approval alone goes.
func TestReviewEmptyRefusedWithoutConversation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, ev := range []string{readmodel.ReviewComment, readmodel.ReviewRequestChanges} {
		w := newTheirsFix(t)
		id := w.start(t)
		pv := w.prepareReview(t, id)
		pv.Event = ev
		if _, err := w.publish.ApproveReview(ctx, pubUser, pv); !errors.Is(err, outbox.ErrReviewEmpty) {
			t.Errorf("%s: approve = %v, want ErrReviewEmpty", ev, err)
		}
		if n := len(w.hub.reviewWrites()); n != 0 {
			t.Errorf("%s: %d writes", ev, n)
		}
	}
	w := newTheirsFix(t)
	id := w.start(t)
	pv := w.prepareReview(t, id)
	pv.Event = readmodel.ReviewApprove
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	w.send(t)
	if ws := w.hub.reviewWrites(); len(ws) != 1 || ws[0].op != "SubmitReview" || ws[0].event != "APPROVE" {
		t.Errorf("writes = %+v", ws)
	}
}

// Many syncs (also from another process, the MCP server's) make one conversation thread
// only.
func TestAttackEmptyConversationOnce(t *testing.T) {
	t.Parallel()
	w := newTheirsFix(t)
	id := w.start(t)
	links := fakeLinks{}
	mcp := NewSync(testStore{w.st}, w.hgit, w.clock, hubReader{h: w.hub}, links).WithAgentCounter(&fakeAgents{left: 100}).
		WithTheirs(w.hgit, hubReader{h: w.hub}, links, w.lock)
	for i := 0; i < 4; i++ {
		w.syncTheirs(t, id)
		w.clock.add(2 * time.Second)
		if _, err := mcp.SyncPR(context.Background(), actor.AgentMCP("claude"), id, SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	if n := convCountOf(t, w.query, id); n != 1 {
		t.Fatalf("conversation threads = %d", n)
	}
}

// On the viewer's own pull request an empty conversation makes no thread, as before.
func TestAttackEmptyConversationOursNone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.published(t)
	head := f.git.oid("feat/x")
	f.hub.edit(1, func(p *hubPR) { p.headOID = head })
	for i := 0; i < 2; i++ {
		f.clock.add(2 * time.Second)
		if _, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	if n := convCountOf(t, f.query, f.change); n != 0 {
		t.Fatalf("conversation threads on our own pull request = %d", n)
	}
	ths, err := f.query.Threads(ctx, actor.AgentMCP("claude"), f.change, ThreadFilter{State: "all"})
	if err != nil || len(ths) != 0 {
		t.Fatalf("agent's threads = %+v, %v", ths, err)
	}
}

// The empty thread does not count as work for anyone (the status's totals: wire's
// TestAttackEmptyConversationCounts).
func TestAttackEmptyConversationCounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	ov, err := w.query.Overview(ctx, pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	if ov.Unresolved != 0 || ov.NeedsAgent != 0 {
		t.Errorf("counts = %d unresolved, %d needs agent", ov.Unresolved, ov.NeedsAgent)
	}
	if ov.GH != nil && (ov.GH.Awaiting != 0 || ov.GH.New != 0) {
		t.Errorf("board = %+v", ov.GH)
	}
	if ov.PR != nil && ov.PR.NotHanded != 0 {
		t.Errorf("pr = %+v", ov.PR)
	}
	// With the filter of what is open and not for the agent, the thread is still one
	// (the user's body goes on it), and the agent's own list shows it too.
	for _, a := range []actor.Actor{pubUser, actor.AgentMCP("claude"), actor.AgentCLI} {
		ths, err := w.query.Threads(ctx, a, id, ThreadFilter{State: "open"})
		if err != nil {
			t.Fatal(err)
		}
		if len(ths) != 1 {
			t.Errorf("%s sees %d threads", a, len(ths))
		}
	}
}

// A body sent, then synced: GitHub's review body lands in the same single conversation
// thread, however many times it is synced.
func TestAttackEmptyConversationAfterSend(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	w.bodyDrafted(t, id, "送った本文")
	pv := w.prepareReview(t, id)
	pv.Event = readmodel.ReviewRequestChanges
	if pv.Body == nil || !pv.Body.Selected {
		t.Fatalf("body = %+v", pv.Body)
	}
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	if len(w.hub.reviewWrites()) != 1 {
		t.Fatalf("writes = %s", w.hub.opsOf())
	}
	for i := 0; i < 2; i++ {
		w.syncTheirs(t, id)
	}
	conv := w.convOf(t, id)
	found := false
	for _, cm := range conv.Comments {
		if strings.Contains(string(cm.Body), "送った本文") && !cm.Draft {
			found = true
		}
	}
	if !found {
		t.Errorf("GitHub's review body is not in the conversation: %+v", conv.Comments)
	}
}

// #37 stays: an existing pending review takes no body (also on an empty conversation); with
// none, the body goes with the make.
func TestAttackEmptyConversationPending(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	w.bodyDrafted(t, id, "本文です")
	w.hub.setPending(2, &hubPending{id: "PRR_e", commit: w.head})
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Body.Selected = true
	if !pv.BodyBlocked() {
		t.Fatalf("not blocked: %+v", pv.PendingReview)
	}
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); !errors.Is(err, ErrPendingNoBody) {
		t.Fatalf("approve = %v", err)
	}
	w.send(t)
	if n := len(w.hub.writesOf()); n != 0 {
		t.Errorf("writes = %s", w.hub.opsOf())
	}

	w2 := newTheirsFix(t)
	id2 := w2.start(t)
	w2.bodyDrafted(t, id2, "本文です")
	pv = w2.prepareReview(t, id2)
	pv.SendMode = readmodel.SendPending
	if pv.BodyBlocked() || pv.Body == nil || !pv.Body.Selected {
		t.Fatalf("body = %+v", pv.Body)
	}
	if _, err := w2.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	w2.send(t)
	if pr := w2.hub.pendingOf(2); pr == nil || !strings.Contains(pr.body, "本文です") {
		t.Fatalf("pending = %+v (writes %s)", pr, w2.hub.opsOf())
	}
}

// board is the pull request's side of change id's overview.
func (w *theirsFix) board(t *testing.T, id string) *readmodel.GHBoard {
	t.Helper()
	ov, err := w.query.Overview(context.Background(), pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	if ov.GH == nil {
		t.Fatal("no pull request side")
	}
	return ov.GH
}

// seenAll marks every GitHub thread of change id seen.
func (w *theirsFix) seenAll(t *testing.T, id string) {
	t.Helper()
	ths, err := w.query.Threads(context.Background(), pubUser, id, ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if !th.IsGitHub() {
			continue
		}
		if err := w.sync.MarkSeen(context.Background(), pubUser, th.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// #88: the review the user sent (its body and its line comments) comes back on the next
// sync as the viewer's own comments; they are not counted as new. Another person's comment
// still is.
func TestOwnReviewNotNewAfterSync(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	conv := w.convOf(t, id)
	if _, err := w.review.DraftReply(ctx, pubUser, conv.ID, "全体として良いと思います"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	if pv.Body == nil || len(pv.Lines) != 1 {
		t.Fatalf("body = %+v, lines = %+v", pv.Body, pv.Lines)
	}
	pv.Body.Selected, pv.Lines[0].Selected = true, true
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if res := w.send(t); len(res.Reviewed) != 1 {
		t.Fatalf("send = %+v (%+v)", res, w.reviewOps(t, id))
	}
	w.clock.add(2 * time.Second)
	res, err := w.sync.SyncPR(ctx, pubUser, id, SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	// The viewer's own comments are no news to tell (#90); that they were read is told
	// by the thread below.
	if res.NewComments != 0 {
		t.Fatalf("own review counted in the sync's new comments: %+v", res)
	}
	if b := w.board(t, id); b.New != 0 || b.NewComments != 0 {
		t.Fatalf("own review counted as new: %+v", b)
	}
	view := w.convOf(t, id)
	if len(view.Comments) == 0 {
		t.Fatal("the review body did not come in")
	}
	for _, c := range view.Comments {
		if c.New {
			t.Errorf("own comment new: %+v", c)
		}
	}

	// The viewer's own line comment edited on GitHub is new again: the editor may be
	// another with write access.
	edit := func(i int, body string) {
		at := w.clock.Now()
		w.hub.edit(2, func(p *hubPR) {
			c := &p.threads[len(p.threads)-1].comments[i]
			c.body, c.edited = body, at
		})
		w.syncTheirs(t, id)
	}
	edit(0, "名前が分かりにくい (直した)")
	if b := w.board(t, id); b.New != 1 || b.NewComments != 1 {
		t.Fatalf("own edited comment not new: %+v", b)
	}
	w.seenAll(t, id)

	// Another person's reply on the line thread is new, as before.
	at := w.clock.Now()
	w.hub.edit(2, func(p *hubPR) {
		th := p.threads[len(p.threads)-1]
		th.comments = append(th.comments, hubComment{id: "PRRC_other", url: "https://github.com/octo/hello/pull/2#discussion_r9",
			body: "直します", login: "octocat", userID: "U_octocat", association: "CONTRIBUTOR", at: at})
	})
	w.syncTheirs(t, id)
	if b := w.board(t, id); b.New != 1 || b.NewComments != 1 {
		t.Fatalf("another's comment not counted: %+v", b)
	}
	// Read, then edited by its author: new again.
	w.seenAll(t, id)
	if b := w.board(t, id); b.New != 0 {
		t.Fatalf("after seen: %+v", b)
	}
	edit(1, "直しました")
	if b := w.board(t, id); b.New != 1 || b.NewComments != 1 {
		t.Fatalf("another's edited comment not counted: %+v", b)
	}
}
