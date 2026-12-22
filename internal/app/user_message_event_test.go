package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// The user's message and a plan accepted as events (#263, openspec/changes/archive/
// 2026-12-22-user-message-event design.md): one line each, the message's id and nothing of its text,
// thread or place, and the TUI's lane put on a change with none.

// lastEvents are the store's events after the first n.
func (f *sendFix) lastEvents(t *testing.T, n int) []review.Event {
	t.Helper()
	var es []review.Event
	if err := f.st.View(context.Background(), func(tx *store.Tx) error {
		var err error
		es, _, err = tx.Events(0, store.MaxEventsRead)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return es[min(n, len(es)):]
}

func (f *sendFix) lane(t *testing.T) string {
	t.Helper()
	var c review.Change
	if err := f.st.View(context.Background(), func(tx *store.Tx) error {
		var err error
		c, err = tx.Change(review.ChangeID(f.change))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return string(c.Lane)
}

// wantMessageEvent fails unless es is the one event kind of message id, by the user.
func wantMessageEvent(t *testing.T, what string, es []review.Event, kind review.EventKind, change, id string) {
	t.Helper()
	if len(es) != 1 {
		t.Errorf("%s: %d events, want 1: %+v", what, len(es), es)
		return
	}
	want := review.Event{Seq: es[0].Seq, At: es[0].At, Kind: kind, ChangeID: review.ChangeID(change), Message: id, By: review.EventByUser}
	if es[0] != want {
		t.Errorf("%s: %+v, want %+v", what, es[0], want)
	}
}

// Each way the user says something writes one user_message; the agent's word none.
func TestUserMessageEvents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	const secret = "token は xxx"
	var local string
	for _, c := range []struct {
		name string
		say  func() (review.Message, error)
	}{
		{"the conversation", func() (review.Message, error) {
			return f.review.Say(ctx, pubUser, SayInput{Change: f.change, Body: secret})
		}},
		{"a line", func() (review.Message, error) {
			return f.review.Say(ctx, pubUser, SayInput{Change: f.change, Body: secret, Path: "a.go", Line: 2})
		}},
		{"a new thread on a line", func() (review.Message, error) {
			th, m, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: secret, Path: "a.go", Line: 2})
			local = string(th.ID)
			return m, err
		}},
		{"a new thread on the whole", func() (review.Message, error) {
			_, m, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: secret})
			return m, err
		}},
		{"on a thread", func() (review.Message, error) {
			return f.review.Say(ctx, pubUser, SayInput{Thread: local, Body: secret})
		}},
	} {
		n := len(f.lastEvents(t, 0))
		m, err := c.say()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		wantMessageEvent(t, c.name, f.lastEvents(t, n), review.EventUserMessage, f.change, m.ID)
	}
	if got := f.lane(t); got != "" {
		t.Errorf("a TUI of no lane put %q", got)
	}
	n := len(f.lastEvents(t, 0))
	for _, in := range []SayInput{{Change: f.change, Body: "agent"}, {Thread: local, Body: "agent"}} {
		if _, err := f.review.Say(ctx, pubMCP, in); err != nil {
			t.Fatal(err)
		}
	}
	if es := f.lastEvents(t, n); len(es) != 0 {
		t.Errorf("the agent's words: %+v", es)
	}
	for _, w := range []string{"xxx", "a.go", local} {
		f.noText(t, w)
		if c := f.countRows(t, `SELECT count(*) FROM events WHERE instr(ifnull(message,'')||kind||change_id||ifnull(request,''), ?) > 0`, w); c != 0 {
			t.Errorf("the table has %q", w)
		}
	}
}

// A request is one agent_request: its message in the conversation is no user_message.
func TestRequestIsNoUserMessage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "ask", Note: "見て"}); err != nil {
		t.Fatal(err)
	}
	if es := f.lastEvents(t, 0); len(es) != 1 || es[0].Kind != review.EventAgentRequest || es[0].Message != "" {
		t.Errorf("events: %+v", es)
	}
}

// A word refused leaves neither the event nor the lane; said with the thread shown, it is
// one user_message and no thread_handed.
func TestUserMessageRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	n := len(f.lastEvents(t, 0))
	none := func(what string) {
		t.Helper()
		if es := f.lastEvents(t, n); len(es) != 0 {
			t.Errorf("%s: %+v", what, es)
		}
		if l := f.lane(t); l != "" {
			t.Errorf("%s: lane %q", what, l)
		}
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: line.ID, Body: "x", Lane: "prj-a"}); !errors.Is(err, ErrThreadNotShown) {
		t.Fatalf("not shown: %v", err)
	}
	none("a thread not shown")
	if _, err := f.review.Say(ctx, pubUser, SayInput{Change: f.change, Body: "x", Lane: "-bad"}); err == nil {
		t.Error("a lane not of its form was taken")
	}
	none("a bad lane")
	for _, by := range []actor.Actor{pubMCP, pubAgent} {
		if _, err := f.review.Say(ctx, by, SayInput{Change: f.change, Body: "x", Lane: "prj-a"}); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s with a lane: %v", by, err)
		}
		if _, err := f.review.AddComment(ctx, by, CommentInput{Change: f.change, Body: "x", Lane: "prj-a"}); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s's comment with a lane: %v", by, err)
		}
	}
	none("an agent's lane")

	m, err := f.review.Say(ctx, pubUser, SayInput{Thread: line.ID, Body: "x", Show: true, Lane: "prj-a"})
	if err != nil {
		t.Fatal(err)
	}
	wantMessageEvent(t, "shown", f.lastEvents(t, n), review.EventUserMessage, f.change, m.ID)
	if l := f.lane(t); l != "prj-a" {
		t.Errorf("shown: lane %q", l)
	}

	f2 := newSendFix(t)
	draft, err := f2.review.AddComment(ctx, pubUser, CommentInput{Change: f2.change, Body: "下書き", Lane: "prj-a"})
	if err != nil {
		t.Fatal(err)
	}
	if l := f2.lane(t); l != "" {
		t.Errorf("a draft put the lane %q", l)
	}
	if _, err := f2.review.Say(ctx, pubUser, SayInput{Thread: string(draft.ID), Body: "x", Lane: "prj-a"}); !errors.Is(err, ErrThreadHasDrafts) {
		t.Fatalf("drafts: %v", err)
	}
	f2.exec(t, `UPDATE changes SET state = 'closed'`)
	if _, err := f2.review.Say(ctx, pubUser, SayInput{Change: f2.change, Body: "x", Lane: "prj-a"}); !errors.Is(err, review.ErrChangeClosed) {
		t.Fatalf("closed: %v", err)
	}
	if _, _, err := f2.review.StartThread(ctx, pubUser, CommentInput{Change: f2.change, Body: "x", Lane: "prj-a"}); err == nil {
		t.Fatal("a thread on a closed change")
	}
	if es := f2.lastEvents(t, 0); len(es) != 0 || f2.lane(t) != "" {
		t.Errorf("refused: %+v, lane %q", es, f2.lane(t))
	}

	f3 := newSendFix(t)
	f3.fillMessages(t, review.MaxMessagesPerChange, "say", "user:tui")
	if _, err := f3.review.Say(ctx, pubUser, SayInput{Change: f3.change, Body: "x", Lane: "prj-a"}); !errors.Is(err, review.ErrTooManyMessages) {
		t.Fatalf("2,000 messages: %v", err)
	}
	if es := f3.lastEvents(t, 0); len(es) != 0 || f3.lane(t) != "" {
		t.Errorf("past 2,000: %+v, lane %q", es, f3.lane(t))
	}
}

// The TUI's lane is put on a change with none by each way of saying and of accepting a plan,
// and never over one there.
func TestUserMessagePutsLane(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	acts := map[string]func(f *sendFix, id string, lane review.Lane) error{
		"say": func(f *sendFix, _ string, l review.Lane) error {
			_, err := f.review.Say(ctx, pubUser, SayInput{Change: f.change, Body: "x", Lane: l})
			return err
		},
		"say on a thread": func(f *sendFix, id string, l review.Lane) error {
			_, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "x", Lane: l})
			return err
		},
		"start a thread": func(f *sendFix, _ string, l review.Lane) error {
			_, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "x", Lane: l})
			return err
		},
		"accept": func(f *sendFix, id string, l review.Lane) error {
			_, err := acceptPlanV(f.review, ctx, pubUser, l, id, 1)
			return err
		},
		"edit": func(f *sendFix, id string, l review.Lane) error {
			_, err := f.review.EditPlan(ctx, pubUser, l, id, 1, "人の案")
			return err
		},
	}
	for name, act := range acts {
		for _, c := range []struct{ has, tui, want review.Lane }{
			{"", "prj-b", "prj-b"}, {"prj-a", "prj-b", "prj-a"}, {"", "", ""}, {"prj-a", "", "prj-a"},
		} {
			t.Run(name+"/"+string(c.has)+"+"+string(c.tui), func(t *testing.T) {
				t.Parallel()
				f, id := localTalk(t)
				if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
					t.Fatal(err)
				}
				if c.has != "" {
					f.updateStore(t, func(tx Tx) error { return tx.SetChangeLane(review.ChangeID(f.change), c.has) })
				}
				if err := act(f, id, "-bad"); err == nil {
					t.Fatal("a lane not of its form was taken")
				}
				if err := act(f, id, c.tui); err != nil {
					t.Fatal(err)
				}
				if got := f.lane(t); got != string(c.want) {
					t.Errorf("lane %q, want %q", got, c.want)
				}
			})
		}
	}
}

// A plan accepted, as it is or edited, is one plan_accepted of its record, by the user
// though the record's author is the plan's writer; one refused or thrown away is none.
func TestPlanAcceptedEvents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, edit := range []bool{false, true} {
		f, id := localTalk(t)
		if err := f.putPlan(t, pubMCP, id, "案 1"); err != nil {
			t.Fatal(err)
		}
		if err := f.putPlan(t, pubMCP, id, "案 2"); err != nil {
			t.Fatal(err)
		}
		n := len(f.lastEvents(t, 0))
		accept := func(seen int, lane review.Lane) error {
			if edit {
				_, err := f.review.EditPlan(ctx, pubUser, lane, id, seen, "人の案")
				return err
			}
			_, err := acceptPlanV(f.review, ctx, pubUser, lane, id, seen)
			return err
		}
		if err := accept(1, "prj-a"); !errors.Is(err, review.ErrProposalMoved) {
			t.Fatalf("edit %v, a version before: %v", edit, err)
		}
		if es := f.lastEvents(t, n); len(es) != 0 || f.lane(t) != "" {
			t.Errorf("edit %v, refused: %+v, lane %q", edit, es, f.lane(t))
		}
		if err := accept(2, "prj-a"); err != nil {
			t.Fatal(err)
		}
		ms, err := f.query.Messages(ctx, pubMCP, f.change, "")
		if err != nil {
			t.Fatal(err)
		}
		rec := ms.Messages[len(ms.Messages)-1]
		kind, now := "accepted", "案 2"
		if edit {
			kind, now = "edited", "人の案"
		}
		if rec.Kind != kind || rec.ProposalKind != "plan" || rec.ProposalVersion != 2 || rec.Author.String() != string(pubMCP) {
			t.Errorf("edit %v: the record %+v", edit, rec)
		}
		wantMessageEvent(t, kind, f.lastEvents(t, n), review.EventPlanAccepted, f.change, rec.ID)
		if p := f.plan(t, id); p == nil || p.Body.String() != now || p.State != "accepted" {
			t.Errorf("edit %v: the plan now %+v", edit, p)
		}
		for _, w := range []string{"案", "a.go", id} {
			f.noText(t, w)
		}
		// Thrown away: none. The next one accepted: another.
		n++
		if err := f.review.DiscardAcceptedPlan(ctx, pubUser, id, 2); err != nil {
			t.Fatal(err)
		}
		if es := f.lastEvents(t, n); len(es) != 0 {
			t.Errorf("edit %v, thrown away: %+v", edit, es)
		}
		if err := f.putPlan(t, pubMCP, id, "案 3"); err != nil {
			t.Fatal(err)
		}
		if err := accept(3, ""); err != nil {
			t.Fatal(err)
		}
		if es := f.lastEvents(t, n); len(es) != 1 || es[0].Kind != review.EventPlanAccepted {
			t.Errorf("edit %v, the next plan: %+v", edit, es)
		}
	}
}

// Accepting, editing or throwing away a reply proposal is no event.
func TestReplyProposalIsNoEvent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, do := range map[string]func(f *sendFix, id string) error{
		"accept": func(f *sendFix, id string) error {
			_, err := f.review.AcceptSeen(ctx, pubUser, id, "返信案", 1)
			return err
		},
		"edit": func(f *sendFix, id string) error {
			_, err := f.review.EditAccept(ctx, pubUser, id, "人の返信", 1)
			return err
		},
		"discard": func(f *sendFix, id string) error { return f.review.Discard(ctx, pubUser, id, 1) },
	} {
		f := publishedReviewed(t, false)
		line := f.lineThread(t)
		if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: line.ID, Body: "どう?", Show: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.review.DraftReplyFor(ctx, pubMCP, line.ID, "返信案", "", ""); err != nil {
			t.Fatal(err)
		}
		n := len(f.lastEvents(t, 0))
		if err := do(f, line.ID); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if es := f.lastEvents(t, n); len(es) != 0 {
			t.Errorf("%s: %+v", name, es)
		}
	}
}

// From the line to the text (design.md 3 章): the message of the line before as after reads
// the next word, and an agent woken that never read the change reads it from start at once.
func TestUserMessageEventToText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.say(t, "user", "一つ目")
	f.say(t, "user", "二つ目")
	es := f.lastEvents(t, 0)
	if len(es) != 2 {
		t.Fatalf("events: %+v", es)
	}
	ms, err := f.query.Messages(ctx, pubMCP, f.change, es[0].Message)
	if err != nil || len(ms.Messages) != 1 || ms.Messages[0].ID != es[1].Message || ms.Messages[0].Body.String() != "二つ目" {
		t.Errorf("after the first: %+v %v", ms.Messages, err)
	}
	began := time.Now()
	w, err := f.query.WaitMessages(ctx, pubMCP, f.change, "start", 30*time.Second)
	if err != nil || w.Status != readmodel.MessagesSaid || len(w.Messages) != 2 || w.Messages[1].ID != es[1].Message {
		t.Errorf("from start: %+v %v", w, err)
	}
	if d := time.Since(began); d > 15*time.Second {
		t.Errorf("waited %v", d)
	}
}
