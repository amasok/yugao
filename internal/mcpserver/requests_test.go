package mcpserver

import (
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// wait_for_request answers timeout with an empty list when nothing was asked, refuses a
// wait past 10 minutes, and take_request / finish_request refuse a request that is not
// there (the round itself is app's: TestRequestRoundTrip).
func TestRequestToolsShape(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	f.start(t)
	var w readmodel.RequestWait
	mustCall(t, f.cs, "wait_for_request", map[string]any{"timeout_sec": 1}, &w)
	if w.Status != "timeout" || w.Requests == nil || len(w.Requests) != 0 {
		t.Errorf("wait_for_request = %+v", w)
	}
	for name, args := range map[string]map[string]any{
		"wait_for_request": {"timeout_sec": 601},
		"take_request":     {"request": "req_01J00000000000000000000000"},
		"finish_request":   {"request": "req_01J00000000000000000000000", "result": "done"},
	} {
		if res := call(t, f.cs, name, args, nil); !res.IsError {
			t.Errorf("%s %v was not refused", name, args)
		}
	}
	if res := call(t, f.cs, "finish_request", map[string]any{"request": "req_01J00000000000000000000000", "result": "ok"}, nil); !res.IsError {
		t.Error("a result of no kind was not refused")
	}
}
