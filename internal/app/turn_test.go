package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The turn coming back by itself, the request after it and the user taking it back to go on
// (#254, openspec/changes/archive/2026-12-24-turn-return), on the real store.

// turn is the change as the TUI's overview has it.
func (f *pubFix) turn(t *testing.T) readmodel.Overview {
	t.Helper()
	ov, err := f.query.Overview(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return ov
}

func (f *pubFix) wantTurn(t *testing.T, when, turn string, round int, returned bool) {
	t.Helper()
	if ov := f.turn(t); ov.Turn != turn || ov.Round != round || ov.Returned != returned {
		t.Fatalf("%s: turn %s round %d returned %v, want %s %d %v", when, ov.Turn, ov.Round, ov.Returned, turn, round, returned)
	}
}

func (f *sendFix) handOff(t *testing.T) {
	t.Helper()
	f.later(time.Second)
	if _, err := f.review.HandOff(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.later(time.Second)
}

func (f *sendFix) answer(t *testing.T, id string) {
	t.Helper()
	f.later(time.Second)
	if _, err := f.review.Say(context.Background(), pubMCP, SayInput{Change: f.change, Thread: id, Body: "答えます"}); err != nil {
		t.Fatal(err)
	}
}

// handedThreads is a change with n line threads handed over (round 1).
func handedThreads(t *testing.T, n int) (*sendFix, []string) {
	t.Helper()
	f := newSendFix(t)
	var ids []string
	for range n {
		ids = append(ids, f.startTalk(t, "ここは?"))
	}
	f.handOff(t)
	return f, ids
}

// queued counts the events approval_queued.
func (f *sendFix) queued(t *testing.T) int {
	t.Helper()
	return f.countRows(t, `SELECT count(*) FROM events WHERE kind = 'approval_queued'`)
}

// Each write that answers or settles a thread leaves the turn with the agent while another
// thread awaits it, and gives it back as the last one. Only an agent's writes the event.
func TestTurnReturns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	line := func(f *sendFix, t *testing.T) string { return f.startTalk(t, "ここは?") }
	body := func(f *sendFix, t *testing.T) string { return f.aboutBody(t, 0, 1) }
	for name, tc := range map[string]struct {
		thread func(*sendFix, *testing.T) string
		write  func(f *sendFix, t *testing.T, id string) error
		byUser bool
	}{
		"say": {line, func(f *sendFix, _ *testing.T, id string) error {
			_, err := f.review.Say(ctx, pubMCP, SayInput{Thread: id, Body: "はい"})
			return err
		}, false},
		"say on the whole change": {func(f *sendFix, t *testing.T) string {
			th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "全体に"})
			if err != nil {
				t.Fatal(err)
			}
			return string(th.ID)
		}, func(f *sendFix, _ *testing.T, id string) error {
			_, err := f.review.Say(ctx, pubMCP, SayInput{Thread: id, Body: "はい"})
			return err
		}, false},
		"say on the body": {body, func(f *sendFix, _ *testing.T, id string) error {
			_, err := f.review.Say(ctx, pubMCP, SayInput{Thread: id, Body: "はい"})
			return err
		}, false},
		"reply": {line, func(f *sendFix, _ *testing.T, id string) error {
			_, err := f.review.Reply(ctx, pubAgent, id, "はい")
			return err
		}, false},
		"addressed": {line, func(f *sendFix, _ *testing.T, id string) error {
			_, err := f.review.MarkAddressed(ctx, pubAgent, id, nil, "直しました")
			return err
		}, false},
		"plan": {line, func(f *sendFix, _ *testing.T, id string) error {
			_, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", "こう直します", "")
			return err
		}, false},
		"rewrite": {body, func(f *sendFix, t *testing.T, id string) error {
			f.draftBody(t, id, "短く", "一")
			return nil
		}, false},
		"finish": {line, func(f *sendFix, t *testing.T, id string) error {
			req := f.takenLocalFix(t, id)
			f.later(time.Second)
			_, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "failed", Note: "できません"})
			return err
		}, false},
		"resolve": {line, func(f *sendFix, _ *testing.T, id string) error {
			_, err := f.review.Resolve(ctx, pubUser, id)
			return err
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSendFix(t)
			f.setBody(t, pubUser, "一\n二\n三")
			a, b := tc.thread(f, t), tc.thread(f, t)
			f.handOff(t)
			seen := f.query1(t, `SELECT reviewed_oid FROM changes`)
			f.commitOnHead("a commit of the agent's")
			before := f.queued(t)
			if err := tc.write(f, t, a); err != nil {
				t.Fatal(err)
			}
			f.wantTurn(t, "one of two", "agent", 1, false)
			f.later(time.Second)
			if err := tc.write(f, t, b); err != nil {
				t.Fatal(err)
			}
			f.wantTurn(t, "both", "user", 1, true)
			want := 1
			if tc.byUser {
				want = 0
			}
			if got := f.queued(t) - before; got != want {
				t.Errorf("%d approval_queued, want %d", got, want)
			}
			if got := f.query1(t, `SELECT reviewed_oid FROM changes`); got != seen {
				t.Errorf("the reviewed head moved: %s, was %s", got, seen)
			}
			if ov := f.turn(t); ov.LastRoundMessage != "" || ov.LastRound != 0 {
				t.Errorf("a summary of a round with none: %q %d", ov.LastRoundMessage, ov.LastRound)
			}
		})
	}
}

// The user's taking of a rewrite resolves its thread; canceling a request leaves the thread
// it named as it was.
func TestTurnReturnsOnTheUsersWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("rewrite accepted", func(t *testing.T) {
		t.Parallel()
		f := newSendFix(t)
		f.setBody(t, pubUser, "一\n二\n三")
		id, other := f.aboutBody(t, 0, 1), f.startTalk(t, "ここは?")
		f.handOff(t)
		f.answer(t, other)
		f.draftBody(t, id, "短く", "一")
		f.wantTurn(t, "all answered", "user", 1, true)
		f.later(time.Second)
		if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "もう少し短く"}); err != nil {
			t.Fatal(err)
		}
		f.handOff(t)
		if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, f.seenRewrite(t, id)); err != nil {
			t.Fatal(err)
		}
		f.wantTurn(t, "accepted", "user", 2, true)
	})
	t.Run("cancel", func(t *testing.T) {
		t.Parallel()
		f, ids := handedThreads(t, 1)
		req := f.takenLocalFix(t, ids[0])
		f.answer(t, ids[0])
		f.wantTurn(t, "the request still open", "agent", 1, false)
		if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "ほかの人に"}); err != nil {
			t.Fatal(err)
		}
		f.wantTurn(t, "released", "agent", 1, false)
		n := f.queued(t)
		if _, err := f.review.Cancel(ctx, pubUser, req.ID); err != nil {
			t.Fatal(err)
		}
		f.wantTurn(t, "canceled", "user", 1, true)
		if f.queued(t) != n {
			t.Error("the user's own write told of an approval")
		}
	})
}

// What does not give the turn back: a thread or a word of the user's added since, a commit
// only linked by the head read again, a comment and a word on no thread of the agent's.
func TestTurnReturnsNot(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, ids := handedThreads(t, 1)
	added := f.startTalk(t, "ここも")
	f.answer(t, ids[0])
	f.wantTurn(t, "a thread added", "agent", 1, false)
	f.later(time.Second)
	word := SayInput{Thread: ids[0], Body: "もう一つ", Mark: markA}
	if _, err := f.review.Say(ctx, pubUser, word); err != nil {
		t.Fatal(err)
	}
	f.answer(t, added)
	f.wantTurn(t, "a word added", "agent", 1, false)
	f.later(time.Second)
	f.git.commit("feat/x", "fix", ids[0])
	f.refreshed(t)
	if ov := f.turn(t); ov.NeedsAgent != 0 {
		t.Fatalf("%d threads await the agent after the fix", ov.NeedsAgent)
	}
	f.wantTurn(t, "only linked", "agent", 1, false)
	if _, err := f.review.Say(ctx, pubUser, word); err != nil {
		t.Fatal(err)
	}
	f.wantTurn(t, "the same word sent again", "agent", 1, false)
	if _, err := f.review.AddComment(ctx, pubMCP, CommentInput{Change: f.change, Body: "気づき", Path: "a.go", Line: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Body: "全体に"}); err != nil {
		t.Fatal(err)
	}
	f.wantTurn(t, "a comment and a word on no thread", "agent", 1, false)
	if _, err := f.review.MarkAddressed(ctx, pubMCP, ids[0], nil, "直しました"); err != nil {
		t.Fatal(err)
	}
	f.wantTurn(t, "addressed", "user", 1, true)
}

// Nothing of a change after its pull request, nor of another person's, gives it back.
func TestTurnReturnsOnlyBeforeThePR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("published", func(t *testing.T) {
		t.Parallel()
		f := newSendFix(t)
		f.published(t)
		id := f.startTalk(t, "ここは?")
		f.handOff(t)
		f.answer(t, id)
		f.wantTurn(t, "answered", "agent", 1, false)
	})
	t.Run("theirs", func(t *testing.T) {
		t.Parallel()
		w, id, thread := asked(t, pubUser)
		if _, err := w.review.HandOff(ctx, pubUser, id); err != nil {
			t.Fatal(err)
		}
		if _, err := w.review.Say(ctx, pubMCP, SayInput{Thread: thread, Body: "はい"}); err != nil {
			t.Fatal(err)
		}
		ov, err := w.query.Overview(ctx, pubUser, id)
		if err != nil || ov.Turn != "agent" || ov.NeedsAgent != 0 {
			t.Errorf("turn %s, %d waiting, %v", ov.Turn, ov.NeedsAgent, err)
		}
	})
}

// A commit no one asked to look at keeps its mark on the confirmation screen after the turn
// came back by itself, and loses it once the agent asks.
func TestTurnReturnsKeepsUnreviewed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, ids := handedThreads(t, 1)
	if _, _, err := f.review.RequestReview(ctx, pubMCP, "", f.change, "一回目"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: ids[0], Body: "まだ"}); err != nil {
		t.Fatal(err)
	}
	f.handOff(t)
	f.commitOnHead("not asked")
	f.answer(t, ids[0])
	f.wantTurn(t, "answered", "user", 2, true)
	if p := f.prepare(t); p.Unreviewed != 1 {
		t.Errorf("%d commits not reviewed, want 1", p.Unreviewed)
	}
	if _, _, err := f.review.RequestReview(ctx, pubMCP, "", f.change, "二回目"); err != nil {
		t.Fatal(err)
	}
	if p := f.prepare(t); p.Unreviewed != 0 {
		t.Errorf("asked: %d commits not reviewed", p.Unreviewed)
	}
}

// Two agents' last answers, a hand-off and a take-back at once: a round ends once, and the
// turn and the rounds agree.
func TestTurnReturnsRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 5 {
		f, ids := handedThreads(t, 2)
		other := f.open(t)
		var wg sync.WaitGroup
		run := func(fn func() error, may ...error) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := fn(); err != nil && !slices.ContainsFunc(may, func(e error) bool { return errors.Is(err, e) }) {
					t.Error(err)
				}
			}()
		}
		run(func() error {
			_, err := f.review.Say(ctx, pubMCP, SayInput{Thread: ids[0], Body: "a"})
			return err
		})
		run(func() error {
			_, err := other.review.Say(ctx, pubAgent, SayInput{Thread: ids[1], Body: "b"})
			return err
		})
		run(func() error { return other.review.TakeBack(ctx, pubUser, f.change) }, review.ErrUserTurn)
		run(func() error { _, err := f.review.HandOff(ctx, pubUser, f.change); return err }, review.ErrAgentTurn, review.ErrNothingToHandOff)
		wg.Wait()
		ov := f.turn(t)
		open := f.countRows(t, `SELECT count(*) FROM rounds WHERE closed_by IS NULL`)
		if (ov.Turn == "agent") != (open == 1) || open > 1 {
			t.Errorf("turn %s with %d rounds open", ov.Turn, open)
		}
		if n := f.countRows(t, `SELECT count(*) FROM rounds`); n != ov.Round {
			t.Errorf("%d rounds, the change says %d", n, ov.Round)
		}
		if n := f.queued(t); n > 2 {
			t.Errorf("%d approval_queued", n)
		}
	}
}

// The agent waiting after the turn came back is not answered at once: only the next hand-off
// ends it.
func TestWaitAfterReturn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, ids := handedThreads(t, 1)
	f.answer(t, ids[0])
	got, err := f.query.Wait(ctx, pubMCP, f.change, time.Second, WaitOptions{})
	if err != nil || got.Status != readmodel.WaitTimeout {
		t.Fatalf("wait = %s, %v", got.Status, err)
	}
	next := f.startTalk(t, "次")
	f.handOff(t)
	got, err = f.query.Wait(ctx, pubMCP, f.change, time.Second, WaitOptions{})
	if err != nil || got.Status != readmodel.WaitYourTurn || got.Round == nil || *got.Round != 2 {
		t.Fatalf("wait = %+v, %v", got, err)
	}
	for _, th := range got.Threads {
		if th.NeedsAgent != (th.ID == next) {
			t.Errorf("thread %s needs_agent %v", th.ID, th.NeedsAgent)
		}
	}
}

// After the turn came back by itself one request is taken, with its summary, head and lane;
// a second one, and one after the user took the turn back or after the PR, are refused.
func TestLateRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("once", func(t *testing.T) {
		t.Parallel()
		f, ids := handedThreads(t, 1)
		f.answer(t, ids[0])
		head := f.commitOnHead("late")
		n := f.queued(t)
		c, _, err := f.review.RequestReview(ctx, pubMCP, "work", f.change, "1 件答えました")
		if err != nil || c.Turn != review.TurnUser || c.Lane != "work" {
			t.Fatalf("request = %+v, %v", c, err)
		}
		f.wantTurn(t, "requested", "user", 1, false)
		ov := f.turn(t)
		if ov.LastRoundMessage != "1 件答えました" || ov.LastRound != 1 || ov.HeadOID != head {
			t.Errorf("overview: %q of %d at %s", ov.LastRoundMessage, ov.LastRound, ov.HeadOID)
		}
		if d, err := f.query.Detail(ctx, pubMCP, f.change); err != nil || d.LastRoundMessage != "1 件答えました" {
			t.Errorf("detail: %q %v", d.LastRoundMessage, err)
		}
		if got := f.queued(t) - n; got != 1 {
			t.Errorf("%d approval_queued", got)
		}
		if _, _, err := f.review.RequestReview(ctx, pubMCP, "", f.change, "また"); !errors.Is(err, review.ErrUserTurn) {
			t.Errorf("twice: %v", err)
		}
		if ov := f.turn(t); ov.LastRoundMessage != "1 件答えました" {
			t.Errorf("the summary was written over: %q", ov.LastRoundMessage)
		}
	})
	t.Run("taken back", func(t *testing.T) {
		t.Parallel()
		f, ids := handedThreads(t, 1)
		if err := f.review.TakeBack(ctx, pubUser, f.change); err != nil {
			t.Fatal(err)
		}
		f.answer(t, ids[0])
		f.wantTurn(t, "answered after", "user", 1, false)
		if _, _, err := f.review.RequestReview(ctx, pubMCP, "", f.change, "m"); !errors.Is(err, review.ErrUserTurn) {
			t.Errorf("request: %v", err)
		}
	})
	t.Run("published", func(t *testing.T) {
		t.Parallel()
		f, ids := handedThreads(t, 1)
		f.answer(t, ids[0])
		f.published(t)
		if _, _, err := f.review.RequestReview(ctx, pubMCP, "", f.change, "m"); !errors.Is(err, review.ErrUserTurn) {
			t.Errorf("request: %v", err)
		}
	})
}

// A request for what was handed before, come after the next round was handed over, is that
// round's summary: the turn stays the agent's, which still reads the new thread.
func TestLateRequestOfTheRoundBefore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, ids := handedThreads(t, 1)
	f.answer(t, ids[0])
	next := f.startTalk(t, "次")
	f.handOff(t)
	if _, err := f.review.MarkAddressed(ctx, pubMCP, ids[0], nil, "直しました"); err != nil {
		t.Fatal(err)
	}
	n := f.queued(t)
	c, _, err := f.review.RequestReview(ctx, pubMCP, "", f.change, "一つ目のまとめ")
	if err != nil || c.Turn != review.TurnAgent {
		t.Fatalf("request = %+v, %v", c, err)
	}
	f.wantTurn(t, "late", "agent", 2, false)
	if f.queued(t) != n {
		t.Error("told of an approval on the agent's turn")
	}
	if ov := f.turn(t); ov.LastRoundMessage != "一つ目のまとめ" || ov.LastRound != 1 {
		t.Errorf("summary %q of %d", ov.LastRoundMessage, ov.LastRound)
	}
	got, err := f.query.Wait(ctx, pubMCP, f.change, time.Second, WaitOptions{})
	if err != nil || got.Status != readmodel.WaitYourTurn ||
		!slices.ContainsFunc(got.Threads, func(th readmodel.Thread) bool { return th.ID == next && th.NeedsAgent }) {
		t.Fatalf("wait = %+v, %v", got, err)
	}
	if c, _, err := f.review.RequestReview(ctx, pubMCP, "", f.change, "二つ目"); err != nil || c.Turn != review.TurnUser {
		t.Fatalf("again = %+v, %v", c, err)
	}
	if ov := f.turn(t); ov.LastRoundMessage != "二つ目" || ov.LastRound != 2 {
		t.Errorf("summary %q of %d", ov.LastRoundMessage, ov.LastRound)
	}
}

// With nothing left awaiting the agent, the first request ends the round now (the fix was
// only linked by its trailer).
func TestLateRequestWithNothingWaiting(t *testing.T) {
	t.Parallel()
	f, ids := handedThreads(t, 1)
	f.answer(t, ids[0])
	next := f.startTalk(t, "次")
	f.handOff(t)
	f.git.commit("feat/x", "fix", next)
	c, _, err := f.review.RequestReview(context.Background(), pubMCP, "", f.change, "両方")
	if err != nil || c.Turn != review.TurnUser {
		t.Fatalf("request = %+v, %v", c, err)
	}
	if ov := f.turn(t); ov.LastRound != 2 || ov.LastRoundMessage != "両方" {
		t.Errorf("summary %q of %d", ov.LastRoundMessage, ov.LastRound)
	}
}

// TakeBackRound takes back the round asked about, writes nothing once it ended, and refuses
// another one.
func TestTakeBackRound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, ids := handedThreads(t, 1)
	if _, err := f.review.TakeBackRound(ctx, pubMCP, f.change, 1); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("an agent took it back: %v", err)
	}
	if took, err := f.review.TakeBackRound(ctx, pubUser, f.change, 1); err != nil || !took {
		t.Fatalf("took %v, %v", took, err)
	}
	f.wantTurn(t, "taken", "user", 1, false)
	f.handOff(t)
	if took, err := f.review.TakeBackRound(ctx, pubUser, f.change, 1); !errors.Is(err, ErrRoundMoved) || took {
		t.Errorf("another round: %v, %v", took, err)
	}
	f.wantTurn(t, "refused", "agent", 2, false)
	f.answer(t, ids[0])
	if took, err := f.review.TakeBackRound(ctx, pubUser, f.change, 2); err != nil || took {
		t.Errorf("come back already: %v, %v", took, err)
	}
	f.wantTurn(t, "nothing written", "user", 2, true)
}

// HandOffAgain takes back and hands over at once: the head the user saw stays; nothing to
// hand changes nothing; a round that came back is handed as with s.
func TestHandOffAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	closed := func(f *sendFix, t *testing.T) string {
		return f.query1(t, `SELECT group_concat(coalesce(closed_by,'open')) FROM (SELECT closed_by FROM rounds ORDER BY number)`)
	}
	reviewed := func(f *sendFix, t *testing.T) string { return f.query1(t, `SELECT reviewed_oid FROM changes`) }

	f, ids := handedThreads(t, 2)
	seen := reviewed(f, t)
	f.answer(t, ids[0])
	f.commitOnHead("the agent's")
	f.refreshed(t)
	if _, err := f.review.HandOffAgain(ctx, pubMCP, f.change, 1); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("an agent handed it over: %v", err)
	}
	if _, err := f.review.HandOffAgain(ctx, pubUser, f.change, 2); !errors.Is(err, ErrRoundMoved) {
		t.Errorf("another round: %v", err)
	}
	r, err := f.review.HandOffAgain(ctx, pubUser, f.change, 1)
	if err != nil || r.Number != 2 {
		t.Fatalf("again = %+v, %v", r, err)
	}
	f.wantTurn(t, "again", "agent", 2, false)
	if got := closed(f, t); got != "take_back,open" {
		t.Errorf("rounds %s", got)
	}
	if got := reviewed(f, t); got != seen {
		t.Errorf("the reviewed head moved to %s", got)
	}

	// Come back meanwhile, with something new to hand: a plain hand-off.
	f.answer(t, ids[1])
	f.startTalk(t, "次")
	if _, err := f.review.HandOffAgain(ctx, pubUser, f.change, 2); err != nil {
		t.Fatal(err)
	}
	if got := reviewed(f, t); got == seen {
		t.Error("the reviewed head of a plain hand-off did not move")
	}

	// Nothing awaits the agent though the turn is its (only linked): all as it was.
	g, one := handedThreads(t, 1)
	g.later(time.Second)
	g.git.commit("feat/x", "fix", one[0])
	g.refreshed(t)
	if _, err := g.review.HandOffAgain(ctx, pubUser, g.change, 1); !errors.Is(err, review.ErrNothingToHandOff) {
		t.Fatalf("nothing to hand: %v", err)
	}
	g.wantTurn(t, "refused", "agent", 1, false)
	if got := closed(g, t); got != "open" {
		t.Errorf("rounds %s", got)
	}
}

// After the pull request, handing over again hands GitHub's threads that wait for the agent,
// and does not move the reviewed head past a commit the user has not seen.
func TestHandOffAgainPublished(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.published(t)
	f.startTalk(t, "ここは?")
	f.handOff(t)
	seen := f.query1(t, `SELECT reviewed_oid FROM changes`)
	f.reviewed()
	f.syncPR(t)
	f.commitOnHead("the agent's")
	f.refreshed(t)
	handed := func() bool {
		id := f.lineThread(t).ID
		return slices.ContainsFunc(f.agentThreads(t, pubAgent, ThreadFilter{State: "all", Origin: "github"}),
			func(th readmodel.Thread) bool { return th.ID == id })
	}
	if handed() {
		t.Fatal("GitHub's thread is the agent's before it is handed")
	}
	if r, err := f.review.HandOffAgain(ctx, pubUser, f.change, 1); err != nil || r.Number != 2 {
		t.Fatalf("again = %+v, %v", r, err)
	}
	f.wantTurn(t, "again", "agent", 2, false)
	if !handed() {
		t.Error("GitHub's thread was not handed")
	}
	if got := f.query1(t, `SELECT reviewed_oid FROM changes`); got != seen {
		t.Errorf("the reviewed head moved from %s to %s", seen, got)
	}
}

// The change waits for the user again in the lists read elsewhere.
func TestTurnReturnsIsListed(t *testing.T) {
	t.Parallel()
	f, ids := handedThreads(t, 1)
	screens := func() string {
		sc, err := f.publish.WebScreens(context.Background(), actor.UserWeb)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range sc.Screens {
			out = append(out, s.Kind)
		}
		return strings.Join(out, ",")
	}
	if got := screens(); got != "" {
		t.Fatalf("on the agent's turn: %s", got)
	}
	f.answer(t, ids[0])
	if got := screens(); got != readmodel.ScreenPublish {
		t.Errorf("come back: %q", got)
	}
}
