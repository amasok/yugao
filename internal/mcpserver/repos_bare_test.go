package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// A repository registered in bare form, through the tools (openspec/changes/archive/2026-12-15-mcp-repos-bare
// design-mcp.md 1 章 and 5 章の段 b): the branch is named by head, change or thread, and
// the tools that run git refuse to guess it.
func TestReposBareThroughTools(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/infra"`)
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	b.Feature.Write("a.go", "1\n2\nthree\n")
	b.Feature.Commit("change a.go")
	reg := workspace.NewRegistry(xdg.ConfigDir(f.e), env.Get(f.e, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/infra", Path: b.Dir, Worktrees: workspace.Places{b.WorktreeDir}}, false); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")

	var repos readmodel.MCPRepos
	mustCall(t, cs, "list_repos", map[string]any{}, &repos)
	if len(repos.Repos) != 1 || repos.Repos[0] != (readmodel.MCPRepo{Scope: "acme/infra", Bare: true}) {
		t.Fatalf("list_repos = %+v", repos)
	}

	// Without the branch: refused as an argument's error, in fixed words.
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"get_review", map[string]any{"repo": "acme/infra"}},
		{"start_review", map[string]any{"repo": "acme/infra", "title": "X"}},
		{"get_diff", map[string]any{"repo": "acme/infra"}},
		{"list_threads", map[string]any{"repo": "acme/infra"}},
	} {
		res := call(t, cs, c.tool, c.args, nil)
		if !res.IsError || !strings.Contains(text(res), "bare の形") || strings.Contains(text(res), b.Dir) ||
			strings.Contains(text(res), b.WorktreeDir) {
			t.Errorf("%s: %s", c.tool, text(res))
		}
	}
	if res := call(t, cs, "start_review", map[string]any{"repo": "acme/infra", "head": "no-such", "title": "X"}, nil); !res.IsError ||
		strings.Contains(text(res), "no-such") || strings.Contains(text(res), b.WorktreeDir) {
		t.Errorf("no worktree: %s", text(res))
	}

	var started readmodel.ChangeResult
	mustCall(t, cs, "start_review", map[string]any{"repo": "acme/infra", "head": "feat/x", "title": "X"}, &started)
	id := started.Change.ID
	var detail readmodel.DetailResult
	mustCall(t, cs, "get_review", map[string]any{"repo": "acme/infra", "change": id}, &detail)
	if detail.Change.ID != id {
		t.Errorf("get_review = %+v", detail.Change)
	}
	mustCall(t, cs, "get_diff", map[string]any{"repo": "acme/infra", "change": "feat/x"}, nil)
	var th readmodel.ThreadResult
	mustCall(t, cs, "add_comment", map[string]any{"repo": "acme/infra", "change": id, "body": "note"}, &th)
	mustCall(t, cs, "reply", map[string]any{"repo": "acme/infra", "thread": th.Thread.ID, "body": "more"}, nil)
	mustCall(t, cs, "get_status", map[string]any{"repo": "acme/infra"}, nil)
	mustCall(t, cs, "list_approvals", map[string]any{"repo": "acme/infra"}, nil)

	// The prompt takes change or thread too, and refuses neither.
	if _, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "ask_review",
		Arguments: map[string]string{"repo": "acme/infra", "question": "why?"}}); err == nil || !strings.Contains(err.Error(), "bare の形") {
		t.Errorf("ask_review without a branch: %v", err)
	}
	if _, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "ask_review",
		Arguments: map[string]string{"repo": "acme/infra", "question": "why?", "thread": th.Thread.ID}}); err != nil {
		t.Errorf("ask_review on the thread: %v", err)
	}
}
