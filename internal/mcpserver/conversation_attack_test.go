package mcpserver

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// No argument names the writer of post_message: whatever is passed in its place, what is
// written is the server's agent's, and a body that is too long, a line without its path or a
// path that is no plain one is refused.
func TestPostMessageAttack(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	for _, key := range []string{"author", "by", "written_by", "actor", "user", "writer", "author_kind"} {
		_ = call(t, f.cs, "post_message", map[string]any{"change": id, "body": "x " + key, key: "user:tui"}, nil)
	}
	for name, args := range map[string]map[string]any{
		"64 KiB + 1":         {"change": id, "body": strings.Repeat("a", 65537)},
		"empty":              {"change": id, "body": ""},
		"spaces":             {"change": id, "body": "  \n"},
		"line only":          {"change": id, "body": "x", "line": 3},
		"path only":          {"change": id, "body": "x", "path": "a.go"},
		"negative line":      {"change": id, "body": "x", "path": "a.go", "line": -1},
		"line past the diff": {"change": id, "body": "x", "path": "a.go", "line": 6},
		"ESC in the path":    {"change": id, "body": "x", "path": "a\x1b[2J.go", "line": 3},
		"a path elsewhere":   {"change": id, "body": "x", "path": "../../etc/passwd", "line": 1},
		"another change":     {"change": "chg_nothere000000000000000000", "body": "x"},
		"a line as a string": {"change": id, "body": "x", "path": "a.go", "line": "3"},
	} {
		if res := call(t, f.cs, "post_message", args, nil); !res.IsError {
			t.Errorf("%s: taken", name)
		}
	}
	ms, err := f.user.Query.Messages(context.Background(), actor.UserTUI, id, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms.Messages {
		if m.Author.String() != "agent:mcp:claude" || m.AuthorKind != "agent" {
			t.Errorf("written as %q (%s): %q", m.Author, m.AuthorKind, m.Body)
		}
		if m.Path != "" && m.Path != "a.go" {
			t.Errorf("path %q", m.Path)
		}
	}
}

// Only the user's and agents' messages are read by an agent, never one of an unknown
// writer put in the store, and control characters of a stored row never come out.
func TestListMessagesAttack(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	if _, err := f.user.Review.Say(context.Background(), actor.UserTUI, app.SayInput{Change: id, Body: "見ました"}); err != nil {
		t.Fatal(err)
	}
	var ms readmodel.Messages
	res := call(t, f.cs, "list_messages", map[string]any{"change": id, "after": "msg_00000000000000000000000000"}, nil)
	if !res.IsError {
		t.Error("an unknown after was taken")
	}
	res = call(t, f.cs, "list_messages", map[string]any{"change": id, "after": "'; DROP TABLE agent_messages;--"}, nil)
	if !res.IsError {
		t.Error("an injected after was taken")
	}
	mustCall(t, f.cs, "list_messages", map[string]any{"change": id}, &ms)
	if len(ms.Messages) != 1 || ms.Messages[0].Body != "見ました" {
		t.Errorf("messages after the attempts: %+v", ms.Messages)
	}
	// A client of another name reads the same conversation (it is the change's).
	cs2 := connect(t, &Server{Agent: f.srv.Agent, Version: "test"}, "other-client")
	var ms2 readmodel.Messages
	mustCall(t, cs2, "list_messages", map[string]any{"change": id}, &ms2)
	if len(ms2.Messages) != 1 {
		t.Errorf("another client reads %d", len(ms2.Messages))
	}
}

// Writing that an agent was seen: never fails the call, and at most once a minute even when
// many calls come at once; a clock that goes back writes again, one that stands still does not.
func TestSeenAttack(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	var mu sync.Mutex
	now := time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)
	writes := 0
	failing := true
	f.srv.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	f.srv.Seen = func(time.Time) error {
		mu.Lock()
		defer mu.Unlock()
		writes++
		if failing {
			return errors.New("disk full")
		}
		return nil
	}
	// The write fails: the call still succeeds, and the failure is not told to the agent.
	res := call(t, f.cs, "list_messages", map[string]any{"change": id}, nil)
	if res.IsError || strings.Contains(text(res), "disk full") {
		t.Fatalf("a failed seen write changed the call: %s", text(res))
	}
	// Many at once within the minute: no more writes.
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = call(t, f.cs, "list_drafts", map[string]any{"change": id}, nil)
		}()
	}
	wg.Wait()
	mu.Lock()
	if writes != 1 {
		t.Errorf("%d writes in one minute", writes)
	}
	// 59 seconds: still none; 60: one.
	now = now.Add(59 * time.Second)
	mu.Unlock()
	mustCall(t, f.cs, "list_messages", map[string]any{"change": id}, nil)
	mu.Lock()
	if writes != 1 {
		t.Errorf("%d writes after 59 s", writes)
	}
	now = now.Add(time.Second)
	failing = false
	mu.Unlock()
	mustCall(t, f.cs, "list_messages", map[string]any{"change": id}, nil)
	mu.Lock()
	if writes != 2 {
		t.Errorf("%d writes after 60 s", writes)
	}
	// The clock goes back: it is written again, and the gate takes the new time.
	now = now.Add(-time.Hour)
	mu.Unlock()
	mustCall(t, f.cs, "list_messages", map[string]any{"change": id}, nil)
	mustCall(t, f.cs, "list_messages", map[string]any{"change": id}, nil)
	mu.Lock()
	defer mu.Unlock()
	if writes != 3 {
		t.Errorf("%d writes after the clock went back", writes)
	}
}

// propose_review's body cannot be given with discard, and is bounded like a reply (65,000
// bytes); a change that is the user's own takes none.
func TestProposeReviewBodyAttack(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	if res := call(t, f.cs, "propose_review", map[string]any{"change": id, "discard": true, "body": "x"}, nil); !res.IsError {
		t.Error("discard with a body")
	}
	if res := call(t, f.cs, "propose_review", map[string]any{"change": id, "body": strings.Repeat("a", 65001)}, nil); !res.IsError {
		t.Error("a body past 65,000 bytes")
	}
	if res := call(t, f.cs, "propose_review", map[string]any{"change": id, "body": "全体として良い"}, nil); !res.IsError {
		t.Error("a body proposed on a change of the user's own")
	}
	var ds readmodel.Drafts
	mustCall(t, f.cs, "list_drafts", map[string]any{"change": id}, &ds)
	if len(ds.Drafts) != 0 {
		t.Errorf("drafts: %+v", ds.Drafts)
	}
}
