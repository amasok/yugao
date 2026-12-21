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

// list_messages' wait_sec (openspec/changes/archive/2026-12-22-agent-watch design-wait.md 2 章, #241).

func TestListMessagesWaitSec(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	var out readmodel.MessageResult
	mustCall(t, f.cs, "post_message", map[string]any{"change": id, "body": "mine"}, &out)

	// wait_sec 0 is the read as it was: no status, no cursor.
	res := call(t, f.cs, "list_messages", map[string]any{"change": id, "wait_sec": 0}, nil)
	if res.IsError || strings.Contains(text(res), `"status"`) || strings.Contains(text(res), `"cursor"`) {
		t.Fatalf("wait_sec 0: %s", text(res))
	}
	// Out of range is refused, with no wait.
	for _, w := range []int{-1, 601} {
		res := call(t, f.cs, "list_messages", map[string]any{"change": id, "wait_sec": w}, nil)
		if !res.IsError || !strings.Contains(text(res), "wait_sec") {
			t.Errorf("wait_sec %d: %s", w, text(res))
		}
	}
	// An after not there is refused before the wait.
	start := time.Now()
	res = call(t, f.cs, "list_messages", map[string]any{"change": id, "after": "msg_01J00000000000000000000000", "wait_sec": 600}, nil)
	if !res.IsError || !strings.Contains(text(res), "after") || time.Since(start) > 5*time.Second {
		t.Errorf("after not there: %s", text(res))
	}

	// The agent's own message does not end it: timeout, the cursor as after.
	var ms readmodel.Messages
	mustCall(t, f.cs, "list_messages", map[string]any{"change": id, "wait_sec": 1}, &ms)
	if ms.Status != readmodel.MessagesTimeout || ms.Cursor != out.Message.ID || len(ms.Messages) != 0 {
		t.Fatalf("timeout: %+v", ms)
	}
	// The user's say ends it.
	done := make(chan readmodel.Messages, 1)
	go func() {
		var got readmodel.Messages
		mustCall(t, f.cs, "list_messages", map[string]any{"change": id, "after": ms.Cursor, "wait_sec": 20}, &got)
		done <- got
	}()
	time.Sleep(300 * time.Millisecond)
	m, err := f.user.Review.Say(context.Background(), actor.UserTUI, app.SayInput{Change: id, Body: "ねえ"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got.Status != readmodel.MessagesSaid || got.Cursor != m.ID || len(got.Messages) != 1 || got.Messages[0].AuthorKind != "user" {
			t.Fatalf("said: %+v", got)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the wait did not end")
	}
}

// list_messages' waits share the place of the other waits: a fifth is refused.
func TestListMessagesWaitSharesWaits(t *testing.T) {
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errs := make(chan error, maxWaits)
	for i := range maxWaits {
		tool, args := "list_messages", map[string]any{"change": id, "wait_sec": 30}
		if i%2 == 1 {
			tool, args = "wait_for_review", map[string]any{"change": id, "timeout_sec": 30}
		}
		go func() {
			_, err := f.cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
			errs <- err
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.srv.busy.mu.Lock()
		n := f.srv.busy.n[waitsKey]
		f.srv.busy.mu.Unlock()
		if n == maxWaits {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d waits running", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"list_messages", map[string]any{"change": id, "wait_sec": 1}},
		{"wait_for_request", map[string]any{"timeout_sec": 1}},
	} {
		res := call(t, f.cs, c.tool, c.args, nil)
		if !res.IsError || !strings.Contains(text(res), "同時に多すぎます") || !strings.Contains(text(res), "list_messages") {
			t.Errorf("%s one more: %s", c.tool, text(res))
		}
	}
	// A read with no wait takes no place.
	if res := call(t, f.cs, "list_messages", map[string]any{"change": id}, nil); res.IsError {
		t.Errorf("no wait: %s", text(res))
	}
	cancel()
	for range maxWaits {
		<-errs
	}
}
