package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on the tools' repo, the reading tools (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md
// 4 章): no store made by a reading tool, nothing of this computer in a result, a cursor
// of one repository used on another.

// readingTools is every reading tool's arguments for repo and change.
func readingTools(repo, change string) map[string]map[string]any {
	return map[string]map[string]any{
		"get_review":     {"repo": repo, "change": change},
		"list_threads":   {"repo": repo, "change": change},
		"get_diff":       {"repo": repo, "change": change},
		"get_approval":   {"repo": repo, "change": change},
		"get_status":     {"repo": repo},
		"list_approvals": {"repo": repo},
		// The waiting tool and the page opened read too (段 b).
		"wait_for_review": {"repo": repo, "change": change, "timeout_sec": 1},
		"open_in_tui":     {"repo": repo, "web": true, "target": "acme/web:" + change},
	}
}

// askAbout calls the prompt ask_review with repo and change (its error is not looked at).
func askAbout(cs *mcp.ClientSession, repo, change string) {
	_, _ = cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: askPromptName,
		Arguments: map[string]string{"question": "q", "repo": repo, "change": change}})
}

func notThere(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s: .git/yugao is there (%v)", dir, err)
	}
}

// A repository allowed with no store: no reading tool makes one, however it is called.
func TestReposAttackReadingToolsMakeNoStore(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	if err := os.RemoveAll(filepath.Join(f.web.Dir, ".git", "yugao")); err != nil {
		t.Fatal(err)
	}
	srv := f.server(t, f.book(t, f.home))
	srv.OpenPage = (&pageSpy{}).open
	cs := connect(t, srv, "c")
	for i := 0; i < 2; i++ {
		for tool, args := range readingTools("acme/web", f.webID) {
			call(t, cs, tool, args, nil)
			notThere(t, f.web.Dir)
			if t.Failed() {
				t.Fatalf("after %s", tool)
			}
		}
		askAbout(cs, "acme/web", f.webID)
		notThere(t, f.web.Dir)
	}
	// A server outside a repository too.
	out := connect(t, &Server{Version: "test", Repos: f.book(t, nil), OpenPage: (&pageSpy{}).open}, "c")
	for tool, args := range readingTools("acme/web", f.webID) {
		call(t, out, tool, args, nil)
	}
	askAbout(out, "acme/web", f.webID)
	call(t, out, "get_status", nil, nil)
	call(t, out, "list_repos", nil, nil)
	notThere(t, f.web.Dir)
}

// Nothing of this computer is in any result or error: not the home, the registration's
// paths, nor the common directories (a broken store, a repository gone, a store of
// another version, outside a repository).
func TestReposAttackNoPathInResults(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"broken store", "folder gone", "not a database file"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f := newReposFix(t, `"acme/web"`)
			forbidden := []string{
				env.Get(f.e, "HOME"), filepath.Dir(f.web.Dir), f.web.Dir, f.api.Dir, f.web.CommonDir(), f.api.CommonDir(),
				xdg.ConfigDir(f.e), xdg.StateDir(f.e),
			}
			switch how {
			case "broken store":
				if err := os.WriteFile(filepath.Join(f.web.Dir, ".git", "yugao", "yugao.db"), []byte("garbage "+f.web.Dir), 0o600); err != nil {
					t.Fatal(err)
				}
			case "folder gone":
				if err := os.Rename(f.web.Dir, f.web.Dir+"-moved"); err != nil {
					t.Fatal(err)
				}
			case "not a database file":
				if err := os.Truncate(filepath.Join(f.web.Dir, ".git", "yugao", "yugao.db"), 0); err != nil {
					t.Fatal(err)
				}
			}
			check := func(label, s string) {
				for _, p := range forbidden {
					if p != "" && strings.Contains(s, p) {
						t.Errorf("%s holds %q:\n%s", label, p, s)
					}
				}
			}
			servers := map[string]*Server{
				"home":    f.server(t, f.book(t, f.home)),
				"outside": {Version: "test", Repos: f.book(t, nil)},
			}
			for name, srv := range servers {
				cs := connect(t, srv, "c")
				for tool, args := range readingTools("acme/web", f.webID) {
					res := call(t, cs, tool, args, nil)
					check(name+" "+tool, text(res))
				}
				res := call(t, cs, "get_status", nil, nil)
				check(name+" get_status", text(res))
				res = call(t, cs, "list_repos", nil, nil)
				check(name+" list_repos", text(res))
				for _, repo := range []string{"acme/none", "acme/web/../x", "ACME/WEB"} {
					res = call(t, cs, "get_review", map[string]any{"repo": repo, "change": f.webID}, nil)
					check(name+" get_review "+repo, text(res))
				}
			}
		})
	}
}

// bigFix is reposFix with a diff of more than a page in each repository's change.
type bigFix struct {
	*reposFix
	apiID string
}

func newBigFix(t *testing.T) *bigFix {
	t.Helper()
	var base, big strings.Builder
	for i := 0; i < 2500; i++ {
		fmt.Fprintf(&base, "line %d %s\n", i, strings.Repeat("a", 150))
		fmt.Fprintf(&big, "line %d %s\n", i, strings.Repeat("b", 150))
	}
	build := func(r *gitfixture.Repo) {
		r.Write("a.go", base.String())
		r.Commit("base")
		r.Feature("feat/x", "a.go", big.String())
	}
	f := &reposFix{e: testenv.New(t)}
	f.api = gitfixture.Prepared(t, "mcpserver.repos.big:api", build)
	f.web = gitfixture.Prepared(t, "mcpserver.repos.big:web", build)
	newStore(t, f.api)
	newStore(t, f.web)
	reg := workspace.NewRegistry(xdg.ConfigDir(f.e), env.Get(f.e, "HOME"))
	for _, e := range []workspace.Entry{{GitHub: "acme/api", Path: f.api.Dir}, {GitHub: "acme/web", Path: f.web.Dir}} {
		if err := reg.Add(e, false); err != nil {
			t.Fatal(err)
		}
	}
	path := xdg.ConfigFile(f.e)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[mcp]\nrepos = [\"acme/web\", \"acme/api\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	start := func(dir string) string {
		s, err := wire.Open(ctx, dir, wire.WithEnv(f.e))
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		c, err := s.Agent().Review.StartReview(ctx, actor.AgentMCP("setup"), app.StartInput{Head: "feat/x", Title: "big"})
		if err != nil {
			t.Fatal(err)
		}
		return string(c.ID)
	}
	f.webID = start(f.web.Dir)
	b := &bigFix{reposFix: f, apiID: start(f.api.Dir)}
	var err error
	f.home, err = wire.OpenMCP(ctx, f.api.Dir, wire.WithEnv(f.e))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.home.Close() })
	return b
}

// A cursor made on one repository is refused on every other way of naming a repository:
// the other repository, the server's own (no repo) and its own scope spelled out; the
// same repository in other letters is the same.
func TestReposAttackCursorOfAnotherRepo(t *testing.T) {
	t.Parallel()
	f := newBigFix(t)
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")

	var web readmodel.Diff
	mustCall(t, cs, "get_diff", map[string]any{"repo": "acme/web", "change": f.webID}, &web)
	if web.Cursor == "" {
		t.Fatalf("no second page (%d files, truncated %v)", len(web.Files), web.Truncated)
	}
	var api readmodel.Diff
	mustCall(t, cs, "get_diff", map[string]any{"change": f.apiID}, &api)
	if api.Cursor == "" {
		t.Fatal("no second page of the home's diff")
	}

	bad := func(label string, args map[string]any) {
		t.Helper()
		res := call(t, cs, "get_diff", args, nil)
		if !res.IsError || !strings.Contains(text(res), errBadCursor.Error()) {
			t.Errorf("%s: %q", label, text(res))
		}
	}
	bad("web's cursor on acme/api", map[string]any{"repo": "acme/api", "change": f.apiID, "cursor": web.Cursor})
	bad("web's cursor on the home without repo", map[string]any{"change": f.apiID, "cursor": web.Cursor})
	bad("the home's cursor on acme/web", map[string]any{"repo": "acme/web", "change": f.webID, "cursor": api.Cursor})

	// The same repository, in other letters, takes it.
	var next readmodel.Diff
	mustCall(t, cs, "get_diff", map[string]any{"repo": "ACME/Web", "change": f.webID, "cursor": web.Cursor}, &next)
	if len(next.Files) == 0 {
		t.Error("the second page is empty")
	}
	// The home's own, with no repo.
	mustCall(t, cs, "get_diff", map[string]any{"change": f.apiID, "cursor": api.Cursor}, &next)
}
