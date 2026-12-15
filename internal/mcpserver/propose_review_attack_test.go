package mcpserver

import (
	"strings"
	"testing"
	"time"
)

// propose_review is a counted write: it takes one of the hour's writes (even when it is
// refused after taking it, like the other write tools), and at the limit it refuses
// and changes nothing.
func TestProposeReviewCountsAsAWrite(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	now := time.Now()
	f.srv.Now = func() time.Time { return now }
	before := len(f.srv.writes.calls)
	call(t, f.cs, "propose_review", map[string]any{"change": id, "event": "COMMENT"}, nil)
	if n := len(f.srv.writes.calls); n != before+1 {
		t.Errorf("writes counted %d -> %d", before, n)
	}
	call(t, f.cs, "propose_review", map[string]any{"change": id, "discard": true}, nil)
	if n := len(f.srv.writes.calls); n != before+2 {
		t.Errorf("discard: writes counted %d -> %d", before, n)
	}
	for len(f.srv.writes.calls) < writesPerHour {
		f.srv.writes.calls = append(f.srv.writes.calls, now)
	}
	for _, args := range []map[string]any{
		{"change": id, "event": "COMMENT"},
		{"change": id, "discard": true},
	} {
		res := call(t, f.cs, "propose_review", args, nil)
		if !res.IsError || !strings.Contains(text(res), "書き込みが多すぎます") {
			t.Errorf("%v at the limit: %v %s", args, res.IsError, text(res))
		}
	}
}
