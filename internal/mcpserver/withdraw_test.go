package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// withdrawRec records the withdrawing asked for; the rest is the fixture's own.
type withdrawRec struct {
	app.AgentReview
	by    actor.Actor
	calls []app.WithdrawInput
}

func (r *withdrawRec) WithdrawDraft(_ context.Context, by actor.Actor, in app.WithdrawInput) (bool, error) {
	r.by = by
	r.calls = append(r.calls, in)
	return false, nil
}

// draft_reply's discard (#316): thread, reason and request, and nothing else; what is not of
// that form reaches no use case.
func TestDraftReplyDiscard(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	var th readmodel.ThreadResult
	mustCall(t, f.cs, "add_comment", map[string]any{"change": id, "path": "a.go", "line": 3, "body": "x"}, &th)
	const req = "req_01J00000000000000000000000"
	with := func(more map[string]any) map[string]any {
		out := map[string]any{"thread": th.Thread.ID, "discard": true, "reason": "直った", "request": req}
		for k, v := range more {
			if out[k] = v; v == nil {
				delete(out, k)
			}
		}
		return out
	}
	// The rules themselves are the use case's (its own pull request: refused).
	for name, more := range map[string]map[string]any{
		"one's own":           nil,
		"a NUL in the reason": {"reason": "a\x00b"},
		"1,025 bytes":         {"reason": strings.Repeat("x", 1025)},
	} {
		if res := call(t, f.cs, "draft_reply", with(more), nil); !res.IsError {
			t.Errorf("%s: %s", name, text(res))
		}
	}

	rec := &withdrawRec{AgentReview: f.srv.Agent.Review}
	srv := &Server{Agent: f.srv.Agent, Version: "test"}
	srv.Agent.Review = rec
	cs := connect(t, srv, "claude")
	for name, tc := range map[string]struct {
		more map[string]any
		want string
	}{
		"no thread":      {map[string]any{"thread": nil, "change": id}, "thread・reason・request"},
		"no reason":      {map[string]any{"reason": nil}, "thread・reason・request"},
		"no request":     {map[string]any{"request": nil}, "thread・reason・request"},
		"a body":         {map[string]any{"body": "x"}, "とは一緒に渡せません"},
		"a plan":         {map[string]any{"plan": "x"}, "とは一緒に渡せません"},
		"a title":        {map[string]any{"new_title": "x"}, "とは一緒に渡せません"},
		"an empty body":  {map[string]any{"new_body": ""}, "とは一緒に渡せません"},
		"a base":         {map[string]any{"base": "x"}, "とは一緒に渡せません"},
		"a place":        {map[string]any{"path": "a.go", "line": 3}, "とは一緒に渡せません"},
		"a side":         {map[string]any{"side": "LEFT"}, "とは一緒に渡せません"},
		"only a reason":  {map[string]any{"discard": nil, "body": "x"}, "discard: true"},
		"discard: false": {map[string]any{"discard": false, "body": "x"}, "discard: true"},
	} {
		if res := call(t, cs, "draft_reply", with(tc.more), nil); !res.IsError || !strings.Contains(text(res), tc.want) {
			t.Errorf("%s: %s", name, text(res))
		}
	}
	if len(rec.calls) != 0 {
		t.Fatalf("reached the use case: %+v", rec.calls)
	}
	var out readmodel.ThreadResult
	mustCall(t, cs, "draft_reply", with(map[string]any{"reason": "a\x1b[2J"}), &out)
	if out.Thread.ID != th.Thread.ID || out.Thread.ReplyDraft != nil {
		t.Errorf("the result = %+v", out)
	}
	if rec.by != actor.AgentMCP("claude") || len(rec.calls) != 1 ||
		rec.calls[0] != (app.WithdrawInput{Thread: th.Thread.ID, Reason: "a\x1b[2J", Request: req}) {
		t.Errorf("%s asked for %+v", rec.by, rec.calls)
	}
}
