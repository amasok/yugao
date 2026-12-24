package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on the turn coming back by itself, the request after it and the two ways of
// taking it back (#254, openspec/changes/archive/2026-12-24-turn-return).

// roundsLine is every round of the store as "number:closed_by:requested".
func (f *sendFix) roundsLine(t *testing.T) string {
	t.Helper()
	return f.query1(t, `SELECT coalesce(group_concat(number || ':' || coalesce(closed_by,'open') || ':' || (coalesce(requested_oid,'') <> '')), '') FROM (SELECT * FROM rounds ORDER BY number)`)
}

// The answer and the turn are one write: when the turn cannot be written, neither is the
// answer, and when the answer cannot, the turn stays.
func TestAttackTurnReturnIsOneWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		trigger string
		write   func(f *sendFix, id string) error
	}{
		"say, the event fails": {`BEFORE INSERT ON events WHEN NEW.kind = 'approval_queued'`, func(f *sendFix, id string) error {
			_, err := f.review.Say(ctx, pubMCP, SayInput{Thread: id, Body: "はい"})
			return err
		}},
		"reply, the round fails": {`BEFORE UPDATE ON rounds`, func(f *sendFix, id string) error {
			_, err := f.review.Reply(ctx, pubAgent, id, "はい")
			return err
		}},
		"addressed, the change fails": {`BEFORE UPDATE OF turn ON changes`, func(f *sendFix, id string) error {
			_, err := f.review.MarkAddressed(ctx, pubAgent, id, nil, "直しました")
			return err
		}},
		"plan, the round fails": {`BEFORE UPDATE ON rounds`, func(f *sendFix, id string) error {
			_, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", "こう直します", "")
			return err
		}},
		"resolve, the round fails": {`BEFORE UPDATE ON rounds`, func(f *sendFix, id string) error {
			_, err := f.review.Resolve(ctx, pubUser, id)
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, ids := handedThreads(t, 1)
			state := func() string {
				return f.query1(t, `SELECT (SELECT turn FROM changes) || ' ' || (SELECT state FROM threads) || ' ' ||
					(SELECT count(*) FROM agent_messages) ||' ' || (SELECT count(*) FROM comments) || ' ' ||
					(SELECT count(*) FROM thread_plans) || ' ' || (SELECT count(*) FROM events)`) + " " + f.roundsLine(t)
			}
			before := state()
			f.exec(t, `CREATE TRIGGER attack_fail `+tc.trigger+` BEGIN SELECT RAISE(ABORT, 'attack'); END`)
			if err := tc.write(f, ids[0]); err == nil {
				t.Fatal("the write worked")
			}
			if got := state(); got != before {
				t.Errorf("half written: %s, was %s", got, before)
			}
			f.exec(t, `DROP TRIGGER attack_fail`)
			if err := tc.write(f, ids[0]); err != nil {
				t.Fatal(err)
			}
			f.wantTurn(t, "sent again", "user", 1, true)
		})
	}
}

// No agent takes the turn back or hands over, whatever round it names; the user naming a
// round that is not the change's writes nothing.
func TestAttackTakeBackRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _ := handedThreads(t, 1)
	before := f.roundsLine(t)
	for _, by := range []actor.Actor{pubMCP, pubAgent, actor.AgentMCP("user:tui"), actor.AgentMCP(""), actor.Actor(""), actor.Actor("github:octocat")} {
		for _, n := range []int{0, 1, 2} {
			if took, err := f.review.TakeBackRound(ctx, by, f.change, n); err == nil || took {
				t.Errorf("%q took round %d back: %v %v", by, n, took, err)
			}
			if _, err := f.review.HandOffAgain(ctx, by, f.change, n); err == nil {
				t.Errorf("%q handed round %d again", by, n)
			}
		}
	}
	for _, n := range []int{-1, 0, 2, 1 << 30} {
		if took, err := f.review.TakeBackRound(ctx, pubUser, f.change, n); !errors.Is(err, ErrRoundMoved) || took {
			t.Errorf("round %d: %v %v", n, took, err)
		}
		if _, err := f.review.HandOffAgain(ctx, pubUser, f.change, n); !errors.Is(err, ErrRoundMoved) {
			t.Errorf("again %d: %v", n, err)
		}
	}
	f.wantTurn(t, "all refused", "agent", 1, false)
	if got := f.roundsLine(t); got != before {
		t.Errorf("rounds %s", got)
	}
}

// A closed change is neither taken back nor handed again.
func TestAttackTakeBackClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _ := handedThreads(t, 1)
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if took, err := f.review.TakeBackRound(ctx, pubUser, f.change, 1); err == nil || took {
		t.Errorf("take back: %v %v", took, err)
	}
	if _, err := f.review.HandOffAgain(ctx, pubUser, f.change, 1); err == nil {
		t.Error("handed again")
	}
}

// Handing again that fails half way leaves the round open and the turn the agent's.
func TestAttackHandOffAgainIsOneWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, trigger := range []string{`BEFORE INSERT ON rounds`, `BEFORE INSERT ON events WHEN NEW.kind = 'thread_handed'`, `BEFORE UPDATE ON changes`} {
		f, _ := handedThreads(t, 1)
		before := f.roundsLine(t)
		f.exec(t, `CREATE TRIGGER attack_fail `+trigger+` BEGIN SELECT RAISE(ABORT, 'attack'); END`)
		if _, err := f.review.HandOffAgain(ctx, pubUser, f.change, 1); err == nil {
			t.Fatalf("%s: worked", trigger)
		}
		f.wantTurn(t, trigger, "agent", 1, false)
		if got := f.roundsLine(t); got != before {
			t.Errorf("%s: rounds %s", trigger, got)
		}
	}
}

// The same y from two screens, and y beside the agent's last answer: one hand-off, one end
// of each round, the rounds and the change agreeing.
func TestAttackTakeBackRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 5 {
		f, ids := handedThreads(t, 1)
		other := f.open(t)
		var wg sync.WaitGroup
		var errs [2]error
		for i, rv := range []*Review{f.review, other.review} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = rv.HandOffAgain(ctx, pubUser, f.change, 1)
			}()
		}
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs[:]...), ErrRoundMoved) {
			t.Fatalf("two y of s: %v / %v", errs[0], errs[1])
		}
		if got := f.roundsLine(t); got != "1:take_back:0,2:open:0" {
			t.Fatalf("rounds %s", got)
		}

		var took [2]bool
		for i, rv := range []*Review{f.review, other.review} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				took[i], errs[i] = rv.TakeBackRound(ctx, pubUser, f.change, 2)
			}()
		}
		wg.Add(1)
		var said error
		go func() {
			defer wg.Done()
			_, said = f.review.Say(ctx, pubMCP, SayInput{Thread: ids[0], Body: "a"})
		}()
		wg.Wait()
		if errs[0] != nil || errs[1] != nil || said != nil || took[0] && took[1] {
			t.Fatalf("two y of P beside an answer: took %v, %v %v %v", took, errs[0], errs[1], said)
		}
		ov := f.turn(t)
		if ov.Turn != "user" || ov.Round != 2 || ov.Returned == (took[0] || took[1]) {
			t.Fatalf("turn %s round %d returned %v, took %v", ov.Turn, ov.Round, ov.Returned, took)
		}
	}
}

// Many requests at once after the turn came back: exactly one is taken.
func TestAttackLateRequestOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, ids := handedThreads(t, 1)
	f.answer(t, ids[0])
	n := f.queued(t)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		rv := f.open(t).review
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = rv.RequestReview(ctx, pubMCP, "", f.change, fmt.Sprintf("まとめ %d", i))
		}()
	}
	wg.Wait()
	ok := 0
	for i, err := range errs {
		switch {
		case err == nil:
			ok++
			if got := f.turn(t).LastRoundMessage; got.String() != fmt.Sprintf("まとめ %d", i) {
				t.Errorf("summary %q, taken was %d", got, i)
			}
		case !errors.Is(err, review.ErrUserTurn):
			t.Errorf("%d: %v", i, err)
		}
	}
	if ok != 1 || f.queued(t)-n != 1 {
		t.Errorf("%d taken, %d events", ok, f.queued(t)-n)
	}
}

// A request refused for what it carries leaves the round waiting for a good one, on both
// ways a late one is taken.
func TestAttackLateRequestBadInput(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, agents := range []bool{false, true} {
		f, ids := handedThreads(t, 1)
		f.answer(t, ids[0])
		if agents {
			f.startTalk(t, "次")
			f.handOff(t)
		}
		before := f.roundsLine(t)
		for _, tc := range []struct {
			by      actor.Actor
			lane    review.Lane
			message string
		}{
			{pubMCP, "a b", "m"},
			{pubMCP, "../x", "m"},
			{pubMCP, "", strings.Repeat("長", 1<<20)},
			{pubUser, "", "m"},
		} {
			if _, _, err := f.review.RequestReview(ctx, tc.by, tc.lane, f.change, tc.message); err == nil {
				t.Errorf("agents %v: taken: %q %q %d", agents, tc.by, tc.lane, len(tc.message))
			}
		}
		if got := f.roundsLine(t); got != before {
			t.Errorf("rounds %s", got)
		}
		c, _, err := f.review.RequestReview(ctx, pubMCP, "work", f.change, "よい")
		if err != nil || c.Lane != "work" || f.query1(t, `SELECT lane FROM changes`) != "work" {
			t.Errorf("agents %v: %+v %v", agents, c, err)
		}
	}
}

// The turn coming back by itself keeps the change's lane.
func TestAttackReturnKeepsLane(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, ids := handedThreads(t, 1)
	if _, _, err := f.review.RequestReview(ctx, pubMCP, "work", f.change, "一"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: ids[0], Body: "まだ"}); err != nil {
		t.Fatal(err)
	}
	f.handOff(t)
	f.answer(t, ids[0])
	f.wantTurn(t, "returned", "user", 2, true)
	if got := f.query1(t, `SELECT lane FROM changes`); got != "work" {
		t.Errorf("lane %q", got)
	}
}

// duringRead is git that runs fn once, the first time the head is read.
type duringRead struct {
	Git
	once *sync.Once
	fn   func()
}

func (g duringRead) BranchOID(ctx context.Context, name string) (string, error) {
	g.once.Do(g.fn)
	return g.Git.BranchOID(ctx, name)
}

// What happens while a request reads the head again is what the request is then taken by.
func TestAttackRequestWhileTheTurnMoves(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		late   bool // the turn came back before the request
		during func(t *testing.T, f *sendFix, other *Review, id string)
		err    error
		rounds string
		turn   review.Turn
	}{
		"comes back": {false, func(t *testing.T, _ *sendFix, o *Review, id string) {
			if _, err := o.Say(ctx, pubMCP, SayInput{Thread: id, Body: "a"}); err != nil {
				t.Error(err)
			}
		}, nil, "1:request:1", review.TurnUser},
		"comes back and is handed again": {false, func(t *testing.T, f *sendFix, o *Review, id string) {
			if _, err := o.Say(ctx, pubMCP, SayInput{Thread: id, Body: "a"}); err != nil {
				t.Error(err)
			}
			if _, err := o.Say(ctx, pubUser, SayInput{Thread: id, Body: "b"}); err != nil {
				t.Error(err)
			}
			f.handOff(t)
		}, nil, "1:request:1,2:open:0", review.TurnAgent},
		"handed again after it came back": {true, func(t *testing.T, f *sendFix, o *Review, id string) {
			if _, err := o.Say(ctx, pubUser, SayInput{Thread: id, Body: "b"}); err != nil {
				t.Error(err)
			}
			f.handOff(t)
		}, nil, "1:request:1,2:open:0", review.TurnAgent},
		"taken back": {false, func(t *testing.T, f *sendFix, o *Review, _ string) {
			if err := o.TakeBack(ctx, pubUser, f.change); err != nil {
				t.Error(err)
			}
		}, review.ErrUserTurn, "1:take_back:0", review.TurnUser},
		"another request first": {true, func(t *testing.T, f *sendFix, o *Review, _ string) {
			if _, _, err := o.RequestReview(ctx, pubMCP, "", f.change, "先"); err != nil {
				t.Error(err)
			}
		}, review.ErrUserTurn, "1:request:1", review.TurnUser},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, ids := handedThreads(t, 1)
			if tc.late {
				f.answer(t, ids[0])
			}
			other := f.open(t).review
			ran := false
			f.review.git = duringRead{f.review.git, new(sync.Once), func() {
				ran = true
				f.later(1e9)
				// (f.handOff goes through f.review, whose git is this: the Once is spent)
				rv := f.review
				f.review = other
				defer func() { f.review = rv }()
				tc.during(t, f, other, ids[0])
			}}
			// (the request goes on the Review read before f.review is swapped)
			rv := f.review
			c, _, err := rv.RequestReview(ctx, pubMCP, "", f.change, "まとめ")
			if !ran {
				t.Fatal("the head was not read")
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("err %v, want %v", err, tc.err)
			}
			if tc.err == nil && c.Turn != tc.turn {
				t.Errorf("answered turn %s", c.Turn)
			}
			if got := f.roundsLine(t); got != tc.rounds {
				t.Errorf("rounds %s, want %s", got, tc.rounds)
			}
			if got := f.turn(t).Turn; got != string(tc.turn) {
				t.Errorf("turn %s", got)
			}
		})
	}
}
