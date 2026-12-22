package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The round trip after the pull request, attacked (issue #18) on the ports' fakes: who may
// write what, what the agent may see, the limits, the closing, and a store written from the
// sandbox.

func ptrBool(b bool) *bool { return &b }

// Neither CLI nor MCP agents make the user's choices, delete a reply, or close a change.
func TestAttackReplyAgentsCannotChoose(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, false)
	line := f.lineThread(t)
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "直しました"); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP, actor.AgentMCP("other")} {
		if _, err := f.review.PickReply(ctx, by, line.ID, true); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s picked: %v", by, err)
		}
		if _, err := f.review.PickReply(ctx, by, line.ID, false); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s unpicked: %v", by, err)
		}
		if err := deleteReplyNow(f.review, ctx, by, line.ID); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s deleted: %v", by, err)
		}
		if _, err := f.review.SetResolveOnSend(ctx, by, line.ID, true); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s chose resolve: %v", by, err)
		}
		for _, h := range []review.Hold{review.HoldHold, review.HoldGive, review.HoldAuto} {
			if _, err := f.review.SetHold(ctx, by, line.ID, h); !errors.Is(err, actor.ErrUserOnly) {
				t.Errorf("%s set hold %s: %v", by, h, err)
			}
		}
		if err := f.review.Close(ctx, by, f.change); err == nil {
			t.Errorf("%s closed a published change", by)
		}
	}
	got := f.thread(t, line.ID)
	if got.ReplyDraft == nil || got.ReplyDraft.Picked || got.GitHub.ResolveOnSend || got.GitHub.Hold != string(review.HoldAuto) {
		t.Fatalf("thread changed: %+v", got)
	}
	if c := f.changeState(t); c.State != review.StatePublished || f.closedBy(t) != "" {
		t.Errorf("change = %s by %q", c.State, f.closedBy(t))
	}
}

// Another agent writer name cannot replace the user's draft either, and the agent rewriting
// takes back both the pick and the resolve on sending.
func TestAttackReplyRewriteTakesChoicesBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, true)
	line := f.lineThread(t)
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "一つ目"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.SetResolveOnSend(ctx, pubUser, line.ID, true); err != nil {
		t.Fatal(err)
	}
	// The same body again changes nothing the user saw.
	if _, err := f.review.DraftReply(ctx, pubAgent, line.ID, "一つ目"); err != nil {
		t.Fatal(err)
	}
	if got := f.thread(t, line.ID); got.ReplyDraft == nil || !got.GitHub.ResolveOnSend {
		t.Errorf("the same body took the choices back: %+v", got.ReplyDraft)
	}
	if _, err := f.review.DraftReply(ctx, pubAgent, line.ID, "二つ目"); err != nil {
		t.Fatal(err)
	}
	got := f.thread(t, line.ID)
	if got.ReplyDraft == nil || got.ReplyDraft.Body != "二つ目" || got.ReplyDraft.Picked || got.GitHub.ResolveOnSend {
		t.Errorf("after the rewrite: %+v resolve=%v", got.ReplyDraft, got.GitHub.ResolveOnSend)
	}
	// Once the user picks (accepts) it, no agent rewrites it, even with the same body.
	if _, err := f.review.PickReply(ctx, pubUser, line.ID, true); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"二つ目", "三つ目"} {
		if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, body); !errors.Is(err, review.ErrAcceptedReply) {
			t.Errorf("rewrite %q of an accepted draft: %v", body, err)
		}
	}
	// Only one live draft for the thread, whoever writes.
	if n := f.countRows(t, `SELECT count(*) FROM gh_replies WHERE thread_id = ? AND state = 'draft'`, line.ID); n != 1 {
		t.Errorf("%d live drafts", n)
	}
}

// What the agent may reach: nothing before the hand-off, never a bot's or an outsider's
// thread (until the user gives it), and a thread it cannot see is not found.
func TestAttackReplyReach(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	f.addStranger(t)
	line := f.lineThread(t)
	stranger := f.threadBy(t, "stranger")
	bot := f.threadBy(t, "ci-bot")
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		for _, th := range []readmodel.Thread{line, stranger, bot} {
			if _, err := f.review.DraftReply(ctx, by, th.ID, "x"); !errors.Is(err, ErrThreadNotFound) {
				t.Errorf("%s before the hand-off, %s: %v", by, th.ID, err)
			}
			if _, err := f.query.Thread(ctx, by, th.ID); !errors.Is(err, ErrThreadNotFound) {
				t.Errorf("%s reads %s before the hand-off: %v", by, th.ID, err)
			}
		}
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		for _, th := range []readmodel.Thread{stranger, bot} {
			if _, err := f.review.DraftReply(ctx, by, th.ID, "x"); !errors.Is(err, ErrThreadNotFound) {
				t.Errorf("%s drafted on a thread not handed (%s): %v", by, th.ID, err)
			}
			if _, err := f.query.Thread(ctx, by, th.ID); !errors.Is(err, ErrThreadNotFound) {
				t.Errorf("%s reads a thread not handed (%s): %v", by, th.ID, err)
			}
		}
	}
	for _, th := range f.agentThreads(t, pubMCP, ThreadFilter{State: "all"}) {
		if th.ID == stranger.ID || th.ID == bot.ID {
			t.Errorf("listed: %+v", th)
		}
	}
	// give: the next hand-off hands the outsider's thread.
	if _, _, err := f.review.RequestReview(ctx, pubAgent, "", f.change, "見てください"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.SetHold(ctx, pubUser, stranger.ID, review.HoldGive); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, stranger.ID, "対応します"); err != nil {
		t.Errorf("given thread: %v", err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, bot.ID, "x"); !errors.Is(err, ErrThreadNotFound) {
		t.Errorf("the bot's thread became reachable: %v", err)
	}
}

// A hold chosen for a thread that was handed keeps new comments from it.
func TestAttackReplyHoldAfterHandOff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, false)
	line := f.lineThread(t)
	if _, err := f.review.SetHold(ctx, pubUser, line.ID, review.HoldHold); err != nil {
		t.Fatal(err)
	}
	for _, th := range f.agentThreads(t, pubAgent, ThreadFilter{State: "all", NeedsAgent: ptrBool(true)}) {
		if th.ID == line.ID {
			t.Errorf("held thread still needs the agent")
		}
	}
	if _, err := f.review.SetHold(ctx, pubUser, line.ID, review.Hold("bogus")); err == nil {
		t.Error("a hold of 'bogus'")
	}
	if _, err := f.review.SetHold(ctx, pubUser, "th_nothere", review.HoldHold); err == nil {
		t.Error("unknown thread")
	}
}

// A local thread takes no reply draft and no GitHub choices.
func TestAttackReplyLocalThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "ローカル", Path: "a.go", Side: "RIGHT", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubUser, string(th.ID), "x"); err == nil {
		t.Error("a reply draft on a local thread")
	}
	if _, err := f.review.SetHold(ctx, pubUser, string(th.ID), review.HoldHold); err == nil {
		t.Error("hold on a local thread")
	}
	if _, err := f.review.SetResolveOnSend(ctx, pubUser, string(th.ID), true); err == nil {
		t.Error("resolve on sending on a local thread")
	}
}

// The limits of a reply's body.
func TestAttackReplyBodyLimits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, false)
	line := f.lineThread(t)
	max := strings.Repeat("a", review.MaxReplyBytes)
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, max); err != nil {
		t.Errorf("exactly the most: %v", err)
	}
	// Multi-byte: the limit is in bytes.
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, strings.Repeat("あ", review.MaxReplyBytes/3+1)); !errors.Is(err, review.ErrReplyTooLong) {
		t.Errorf("too many bytes of 3: %v", err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, max+"a"); !errors.Is(err, review.ErrReplyTooLong) {
		t.Errorf("one over: %v", err)
	}
	for name, body := range map[string]string{
		"empty": "", "spaces": "   ", "tabs and newlines": "\t\n\r\n", "ideographic space": "　　",
	} {
		if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, body); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	for name, body := range map[string]string{
		"lone continuation": "a\x80b", "truncated": "あ"[:2], "overlong": "\xc0\xaf", "surrogate": "\xed\xa0\x80",
	} {
		if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, body); !errors.Is(err, review.ErrNotUTF8) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Control characters and direction marks are kept as typed (the body is sent as the
	// writer meant) but never shown raw.
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "ok\x1b]52;c;aGk=\x07 ‮gnp.exe\x00end"); err == nil {
		got := f.thread(t, line.ID)
		if got.ReplyDraft == nil {
			t.Fatalf("%+v", got)
		}
		if strings.ContainsAny(string(got.ReplyDraft.Body), "\x1b\x07\x00‮") {
			t.Errorf("raw control characters shown: %q", got.ReplyDraft.Body)
		}
	}
}

// After the pull request is closed, no local round trip goes on; GitHub's state is the last
// sync's.
func TestAttackReplyClosedPullRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, false)
	line := f.lineThread(t)
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "直しました"); err != nil {
		t.Fatal(err)
	}
	f.hub.setState(1, review.PRMerged)
	f.syncPR(t)
	// Merged: the sync closed the change, so even less goes on.
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "もう一度"); err == nil {
		t.Error("a draft after the merge")
	}
	if _, err := f.review.PickReply(ctx, pubUser, line.ID, true); err == nil {
		t.Error("a pick after the merge")
	}
	if _, err := f.review.Reply(ctx, pubUser, line.ID, "x"); err == nil {
		t.Error("a local reply after the merge")
	}
	if _, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "x"}); err == nil {
		t.Error("a comment after the merge")
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err == nil {
		t.Error("a hand-off after the merge")
	}
	if _, _, err := f.review.RequestReview(ctx, pubAgent, "", f.change, "x"); err == nil {
		t.Error("a request after the merge")
	}
	if err := f.review.Close(ctx, pubUser, f.change); err == nil {
		t.Error("closed twice")
	}
	if got := f.closedBy(t); got != review.ClosedByGitHub {
		t.Errorf("the merge closer was overwritten: %q", got)
	}
}

// A published change whose pull request is CLOSED (not merged) stays published until the
// user closes it; in between nothing local goes on.
func TestAttackReplyPRClosedStillPublished(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, false)
	line := f.lineThread(t)
	f.hub.setState(1, review.PRClosed)
	f.syncPR(t)
	if c := f.changeState(t); c.State != review.StatePublished {
		t.Fatalf("the sync closed the change (%s)", c.State)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "x"); !errors.Is(err, review.ErrPRNotOpen) {
		t.Errorf("draft on a closed pull request: %v", err)
	}
	if _, _, err := f.review.RequestReview(ctx, pubAgent, "", f.change, "x"); !errors.Is(err, review.ErrPRNotOpen) {
		t.Errorf("request: %v", err)
	}
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if got := f.closedBy(t); got != string(pubUser) {
		t.Errorf("closed by %q", got)
	}
}

// Before any sync the state of the pull request is unknown and is taken as open; with the
// link signature gone from the store the link cannot be trusted, and the user may close.
func TestAttackReplyCloseNeedsEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.published(t)
	if err := f.review.Close(ctx, pubUser, f.change); !errors.Is(err, review.ErrPROpen) {
		t.Fatalf("close before the first sync: %v", err)
	}
	// The sandbox clears the signature: the link is not trusted, so the user may close it.
	f.exec(t, `UPDATE changes SET pr_link_sig = 'zz' WHERE id = '`+f.change+`'`)
	f.reopen(t)
	if err := f.review.Close(ctx, pubAgent, f.change); err == nil {
		t.Fatal("an agent closed it")
	}
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatalf("close with a bad link: %v", err)
	}
	if got := f.closedBy(t); got != string(pubUser) {
		t.Errorf("closed by %q", got)
	}
}

// wait and the branch's name.
func TestAttackReplyBranchName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	for _, ref := range []string{"nope/x", "feat/", "chg_01J00000000000000000000000", "feat/x "} {
		if _, err := f.query.Summary(ctx, pubAgent, ref); err == nil {
			t.Errorf("%q found a change", ref)
		}
	}
	if sum, err := f.query.Summary(ctx, pubAgent, "feat/x"); err != nil || sum.ID != f.change {
		t.Errorf("by branch: %+v %v", sum, err)
	}
	f.hub.setState(1, review.PRMerged)
	f.syncPR(t)
	// A closed change is no longer found by its branch's name (its id still finds it).
	if _, err := f.query.Summary(ctx, pubAgent, "feat/x"); err == nil {
		t.Error("a closed change found by the branch's name")
	}
	res, err := f.query.Wait(ctx, pubAgent, f.change, time.Second, WaitOptions{AfterPublish: true})
	if err != nil || res.Status != readmodel.WaitClosed || res.ClosedBy != review.ClosedByGitHub {
		t.Errorf("wait after the merge: %+v %v", res, err)
	}
}

// The store written from the sandbox: a forged writer or choice does not widen what the
// agent reaches, and what is shown is cleaned.
func TestAttackReplyForgedRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, false)
	line := f.lineThread(t)
	db := f.db(t)
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	// A second live draft on a thread is refused by the table.
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "本物"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at)
  VALUES ('rp_01J00000000000000000009999', ?, ?, 'x', 'user:tui', 1, 'draft', ?, ?)`, f.change, line.ID, now, now); err == nil {
		t.Error("two live drafts")
	}
	for _, q := range []string{
		`UPDATE threads SET hold = 'GIVE'`, `UPDATE threads SET hold = ''`, `UPDATE gh_replies SET state = 'sent'`,
		`UPDATE gh_replies SET body = NULL`,
	} {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("%s accepted", q)
		}
	}
	// A body with escapes, written straight in, is cleaned on the way out.
	if _, err := db.Exec(`UPDATE gh_replies SET body = ?`, "ok\x1b]52;c;aGk=\x07‮!"); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	if got := f.thread(t, line.ID); got.ReplyDraft == nil || strings.ContainsAny(string(got.ReplyDraft.Body), "\x1b\x07‮") {
		t.Errorf("body shown: %+v", got.ReplyDraft)
	}
	// A draft marked as the user's from outside is the user's as far as the agent goes: it
	// cannot be replaced (the safe side).
	if _, err := db.Exec(`UPDATE gh_replies SET written_by = 'user:tui'`); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "上書き"); !errors.Is(err, review.ErrUserReply) {
		t.Errorf("replaced a draft marked as the user's: %v", err)
	}
	if _, err := db.Exec(`UPDATE gh_replies SET picked = 1`); err != nil {
		t.Fatal(err)
	}
	// Whatever the rows say, the agent still does not reach the threads not handed.
	f.addStranger(t)
	stranger := f.threadBy(t, "stranger")
	if _, err := db.Exec(`UPDATE gh_replies SET thread_id = ? WHERE state = 'draft'`, stranger.ID); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	if _, err := f.review.DraftReply(ctx, pubMCP, stranger.ID, "x"); !errors.Is(err, ErrThreadNotFound) {
		t.Errorf("a reply row moved onto a thread not handed opened it: %v", err)
	}
}
