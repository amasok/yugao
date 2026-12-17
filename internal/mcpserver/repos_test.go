package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The tools' repo (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 1・4 章), the reading tools
// (段 a).

// testBook makes wire.MCPRepos a RepoBook, as cmd/yugao's mcpRepoBook does.
type testBook struct{ m *wire.MCPRepos }

func (b testBook) Enabled() bool { return b.m.Enabled() }

func (b testBook) Lookup(ctx context.Context, repo string, t Target, write bool) (Face, func(), error) {
	s, rel, err := b.m.Lookup(ctx, repo, wire.MCPTarget(t), write)
	if err != nil {
		return Face{}, nil, err
	}
	return Face{Agent: s.Agent(), Status: s.Status, Approval: s.Approval, ApprovalList: s.ApprovalList}, rel, nil
}

func (b testBook) ReadOnly(ctx context.Context, repo string) (Face, error) {
	st, l, err := b.m.ReadOnly(ctx, repo)
	return Face{Status: st, ApprovalList: l}, err
}

func (b testBook) List(ctx context.Context) (readmodel.MCPRepos, error) { return b.m.List(ctx) }

func (b testBook) FolderStatus(ctx context.Context) (*app.Status, error) {
	return b.m.FolderStatus(ctx)
}

func (b testBook) Events(ctx context.Context, repo string) (*app.Events, error) {
	return b.m.Events(ctx, repo)
}

// offBook is a RepoBook whose [mcp] repos was empty at the start.
type offBook struct{ testBook }

func (offBook) Enabled() bool { return false }

// reposFix is acme/api (the server's own) and acme/web, each with a change of feat/x
// started, registered and allowed ([mcp] repos = repos).
type reposFix struct {
	e        env.Env
	api, web *gitfixture.Repo
	home     *wire.Services
	webID    string
}

func newReposFix(t *testing.T, repos string) *reposFix {
	t.Helper()
	build := func(r *gitfixture.Repo) {
		r.Write("a.go", "1\n2\n3\n")
		r.Commit("base")
		r.Feature("feat/x", "a.go", "1\n2\nthree\n")
	}
	f := &reposFix{e: testenv.New(t)}
	f.api = gitfixture.Prepared(t, "mcpserver.repos:api", build)
	f.web = gitfixture.Prepared(t, "mcpserver.repos:web", build)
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
	if err := os.WriteFile(path, []byte("[mcp]\nrepos = ["+repos+"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	user, err := wire.Open(ctx, f.web.Dir, wire.WithEnv(f.e))
	if err != nil {
		t.Fatal(err)
	}
	c, err := user.Agent().Review.StartReview(ctx, actor.AgentMCP("setup"), app.StartInput{Head: "feat/x", Title: "web change"})
	if err != nil {
		t.Fatal(err)
	}
	f.webID = string(c.ID)
	user.Close()
	f.home, err = wire.OpenMCP(ctx, f.api.Dir, wire.WithEnv(f.e))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.home.Close() })
	return f
}

func (f *reposFix) book(t *testing.T, home *wire.Services) testBook {
	t.Helper()
	m := wire.NewMCPRepos(context.Background(), home, wire.WithEnv(f.e))
	t.Cleanup(m.Close)
	return testBook{m}
}

func (f *reposFix) server(t *testing.T, book RepoBook) *Server {
	t.Helper()
	return &Server{Agent: f.home.Agent(), Status: f.home.Status, Approval: f.home.Approval, ApprovalList: f.home.ApprovalList,
		Version: "test", Repos: book}
}

func toolSchemas(t *testing.T, cs *mcp.ClientSession) map[string]string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, tl := range res.Tools {
		b, err := json.Marshal(tl.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		out[tl.Name] = string(b)
	}
	return out
}

// [mcp] repos empty at the start: the tools and their inputs are those of before, and
// repo passed is refused with nothing written.
func TestReposOffSchemaUnchanged(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	plain := toolSchemas(t, connect(t, f.server(t, nil), "c"))
	off := f.server(t, offBook{f.book(t, f.home)})
	offCS := connect(t, off, "c")
	if got := toolSchemas(t, offCS); !reflect.DeepEqual(got, plain) {
		t.Errorf("schemas differ:\n%v\n%v", got, plain)
	}
	names := []string{}
	for n, s := range plain {
		names = append(names, n)
		if strings.Contains(s, `"repo"`) {
			t.Errorf("%s takes repo: %s", n, s)
		}
	}
	if slices.Sort(names); !slices.Equal(names, slices.Sorted(slices.Values(ToolNamesFor(false)))) {
		t.Errorf("tools = %v", names)
	}
	for _, tool := range []string{"get_review", "list_threads", "get_status", "list_approvals", "get_approval"} {
		res, err := offCS.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: map[string]any{"repo": "acme/web"}})
		if err == nil && !res.IsError {
			t.Errorf("%s took repo", tool)
		}
	}
	// The second guard, behind the schema.
	if _, _, err := off.face(context.Background(), "acme/web", Target{}, false); err != ErrRepoArg {
		t.Errorf("face = %v", err)
	}
}

// [mcp] repos not empty: every reading tool takes repo, list_repos is there, and the
// instructions say so.
func TestReposReadingTools(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	srv := f.server(t, f.book(t, f.home))
	cs := connect(t, srv, "c")
	schemas := toolSchemas(t, cs)
	if len(schemas) != len(ToolNamesFor(true)) || schemas["list_repos"] == "" {
		t.Fatalf("tools = %v", schemas)
	}
	for _, tool := range []string{"get_review", "list_threads", "get_diff", "get_status", "get_approval", "list_approvals"} {
		if !strings.Contains(schemas[tool], `"repo"`) {
			t.Errorf("%s does not take repo", tool)
		}
	}
	if !strings.Contains(srv.instructions(), "list_repos") || strings.Contains(instructions, "list_repos") {
		t.Error("the instructions' paragraph")
	}

	var repos readmodel.MCPRepos
	mustCall(t, cs, "list_repos", nil, &repos)
	if len(repos.Repos) != 1 || repos.Repos[0].Scope != "acme/web" {
		t.Errorf("list_repos = %+v", repos)
	}
	var d readmodel.DetailResult
	mustCall(t, cs, "get_review", map[string]any{"repo": "ACME/web", "change": f.webID}, &d)
	if string(d.Change.ID) != f.webID || d.Change.Title != "web change" {
		t.Errorf("get_review = %+v", d.Change.ChangeSummary)
	}
	var ths readmodel.ThreadsResult
	mustCall(t, cs, "list_threads", map[string]any{"repo": "acme/web", "change": f.webID}, &ths)
	var diff readmodel.Diff
	mustCall(t, cs, "get_diff", map[string]any{"repo": "acme/web", "change": f.webID}, &diff)
	if len(diff.Files) != 1 {
		t.Errorf("get_diff = %+v", diff)
	}
	var st readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{"repo": "acme/web"}, &st)
	if len(st.Repos) != 1 || st.Repos[0].Scope != "acme/web" || len(st.Repos[0].Rows) != 1 {
		t.Errorf("get_status = %+v", st)
	}
	var list readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{"repo": "acme/web"}, &list)
	var ap readmodel.Approval
	mustCall(t, cs, "get_approval", map[string]any{"repo": "acme/web", "change": f.webID}, &ap)

	// The home's change is not found in web, nor web's in the home.
	res := call(t, cs, "get_review", map[string]any{"change": f.webID}, nil)
	if !res.IsError {
		t.Error("web's change found in the home")
	}
	// Not allowed: the same words, no input in them.
	res = call(t, cs, "get_review", map[string]any{"repo": "acme/zzz"}, nil)
	if !res.IsError || text(res) != i18n.Message(i18n.Ja, wire.ErrRepoNotAllowed) {
		t.Errorf("not allowed = %q", text(res))
	}
	// A cursor of another repository is refused as bad.
	cur := cursor{V: 1, Range: "all", Repo: repoKey("acme/api")}.encode()
	res = call(t, cs, "get_diff", map[string]any{"repo": "acme/web", "change": f.webID, "cursor": cur}, nil)
	if !res.IsError || !strings.Contains(text(res), errBadCursor.Error()) {
		t.Errorf("cursor of another repo = %q", text(res))
	}
}

// Outside a repository: get_status of every repository allowed, the other tools need
// repo.
func TestReposOutside(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web", "acme/api"`)
	srv := &Server{Version: "test", Repos: f.book(t, nil)}
	cs := connect(t, srv, "c")
	var st readmodel.Status
	mustCall(t, cs, "get_status", nil, &st)
	if st.Mode != readmodel.StatusFolder || len(st.Repos) != 2 {
		t.Errorf("get_status = %+v", st)
	}
	want := i18n.Message(i18n.Ja, ErrRepoRequired)
	for _, tool := range []string{"get_review", "list_threads", "get_diff", "get_approval", "list_approvals"} {
		if res := call(t, cs, tool, nil, nil); !res.IsError || text(res) != want {
			t.Errorf("%s = %q", tool, text(res))
		}
	}
	res := call(t, cs, "start_review", map[string]any{"title": "x"}, nil)
	if !res.IsError || text(res) != want {
		t.Errorf("start_review = %q", text(res))
	}
	var d readmodel.DetailResult
	mustCall(t, cs, "get_review", map[string]any{"repo": "acme/web", "change": f.webID}, &d)
}
