package wire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// The requests before the pull request on a real repository and store, over MCP
// (local-canvas design-ask.md): the agent reviews, the user asks a fix of what it found, the
// agent commits on the change's branch and finishes without commit. yugao makes no
// worktree, no branch and no commit, and runs no hook.

func TestAttackLocalReviewThenFix(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.repo.Switch("feat/x")

	// Every hook a worktree or a ref of yugao's would run leaves a mark.
	ran := filepath.Join(t.TempDir(), "ran")
	hooks := []string{}
	for _, name := range []string{"post-checkout", "reference-transaction", "pre-commit", "post-commit", "post-index-change"} {
		p := filepath.Join(f.repo.CommonDir(), "hooks", name)
		testenv.WriteScript(t, p, "#!/bin/sh\necho "+name+" >> '"+ran+"'\n")
		hooks = append(hooks, p)
	}
	gitState := func() string {
		return f.repo.Git("for-each-ref") + "\n--\n" + f.repo.Git("worktree", "list", "--porcelain")
	}
	quiet := func(before, what string) {
		t.Helper()
		if after := gitState(); after != before {
			t.Errorf("%s changed git:\n%s\nwant\n%s", what, after, before)
		}
		if b, err := os.ReadFile(ran); err == nil {
			t.Errorf("%s ran hooks: %s", what, b)
		}
		if _, err := os.Lstat(filepath.Join(f.repo.Dir, ".worktrees")); err == nil {
			t.Errorf("%s made .worktrees", what)
		}
	}
	before := gitState()

	m := f.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Version: "test"})
	call := func(name string, args map[string]any) (string, bool) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, err := json.Marshal(res.Content)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Content) == 1 {
			if tc, ok := res.Content[0].(*mcpsdk.TextContent); ok {
				return tc.Text, res.IsError
			}
		}
		return string(b), res.IsError
	}
	must := func(name string, args map[string]any) string {
		t.Helper()
		out, isErr := call(name, args)
		if isErr {
			t.Fatalf("%s: %s", name, out)
		}
		return out
	}
	noWorktree := func(what, out string) {
		t.Helper()
		if strings.Contains(out, `"worktree"`) || strings.Contains(out, f.repo.Dir) {
			t.Errorf("%s shows a worktree or a local path: %s", what, out)
		}
	}
	ask := func(in app.RequestInput) review.Request {
		t.Helper()
		req, err := f.s.Review.Request(ctx, actor.UserTUI, in)
		if err != nil {
			t.Fatalf("ask %s: %v", in.Kind, err)
		}
		return req
	}

	// The review.
	rv := ask(app.RequestInput{Change: f.change, Kind: "review"})
	out := must("take_request", map[string]any{"request": rv.ID})
	noWorktree("take review", out)
	must("add_comment", map[string]any{"change": f.change, "body": "ここが気になります", "path": "a.go", "line": 2})
	must("finish_request", map[string]any{"request": rv.ID, "result": "done"})
	quiet(before, "the review")

	// What it found is a thread the fix can be asked on, with a talk, and not of drafts.
	ov, err := f.s.Query.Overview(ctx, actor.UserTUI, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Threads) != 1 || ov.Threads[0].Talk == nil || ov.Threads[0].Talk.State != string(review.TalkOpen) ||
		len(ov.Threads[0].Comments) != 1 || ov.Threads[0].Comments[0].Draft {
		t.Fatalf("the review's thread: %+v", ov.Threads)
	}
	id := ov.Threads[0].ID

	// The fix.
	fx := ask(app.RequestInput{Change: f.change, Kind: "fix", Threads: []string{id}, Note: "お願いします"})
	if fx.Worktree != "" {
		t.Errorf("worktree %q", fx.Worktree)
	}
	out = must("take_request", map[string]any{"request": fx.ID})
	noWorktree("take fix", out)
	if !strings.Contains(out, `"branch":"feat/x"`) && !strings.Contains(out, `"branch": "feat/x"`) {
		t.Errorf("no branch: %s", out)
	}
	quiet(before, "asking and taking the fix")
	for _, result := range []string{"done", "failed"} {
		if out, isErr := call("finish_request", map[string]any{"request": fx.ID, "result": result, "commit": f.repo.OID("feat/x")}); !isErr || !strings.Contains(out, "commit なし") {
			t.Errorf("%s with a commit: %v %s", result, isErr, out)
		}
	}

	// The agent's own commit (its hooks are not yugao's).
	for _, p := range hooks {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	f.repo.Write("a.go", "1\nTwo\n3\n")
	fix := f.repo.Commit("fix\n\nYugao-Thread: " + id)
	after := gitState()
	if _, err := f.s.Review.Refresh(ctx, actor.UserTUI, f.change); err != nil {
		t.Fatal(err)
	}
	out = must("finish_request", map[string]any{"request": fx.ID, "result": "done", "note": "直しました"})
	noWorktree("finish", out)
	quiet(after, "refresh and finish")

	ov, err = f.s.Query.Overview(ctx, actor.UserTUI, f.change)
	if err != nil {
		t.Fatal(err)
	}
	th := ov.Threads[0]
	if th.State == string(review.ThreadResolved) || th.Talk.State != string(review.TalkOpen) ||
		len(th.FixCommits) != 1 || th.FixCommits[0].OID != fix {
		t.Errorf("after the fix: state %s, talk %+v, fixes %+v", th.State, th.Talk, th.FixCommits)
	}
	rs, err := f.s.Query.Requests(ctx, actor.UserTUI, f.change)
	if err != nil || len(rs.Requests) != 2 {
		t.Fatalf("requests %+v %v", rs, err)
	}
	for _, r := range rs.Requests {
		if r.State != "done" || r.Worktree != "" || r.ResultOID != "" || r.Accepted {
			t.Errorf("request %+v", r)
		}
	}
}
