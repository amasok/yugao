package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (f *fixture) waitsRunning() int {
	f.srv.busy.mu.Lock()
	defer f.srv.busy.mu.Unlock()
	return f.srv.busy.n[waitsKey]
}

func (f *fixture) waitForWaits(t *testing.T, want int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for f.waitsRunning() != want {
		if time.Now().After(deadline) {
			t.Fatalf("%d waits running, want %d", f.waitsRunning(), want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Cancelling the calls gives the places back, and refused calls (a fifth, bad input) never
// keep one.
func TestListMessagesWaitAttackCancelFreesPlaces(t *testing.T) {
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	for round := 0; round < 2; round++ {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{}, maxWaits)
		for range maxWaits {
			go func() {
				_, _ = f.cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_messages",
					Arguments: map[string]any{"change": id, "wait_sec": 600}})
				done <- struct{}{}
			}()
		}
		f.waitForWaits(t, maxWaits)
		// The fifth is refused at once, and takes nothing.
		res := call(t, f.cs, "list_messages", map[string]any{"change": id, "wait_sec": 1}, nil)
		if !res.IsError || !strings.Contains(text(res), "同時に多すぎます") {
			t.Fatalf("round %d fifth: %s", round, text(res))
		}
		// An explicit wait_sec 0 reads even when full, with no status.
		res = call(t, f.cs, "list_messages", map[string]any{"change": id, "wait_sec": 0}, nil)
		if res.IsError || strings.Contains(text(res), `"status"`) {
			t.Fatalf("round %d wait_sec 0: %s", round, text(res))
		}
		if f.waitsRunning() != maxWaits {
			t.Fatalf("refused calls changed the places: %d", f.waitsRunning())
		}
		cancel()
		for range maxWaits {
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("a cancelled wait did not return")
			}
		}
		f.waitForWaits(t, 0)
	}
	// After the cancels a wait runs again.
	var ms readmodel.Messages
	mustCall(t, f.cs, "list_messages", map[string]any{"change": id, "wait_sec": 1}, &ms)
	if ms.Status != readmodel.MessagesTimeout {
		t.Fatalf("after cancels: %+v", ms)
	}
	f.waitForWaits(t, 0)
}

// Refused inputs return their place at once: wait_sec out of range or an after not there,
// repeated more than maxWaits times, never fill the places.
func TestListMessagesWaitAttackRefusalsKeepNoPlace(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	for i := 0; i < maxWaits*3; i++ {
		call(t, f.cs, "list_messages", map[string]any{"change": id, "wait_sec": 601}, nil)
		call(t, f.cs, "list_messages", map[string]any{"change": id, "after": "msg_01J00000000000000000000000", "wait_sec": 5}, nil)
		call(t, f.cs, "list_messages", map[string]any{"change": "pr:999", "wait_sec": 5}, nil)
	}
	// Wrong types are refused by the schema.
	for _, w := range []any{1.5, "5", true, nil} {
		res := call(t, f.cs, "list_messages", map[string]any{"change": id, "wait_sec": w}, nil)
		if w == nil {
			continue
		}
		if !res.IsError {
			t.Errorf("wait_sec %v accepted: %s", w, text(res))
		}
	}
	if n := f.waitsRunning(); n != 0 {
		t.Fatalf("%d places kept", n)
	}
}

// A text the user's command answered (agent:ask) and a user's say are told apart: the agent
// that waits is shown only the user's.
func TestListMessagesWaitAttackAskNotShown(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	var out readmodel.MessageResult
	mustCall(t, f.cs, "post_message", map[string]any{"change": id, "body": "mine"}, &out)
	done := make(chan readmodel.Messages, 1)
	go func() {
		var got readmodel.Messages
		mustCall(t, f.cs, "list_messages", map[string]any{"change": id, "after": out.Message.ID, "wait_sec": 20}, &got)
		done <- got
	}()
	f.waitForWaits(t, 1)
	if _, err := f.user.Review.Say(context.Background(), actor.UserTUI, app.SayInput{Change: id, Body: "visible"}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got.Status != readmodel.MessagesSaid || len(got.Messages) != 1 || got.Cursor != got.Messages[0].ID {
			t.Fatalf("got %+v", got)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("not woken")
	}
}
