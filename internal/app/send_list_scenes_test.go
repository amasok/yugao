package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The list before the pull request is made, and of another person's (openspec/changes/archive/2026-12-26-send-all
// design.md 2.2・3.3 章), on the hub's fake GitHub and the real store.

func (f *sendFix) listOf(t *testing.T, id string) readmodel.SendList {
	t.Helper()
	g := *f.pubFix
	g.change = id
	return (&sendFix{pubFix: &g}).sendList(t)
}

// seeAll records everything of change id's list as seen, and reads it again.
func (f *sendFix) seeAll(t *testing.T, id string) readmodel.SendList {
	t.Helper()
	g := *f.pubFix
	g.change = id
	s := &sendFix{pubFix: &g}
	for _, r := range s.sendList(t).Rows {
		s.sawRow(t, r)
		if r.Verdict != "" {
			if err := g.review.MarkSendSeen(context.Background(), pubUser, id, review.SendVerdict, r.Verdict); err != nil {
				t.Fatalf("seen the proposal: %v", err)
			}
		}
	}
	return s.sendList(t)
}

func (f *sendFix) overviewCount(t *testing.T, id string) readmodel.SendCount {
	t.Helper()
	ov, err := f.query.Overview(context.Background(), pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	return ov.ToSend
}

// Before the pull request: the push, the pull request and the requests. The first two are out
// till they were seen, go together, and one y makes the pull request and asks.
func TestSendListBeforeThePR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.git.setRuns()
	f.hub.knows("octocat", "hubot")
	f.withReviewers("hubot")
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	l := f.sendList(t)
	if got := listRows(l); got != "push? publish? requestx request" {
		t.Fatalf("rows = %s (why %v)", got, l.Why)
	}
	if l.Publish == nil || l.Number != 0 || l.Viewer == "" || l.Head != "feat/x" || l.Base != "main" {
		t.Errorf("list = %+v", l)
	}
	if r := l.Rows[2]; r.Name != "octocat" || !r.Agent || l.Goes(r) {
		t.Errorf("the advised request = %+v, counted %v", r, l.Goes(r))
	}
	if r := l.Rows[3]; !r.Offer || r.Agent {
		t.Errorf("the settings' = %+v", r)
	}
	if n := f.overviewCount(t, f.change); n.Rows != 3 || n.Unseen != 1 {
		t.Errorf("count = %+v", n)
	}
	f.sawRow(t, l.Rows[0])
	if got := listRows(f.sendList(t)); got != "push publish? requestx request" {
		t.Errorf("the push alone seen = %s", got)
	}
	l = f.seeAll(t, f.change)
	if got := listRows(l); got != "pushx publishx requestx request" || !l.Goes(l.Rows[2]) {
		t.Fatalf("seen = %s", got)
	}
	if n := f.overviewCount(t, f.change); n.Unseen != 0 {
		t.Errorf("count once seen = %+v", n)
	}
	ops, err := f.publish.ApproveAll(ctx, pubUser, screensOf(l))
	if err != nil || len(ops) != 3 || ops[2].Kind != outbox.KindRequest || len(ops[2].Request.Users) != 1 || ops[2].Request.Users[0].Login != "octocat" {
		t.Fatalf("one y = %+v, %v", ops, err)
	}
	f.send(t)
	if f.creates() != 1 || f.changeState(t).State != review.StatePublished {
		t.Errorf("made %d, %s", f.creates(), f.changeState(t).State)
	}
}

// The push refused, both stay as they were approved, to approve again; given up, they are out.
func TestSendListPushRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.git.setRuns()
	if _, err := f.publish.ApproveAll(ctx, pubUser, screensOf(f.seeAll(t, f.change))); err != nil {
		t.Fatal(err)
	}
	if l := f.sendList(t); !l.Sending.Active || len(l.Sending.Ops) != 2 || l.Sending.Ops[1].Kind != readmodel.SendRowPublish {
		t.Errorf("while sending = %+v", l.Sending)
	}
	f.remote.on("Push", func(outbox.Op) (outbox.Report, bool) {
		return outbox.Report{Outcome: outbox.Refused, Message: "no"}, true
	})
	f.send(t)
	l := f.sendList(t)
	if got := listRows(l); got != "pushx(failed) publishx(held)" {
		t.Fatalf("refused = %s", got)
	}
	for _, r := range l.Rows {
		if _, err := f.publish.StopSending(ctx, pubUser, f.change, r.Op.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := listRows(f.sendList(t)); got != "push publish" {
		t.Errorf("given up = %s", got)
	}
}

// Pushed, and the pull request refused: nothing of it changed, so all of it stays seen and
// y approves it again.
func TestSendListCreateRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.git.setRuns()
	if _, err := f.publish.ApproveAll(ctx, pubUser, screensOf(f.seeAll(t, f.change))); err != nil {
		t.Fatal(err)
	}
	f.remote.on("Create", func(outbox.Op) (outbox.Report, bool) {
		return outbox.Report{Outcome: outbox.Refused, Message: "422"}, true
	})
	f.send(t)
	l := f.sendList(t)
	for _, k := range []readmodel.SendKind{readmodel.SendRowPush, readmodel.SendRowPublish} {
		if r := rowOf(t, l, k); !r.AllSeen() || !r.Picked {
			t.Errorf("%s: %+v (%s)", k, r, listRows(l))
		}
	}
	if _, err := f.publish.ApproveAll(ctx, pubUser, screensOf(l)); err != nil {
		t.Errorf("approved again = %v", err)
	}
}

// The push was seen over one base only: with another, and a commit the user was not shown,
// it is not seen, however the base was changed back meanwhile.
func TestPushSeenOverItsBaseOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.git.setRuns()
	f.git.setBranch("other", f.git.oid("feat/x"))
	f.git.commit("feat/x", "harmless")
	if _, err := f.review.Refresh(ctx, pubAgent, f.change); err != nil {
		t.Fatal(err)
	}
	base := func(to string) {
		t.Helper()
		if _, err := f.review.SetBase(ctx, pubAgent, f.change, to); err != nil {
			t.Fatal(err)
		}
	}
	base("other")
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	seen := review.SeenDigest(review.SeenPushItem(ov.Repo.String(), ov.Head.String(), ov.BaseOID, ov.HeadOID))
	if err := f.review.MarkSendSeen(ctx, pubUser, f.change, review.SendPush, seen); err != nil {
		t.Fatal(err)
	}
	base("main")
	l := f.sendList(t)
	if _, err := f.publish.PushDiff(ctx, pubUser, f.change, ov.BaseOID, ov.HeadOID); !errors.Is(err, ErrChanged) {
		t.Errorf("the diff of the other base = %v", err)
	}
	f.sawRow(t, rowOf(t, l, readmodel.SendRowPublish))
	l = f.sendList(t)
	if r := rowOf(t, l, readmodel.SendRowPush); r.Seen || r.Picked {
		t.Errorf("push = %+v", r)
	}
	for i := range l.Rows {
		l.Rows[i].Picked = l.Rows[i].Kind == readmodel.SendRowPush || l.Rows[i].Kind == readmodel.SendRowPublish
	}
	var ns *NotSeenError
	if _, err := f.publish.ApproveAll(ctx, pubUser, screensOf(l)); !errors.As(err, &ns) {
		t.Errorf("approved = %v", err)
	}
}

// Threads on the title or body are to be read: the pull request is out at first even seen.
func TestSendListPublishThreads(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.git.setRuns()
	f.about(t, review.PartTitle, 0, 0)
	l := f.seeAll(t, f.change)
	if r := rowOf(t, l, readmodel.SendRowPublish); r.Threads != 1 || r.Picked || !r.AllSeen() || rowOf(t, l, readmodel.SendRowPush).Picked {
		t.Errorf("rows = %s, %+v", listRows(l), r)
	}
}

// The diff read before the pull request is the pull request's own.
func TestPushDiffBeforeThePR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	pv := f.sendList(t).Publish
	f.hgit.setDiff(pv.HeadOID, anchor.File{Path: "new.go", Status: anchor.Modified})
	from := f.sendList(t).PushFrom
	d, err := f.publish.PushDiff(ctx, pubUser, f.change, from, pv.HeadOID)
	if err != nil || d.HeadOID != pv.HeadOID || d.BaseOID != f.git.oid("main") || len(d.Files) != 1 {
		t.Fatalf("diff = %+v, %v", d, err)
	}
	for _, x := range [][2]string{{from, from}, {"", pv.HeadOID}, {pv.HeadOID, pv.HeadOID}} {
		if _, err := f.publish.PushDiff(ctx, pubUser, f.change, x[0], x[1]); !errors.Is(err, ErrChanged) {
			t.Errorf("%v = %v", x, err)
		}
	}
}

// What keeps the pull request from being made is told in place of the rows; a closed change
// has no list.
func TestSendListWhyInPlaceOfRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	if _, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "ここ"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if l := f.sendList(t); l.Why == nil || len(l.Rows) != 0 || l.Publish != nil {
		t.Errorf("on the agent's turn = %s, %v", listRows(l), l.Why)
	}
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.publish.SendList(ctx, pubUser, f.change); !errors.Is(err, review.ErrChangeClosed) {
		t.Errorf("closed = %v", err)
	}
}

// Another person's: the review with its line, out till the line and the agent's kind were
// seen; one y submits one review.
func TestSendListTheirs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, line := drafted(t)
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, Reason: "why"})
	l := w.listOf(t, id)
	if got := listRows(l); got != "review? line?" {
		t.Fatalf("rows = %s (why %v)", got, l.Why)
	}
	if l.Number != 2 || l.Rows[0].Verdict == "" || l.Rows[1].Thread != line || l.Rows[1].Name != "b.go:1" || !l.Rows[1].Agent {
		t.Errorf("list = %+v", l.Rows)
	}
	if n := w.overviewCount(t, id); n.Rows != 2 || n.Unseen != 2 {
		t.Errorf("count = %+v", n)
	}
	l = w.seeAll(t, id)
	if got := listRows(l); got != "reviewx linex" {
		t.Fatalf("seen = %s", got)
	}
	if n := w.overviewCount(t, id); n.Rows != 2 || n.Unseen != 0 {
		t.Errorf("count once seen = %+v", n)
	}
	if _, err := w.publish.ApproveAll(ctx, pubUser, screensOf(l)); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 1 {
		t.Errorf("reviews made: %s", w.hub.opsOf())
	}
}

// Without the row of the review its line comments are out, and what is written stays a draft.
func TestSendListTheirsReviewOut(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	l := w.seeAll(t, id)
	if got := listRows(l); got != "reviewx linex" {
		t.Fatalf("rows = %s", got)
	}
	takeOut(&l, readmodel.SendRowReview)
	l.JoinReview()
	if r := rowOf(t, l, readmodel.SendRowLine); r.Picked || !r.NeedsReview {
		t.Errorf("the line without its review = %+v", r)
	}
	if s := l.Screens(); len(s) != 0 {
		t.Errorf("screens = %+v", s)
	}
}

// An APPROVE an agent proposes is picked only as the user's setting has it, and even then
// only once the proposal was seen.
func TestSendListApproveAsProposed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	if l := w.listOf(t, id); listRows(l) != "review" || !l.Rows[0].Offer || l.Rows[0].Picked {
		t.Errorf("with nothing to say = %+v", l.Rows)
	}
	w.propose(t, id, ProposeReviewInput{Event: review.EventApprove, Reason: "問題なし"})
	if l := w.seeAll(t, id); l.Review.Event != readmodel.ReviewComment || l.Rows[0].Picked {
		t.Errorf("without the setting = %s %+v", l.Review.Event, l.Rows)
	}
	w.publish.WithApproveProposal(func() (bool, string) { return true, "" })
	g := newTheirsFix(t)
	g.publish.WithApproveProposal(func() (bool, string) { return true, "" })
	gid := g.start(t)
	g.propose(t, gid, ProposeReviewInput{Event: review.EventApprove, Reason: "問題なし"})
	l := g.listOf(t, gid)
	if listRows(l) != "review?" || l.Review.Event != readmodel.ReviewApprove || l.Rows[0].Verdict == "" {
		t.Fatalf("with it = %s %+v", l.Review.Event, l.Rows)
	}
	forced := l
	forced.Rows = slices.Clone(l.Rows)
	forced.Rows[0].Picked = true
	if _, err := g.publish.ApproveAll(ctx, pubUser, screensOf(forced)); notSeen(t, err) != "verdict" {
		t.Errorf("not seen = %v", err)
	}
	l = g.seeAll(t, gid)
	if listRows(l) != "reviewx" {
		t.Fatalf("seen = %s", listRows(l))
	}
	if _, err := g.publish.ApproveAll(ctx, pubUser, screensOf(l)); err != nil {
		t.Error(err)
	}
}

// The reply to the viewer's thread and its resolve go without a review.
func TestSendListTheirsReplies(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newThreadsFix(t)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.review.DraftReply(ctx, pubUser, mine.ID, "確認しました"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.review.SetResolveOnSend(ctx, pubUser, mine.ID, true); err != nil {
		t.Fatal(err)
	}
	l := w.listOf(t, w.id)
	if got := listRows(l); got != "review replyx" {
		t.Fatalf("rows = %s", got)
	}
	if n := w.overviewCount(t, w.id); n.Rows != 1 || n.Unseen != 0 {
		t.Errorf("count = %+v", n)
	}
	ops, err := w.publish.ApproveAll(ctx, pubUser, screensOf(l))
	if err != nil || len(ops) != 2 || ops[0].Kind != outbox.KindReply || ops[1].Kind != outbox.KindResolve {
		t.Fatalf("ops = %+v, %v", ops, err)
	}
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 0 {
		t.Errorf("a review was made: %s", w.hub.opsOf())
	}
}
