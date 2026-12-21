package mcpserver

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// wait_for_request's change and lane (openspec/changes/archive/2026-12-22-agent-watch design-wait.md 3.1):
// they narrow, the server's --lane does not, and a change not there or a lane not of its
// form is refused; finish_request takes release (4 章).
func TestRequestMCPWaitNarrowed(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	change := f.start(t)
	f.seedRequest(t, reqA, change, "reply", "queued", "[]", "note")
	wait := func(args map[string]any) readmodel.RequestWait {
		t.Helper()
		args["timeout_sec"] = 1
		var w readmodel.RequestWait
		mustCall(t, f.cs, "wait_for_request", args, &w)
		return w
	}
	if w := wait(map[string]any{"change": change}); len(w.Requests) != 1 {
		t.Errorf("its change: %+v", w)
	}
	if w := wait(map[string]any{"lane": "prj-a"}); w.Status != "timeout" || len(w.Requests) != 0 {
		t.Errorf("a lane the change has not: %+v", w)
	}
	for name, args := range map[string]map[string]any{
		"a change not there":     {"change": "pr:999", "timeout_sec": 600},
		"a lane not of its form": {"lane": "-bad", "timeout_sec": 600},
	} {
		if res := call(t, f.cs, "wait_for_request", args, nil); !res.IsError {
			t.Errorf("%s was taken", name)
		}
	}
	// A server started with a lane does not narrow by it.
	srv2, err := wire.Open(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv2.Close() })
	cs2 := connect(t, &Server{Agent: srv2.Agent(), Version: "test", Lane: review.Lane("prj-z")}, "other")
	var w readmodel.RequestWait
	mustCall(t, cs2, "wait_for_request", map[string]any{"timeout_sec": 1}, &w)
	if len(w.Requests) != 1 {
		t.Errorf("the server's lane narrowed: %+v", w)
	}
	// Taken and released: back in the queue, shown released, only to a narrowed wait.
	mustCall(t, f.cs, "take_request", map[string]any{"request": reqA}, nil)
	if res := call(t, f.cs, "finish_request", map[string]any{"request": reqA, "result": "release"}, nil); !res.IsError {
		t.Error("release with no note")
	}
	var u readmodel.RequestUpdate
	mustCall(t, f.cs, "finish_request", map[string]any{"request": reqA, "result": "release", "note": "担当外"}, &u)
	if u.Request.State != "queued" || u.Request.ReleasedBy == "" || u.Request.TakenBy != "" || u.Request.ResultNote.String() != "担当外" {
		t.Errorf("released = %+v", u.Request)
	}
	if w := wait(map[string]any{}); len(w.Requests) != 0 {
		t.Errorf("a released request to a wait not narrowed: %+v", w)
	}
	if w := wait(map[string]any{"change": change}); len(w.Requests) != 1 || w.Requests[0].ReleasedBy == "" {
		t.Errorf("a released request to a narrowed wait: %+v", w)
	}
}
