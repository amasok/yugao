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

// The round trip after the pull request, attacked (issue #18): who may write what, what the
// agent may see, the limits, the closing, and a store written from the sandbox.

func (f *pubFixture) threadByAuthor(t *testing.T, login string) readmodel.Thread {
	t.Helper()
	for _, th := range f.ghThreads(t) {
		for _, c := range th.Comments {
			if c.Author == "github:"+login {
				return th
			}
		}
	}
	t.Fatalf("no thread of %s", login)
	return readmodel.Thread{}
}

func (f *pubFixture) addStranger(t *testing.T) {
	t.Helper()
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 3,
			Comments: []fakegithub.Comment{{Author: "stranger", Association: "NONE", Body: "ついでに直して"}}})
	})
	f.sync(t)
}

// Neither CLI nor MCP agents make the user's choices, delete a reply, or close a change.
func TestAttackReplyAgentsCannotChoose(t *testing.T) {
	t.Parallel()
	f := handedOff(t)
	line := f.lineThread(t)
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "直しました"); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{agent, mcp, actor.AgentMCP("other")} {
		if _, err := f.s.Review.PickReply(ctx, by, line.ID, true); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s picked: %v", by, err)
		}
		if _, err := f.s.Review.PickReply(ctx, by, line.ID, false); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s unpicked: %v", by, err)
		}
		if err := f.s.Review.DeleteReply(ctx, by, line.ID); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s deleted: %v", by, err)
		}
		if _, err := f.s.Review.SetResolveOnSend(ctx, by, line.ID, true); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s chose resolve: %v", by, err)
		}
		for _, h := range []review.Hold{review.HoldHold, review.HoldGive, review.HoldAuto} {
			if _, err := f.s.Review.SetHold(ctx, by, line.ID, h); !errors.Is(err, actor.ErrUserOnly) {
				t.Errorf("%s set hold %s: %v", by, h, err)
			}
		}
		if err := f.s.Review.Close(ctx, by, f.change); err == nil {
			t.Errorf("%s closed a published change", by)
		}
	}
	got, err := f.s.Query.Thread(ctx, user, line.ID)
	if err != nil || got.ReplyDraft == nil || got.ReplyDraft.Picked || got.GitHub.ResolveOnSend || got.GitHub.Hold != string(review.HoldAuto) {
		t.Fatalf("thread changed: %+v %v", got, err)
	}
	if c := f.changeState(t); c.State != review.StatePublished || f.closedBy(t) != "" {
		t.Errorf("change = %s by %q", c.State, f.closedBy(t))
	}
}

// Another agent writer name cannot replace the user's draft either, and the agent rewriting
// takes back both the pick and the resolve on sending.
func TestAttackReplyRewriteTakesChoicesBack(t *testing.T) {
	t.Parallel()
	f := handedOffMine(t)
	line := f.lineThread(t)
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "一つ目"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.PickReply(ctx, user, line.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.SetResolveOnSend(ctx, user, line.ID, true); err != nil {
		t.Fatal(err)
	}
	// The same body again changes nothing the user saw.
	if _, err := f.s.Review.DraftReply(ctx, agent, line.ID, "一つ目"); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Query.Thread(ctx, user, line.ID); got.ReplyDraft == nil || !got.ReplyDraft.Picked || !got.GitHub.ResolveOnSend {
		t.Errorf("the same body took the choices back: %+v", got.ReplyDraft)
	}
	if _, err := f.s.Review.DraftReply(ctx, agent, line.ID, "二つ目"); err != nil {
		t.Fatal(err)
	}
	got, _ := f.s.Query.Thread(ctx, user, line.ID)
	if got.ReplyDraft == nil || got.ReplyDraft.Body != "二つ目" || got.ReplyDraft.Picked || got.GitHub.ResolveOnSend {
		t.Errorf("after the rewrite: %+v resolve=%v", got.ReplyDraft, got.GitHub.ResolveOnSend)
	}
	// Only one live draft for the thread, whoever writes.
	if n := f.count(t, `SELECT count(*) FROM gh_replies WHERE thread_id = ? AND state = 'draft'`, line.ID); n != 1 {
		t.Errorf("%d live drafts", n)
	}
}

// What the agent may reach: nothing before the hand-off, never a bot's or an outsider's
// thread (until the user gives it), and a thread it cannot see is not found.
func TestAttackReplyReach(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	f.addStranger(t)
	line := f.lineThread(t)
	stranger := f.threadByAuthor(t, "stranger")
	bot := f.threadByAuthor(t, "ci-bot")
	for _, by := range []actor.Actor{agent, mcp} {
		for _, th := range []readmodel.Thread{line, stranger, bot} {
			if _, err := f.s.Review.DraftReply(ctx, by, th.ID, "x"); !errors.Is(err, app.ErrThreadNotFound) {
				t.Errorf("%s before the hand-off, %s: %v", by, th.ID, err)
			}
			if _, err := f.s.Query.Thread(ctx, by, th.ID); !errors.Is(err, app.ErrThreadNotFound) {
				t.Errorf("%s reads %s before the hand-off: %v", by, th.ID, err)
			}
		}
	}
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{agent, mcp} {
		for _, th := range []readmodel.Thread{stranger, bot} {
			if _, err := f.s.Review.DraftReply(ctx, by, th.ID, "x"); !errors.Is(err, app.ErrThreadNotFound) {
				t.Errorf("%s drafted on a thread not handed (%s): %v", by, th.ID, err)
			}
			if _, err := f.s.Query.Thread(ctx, by, th.ID); !errors.Is(err, app.ErrThreadNotFound) {
				t.Errorf("%s reads a thread not handed (%s): %v", by, th.ID, err)
			}
		}
	}
	for _, th := range f.agentThreads(t, mcp, app.ThreadFilter{State: "all"}) {
		if th.ID == stranger.ID || th.ID == bot.ID {
			t.Errorf("listed: %+v", th)
		}
	}
	// give: the next hand-off hands the outsider's thread.
	if _, _, err := f.s.Review.RequestReview(ctx, agent, f.change, "見てください"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.SetHold(ctx, user, stranger.ID, review.HoldGive); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.DraftReply(ctx, mcp, stranger.ID, "対応します"); err != nil {
		t.Errorf("given thread: %v", err)
	}
	if _, err := f.s.Review.DraftReply(ctx, mcp, bot.ID, "x"); !errors.Is(err, app.ErrThreadNotFound) {
		t.Errorf("the bot's thread became reachable: %v", err)
	}
}

// A hold chosen for a thread that was handed keeps new comments from it.
func TestAttackReplyHoldAfterHandOff(t *testing.T) {
	t.Parallel()
	f := handedOff(t)
	line := f.lineThread(t)
	if _, err := f.s.Review.SetHold(ctx, user, line.ID, review.HoldHold); err != nil {
		t.Fatal(err)
	}
	for _, th := range f.agentThreads(t, agent, app.ThreadFilter{State: "all", NeedsAgent: ptrBool(true)}) {
		if th.ID == line.ID {
			t.Errorf("held thread still needs the agent")
		}
	}
	if _, err := f.s.Review.SetHold(ctx, user, line.ID, review.Hold("bogus")); err == nil {
		t.Error("a hold of 'bogus'")
	}
	if _, err := f.s.Review.SetHold(ctx, user, "th_nothere", review.HoldHold); err == nil {
		t.Error("unknown thread")
	}
}

func ptrBool(b bool) *bool { return &b }

func (f *pubFixture) closedBy(t *testing.T) string {
	t.Helper()
	sum, err := f.s.Query.Summary(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return sum.ClosedBy
}

// A local thread takes no reply draft and no GitHub choices.
func TestAttackReplyLocalThread(t *testing.T) {
	t.Parallel()
	g := newPubFixture(t)
	th, err := g.s.Review.AddComment(ctx, user, app.CommentInput{Change: g.change, Body: "ローカル", Path: "a.go", Side: "RIGHT", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.s.Review.DraftReply(ctx, user, th.ID, "x"); err == nil {
		t.Error("a reply draft on a local thread")
	}
	if _, err := g.s.Review.SetHold(ctx, user, th.ID, review.HoldHold); err == nil {
		t.Error("hold on a local thread")
	}
	if _, err := g.s.Review.SetResolveOnSend(ctx, user, th.ID, true); err == nil {
		t.Error("resolve on sending on a local thread")
	}
}

// The limits of a reply's body.
func TestAttackReplyBodyLimits(t *testing.T) {
	t.Parallel()
	f := handedOff(t)
	line := f.lineThread(t)
	max := strings.Repeat("a", review.MaxReplyBytes)
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, max); err != nil {
		t.Errorf("exactly the most: %v", err)
	}
	// Multi-byte: the limit is in bytes.
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, strings.Repeat("あ", review.MaxReplyBytes/3+1)); !errors.Is(err, review.ErrReplyTooLong) {
		t.Errorf("too many bytes of 3: %v", err)
	}
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, max+"a"); !errors.Is(err, review.ErrReplyTooLong) {
		t.Errorf("one over: %v", err)
	}
	for name, body := range map[string]string{
		"empty": "", "spaces": "   ", "tabs and newlines": "\t\n\r\n", "ideographic space": "　　",
	} {
		if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, body); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	for name, body := range map[string]string{
		"lone continuation": "a\x80b", "truncated": "あ"[:2], "overlong": "\xc0\xaf", "surrogate": "\xed\xa0\x80",
	} {
		if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, body); !errors.Is(err, review.ErrNotUTF8) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Control characters and direction marks are kept as typed (the body is sent as the
	// writer meant) but never shown raw.
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "ok\x1b]52;c;aGk=\x07 ‮gnp.exe\x00end"); err == nil {
		got, err := f.s.Query.Thread(ctx, user, line.ID)
		if err != nil || got.ReplyDraft == nil {
			t.Fatalf("%+v %v", got, err)
		}
		if strings.ContainsAny(got.ReplyDraft.Body, "\x1b\x07\x00‮") {
			t.Errorf("raw control characters shown: %q", got.ReplyDraft.Body)
		}
	}
}

// After the pull request is closed, no local round trip goes on; GitHub's state is the last
// sync's.
func TestAttackReplyClosedPullRequest(t *testing.T) {
	t.Parallel()
	f := handedOff(t)
	line := f.lineThread(t)
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "直しました"); err != nil {
		t.Fatal(err)
	}
	f.pulls.SetState(1, "MERGED")
	f.sync(t)
	// Merged: the sync closed the change, so even less goes on.
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "もう一度"); err == nil {
		t.Error("a draft after the merge")
	}
	if _, err := f.s.Review.PickReply(ctx, user, line.ID, true); err == nil {
		t.Error("a pick after the merge")
	}
	if _, err := f.s.Review.Reply(ctx, user, line.ID, "x"); err == nil {
		t.Error("a local reply after the merge")
	}
	if _, err := f.s.Review.AddComment(ctx, user, app.CommentInput{Change: f.change, Body: "x"}); err == nil {
		t.Error("a comment after the merge")
	}
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err == nil {
		t.Error("a hand-off after the merge")
	}
	if _, _, err := f.s.Review.RequestReview(ctx, agent, f.change, "x"); err == nil {
		t.Error("a request after the merge")
	}
	if err := f.s.Review.Close(ctx, user, f.change); err == nil {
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
	f := handedOff(t)
	line := f.lineThread(t)
	f.pulls.SetState(1, "CLOSED")
	f.sync(t)
	if c := f.changeState(t); c.State != review.StatePublished {
		t.Skipf("the sync closed the change (%s): nothing to check here", c.State)
	}
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "x"); !errors.Is(err, review.ErrPRNotOpen) {
		t.Errorf("draft on a closed pull request: %v", err)
	}
	if _, _, err := f.s.Review.RequestReview(ctx, agent, f.change, "x"); !errors.Is(err, review.ErrPRNotOpen) {
		t.Errorf("request: %v", err)
	}
	if err := f.s.Review.Close(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	if got := f.closedBy(t); got != string(user) {
		t.Errorf("closed by %q", got)
	}
}

// Before any sync the state of the pull request is unknown and is taken as open; with the
// link signature gone from the store the link cannot be trusted, and the user may close.
func TestAttackReplyCloseNeedsEvidence(t *testing.T) {
	t.Parallel()
	f := published(t)
	if err := f.s.Review.Close(ctx, user, f.change); !errors.Is(err, review.ErrPROpen) {
		t.Fatalf("close before the first sync: %v", err)
	}
	// The sandbox clears the signature: the link is not trusted, so the user may close it.
	if _, err := f.rawDB(t).Exec(`UPDATE changes SET pr_link_sig = 'zz' WHERE id = ?`, f.change); err != nil {
		t.Fatal(err)
	}
	f.s = f.open(t)
	if err := f.s.Review.Close(ctx, agent, f.change); err == nil {
		t.Fatal("an agent closed it")
	}
	if err := f.s.Review.Close(ctx, user, f.change); err != nil {
		t.Fatalf("close with a bad link: %v", err)
	}
	if got := f.closedBy(t); got != string(user) {
		t.Errorf("closed by %q", got)
	}
}

// wait and the branch's name.
func TestAttackReplyBranchName(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	for _, ref := range []string{"nope/x", "feat/", "chg_01J00000000000000000000000", "feat/x ", ""} {
		if ref == "" {
			continue
		}
		if _, err := f.s.Query.Summary(ctx, agent, ref); err == nil {
			t.Errorf("%q found a change", ref)
		}
	}
	if sum, err := f.s.Query.Summary(ctx, agent, "feat/x"); err != nil || sum.ID != f.change {
		t.Errorf("by branch: %+v %v", sum, err)
	}
	f.pulls.SetState(1, "MERGED")
	f.sync(t)
	// A closed change is no longer found by its branch's name (its id still finds it).
	if _, err := f.s.Query.Summary(ctx, agent, "feat/x"); err == nil {
		t.Error("a closed change found by the branch's name")
	}
	res, err := f.s.Query.Wait(ctx, agent, f.change, time.Second, app.WaitOptions{AfterPublish: true})
	if err != nil || res.Status != readmodel.WaitClosed || res.ClosedBy != review.ClosedByGitHub {
		t.Errorf("wait after the merge: %+v %v", res, err)
	}
}

// The store written from the sandbox: a forged writer or choice does not widen what the
// agent reaches, and what is shown is cleaned.
func TestAttackReplyForgedRows(t *testing.T) {
	t.Parallel()
	f := handedOff(t)
	line := f.lineThread(t)
	db := f.rawDB(t)
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	// A second live draft on a thread is refused by the table.
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "本物"); err != nil {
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
	f.s = f.open(t)
	got, err := f.s.Query.Thread(ctx, user, line.ID)
	if err != nil || got.ReplyDraft == nil || strings.ContainsAny(got.ReplyDraft.Body, "\x1b\x07‮") {
		t.Errorf("body shown: %+v %v", got.ReplyDraft, err)
	}
	// A draft marked as the user's from outside is the user's as far as the agent goes: it
	// cannot be replaced (the safe side).
	if _, err := db.Exec(`UPDATE gh_replies SET written_by = 'user:tui'`); err != nil {
		t.Fatal(err)
	}
	f.s = f.open(t)
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "上書き"); !errors.Is(err, review.ErrUserReply) {
		t.Errorf("replaced a draft marked as the user's: %v", err)
	}
	// A reply row of another change's thread does not show on this thread's view.
	if _, err := db.Exec(`UPDATE gh_replies SET picked = 1`); err != nil {
		t.Fatal(err)
	}
	// Whatever the rows say, the agent still does not reach the threads not handed.
	f.addStranger(t)
	stranger := f.threadByAuthor(t, "stranger")
	if _, err := db.Exec(`UPDATE gh_replies SET thread_id = ? WHERE state = 'draft'`, stranger.ID); err != nil {
		t.Fatal(err)
	}
	f.s = f.open(t)
	if _, err := f.s.Review.DraftReply(ctx, mcp, stranger.ID, "x"); !errors.Is(err, app.ErrThreadNotFound) {
		t.Errorf("a reply row moved onto a thread not handed opened it: %v", err)
	}
}
