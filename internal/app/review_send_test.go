package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Sending the review of another person's pull request (openspec/changes/archive/2026-12-06-review-others
// design-review.md, tasks 3.1〜3.9) on the ports' fakes: the agent drafts line comments,
// only the user picks the kind and approves, and GitHub gets it once.

// theirsFix is a sendFix with pull request #2 of octocat's on the hub: its head (a commit
// on main, kept at the branch "pr2" of the fake git) adds b.go.
type theirsFix struct {
	*sendFix
	head string
}

func newTheirsFix(t *testing.T, files ...anchor.File) *theirsFix {
	t.Helper()
	f := newSendFix(t)
	base := f.git.oid("main")
	f.git.setBranch("pr2", base)
	w := &theirsFix{sendFix: f, head: f.git.commit("pr2", "Fix parser")}
	if len(files) == 0 {
		files = []anchor.File{addedFile("b.go", 1)}
	}
	f.hgit.setDiff(w.head, files...)
	f.hub.add(&hubPR{number: 2, head: "fix", base: "main", headOID: w.head, baseOID: base, theirs: true,
		author: review.PRAuthor{Login: "octocat"}, headRepo: "octocat/hello", title: "Fix parser", body: "直しました <!-- 秘密 -->"})
	return w
}

// push is the author pushing a commit whose diff is files: GitHub's head moves to it.
func (w *theirsFix) push(files ...anchor.File) string {
	w.head = w.git.commit("pr2", "More")
	w.hgit.setDiff(w.head, files...)
	head := w.head
	w.hub.edit(2, func(p *hubPR) { p.headOID = head })
	return head
}

func (w *theirsFix) start(t *testing.T) string {
	t.Helper()
	c, _, err := w.sync.StartTheirs(context.Background(), pubUser, "", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	return string(c.ID)
}

// give gives the change to the agent with a whole comment of the user's.
func (w *theirsFix) give(t *testing.T, id string) {
	t.Helper()
	ctx := context.Background()
	if _, err := w.review.AddComment(ctx, pubUser, CommentInput{Change: id, Body: "読んで"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.review.HandOff(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
}

// drafted is newTheirsFix with the change started, handed to the agent, a line comment
// drafted by the agent on b.go:1 and the turn given back.
func drafted(t *testing.T) (*theirsFix, string, string) {
	t.Helper()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	w.give(t, id)
	th, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "名前が分かりにくい"})
	if err != nil {
		t.Fatalf("draft at: %v", err)
	}
	if _, _, err := w.review.RequestReview(ctx, pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	return w, id, string(th.ID)
}

func (w *theirsFix) prepareReview(t *testing.T, id string) readmodel.ReviewPreview {
	t.Helper()
	pv, err := w.publish.PrepareReview(context.Background(), pubUser, id, false)
	if err != nil {
		t.Fatalf("prepare review: %v", err)
	}
	return pv
}

// approveLine approves the review with the first line picked, in mode.
func (w *theirsFix) approveLine(t *testing.T, id, mode string) {
	t.Helper()
	pv := w.prepareReview(t, id)
	if mode != "" {
		pv.SendMode = mode
	}
	pv.Lines[0].Selected = true
	if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
}

func (w *theirsFix) reviewOps(t *testing.T, id string) []readmodel.PublishOp {
	t.Helper()
	ov, err := w.query.Overview(context.Background(), pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	return ov.Outbox
}

// opIn reports whether an operation of the change is of kind (any, if "") and in one of
// states.
func (w *theirsFix) opIn(t *testing.T, id, kind string, states ...string) bool {
	t.Helper()
	for _, o := range w.reviewOps(t, id) {
		if (kind == "" || o.Kind == kind) && contains(states, o.State) {
			return true
		}
	}
	return false
}

// The agent's line draft goes as one submitted review of the kind the user picked, on the
// head, with the marker; a second send sends nothing more.
func TestReviewSubmittedOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread := drafted(t)
	pv := w.prepareReview(t, id)
	if len(pv.Lines) != 1 || !pv.Lines[0].CanSend || pv.Lines[0].Path != "b.go" || pv.Lines[0].Line != 1 {
		t.Fatalf("lines = %+v", pv.Lines)
	}
	if pv.Event != readmodel.ReviewComment {
		t.Errorf("event at first = %q", pv.Event)
	}
	pv.Lines[0].Selected = true
	pv.Event = readmodel.ReviewRequestChanges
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
	got := ws[0]
	if got.event != "REQUEST_CHANGES" || got.commit != w.head || len(got.lines) != 1 {
		t.Fatalf("review = %+v", got)
	}
	if l := got.lines[0]; l.path != "b.go" || l.line != 1 || !strings.Contains(l.body, "名前が分かりにくい") ||
		!strings.Contains(l.body, "<!-- yugao:op=") {
		t.Errorf("line = %+v", l)
	}
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 1 {
		t.Errorf("sent %d times", n)
	}
	view, err := w.query.Thread(ctx, pubUser, thread)
	if err != nil {
		t.Fatal(err)
	}
	if view.ReplyDraft != nil && view.ReplyDraft.State == "draft" {
		t.Errorf("the draft is still a draft: %+v", view.ReplyDraft)
	}
}

// The answer of the submit lost: the next send finds the review by its marker and does not
// submit again.
func TestReviewLostAnswerNotSentAgain(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, "")
	w.hub.cutAfter("SubmitReview", 1)
	w.send(t)
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 1 {
		t.Fatalf("submitted %d times (%+v)", n, w.reviewOps(t, id))
	}
	if !w.opIn(t, id, string(outbox.KindSubmitReview), "done") {
		t.Errorf("ops = %+v", w.reviewOps(t, id))
	}
}

// Stacked on a pending review: one is made on the head and the line comment added to it;
// nothing is submitted.
func TestReviewStackedOnPending(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, readmodel.SendPending)
	res := w.send(t)
	if len(res.Reviewed) != 1 || !res.Stacked {
		t.Fatalf("send = %+v (%+v)", res, w.reviewOps(t, id))
	}
	if got := w.hub.opsOf("SubmitReview", "AddReviewThread"); got != "AddReviewThread" {
		t.Fatalf("review writes = %s", got)
	}
	if n := w.hub.wrote("AddPendingReview"); n != 1 {
		t.Errorf("pending reviews made: %d", n)
	}
	if p := w.hub.pendingOf(2); p == nil || p.commit != w.head {
		t.Errorf("pending = %+v", p)
	}
}

// The author pushes after the approval: nothing is sent and the operation is held.
func TestReviewHeldWhenTheAuthorPushed(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, "")
	w.push(addedFile("b.go", 1))
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 0 {
		t.Fatalf("sent after the push: %s", w.hub.opsOf())
	}
	if !w.opIn(t, id, "", "held", "failed") {
		t.Errorf("ops = %+v", w.reviewOps(t, id))
	}
}

// The agent can neither open the screen nor approve, nor pick the kind; a comment review
// with nothing in it is refused.
func TestReviewOnlyTheUserApproves(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	for _, by := range []actor.Actor{pubAgent, actor.Actor("agent:mcp:x")} {
		if _, err := w.publish.PrepareReview(ctx, by, id, false); err == nil {
			t.Errorf("%s opened the screen", by)
		}
	}
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	pv.Event = readmodel.ReviewApprove
	if _, err := w.publish.ApproveReview(ctx, pubAgent, pv); err == nil {
		t.Error("an agent approved")
	}
	pv.Lines[0].Selected = false
	pv.Event = readmodel.ReviewComment
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); !errors.Is(err, outbox.ErrReviewEmpty) {
		t.Errorf("empty comment: %v", err)
	}
	w.send(t)
	if ws := w.hub.writesOf(); len(ws) != 0 {
		t.Errorf("sent: %s", w.hub.opsOf())
	}
}

// A line out of the diff is refused when drafted, and nothing is written.
func TestReviewDraftOutOfTheDiff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	w.give(t, id)
	if _, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 9, Body: "x"}); err == nil {
		t.Error("a line out of the diff was drafted")
	}
	if _, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "a.go", Line: 1, Body: "x"}); err == nil {
		t.Error("a file out of the diff was drafted")
	}
	if ws := w.hub.writesOf(); len(ws) != 0 {
		t.Errorf("written: %s", w.hub.opsOf())
	}
}

// A pending review of the viewer's made in the browser after the approval: the submit is
// held with why, not sent and not failed.
func TestReviewHeldWhenAPendingAppears(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, "")
	w.hub.edit(2, func(p *hubPR) { p.pending = &hubPending{id: "PRR_browser", commit: w.head} })
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 0 {
		t.Fatalf("sent: %s", w.hub.opsOf())
	}
	held := false
	for _, o := range w.reviewOps(t, id) {
		if o.State == "held" && strings.Contains(string(o.Message), "下書きのレビューがあります") {
			held = true
		}
	}
	if !held {
		t.Errorf("ops = %+v (want held: %s)", w.reviewOps(t, id), ErrPendingExists)
	}
}

// The same line comment twice in the selection is one comment on GitHub.
func TestAttackSameLineTwice(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	pv.Lines = append(pv.Lines, pv.Lines[0])
	_, err := w.publish.ApproveReview(context.Background(), pubUser, pv)
	w.send(t)
	for _, x := range w.hub.reviewWrites() {
		if len(x.lines) > 1 {
			t.Errorf("one draft sent %d times in a review (approve err: %v)", len(x.lines), err)
		}
	}
}
