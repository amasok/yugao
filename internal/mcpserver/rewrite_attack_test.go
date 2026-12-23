package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the rewrite through the tools (#253): the proposed text stays out of every
// answer but the thread read alone, extra arguments give no power, and there is no tool that
// takes it.
func TestAttackRewriteTools(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	ov, err := f.user.Query.Overview(ctx, actor.UserTUI, id)
	if err != nil {
		t.Fatal(err)
	}
	th, _, err := f.user.Review.StartThread(ctx, actor.UserTUI, app.CommentInput{Change: id, Body: "題を短く", About: review.PartTitle, Base: ov.TextBase})
	if err != nil {
		t.Fatal(err)
	}
	thread := string(th.ID)
	const secret = "ヒミツの案の本文"
	var out readmodel.ThreadResult
	// Unknown arguments that would name another writer or accept it are refused or ignored.
	for _, extra := range []map[string]any{{"author": "user:tui"}, {"accept": true}, {"written_by": "user:tui"}} {
		args := map[string]any{"thread": thread, "plan": "p", "new_body": secret, "base": ov.TextBase}
		for k, v := range extra {
			args[k] = v
		}
		if res := call(t, f.cs, "draft_reply", args, nil); !res.IsError {
			t.Logf("accepted and ignored: %v", extra)
		}
	}
	mustCall(t, f.cs, "draft_reply", map[string]any{"thread": thread, "plan": "p", "new_body": secret, "base": ov.TextBase}, &out)
	if p := out.Thread.Plan; p == nil || p.State != "waiting" || !strings.HasPrefix(p.WrittenBy.String(), "agent:mcp:") {
		t.Fatalf("%+v", p)
	}
	after, err := f.user.Query.Overview(ctx, actor.UserTUI, id)
	if err != nil {
		t.Fatal(err)
	}
	if after.TextBase != ov.TextBase {
		t.Fatal("putting a rewrite wrote the texts")
	}
	for tool, args := range map[string]map[string]any{
		"list_threads":    {"change": id},
		"list_drafts":     {"change": id},
		"list_messages":   {"change": id},
		"get_review":      {"change": id},
		"wait_for_review": {"change": id, "timeout_sec": 1},
		"request_review":  {"change": id},
		"reply":           {"thread": thread, "body": "どうでしょう"},
		"mark_addressed":  {"thread": thread},
	} {
		res := call(t, f.cs, tool, args, nil)
		if strings.Contains(text(res), secret) {
			t.Errorf("%s leaks the proposed body: %s", tool, text(res))
		}
	}
	// Marked addressed by the agent itself, the talk still refuses its own rewriting.
	for _, args := range []map[string]any{{"change": id, "body": "x"}, {"change": id, "discard": true}} {
		if res := call(t, f.cs, "update_description", args, nil); !res.IsError {
			t.Errorf("update_description %v: %s", args, text(res))
		}
	}
	tools, err := f.cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		for _, w := range []string{"accept", "discard", "resolve", "reopen", "start_thread"} {
			if strings.Contains(tool.Name, w) {
				t.Errorf("a tool of the user's: %s", tool.Name)
			}
		}
	}
}
