package wire

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The round trip after the pull request (openspec/changes/archive/2026-12-04-review-response design.md 4 章,
// tasks 2.1〜2.5): the user hands GitHub's review to the agent, the agent drafts replies,
// the user picks what to send.

func (f *pubFixture) lineThread(t *testing.T) readmodel.Thread {
	t.Helper()
	for _, th := range f.ghThreads(t) {
		if th.GitHub.Subject == string(review.SubjectLine) {
			return th
		}
	}
	t.Fatal("no line thread")
	return readmodel.Thread{}
}

func (f *pubFixture) agentThreads(t *testing.T, by actor.Actor, filter app.ThreadFilter) []readmodel.Thread {
	t.Helper()
	ths, err := f.s.Query.Threads(ctx, by, f.change, filter)
	if err != nil {
		t.Fatal(err)
	}
	return ths
}

// viewerNote is the viewer's first comment of the thread viewerStarts makes.
const viewerNote = "ここは two のままにしています"

// viewerStarts makes the viewer (me) the one who started the line thread of reviewed: a
// note of the viewer's comes first, rev's answer after it. Only then may the user resolve
// the thread (design.md 5.3).
func (f *pubFixture) viewerStarts() {
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		mine := fakegithub.Comment{Author: "me", Association: "OWNER", Body: viewerNote,
			CreatedAt: r.Threads[0].Comments[0].CreatedAt.Add(-time.Minute)}
		r.Threads[0].Comments = append([]fakegithub.Comment{mine}, r.Threads[0].Comments...)
	})
}

// handed is a published change whose review was synced and handed to the agent.
func handedOff(t *testing.T) *pubFixture {
	t.Helper()
	return handOff(t, false)
}

// handedOffMine is handedOff with the line thread started by the viewer.
func handedOffMine(t *testing.T) *pubFixture {
	t.Helper()
	return handOff(t, true)
}

func handOff(t *testing.T, mine bool) *pubFixture {
	t.Helper()
	f := published(t)
	f.reviewed(t)
	if mine {
		f.viewerStarts()
	}
	f.sync(t)
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatalf("hand off: %v", err)
	}
	return f
}

// Nothing of GitHub's review reaches the agent before the hand-off; after it, the threads
// that wait for an answer do, and the agent drafts a reply the user picks.
func TestReplyRoundTrip(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	line := f.lineThread(t)
	if !line.NeedsAgent {
		t.Fatalf("the member's thread does not wait for the agent: %+v", line)
	}
	if _, err := f.s.Review.DraftReply(ctx, agent, line.ID, "直しました"); err == nil {
		t.Fatal("an agent drafted a reply on a thread it was not handed")
	}
	if ths := f.agentThreads(t, agent, app.ThreadFilter{State: "all", Origin: "github"}); len(ths) != 0 {
		t.Fatalf("agent sees %d GitHub threads before the hand-off", len(ths))
	}
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatalf("hand off a published change: %v", err)
	}
	ths := f.agentThreads(t, agent, app.ThreadFilter{State: "all", Origin: "github"})
	var seen *readmodel.Thread
	for i := range ths {
		if ths[i].ID == line.ID {
			seen = &ths[i]
		}
		// The bot's conversation is not handed.
		if ths[i].GitHub != nil && ths[i].GitHub.Subject == string(review.SubjectConversation) {
			for _, c := range ths[i].Comments {
				if c.Author == "github:ci-bot" {
					t.Errorf("the bot's comment was handed: %+v", c)
				}
			}
		}
	}
	if seen == nil || !seen.NeedsAgent || len(seen.Comments) == 0 || !seen.Comments[0].External {
		t.Fatalf("agent's view of the line thread = %+v", seen)
	}
	// The local threads only: none of GitHub's.
	for _, th := range f.agentThreads(t, agent, app.ThreadFilter{State: "all", Origin: "local"}) {
		if th.GitHub != nil {
			t.Errorf("origin local gave %s", th.ID)
		}
	}
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "2 にしました"); err != nil {
		t.Fatalf("draft reply: %v", err)
	}
	got, err := f.s.Query.Thread(ctx, user, line.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ReplyDraft == nil || got.ReplyDraft.Body != "2 にしました" || got.ReplyDraft.AuthorKind != "agent" ||
		got.ReplyDraft.Picked || got.State != "addressed" || got.NeedsAgent {
		t.Fatalf("after the draft: %+v (%+v)", got, got.ReplyDraft)
	}
	// Only the user picks it; the agent cannot.
	if _, err := f.s.Review.PickReply(ctx, agent, line.ID, true); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("agent picked: %v", err)
	}
	if _, err := f.s.Review.PickReply(ctx, user, line.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if ov.GH == nil || ov.GH.Picked != 1 {
		t.Errorf("board = %+v", ov.GH)
	}
	// The agent writing it again takes it out of what to send.
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "2 にしました (テストも)"); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Query.Thread(ctx, user, line.ID); got.ReplyDraft == nil || got.ReplyDraft.Picked {
		t.Errorf("rewritten draft still picked: %+v", got.ReplyDraft)
	}
}

// The user's reply draft is the user's: the agent cannot replace it, and the thread no
// longer waits for the agent.
func TestReplyUserDraftIsKept(t *testing.T) {
	t.Parallel()
	f := handedOff(t)
	line := f.lineThread(t)
	if _, err := f.s.Review.DraftReply(ctx, user, line.ID, "ユーザーの返信"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "上書き"); !errors.Is(err, review.ErrUserReply) {
		t.Fatalf("agent replaced the user's draft: %v", err)
	}
	got, err := f.s.Query.Thread(ctx, user, line.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ReplyDraft == nil || got.ReplyDraft.Body != "ユーザーの返信" || got.NeedsAgent {
		t.Errorf("thread = %+v (%+v)", got, got.ReplyDraft)
	}
	// The agent cannot delete it either.
	if err := f.s.Review.DeleteReply(ctx, agent, line.ID); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("agent deleted: %v", err)
	}
	if err := f.s.Review.DeleteReply(ctx, user, line.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Query.Thread(ctx, user, line.ID); got.ReplyDraft != nil || !got.NeedsAgent {
		t.Errorf("after delete: %+v", got)
	}
}

// What only the user chooses: resolving on sending and holding a thread back. Each takes
// the thread from the agent.
func TestReplyUserChoices(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.viewerStarts()
	f.sync(t)
	line := f.lineThread(t)
	for _, by := range []actor.Actor{agent, mcp} {
		if _, err := f.s.Review.SetResolveOnSend(ctx, by, line.ID, true); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s chose resolve: %v", by, err)
		}
		if _, err := f.s.Review.SetHold(ctx, by, line.ID, review.HoldHold); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s held: %v", by, err)
		}
	}
	if _, err := f.s.Review.SetHold(ctx, user, line.ID, review.HoldHold); err != nil {
		t.Fatal(err)
	}
	if got := f.lineThread(t); got.NeedsAgent || !got.GitHub.Held {
		t.Errorf("held thread = %+v", got)
	}
	// The held thread was the only one waiting: there is nothing to hand.
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err == nil {
		t.Fatal("a held thread was handed")
	}
	for _, th := range f.agentThreads(t, agent, app.ThreadFilter{State: "all"}) {
		if th.ID == line.ID {
			t.Errorf("the agent sees a held thread: %+v", th)
		}
	}
	if _, err := f.s.Review.SetHold(ctx, user, line.ID, review.HoldAuto); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.SetResolveOnSend(ctx, user, line.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := f.lineThread(t); got.NeedsAgent || !got.GitHub.ResolveOnSend {
		t.Errorf("resolve chosen = %+v", got)
	}
	// A GitHub thread is not resolved here: it is resolved on GitHub when sending.
	if _, err := f.s.Review.Resolve(ctx, user, line.ID); err == nil {
		t.Error("a GitHub thread was resolved locally")
	}
}

// A new comment from someone else puts a held thread back to auto.
func TestReplyNewCommentUnholds(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	line := f.lineThread(t)
	if _, err := f.s.Review.SetHold(ctx, user, line.ID, review.HoldHold); err != nil {
		t.Fatal(err)
	}
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads[0].Comments = append(r.Threads[0].Comments, fakegithub.Comment{Author: "rev", Association: "MEMBER",
			Body: "まだですか", CreatedAt: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)})
	})
	f.sync(t)
	if got := f.lineThread(t); got.GitHub.Hold != string(review.HoldAuto) || !got.NeedsAgent {
		t.Errorf("after a new comment: hold %q, needs agent %v", got.GitHub.Hold, got.NeedsAgent)
	}
}

// The comments that arrive after the hand-off stay hidden until the next one.
func TestReplyLaterCommentsHidden(t *testing.T) {
	t.Parallel()
	f := handedOff(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads[0].Comments = append(r.Threads[0].Comments, fakegithub.Comment{Author: "rev", Association: "MEMBER",
			Body: "追加の指摘", CreatedAt: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)})
	})
	f.sync(t)
	has := func() bool {
		for _, th := range f.agentThreads(t, agent, app.ThreadFilter{State: "all", Origin: "github"}) {
			for _, c := range th.Comments {
				if strings.Contains(c.Body, "追加の指摘") {
					return true
				}
			}
		}
		return false
	}
	if has() {
		t.Fatal("a comment after the hand-off reached the agent")
	}
	// The agent gives the change back; the user hands it again.
	if _, _, err := f.s.Review.RequestReview(ctx, agent, f.change, "見てください"); err != nil {
		t.Fatalf("request review on a published change: %v", err)
	}
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	if !has() {
		t.Error("the next hand-off did not show it")
	}
}

// A non-GitHub thread takes no reply draft; a body too long is refused.
func TestReplyRefusals(t *testing.T) {
	t.Parallel()
	f := handedOff(t)
	line := f.lineThread(t)
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, strings.Repeat("a", review.MaxReplyBytes+1)); !errors.Is(err, review.ErrReplyTooLong) {
		t.Errorf("too long: %v", err)
	}
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "  \n"); err == nil {
		t.Error("blank reply accepted")
	}
	if _, err := f.s.Review.DraftReply(ctx, mcp, "th_nothere", "x"); err == nil {
		t.Error("unknown thread accepted")
	}
}

// wait: a published change waits for the hand-off with after_publish, and ends at once
// without it; the change is found by its branch's name.
func TestReplyWaitAfterPublish(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	res, err := f.s.Query.Wait(ctx, agent, "feat/x", time.Second, app.WaitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != readmodel.WaitPublished {
		t.Errorf("without after_publish: %+v", res)
	}
	res, err = f.s.Query.Wait(ctx, agent, "feat/x", time.Second, app.WaitOptions{AfterPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != readmodel.WaitTimeout {
		t.Errorf("with after_publish, before the hand-off: %+v", res)
	}
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	res, err = f.s.Query.Wait(ctx, agent, "feat/x", time.Second, app.WaitOptions{AfterPublish: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != readmodel.WaitYourTurn || !strings.Contains(res.NextAction, "draft_reply") {
		t.Errorf("after the hand-off: %+v", res)
	}
}

// A merged pull request closes the change as GitHub's doing (closed_by), and the next
// action says so.
func TestReplyMergedClosedByGitHub(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.pulls.SetState(1, "MERGED")
	if res := f.sync(t); !res.Closed {
		t.Fatalf("sync = %+v", res)
	}
	sum, err := f.s.Query.Summary(ctx, agent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	next := readmodel.NextAction(review.State(sum.State), review.Turn(sum.Turn), sum.ClosedBy)
	if sum.State != "closed" || sum.ClosedBy != review.ClosedByGitHub || !strings.Contains(next, "merge") {
		t.Errorf("summary: state %s, closed by %q, next %q", sum.State, sum.ClosedBy, next)
	}
}

// A published change is closed by the user only when its pull request is no longer open
// (or its link is not to be trusted); the user's close is kept as the user's.
func TestReplyCloseRules(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	if err := f.s.Review.Close(ctx, user, f.change); err == nil {
		t.Fatal("closed with the pull request open")
	}
	f.pulls.SetState(1, "CLOSED")
	f.sync(t)
	if err := f.s.Review.Close(ctx, agent, f.change); err == nil {
		t.Fatal("an agent closed the change")
	}
	if err := f.s.Review.Close(ctx, user, f.change); err != nil {
		t.Fatalf("close after GitHub closed it: %v", err)
	}
	if c, err := f.s.Query.Summary(ctx, user, f.change); err != nil || c.State != "closed" || c.ClosedBy != string(user) {
		t.Errorf("change = %s by %q (%v)", c.State, c.ClosedBy, err)
	}
}
