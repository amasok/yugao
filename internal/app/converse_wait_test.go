package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The wait for the user's message (list_messages' wait_sec, openspec/changes/archive/2026-12-22-agent-watch
// design-wait.md 2 章, #241).

func (f *sendFix) say(t *testing.T, by string, body string) review.Message {
	t.Helper()
	w := pubMCP
	if by == "user" {
		w = pubUser
	}
	m, err := f.review.Say(context.Background(), w, SayInput{Change: f.change, Body: body})
	if err != nil {
		t.Fatalf("say: %v", err)
	}
	return m
}

// waitAsync starts a wait and returns where its answer comes.
func (f *sendFix) waitAsync(after string, d time.Duration) <-chan waitAnswer {
	ch := make(chan waitAnswer, 1)
	go func() {
		res, err := f.query.WaitMessages(context.Background(), pubMCP, f.change, after, d)
		ch <- waitAnswer{res, err}
	}()
	return ch
}

type waitAnswer struct {
	res readmodel.Messages
	err error
}

func TestWaitMessagesUserSays(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	first := f.say(t, "agent", "hello")
	ch := f.waitAsync(first.ID, 10*time.Second)
	time.Sleep(200 * time.Millisecond)
	f.say(t, "agent", "my own words do not wake me")
	time.Sleep(200 * time.Millisecond)
	said := f.say(t, "user", "a question")
	a := <-ch
	if a.err != nil {
		t.Fatal(a.err)
	}
	if a.res.Status != readmodel.MessagesSaid || a.res.Cursor != said.ID {
		t.Fatalf("status %q cursor %q, want said %s", a.res.Status, a.res.Cursor, said.ID)
	}
	// The agent's own message after after comes with the user's, in the order said.
	if len(a.res.Messages) != 2 || a.res.Messages[1].ID != said.ID || a.res.Messages[0].Body.String() != "my own words do not wake me" {
		t.Fatalf("messages %+v", a.res.Messages)
	}
	// The cursor read on loses nothing said right after.
	next := f.say(t, "user", "and another")
	res, err := f.query.WaitMessages(context.Background(), pubMCP, f.change, a.res.Cursor, MinWait)
	if err != nil || res.Status != readmodel.MessagesSaid || len(res.Messages) != 1 || res.Messages[0].ID != next.ID {
		t.Fatalf("next wait: %+v %v", res, err)
	}
}

func TestWaitMessagesAgentAloneTimesOut(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	first := f.say(t, "user", "before")
	f.say(t, "agent", "only the agent")
	// A proposal's records are the agent's: they do not end the wait.
	f.fillMessages(t, 1, string(review.MessageDiscarded), string(pubMCP))
	f.fillMessages(t, 1, string(review.MessageAccepted), string(pubMCP))
	f.fillMessages(t, 1, string(review.MessageEdited), string(pubMCP))
	res, err := f.query.WaitMessages(context.Background(), pubMCP, f.change, first.ID, MinWait)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != readmodel.MessagesTimeout || res.Cursor != first.ID || len(res.Messages) != 0 || res.Messages == nil {
		t.Fatalf("got %+v", res)
	}
	b, _ := json.Marshal(res)
	if !strings.Contains(string(b), `"messages":[]`) || !strings.Contains(string(b), `"status":"timeout"`) {
		t.Errorf("json %s", b)
	}
}

func TestWaitMessagesFromNow(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	f.say(t, "user", "old")
	last := f.say(t, "agent", "last")
	// Without after, what was said before the call is not returned.
	res, err := f.query.WaitMessages(context.Background(), pubMCP, f.change, "", MinWait)
	if err != nil || res.Status != readmodel.MessagesTimeout || res.Cursor != last.ID {
		t.Fatalf("from now: %+v %v", res, err)
	}
	ch := f.waitAsync("", 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	now := f.say(t, "user", "now")
	a := <-ch
	if a.err != nil || a.res.Status != readmodel.MessagesSaid || len(a.res.Messages) != 1 || a.res.Messages[0].ID != now.ID {
		t.Fatalf("got %+v %v", a.res, a.err)
	}
}

// A wait from now names no message the agent is not shown (agent:ask) as its cursor.
func TestWaitMessagesFromNowCursorHidesAsk(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	seen := f.say(t, "user", "shown")
	f.fillMessages(t, 1, string(review.MessageSay), "agent:ask")
	res, err := f.query.WaitMessages(context.Background(), pubMCP, f.change, "", MinWait)
	if err != nil || res.Status != readmodel.MessagesTimeout || res.Cursor != seen.ID {
		t.Fatalf("cursor %q, want %s: %+v %v", res.Cursor, seen.ID, res, err)
	}
	// Only agent:ask's: the cursor is the start, and the wait still starts after it.
	g := publishedReviewed(t, false)
	g.fillMessages(t, 1, string(review.MessageSay), "agent:ask")
	res, err = g.query.WaitMessages(context.Background(), pubMCP, g.change, "", MinWait)
	if err != nil || res.Cursor != readmodel.MessagesFromStart || len(res.Messages) != 0 {
		t.Fatalf("only agent:ask: %+v %v", res, err)
	}
}

func TestWaitMessagesEmptyConversationStart(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	res, err := f.query.WaitMessages(context.Background(), pubMCP, f.change, "", MinWait)
	if err != nil || res.Status != readmodel.MessagesTimeout || res.Cursor != readmodel.MessagesFromStart {
		t.Fatalf("empty: %+v %v", res, err)
	}
	// Said between two calls: the cursor start finds it.
	m := f.say(t, "user", "between")
	res, err = f.query.WaitMessages(context.Background(), pubMCP, f.change, res.Cursor, MinWait)
	if err != nil || res.Status != readmodel.MessagesSaid || len(res.Messages) != 1 || res.Messages[0].ID != m.ID {
		t.Fatalf("start: %+v %v", res, err)
	}
	// Messages takes start as from the start.
	all, err := f.query.Messages(context.Background(), pubMCP, f.change, readmodel.MessagesFromStart)
	if err != nil || len(all.Messages) != 1 || all.Status != "" || all.Cursor != "" {
		t.Fatalf("Messages start: %+v %v", all, err)
	}
}

func TestWaitMessagesRequestWakes(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	ch := f.waitAsync("", 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	f.askReply(t)
	a := <-ch
	if a.err != nil || a.res.Status != readmodel.MessagesSaid || len(a.res.Messages) != 1 || a.res.Messages[0].Kind != string(review.MessageRequest) {
		t.Fatalf("got %+v %v", a.res, a.err)
	}
}

func TestWaitMessagesRefusedAtOnce(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	ctx := context.Background()
	start := time.Now()
	var ie *InputError
	for _, d := range []time.Duration{0, -time.Second, MinWait - time.Millisecond, MaxMessageWait + time.Second} {
		if _, err := f.query.WaitMessages(ctx, pubMCP, f.change, "", d); !errors.As(err, &ie) || ie.Field != "timeout" {
			t.Errorf("timeout %v: %v", d, err)
		}
	}
	for _, after := range []string{"msg_01J00000000000000000000000", "x'; DROP TABLE agent_messages; --", "START"} {
		if _, err := f.query.WaitMessages(ctx, pubMCP, f.change, after, MaxMessageWait); !errors.As(err, &ie) || ie.Field != "after" {
			t.Errorf("after %q: %v", after, err)
		}
	}
	if _, err := f.query.WaitMessages(ctx, pubMCP, "pr:999", "", MaxMessageWait); !errors.As(err, &ie) || ie.Field != "change" {
		t.Errorf("a change not there: %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the refusals waited %v", d)
	}
}

// The message after names is removed while the wait runs (past 2,000 kept): the wait reads
// on from its position.
func TestWaitMessagesAfterRemovedMeanwhile(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	// As InsertMessage removes them, the oldest goes, never the last (whose rowid SQLite
	// would give again).
	gone := f.say(t, "agent", "to be removed")
	f.say(t, "agent", "kept")
	ch := f.waitAsync(gone.ID, 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	if _, err := f.sqlDB(t).Exec(`DELETE FROM agent_messages WHERE id = ?`, gone.ID); err != nil {
		t.Fatal(err)
	}
	m := f.say(t, "user", "still heard")
	a := <-ch
	if a.err != nil || a.res.Status != readmodel.MessagesSaid || len(a.res.Messages) != 2 || a.res.Messages[1].ID != m.ID {
		t.Fatalf("got %+v %v", a.res, a.err)
	}
}

func TestWaitMessagesStopsWithContext(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := f.query.WaitMessages(ctx, pubMCP, f.change, "", MaxMessageWait)
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the wait did not stop")
	}
}
