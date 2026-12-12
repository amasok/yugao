package mcpserver

import (
	"strings"
	"testing"
)

// start_review's pr (openspec/changes/archive/2026-12-06-review-others design-theirs.md 3.3): alone, and only
// where the server can read GitHub.
func TestStartReviewPRIsAlone(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	for _, args := range []map[string]any{
		{"pr": 2, "title": "x"},
		{"pr": 2, "head": "feat/x"},
		{"pr": 2, "body": "x"},
	} {
		res := call(t, f.cs, "start_review", args, nil)
		if !res.IsError || !strings.Contains(text(res), "一緒には渡せません") {
			t.Errorf("%v = %s", args, text(res))
		}
	}
	// This server has no sync: nothing is read from GitHub.
	if res := call(t, f.cs, "start_review", map[string]any{"pr": 2}, nil); !res.IsError {
		t.Errorf("pr without a sync = %s", text(res))
	}
	if res := call(t, f.cs, "start_review", map[string]any{}, nil); !res.IsError || !strings.Contains(text(res), "title") {
		t.Errorf("no title = %s", text(res))
	}
}

// pr:<n> names no change when there is none, and a bad number is refused.
func TestChangePRRef(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	for _, ref := range []string{"pr:2", "pr:0", "pr:-1", "pr:02", "pr:x", "pr:99999999999"} {
		if res := call(t, f.cs, "get_review", map[string]any{"change": ref}, nil); !res.IsError {
			t.Errorf("%s = %s", ref, text(res))
		}
	}
}
