package mcpserver

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// A request in one line (ask, #243) over MCP, on the change before its pull request: the
// wait and the take show kind ask, no pr and no threads; it is taken by one agent only.
func TestAskMCPBeforeThePR(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	change := f.start(t)
	f.seedRequest(t, reqA, change, "ask", "queued", "[]", "\x1b[31mCI を見て\x07")

	var raw map[string]any
	mustCall(t, f.cs, "wait_for_request", map[string]any{"timeout_sec": 1}, &raw)
	reqs, _ := raw["requests"].([]any)
	if raw["status"] != "queued" || len(reqs) != 1 {
		t.Fatalf("wait = %+v", raw)
	}
	r := reqs[0].(map[string]any)
	if r["kind"] != "ask" {
		t.Errorf("kind = %v", r["kind"])
	}
	if _, has := r["pr"]; has {
		t.Errorf("pr is not left out: %+v", r)
	}
	if n, _ := r["note"].(string); strings.ContainsAny(n, "\x1b\x07") || !strings.Contains(n, "CI を見て") {
		t.Errorf("note = %q", n)
	}
	if th, _ := r["threads"].([]any); th == nil || len(th) != 0 {
		t.Errorf("threads = %#v", r["threads"])
	}

	var got map[string]any
	mustCall(t, f.cs, "take_request", map[string]any{"request": reqA}, &got)
	tr, _ := got["request"].(map[string]any)
	if tr["kind"] != "ask" || tr["state"] != "taken" {
		t.Fatalf("take = %+v", got)
	}
	if _, has := tr["pr"]; has {
		t.Errorf("pr in take: %+v", tr)
	}
	if th, ok := got["threads"].([]any); !ok || len(th) != 0 {
		t.Errorf("threads = %#v", got["threads"])
	}
	if res := call(t, f.cs, "take_request", map[string]any{"request": reqA}, nil); !res.IsError {
		t.Error("an ask was taken twice")
	}
	// Narrowed to its change, a taken ask is no longer waited for.
	var w readmodel.RequestWait
	mustCall(t, f.cs, "wait_for_request", map[string]any{"change": change, "timeout_sec": 1}, &w)
	if w.Status != "timeout" || len(w.Requests) != 0 {
		t.Errorf("after the take: %+v", w)
	}
	var fin map[string]any
	mustCall(t, f.cs, "finish_request", map[string]any{"request": reqA, "result": "done", "note": "見た"}, &fin)
	if fin["state"] != "done" {
		if rq, _ := fin["request"].(map[string]any); rq == nil || rq["state"] != "done" {
			t.Errorf("finish = %+v", fin)
		}
	}
}
