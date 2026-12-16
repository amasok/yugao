package mcpserver

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// post_message writes as the server's agent whatever the arguments say (no argument chooses
// the writer); list_messages reads the user's and the agents' messages.
func TestPostMessageWriterIsTheServers(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	res := call(t, f.cs, "post_message", map[string]any{"change": id, "body": "見ました", "author": "user:tui"}, nil)
	if !res.IsError {
		// An argument the tool does not have is either refused or not used.
		var ms readmodel.Messages
		mustCall(t, f.cs, "list_messages", map[string]any{"change": id}, &ms)
		for _, m := range ms.Messages {
			if m.Author.String() != "agent:mcp:claude" {
				t.Errorf("written as %q", m.Author)
			}
		}
	}
	var out readmodel.MessageResult
	mustCall(t, f.cs, "post_message", map[string]any{"change": id, "body": "三行目です", "path": "a.go", "line": 3}, &out)
	if out.Message.Author.String() != "agent:mcp:claude" || out.Message.Path != "a.go" || out.Message.Line != 3 {
		t.Fatalf("post_message = %+v", out)
	}
	if _, err := f.user.Review.Say(context.Background(), actor.UserTUI, app.SayInput{Change: id, Body: "ありがとう"}); err != nil {
		t.Fatal(err)
	}
	var ms readmodel.Messages
	mustCall(t, f.cs, "list_messages", map[string]any{"change": id, "after": out.Message.ID}, &ms)
	if len(ms.Messages) != 1 || ms.Messages[0].AuthorKind != "user" || ms.Messages[0].Body != "ありがとう" {
		t.Errorf("after: %+v", ms.Messages)
	}
	// A line not in the diff is refused.
	if res := call(t, f.cs, "post_message", map[string]any{"change": id, "body": "x", "path": "a.go", "line": 99}, nil); !res.IsError {
		t.Error("a line not in the diff was taken")
	}
}

// list_drafts answers the change's drafts as the server's agent reads them (which drafts an
// agent is shown, the handed threads' only, is app's: TestDraftsHandedOnlyAttack).
func TestListDraftsShape(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	var ds readmodel.Drafts
	mustCall(t, f.cs, "list_drafts", map[string]any{"change": id}, &ds)
	if ds.ChangeID != id || ds.Drafts == nil {
		t.Errorf("list_drafts = %+v", ds)
	}
}

// Any tool call writes that an agent was seen, at most once a minute.
func TestToolCallMarksSeen(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	var mu sync.Mutex
	now := time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)
	var seen []time.Time
	f.srv.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	f.srv.Seen = func(at time.Time) error { mu.Lock(); defer mu.Unlock(); seen = append(seen, at); return nil }
	id := f.start(t)
	mustCall(t, f.cs, "list_messages", map[string]any{"change": id}, nil)
	mu.Lock()
	n := len(seen)
	now = now.Add(61 * time.Second)
	mu.Unlock()
	if n != 1 {
		t.Fatalf("two calls in a minute wrote %d times", n)
	}
	mustCall(t, f.cs, "list_drafts", map[string]any{"change": id}, nil)
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || !seen[1].Equal(now) {
		t.Errorf("after a minute: %v", seen)
	}
}
