package mcpserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The tools' repo (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 1・4 章), the writing and
// waiting tools and the prompt (段 b).

// allowMore registers dir as scope and writes [mcp] repos = repos again.
func (f *reposFix) allowMore(t *testing.T, scope, dir, repos string) {
	t.Helper()
	reg := workspace.NewRegistry(xdg.ConfigDir(f.e), env.Get(f.e, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: scope, Path: dir}, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(xdg.ConfigFile(f.e), []byte("[mcp]\nrepos = ["+repos+"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// changesOf is the changes of the repository dir, read by the user.
func (f *reposFix) changesOf(t *testing.T, dir string) []readmodel.ChangeSummary {
	t.Helper()
	s, err := wire.Open(context.Background(), dir, wire.WithEnv(f.e))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cs, err := s.Agent().Query.Changes(context.Background(), actor.UserTUI)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

// Every tool but list_repos takes repo when [mcp] repos is not empty.
func TestReposEveryToolTakesRepo(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	schemas := toolSchemas(t, connect(t, f.server(t, f.book(t, f.home)), "c"))
	for _, name := range ToolNamesFor(true) {
		if name == "list_repos" {
			continue
		}
		if !strings.Contains(schemas[name], `"repo"`) {
			t.Errorf("%s does not take repo", name)
		}
	}
}

// The writing tools with repo write the store of that repository only, as the agent.
func TestReposWritingTools(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	srv := f.server(t, f.book(t, f.home))
	cs := connect(t, srv, "claude-code")
	ctx := context.Background()

	var th readmodel.ThreadResult
	mustCall(t, cs, "add_comment", map[string]any{"repo": "ACME/Web", "change": f.webID, "body": "見て", "path": "a.go", "line": 3}, &th)
	var cm readmodel.CommentResult
	mustCall(t, cs, "reply", map[string]any{"repo": "acme/web", "thread": th.Thread.ID, "body": "返信"}, &cm)
	if cm.Comment.Author.String() != string(actor.AgentMCP("claude-code")) {
		t.Errorf("reply's writer = %q", cm.Comment.Author)
	}
	var desc readmodel.DescribeResult
	mustCall(t, cs, "update_description", map[string]any{"repo": "acme/web", "change": f.webID, "title": "web change 2"}, &desc)
	var prop readmodel.ProposeResult
	mustCall(t, cs, "propose_reviewers", map[string]any{"repo": "acme/web", "change": f.webID, "reviewers": []string{"octocat"}}, &prop)

	// Written in web's store: the thread, its reply and the title.
	web, err := wire.Open(ctx, f.web.Dir, wire.WithEnv(f.e))
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close()
	got, err := web.Agent().Query.Thread(ctx, actor.UserTUI, th.Thread.ID)
	if err != nil || len(got.Comments) != 2 {
		t.Fatalf("web's thread = %+v, %v", got, err)
	}
	if d, err := web.Agent().Query.Detail(ctx, actor.UserTUI, f.webID); err != nil || d.Title != "web change 2" {
		t.Errorf("web's change = %+v, %v", d.ChangeSummary, err)
	}
	// Not in the home's: the thread is not found there, and it has no change.
	if res := call(t, cs, "reply", map[string]any{"thread": th.Thread.ID, "body": "x"}, nil); !res.IsError {
		t.Error("web's thread found in the home")
	}
	if chs, err := f.home.Agent().Query.Changes(ctx, actor.UserTUI); err != nil || len(chs) != 0 {
		t.Errorf("the home's changes = %+v, %v", chs, err)
	}

	// wait_for_review of web's change: it is the user's turn there, so it times out.
	var w readmodel.WaitResult
	mustCall(t, cs, "wait_for_review", map[string]any{"repo": "acme/web", "change": f.webID, "timeout_sec": 1}, &w)
	if w.Status != "timeout" {
		t.Errorf("wait = %+v", w)
	}
	// sync_reviews of web's change: not published, refused by the use case (not by repo).
	res := call(t, cs, "sync_reviews", map[string]any{"repo": "acme/web", "change": f.webID}, nil)
	if !res.IsError || strings.Contains(text(res), "repo") {
		t.Errorf("sync_reviews = %q", text(res))
	}
	// Not allowed: refused with the same words, nothing written.
	res = call(t, cs, "add_comment", map[string]any{"repo": "acme/zzz", "change": f.webID, "body": "x"}, nil)
	if !res.IsError || text(res) != i18n.Message(i18n.Ja, wire.ErrRepoNotAllowed) {
		t.Errorf("not allowed = %q", text(res))
	}
}

// start_review with repo on an allowed repository with no store makes its store there.
func TestReposStartReviewMakesStore(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	fresh := gitfixture.Prepared(t, "mcpserver.repos:fresh", func(r *gitfixture.Repo) {
		r.Write("a.go", "1\n2\n3\n")
		r.Commit("base")
		r.Feature("feat/x", "a.go", "1\n2\nthree\n")
	})
	f.allowMore(t, "acme/fresh", fresh.Dir, `"acme/web", "acme/fresh"`)
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")
	if _, err := os.Lstat(filepath.Join(fresh.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a store before: %v", err)
	}
	// A bad input is refused before the store is made.
	if res := call(t, cs, "start_review", map[string]any{"repo": "acme/fresh", "head": "feat/x"}, nil); !res.IsError {
		t.Fatal("no title taken")
	}
	if _, err := os.Lstat(filepath.Join(fresh.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a store made for a refused input: %v", err)
	}
	var out readmodel.ChangeResult
	mustCall(t, cs, "start_review", map[string]any{"repo": "acme/fresh", "head": "feat/x", "title": "fresh"}, &out)
	if chs := f.changesOf(t, fresh.Dir); len(chs) != 1 || chs[0].ID != out.Change.ID {
		t.Errorf("fresh's changes = %+v", chs)
	}
	if chs := f.changesOf(t, f.web.Dir); len(chs) != 1 {
		t.Errorf("web's changes = %+v", chs)
	}
}

// Outside a repository: the writing and waiting tools and the prompt need repo, and work
// with it.
func TestReposOutsideWriting(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil), OpenPage: (&pageSpy{}).open}, "c")
	want := i18n.Message(i18n.Ja, ErrRepoRequired)
	for tool, args := range map[string]map[string]any{
		"add_comment":        {"change": f.webID, "body": "x"},
		"reply":              {"thread": "x", "body": "x"},
		"mark_addressed":     {"thread": "x", "body": "x"},
		"request_review":     {"change": f.webID},
		"wait_for_review":    {"change": f.webID, "timeout_sec": 1},
		"update_description": {"change": f.webID, "title": "x"},
		"draft_reply":        {"thread": "x", "body": "x"},
		"propose_reviewers":  {"change": f.webID, "reviewers": []string{}},
		"sync_reviews":       {"change": f.webID},
		"open_in_tui":        {"web": true, "target": "acme/web:" + f.webID},
	} {
		if res := call(t, cs, tool, args, nil); !res.IsError || text(res) != want {
			t.Errorf("%s = %q", tool, text(res))
		}
	}
	_, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: askPromptName, Arguments: map[string]string{"question": "q"}})
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("prompt = %v", err)
	}
	var th readmodel.ThreadResult
	mustCall(t, cs, "add_comment", map[string]any{"repo": "acme/web", "change": f.webID, "body": "見て"}, &th)
	p, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: askPromptName,
		Arguments: map[string]string{"question": "q", "repo": "acme/web", "change": f.webID}})
	if err != nil {
		t.Fatal(err)
	}
	body := p.Messages[0].Content.(*mcp.TextContent).Text
	if !strings.Contains(body, "acme/web") || !strings.Contains(body, f.webID) {
		t.Errorf("prompt = %q", body)
	}
}

// The prompt takes repo only when [mcp] repos is not empty, and asks about that
// repository's change.
func TestReposPrompt(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")
	ps, err := cs.ListPrompts(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	has := false
	for _, a := range ps.Prompts[0].Arguments {
		has = has || a.Name == "repo"
	}
	if !has {
		t.Error("ask_review takes no repo")
	}
	p, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: askPromptName,
		Arguments: map[string]string{"question": "q", "repo": "acme/web", "change": f.webID}})
	if err != nil {
		t.Fatal(err)
	}
	if body := p.Messages[0].Content.(*mcp.TextContent).Text; !strings.Contains(body, f.webID) {
		t.Errorf("prompt = %q", body)
	}
	// The home does not have web's change.
	if _, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: askPromptName,
		Arguments: map[string]string{"question": "q", "change": f.webID}}); err == nil {
		t.Error("web's change found in the home")
	}
	// Off: repo is refused (the second guard).
	off := connect(t, f.server(t, offBook{f.book(t, f.home)}), "c")
	if _, err := off.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: askPromptName,
		Arguments: map[string]string{"question": "q", "repo": "acme/web", "change": f.webID}}); err == nil {
		t.Error("off: repo taken")
	}
}

// open_in_tui's web: true with repo opens the screen of that repository's change, of its
// scope; without repo, the server's repository is another: not_allowed.
func TestReposOpenInWeb(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	srv := f.server(t, f.book(t, f.home))
	spy := &pageSpy{}
	srv.OpenPage = spy.open
	cs := connect(t, srv, "c")
	target := "acme/web:" + f.webID
	var out readmodel.TUIOpened
	mustCall(t, cs, "open_in_tui", map[string]any{"web": true, "target": target}, &out)
	if out.Delivered || out.Reason != "refused" || out.Detail != "not_allowed" || len(spy.got()) != 0 {
		t.Errorf("web's change from the home: %+v, asked %q", out, spy.got())
	}
	out = readmodel.TUIOpened{}
	mustCall(t, cs, "open_in_tui", map[string]any{"repo": "acme/web", "web": true, "target": target}, &out)
	if !out.Delivered || out.Via != "web" {
		t.Errorf("%+v", out)
	}
	if got := spy.got(); len(got) != 1 || got[0] != readmodel.WebPath("acme/web", f.webID) {
		t.Errorf("asked %q", got)
	}
}
