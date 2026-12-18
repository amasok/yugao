package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// change-refs (#216): wait_for_request and take_request carry the change's prj and asagao
// (values only); finish_request's answer does not.
func TestAttackMCPRequestRefs(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	change := f.start(t)
	f.seedRequest(t, reqA, change, "reply", "queued", "[]", "")
	p, a := "prj-x", "desk:3f9a"
	if _, err := f.user.Review.SetRefs(context.Background(), actor.UserTUI, change, review.RefsInput{Prj: &p, Asagao: &a}); err != nil {
		t.Fatal(err)
	}
	want := func(what, js string, refs bool) {
		t.Helper()
		if refs != (strings.Contains(js, `"prj":"prj-x"`) && strings.Contains(js, `"asagao":"desk:3f9a"`)) {
			t.Errorf("%s: refs = %v: %s", what, refs, js)
		}
		if strings.Contains(js, "prj_by") || strings.Contains(js, "asagao_by") {
			t.Errorf("%s shows the writers: %s", what, js)
		}
		if !refs && (strings.Contains(js, `"prj"`) || strings.Contains(js, `"asagao"`)) {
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
