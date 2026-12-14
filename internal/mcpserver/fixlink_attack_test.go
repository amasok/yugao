package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

func bigFile(tag string) string {
	var b strings.Builder
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&b, "%s %05d %s\n", tag, i, strings.Repeat("x", 90))
	}
	return b.String()
}

// A cursor belongs to the range, the thread and the fix commits it was made for: it is
// refused with another range, another thread (even with the same commits) and after the
// thread got another fix commit.
func TestAttackCursorBoundToRangeAndThread(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\n三\n4\n5\n")
	id := f.start(t)
	ctx := context.Background()
	th1 := f.handOff(t, "一つ目")
	th2s, err := f.srv.Review.AddComment(ctx, actor.AgentMCP("claude-code"), app.CommentInput{Change: id, Body: "二つ目", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	th2 := string(th2s.ID)
	f.repo.Write("big1.txt", bigFile("one"))
	f.repo.Commit("big one\n\nYugao-Thread: " + th1 + "\nYugao-Thread: " + th2)
	f.repo.Write("big2.txt", bigFile("two"))
	f.repo.Commit("big two\n\nYugao-Thread: " + th1 + "\nYugao-Thread: " + th2)
	var req readmodel.RequestResult
	mustCall(t, f.cs, "request_review", map[string]any{"change": id}, &req)

	var first readmodel.Diff
	mustCall(t, f.cs, "get_diff", map[string]any{"range": "thread", "thread": th1}, &first)
	if first.Cursor == "" {
		t.Fatalf("no cursor: %d files, truncated %v", len(first.Files), first.Truncated)
	}
	ok := map[string]any{"range": "thread", "thread": th1, "cursor": first.Cursor}
	if res := call(t, f.cs, "get_diff", ok, nil); res.IsError {
		t.Fatalf("the right cursor: %.200s", text(res))
	}
	for name, args := range map[string]map[string]any{
		"another thread, same commits": {"range": "thread", "thread": th2, "cursor": first.Cursor},
		"the all range":                {"change": id, "range": "all", "cursor": first.Cursor},
		"the default range":            {"change": id, "cursor": first.Cursor},
		"since_review":                 {"change": id, "range": "since_review", "cursor": first.Cursor},
	} {
		if res := call(t, f.cs, "get_diff", args, nil); !res.IsError {
			t.Errorf("%s: cursor taken: %.100s", name, text(res))
		}
	}
	// A cursor of all is not good for thread.
	var all readmodel.Diff
	mustCall(t, f.cs, "get_diff", map[string]any{"change": id}, &all)
	if all.Cursor != "" {
		if res := call(t, f.cs, "get_diff", map[string]any{"range": "thread", "thread": th1, "cursor": all.Cursor}, nil); !res.IsError {
			t.Errorf("a cursor of all taken by thread: %.100s", text(res))
		}
	}
	// A third fix commit appears: the commits the cursor knew are not the ones now.
	f.repo.Write("a.go", "1\n2\n三\n四\n5\n")
	three := f.repo.Commit("three")
	mustCall(t, f.cs, "mark_addressed", map[string]any{"thread": th1, "commits": []string{three}}, nil)
	if res := call(t, f.cs, "get_diff", ok, nil); !res.IsError {
		t.Errorf("a cursor made before another fix commit was linked: %.100s", text(res))
	}
}
