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

// A rewrite of the title and body through the tools (#253, openspec/changes/archive/2026-12-23-body-threads
// design.md 5 章): read alone with its texts and base, put with draft_reply, refused with a
// body or a place, listed without the texts, and update_description refused meanwhile.
func TestDraftReplyRewrite(t *testing.T) {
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
	var ths readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"thread": thread}, &ths)
	if len(ths.Threads) != 1 || ths.Threads[0].About == nil || ths.Threads[0].About.Base == "" {
		t.Fatalf("read alone: %+v", ths)
	}
	base := ths.Threads[0].About.Base
	in := func(more map[string]any) map[string]any {
		out := map[string]any{"thread": thread, "plan": "短くした", "new_title": "短い題", "base": base}
		for k, v := range more {
			if out[k] = v; v == nil {
				delete(out, k)
			}
		}
		return out
	}
	for name, c := range map[string]struct {
		in   map[string]any
		want string
	}{
		"with a body":        {in(map[string]any{"body": "返信"}), "一緒に渡せません"},
		"with a place":       {in(map[string]any{"thread": nil, "path": "a.go", "line": 3}), "一緒に渡せません"},
		"without a note":     {in(map[string]any{"plan": nil}), "plan"},
		"without a base":     {in(map[string]any{"base": nil}), "base"},
		"without texts":      {in(map[string]any{"new_title": nil}), "new_title か new_body"},
		"on an old base":     {in(map[string]any{"base": strings.Repeat("0", 64)}), "読み直して"},
		"a plan by itself":   {map[string]any{"thread": thread, "plan": "説明だけ"}, "new_title"},
		"update_description": {nil, "draft_reply"},
	} {
		tool, args := "draft_reply", c.in
		if args == nil {
			tool, args = "update_description", map[string]any{"change": id, "title": "x"}
		}
		if res := call(t, f.cs, tool, args, nil); !res.IsError || !strings.Contains(text(res), c.want) {
			t.Errorf("%s: %s", name, text(res))
		}
	}

	var out readmodel.ThreadResult
	mustCall(t, f.cs, "draft_reply", in(nil), &out)
	if p := out.Thread.Plan; p == nil || p.Rewrite == nil || !p.Rewrite.Title || p.Rewrite.Body || p.Rewrite.Stale || p.Rewrite.NewTitle != "" {
		t.Fatalf("the answer: %+v", out.Thread.Plan)
	}
	mustCall(t, f.cs, "list_threads", map[string]any{"thread": thread}, &ths)
	if rw := ths.Threads[0].Plan.Rewrite; rw.NewTitle != "短い題" || rw.NewBody != "" {
		t.Errorf("read alone: %+v", rw)
	}
	for tool, args := range map[string]map[string]any{"list_threads": {"change": id}, "list_drafts": {"change": id}} {
		res := call(t, f.cs, tool, args, nil)
		if s := text(res); res.IsError || strings.Contains(s, "短い題") || !strings.Contains(s, `"stale":false`) {
			t.Errorf("%s: %s", tool, s)
		}
	}
}
