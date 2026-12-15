package mcpserver

import (
	"strings"
	"testing"
)

// propose_review (#168 design.md 7 章): refused on one's own change and with discard and
// a proposal together, before anything is written; the input takes no writer.
func TestProposeReviewRefuses(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	res := call(t, f.cs, "propose_review", map[string]any{"change": id, "event": "COMMENT"}, nil)
	if !res.IsError || !strings.Contains(text(res), "ほかの人の PR ではありません") {
		t.Errorf("one's own change: %s", text(res))
	}
	for _, args := range []map[string]any{
		{"change": id, "discard": true, "event": "COMMENT"},
		{"change": id, "discard": true, "send_mode": "pending"},
		{"change": id, "discard": true, "reason": "x"},
	} {
		res := call(t, f.cs, "propose_review", args, nil)
		if !res.IsError || !strings.Contains(text(res), "一緒に渡せません") {
			t.Errorf("%v: %s", args, text(res))
		}
	}
	for _, args := range []map[string]any{
		{"change": id, "event": "COMMENT", "proposed_by": "user:tui"},
		{"change": id, "event": "COMMENT", "by": "user:tui"},
	} {
		if res := call(t, f.cs, "propose_review", args, nil); !res.IsError {
			t.Errorf("a writer in the input was taken: %v", args)
		}
	}
}
