package mcpserver

import (
	"strings"
	"testing"
)

// draft_reply with a place: refused on one's own change (only another person's pull request
// takes a line draft), and a place with a thread is refused before anything is written
// (openspec/changes/archive/2026-12-06-review-others design-review.md 1 章).
func TestDraftReplyPlace(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	thread := f.handOff(t, "直して")
	res := call(t, f.cs, "draft_reply", map[string]any{"change": id, "path": "a.go", "line": 3, "body": "x"}, nil)
	if !res.IsError || !strings.Contains(text(res), "ほかの人の PR ではありません") {
		t.Errorf("a line draft on one's own change: %s", text(res))
	}
	res = call(t, f.cs, "draft_reply", map[string]any{"thread": thread, "path": "a.go", "line": 3, "body": "x"}, nil)
	if !res.IsError || !strings.Contains(text(res), "一緒に渡せません") {
		t.Errorf("a thread with a place: %s", text(res))
	}
}
