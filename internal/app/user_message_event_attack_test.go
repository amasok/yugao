package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on the events of the user's word and of a plan accepted (#263): a write that fails
// half way, refusals, and writes at the same time.

var errNoEventAttack = errors.New("the event cannot be written")

// noEventStore is the store with every AddEvent failing: the last write of the use cases.
type noEventStore struct{ testStore }

type noEventTx struct{ Tx }

func (noEventTx) AddEvent(review.Event) error { return errNoEventAttack }

func (s noEventStore) Update(ctx context.Context, fn func(Tx) error) error {
	return s.testStore.Update(ctx, func(tx Tx) error { return fn(noEventTx{tx}) })
}

// kept is what a word or an accept may write, as one line.
func (f *sendFix) kept(t *testing.T) string {
	t.Helper()
	var s string
	if err := f.db(t).QueryRow(`SELECT
  (SELECT count(*) FROM agent_messages) || '/' || (SELECT count(*) FROM threads) || '/' || (SELECT count(*) FROM events)
  || '/' || (SELECT count(*) FROM comments) || '/' || (SELECT ifnull(group_concat(lane, ','), '') FROM changes)
  || '/' || (SELECT ifnull(group_concat(state||':'||version||':'||body, ','), '') FROM thread_plans)`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// The event is written in the Tx of what it tells of: when it fails, neither the message, the
// thread, the accept nor the lane stays.
func TestAttackEventWriteFailsNothingStays(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	acts := map[string]func(r *Review, f *sendFix, id string) error{
		"say": func(r *Review, f *sendFix, _ string) error {
			_, err := r.Say(ctx, pubUser, SayInput{Change: f.change, Body: "x", Lane: "prj-a"})
			return err
		},
		"say on a thread": func(r *Review, f *sendFix, id string) error {
			_, err := r.Say(ctx, pubUser, SayInput{Thread: id, Body: "x", Lane: "prj-a"})
			return err
		},
		"start a thread": func(r *Review, f *sendFix, _ string) error {
			_, _, err := r.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "x", Lane: "prj-a"})
			return err
		},
		"accept": func(r *Review, f *sendFix, id string) error {
			_, err := r.AcceptPlan(ctx, pubUser, "prj-a", id, "案", 1)
			return err
		},
		"edit": func(r *Review, f *sendFix, id string) error {
			_, err := r.EditPlan(ctx, pubUser, "prj-a", id, 1, "人の案")
			return err
		},
	}
	for name, act := range acts {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, id := localTalk(t)
			if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
				t.Fatal(err)
			}
			before := f.kept(t)
			broken := *f.review
			broken.store = noEventStore{testStore{f.st}}
			if err := act(&broken, f, id); !errors.Is(err, errNoEventAttack) {
				t.Fatalf("err %v", err)
			}
			if got := f.kept(t); got != before {
				t.Errorf("kept %q, was %q", got, before)
			}
		})
	}
}

// A plan accepted twice, a plan thrown away, a closed change, a conversation full of the
// user's words and lanes not of their form: nothing more is written.
func TestAttackAcceptRefusedLeavesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	accept := func(f *sendFix, id string, lane review.Lane) error {
		_, err := acceptPlanV(f.review, ctx, pubUser, lane, id, 1)
		return err
	}
	edit := func(f *sendFix, id string, lane review.Lane) error {
		_, err := f.review.EditPlan(ctx, pubUser, lane, id, 1, "人の案")
		return err
	}
	setups := map[string]struct {
		do   func(t *testing.T, f *sendFix, id string)
		want error
		lane review.Lane
	}{
		"accepted before": {func(t *testing.T, f *sendFix, id string) {
			if err := accept(f, id, ""); err != nil {
				t.Fatal(err)
			}
		}, review.ErrNotProposal, "prj-a"},
		"thrown away": {func(t *testing.T, f *sendFix, id string) {
			if err := f.review.DiscardPlan(ctx, pubUser, id, 1); err != nil {
				t.Fatal(err)
			}
		}, nil, "prj-a"},
		"closed": {func(t *testing.T, f *sendFix, _ string) {
			f.exec(t, `UPDATE changes SET state = 'closed'`)
		}, review.ErrChangeClosed, "prj-a"},
		"2000 words of the user": {func(t *testing.T, f *sendFix, _ string) {
			f.fillMessages(t, review.MaxMessagesPerChange-f.countRows(t, `SELECT count(*) FROM agent_messages`), "say", "user:tui")
		}, review.ErrTooManyMessages, "prj-a"},
		"lane with a newline":  {nil, nil, "prj-a\n"},
		"lane with an escape":  {nil, nil, "prj\x1b[2J"},
		"lane with a space":    {nil, nil, "prj a"},
		"lane of 4096":         {nil, nil, review.Lane(strings.Repeat("a", 4096))},
		"lane not UTF-8":       {nil, nil, "prj\xff"},
		"lane with a NUL byte": {nil, nil, "prj\x00a"},
	}
	for name, c := range setups {
		for how, act := range map[string]func(*sendFix, string, review.Lane) error{"accept": accept, "edit": edit} {
			t.Run(name+"/"+how, func(t *testing.T) {
				t.Parallel()
				f, id := localTalk(t)
				if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
					t.Fatal(err)
				}
				if c.do != nil {
					c.do(t, f, id)
				} else {
					// The change has a lane already, so that the store's own check of a lane it
					// writes is not what refuses: the call's lane must be checked by itself.
					f.updateStore(t, func(tx Tx) error { return tx.SetChangeLane(review.ChangeID(f.change), "prj-z") })
				}
				before := f.kept(t)
				err := act(f, id, c.lane)
				if err == nil {
					t.Fatal("taken")
				}
				if c.want != nil && !errors.Is(err, c.want) {
					t.Errorf("err %v, want %v", err, c.want)
				}
				if got := f.kept(t); got != before {
					t.Errorf("kept %q, was %q", got, before)
				}
			})
		}
	}
}

// Every agent's way (CLI, MCP), with and without a lane, on the conversation, a line, a thread
// and a new thread; a plan written and written again: no event and no lane. A waiting plan
// thrown away by the user: none either.
func TestAttackAgentAndDiscardNoEvent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	n := len(f.lastEvents(t, 0))
	for _, by := range []actor.Actor{pubMCP, pubAgent} {
		for _, in := range []SayInput{
			{Change: f.change, Body: "a"},
			{Change: f.change, Body: "a", Path: "a.go", Line: 2},
			{Thread: id, Body: "a"},
		} {
			if _, err := f.review.Say(ctx, by, in); err != nil {
				t.Fatalf("%s %+v: %v", by, in, err)
			}
			in.Lane = "prj-x"
			if _, err := f.review.Say(ctx, by, in); !errors.Is(err, actor.ErrUserOnly) {
				t.Errorf("%s %+v with a lane: %v", by, in, err)
			}
		}
		// An agent may not start a thread of talk, or may; either way no event.
		_, _, _ = f.review.StartThread(ctx, by, CommentInput{Change: f.change, Body: "a"})
		if _, _, err := f.review.StartThread(ctx, by, CommentInput{Change: f.change, Body: "a", Lane: "prj-x"}); err == nil {
			t.Errorf("%s started a thread with a lane", by)
		}
		if _, err := acceptPlanV(f.review, ctx, by, "prj-x", id, 1); err == nil {
			t.Errorf("%s accepted", by)
		}
		if _, err := f.review.EditPlan(ctx, by, "prj-x", id, 1, "y"); err == nil {
			t.Errorf("%s edited", by)
		}
	}
	for _, body := range []string{"案", "案 2"} {
		if err := f.putPlan(t, pubMCP, id, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.review.DiscardPlan(ctx, pubUser, id, 2); err != nil {
		t.Fatal(err)
	}
	if es := f.lastEvents(t, n); len(es) != 0 {
		t.Errorf("events: %+v", es)
	}
	if l := f.lane(t); l != "" {
		t.Errorf("lane %q", l)
	}
}

// Accepts of one plan at the same time (a and e from several TUIs): one wins, with one event
// and its lane.
func TestAttackConcurrentAccepts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
		t.Fatal(err)
	}
	n := len(f.lastEvents(t, 0))
	const writers = 8
	lanes := make([]review.Lane, writers)
	errs := make([]error, writers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range writers {
		lanes[i] = review.Lane("prj-" + string(rune('a'+i)))
		wg.Go(func() {
			<-start
			if i%2 == 0 {
				_, errs[i] = acceptPlanV(f.review, ctx, pubUser, lanes[i], id, 1)
			} else {
				_, errs[i] = f.review.EditPlan(ctx, pubUser, lanes[i], id, 1, "人の案")
			}
		})
	}
	close(start)
	wg.Wait()
	var won []review.Lane
	for i, err := range errs {
		switch {
		case err == nil:
			won = append(won, lanes[i])
		case !errors.Is(err, review.ErrNotProposal):
			t.Errorf("writer %d: %v", i, err)
		}
	}
	if len(won) != 1 {
		t.Fatalf("winners %v", won)
	}
	if es := f.lastEvents(t, n); len(es) != 1 || es[0].Kind != review.EventPlanAccepted {
		t.Errorf("events: %+v", es)
	}
	if l := f.lane(t); l != string(won[0]) {
		t.Errorf("lane %q, the winner %q", l, won[0])
	}
}

// Words of TUIs of different lanes at the same time: one line each, and the lane is the one of
// the first written.
func TestAttackConcurrentSaysFirstLaneStays(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 5 {
		f := newSendFix(t)
		const writers = 8
		ids := make([]string, writers)
		errs := make([]error, writers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range writers {
			wg.Go(func() {
				<-start
				lane := review.Lane("prj-" + string(rune('a'+i)))
				if i%2 == 0 {
					m, err := f.review.Say(ctx, pubUser, SayInput{Change: f.change, Body: "x", Lane: lane})
					ids[i], errs[i] = m.ID, err
				} else {
					_, m, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "x", Lane: lane})
					ids[i], errs[i] = m.ID, err
				}
			})
		}
		close(start)
		wg.Wait()
		of := map[string]string{}
		for i, err := range errs {
			if err != nil {
				t.Fatalf("writer %d: %v", i, err)
			}
			of[ids[i]] = "prj-" + string(rune('a'+i))
		}
		es := f.lastEvents(t, 0)
		if len(es) != writers {
			t.Fatalf("%d events", len(es))
		}
		if got, want := f.lane(t), of[es[0].Message]; got != want {
			t.Errorf("lane %q, the first written %q", got, want)
		}
		for _, e := range es {
			if _, ok := of[e.Message]; !ok {
				t.Errorf("a line twice or of no message: %+v", e)
			}
			delete(of, e.Message)
		}
	}
}
