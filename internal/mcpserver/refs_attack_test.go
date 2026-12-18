package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// change-refs (#216): wait_for_request and take_request carry the change's references
// (values only); finish_request's answer does not.
func TestAttackMCPRequestRefs(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	change := f.start(t)
	f.seedRequest(t, reqA, change, "reply", "queued", "[]", "")
	in := review.RefsInput{{Key: "prj", Op: review.RefSet, Value: "prj-x"}, {Key: "asana", Op: review.RefSet, Value: "desk:3f9a"},
		{Key: "jira", Op: review.RefUnset}}
	if _, err := f.user.Review.SetRefs(context.Background(), actor.UserTUI, change, in); err != nil {
		t.Fatal(err)
	}
	want := func(what, js string, refs bool) {
		t.Helper()
		if refs != strings.Contains(js, `"refs":{"asana":"desk:3f9a","prj":"prj-x"}`) {
			t.Errorf("%s: refs = %v: %s", what, refs, js)
		}
		if strings.Contains(js, "refs_by") || strings.Contains(js, "jira") {
			t.Errorf("%s shows the writers: %s", what, js)
		}
		if !refs && strings.Contains(js, `"refs"`) {
			t.Errorf("%s: %s", what, js)
		}
	}
	res := call(t, f.cs, "wait_for_request", map[string]any{"timeout_sec": 1}, nil)
	want("wait", text(res), true)
	res = call(t, f.cs, "take_request", map[string]any{"request": reqA}, nil)
	if res.IsError {
		t.Fatal(text(res))
	}
	want("take", text(res), true)
	res = call(t, f.cs, "finish_request", map[string]any{"request": reqA, "result": "done"}, nil)
	if res.IsError {
		t.Fatal(text(res))
	}
	want("finish", text(res), false)
}
