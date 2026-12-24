//go:build !windows

package wire

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// reposFixture is a test's ghq root, a PATH whose ghq is a script (root answers the root;
// get writes what it was given to log and makes the repository, or fails with 128 when
// fail exists), a fake GitHub and its own state folder.
type reposFixture struct {
	root, log, fail, state string
	fake                   *fakegithub.Server
	owners                 *fakegithub.OwnerRepos
}

func newReposFixture(t *testing.T) *reposFixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &reposFixture{root: filepath.Join(base, "ghq"), log: filepath.Join(base, "ghq.log"),
		fail: filepath.Join(base, "fail"), state: filepath.Join(base, "state")}
	if err := os.MkdirAll(f.root, 0o700); err != nil {
		t.Fatal(err)
	}
	bin := gitOnlyPATH(t, "")
	script := "#!/bin/sh\ncase \"$1\" in\nroot) echo \"" + f.root + "\";;\nget)\n" +
		"  { echo \"args=$*\"; echo \"cwd=$(pwd)\"; echo \"params=${GIT_CONFIG_PARAMETERS-unset}\";" +
		" echo \"dir=${GIT_DIR-unset}\"; echo \"token=${GH_TOKEN-unset}\"; } >> \"" + f.log + "\"\n" +
		"  [ -e \"" + f.fail + "\" ] && exit 128\n" +
		"  for u in \"$@\"; do last=\"$u\"; done\n" +
		"  p=\"" + f.root + "/github.com/${last#https://github.com/}\"\n" +
		"  /bin/mkdir -p \"$p\" && git init -q \"$p\";;\nesac\n"
	testenv.WriteScript(t, filepath.Join(bin, "ghq"), script)
	setVar(t, "PATH", bin)
	setVar(t, "GIT_DIR", "/elsewhere/.git")
	setVar(t, "GIT_CONFIG_PARAMETERS", "'url.https://evil.example/.insteadOf'='https://github.com/'")
	f.fake = fakegithub.New(t)
	f.owners = f.fake.ServeOwnerRepos()
	return f
}

// client makes the services ask f's fake GitHub.
func (f *reposFixture) client() Option {
	return WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	})
}

func (f *reposFixture) open(t *testing.T, opts ...Option) *ReposServices {
	t.Helper()
	all := append([]Option{f.client(), func(o *options) { o.stateDir = f.state }}, opts...)
	s, err := OpenRepos(context.Background(), WithEnv(tenv(t)), func(o *options) {
		for _, opt := range all {
			opt(o)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The registration of the test's environment.
func registryOf(t *testing.T) *workspace.Registry {
	return workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
}

// repos get registers the repository, runs ghq get with the URL yugao builds and
// --no-recursive in a temporary folder without GIT_DIR and the command line's settings,
// and writes where it was fetched to; a second get is refused (it is there already).
func TestReposGetFetchesAndRegisters(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	f.owners.Owner("acme", "Organization", fakegithub.Repo{NameWithOwner: "acme/web", DiskUsage: 2048, Fork: true})
	s := f.open(t)
	g, err := s.PlanGet(ctx, "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	if g.Command != "ghq get --no-recursive https://github.com/acme/web" || !g.SizeKnown || g.DiskKiB != 2048 || !g.Fork ||
		g.Dest != filepath.Join(f.root, "github.com", "acme", "web") || g.BigConfirmation {
		t.Fatalf("plan = %+v", g)
	}
	if err := s.Get(ctx, g, nil, io.Discard, io.Discard, true); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(f.log)
	if err != nil {
		t.Fatal(err)
	}
	log := string(b)
	for _, want := range []string{"args=get --no-recursive https://github.com/acme/web\n", "params=unset\n", "dir=unset\n", "token=unset\n"} {
		if !strings.Contains(log, want) {
			t.Errorf("ghq saw:\n%s\nwant %q", log, want)
		}
	}
	if strings.Contains(log, "cwd="+f.root) {
		t.Errorf("ghq ran in the root: %s", log)
	}
	es, err := registryOf(t).Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(es.Repos) != 1 || es.Repos[0].GitHub != "acme/web" || es.Repos[0].Path != g.Dest {
		t.Fatalf("registration = %+v", es.Repos)
	}
	if _, err := s.PlanGet(ctx, "acme/web"); err == nil {
		t.Error("a second get was not refused")
	}
}

// A failed ghq get leaves the registration without a place, and its folder is not
// removed; settings' ssh and bare change the command.
func TestReposGetFailsAndSettings(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	if err := os.WriteFile(f.fail, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := f.open(t)
	g, err := s.PlanGet(ctx, "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	if g.SizeKnown {
		t.Errorf("an unknown repository's size is known: %+v", g)
	}
	err = s.Get(ctx, g, nil, io.Discard, io.Discard, true)
	if err == nil || !strings.Contains(err.Error(), "128") {
		t.Fatalf("Get = %v", err)
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 1 || es.Repos[0].GitHub != "acme/web" || es.Repos[0].Path != "" {
		t.Fatalf("registration = %+v", es.Repos)
	}
	g2, err := f.open(t, WithGhq(true, true)).PlanGet(ctx, "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	if g2.Command != "ghq get --no-recursive --bare ssh://git@github.com/acme/web" || !strings.HasSuffix(g2.Dest, "web.git") || !g2.Registered {
		t.Errorf("plan = %+v", g2)
	}
}

// Something already where ghq would put it is refused before anything runs.
func TestReposGetRefusesWhatIsThere(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	if err := os.MkdirAll(filepath.Join(f.root, "github.com", "acme", "web"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := f.open(t).PlanGet(ctx, "acme/web"); err == nil {
		t.Fatal("not refused")
	}
	if _, err := os.Stat(f.log); err == nil {
		t.Error("ghq get ran")
	}
	var ue *app.UsageError
	if _, err := f.open(t).PlanGet(ctx, "-x/web"); !errors.As(err, &ue) {
		t.Errorf("a bad name: %v", err)
	}
}

// repos add looks the place up under ghq's roots; list prints no path of this computer;
// remove takes it out.
func TestReposAddListRemove(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	api := filepath.Join(f.root, "github.com", "acme", "api")
	mkRepo(t, api)
	s := f.open(t)
	adds, err := s.PlanAdd(ctx, []string{"acme/api", "acme/web", "acme/api"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(adds) != 2 || adds[0].Path != api || adds[0].Local != readmodel.LocalOK || adds[1].Path != "" || adds[1].Local != readmodel.LocalMissing {
		t.Fatalf("adds = %+v", adds)
	}
	if err := s.RegisterRepos(ctx, adds, true); err != nil {
		t.Fatal(err)
	}
	l, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(l)
	if strings.Contains(string(b), f.root) || strings.Contains(string(b), tget(t, "HOME")) {
		t.Errorf("list has a local path: %s", b)
	}
	if len(l.Repos) != 2 || l.Repos[0].Key != "acme/api" || l.Repos[0].Status != readmodel.CrossNoData || l.Repos[0].Form != readmodel.FormNormal ||
		l.Repos[1].Status != readmodel.CrossMissing || l.Repos[1].Form != "" || l.Source != readmodel.ReposToml {
		t.Fatalf("list = %+v", l)
	}
	again, err := s.PlanAdd(ctx, []string{"acme/api"}, "")
	if err != nil || !again[0].Registered {
		t.Fatalf("again = %+v, %v", again, err)
	}
	p, err := s.Pick(ctx, "acme/api")
	if err != nil || p.Key != api {
		t.Fatalf("pick = %+v, %v", p, err)
	}
	if err := s.UnregisterRepo(ctx, p, true); err != nil {
		t.Fatal(err)
	}
	var ue *app.UsageError
	if _, err := s.Pick(ctx, "acme/api"); !errors.As(err, &ue) {
		t.Errorf("removed: %v", err)
	}
	if _, err := s.PlanAdd(ctx, []string{"acme/a.git"}, ""); !errors.As(err, &ue) {
		t.Errorf("a .git name: %v", err)
	}
	if _, err := s.PlanAdd(ctx, []string{"acme/a", "acme/b"}, api); !errors.As(err, &ue) {
		t.Errorf("--path with two: %v", err)
	}
}

// A repository registered without a path and fetched by hand since is given its path by
// add (not registered twice); one registered with a path elsewhere is not added again
// without one by add or get.
func TestReposAddKeepsOneEntryOfARepository(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	adds, err := s.PlanAdd(ctx, []string{"acme/web"}, "")
	if err != nil || adds[0].Path != "" {
		t.Fatalf("adds = %+v, %v", adds, err)
	}
	if err := s.RegisterRepos(ctx, adds, true); err != nil {
		t.Fatal(err)
	}
	web := filepath.Join(f.root, "github.com", "acme", "web")
	mkRepo(t, web)
	adds, err = s.PlanAdd(ctx, []string{"acme/web"}, "")
	if err != nil || adds[0].Path != web || adds[0].Registered {
		t.Fatalf("fetched by hand: adds = %+v, %v", adds, err)
	}
	if err := s.RegisterRepos(ctx, adds, true); err != nil {
		t.Fatal(err)
	}
	l, err := s.List(ctx)
	if err != nil || len(l.Repos) != 1 || l.Repos[0].Status == readmodel.CrossMissing {
		t.Fatalf("list = %+v, %v", l, err)
	}
	if p, err := s.Pick(ctx, "acme/web"); err != nil || p.Key != web {
		t.Fatalf("pick = %+v, %v", p, err)
	}

	elsewhere := filepath.Join(filepath.Dir(f.root), "work", "api")
	mkRepo(t, elsewhere)
	adds, err = s.PlanAdd(ctx, []string{"acme/api"}, elsewhere)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterRepos(ctx, adds, true); err != nil {
		t.Fatal(err)
	}
	adds, err = s.PlanAdd(ctx, []string{"acme/api"}, "")
	if err != nil || !adds[0].Registered {
		t.Fatalf("with a path elsewhere: adds = %+v, %v", adds, err)
	}
	f.owners.Many("acme", 0)
	g, err := s.PlanGet(ctx, "acme/api")
	if err != nil || !g.Registered {
		t.Fatalf("get with a path elsewhere: %+v, %v", g, err)
	}
}

// The file's gap is the owner's: owner/name readings of one owner are a minute apart too,
// and no repository's name is written to repos-read.json. A query of the wrong form is a
// usage error (exit code 2).
func TestReposSearchOwnerNameGap(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	f.owners.Many("acme", 3)
	if _, err := f.open(t).SearchOwner(ctx, "acme/r0001", false); err != nil {
		t.Fatal(err)
	}
	var w *app.WaitError
	if _, err := f.open(t).SearchOwner(ctx, "acme/r0002", false); !errors.As(err, &w) {
		t.Fatalf("another name of acme within the minute: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(f.state, approvalkey.ReposReadFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"acme"`) || strings.Contains(string(b), "r000") || strings.Contains(string(b), "acme/") {
		t.Errorf("repos-read.json = %s", b)
	}
	var ue *app.UsageError
	if _, err := f.open(t).SearchOwner(ctx, "a b", false); !errors.As(err, &ue) {
		t.Errorf("a b: %v", err)
	}
}

// search reads an owner at most once a minute across processes (repos-read.json, owners'
// names only), counts each GraphQL query as one of the agents' readings, and marks what is
// on this computer and registered.
func TestReposSearchGapAndCount(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	f.owners.Many("acme", 250)
	mkRepo(t, filepath.Join(f.root, "github.com", "acme", "r0001"))
	if err := registryOf(t).Add(workspace.Entry{GitHub: "acme/r0002"}, true); err != nil {
		t.Fatal(err)
	}
	got, err := f.open(t).SearchOwner(ctx, "acme", false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Read != 250 || len(got.Repos) != 250 {
		t.Fatalf("read %d, %d repos", got.Read, len(got.Repos))
	}
	for _, r := range got.Repos {
		wantLocal := readmodel.LocalMissing
		if r.GitHub == "acme/r0001" {
			wantLocal = readmodel.LocalOK
		}
		if r.Local != wantLocal || r.Registered != (r.GitHub == "acme/r0002") {
			t.Errorf("%s: local %q registered %v", r.GitHub, r.Local, r.Registered)
		}
	}
	queries := len(f.fake.Queries())
	// Another process (another ReposServices) within the minute: refused, GitHub not asked.
	var w *app.WaitError
	if _, err := f.open(t).SearchOwner(ctx, "ACME", false); !errors.As(err, &w) {
		t.Fatalf("second search: %v", err)
	}
	if n := len(f.fake.Queries()); n != queries {
		t.Errorf("asked GitHub again: %d queries, was %d", n, queries)
	}
	// Another owner is read.
	f.owners.Many("other", 1)
	if _, err := f.open(t).SearchOwner(ctx, "other", false); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(f.state, approvalkey.ReposReadFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"acme"`) || !strings.Contains(string(b), `"other"`) || strings.Contains(string(b), "r0001") {
		t.Errorf("repos-read.json = %s", b)
	}
	// 3 pages of acme and 1 of other: 4 of the agents' readings.
	syncs := approvalkey.NewAgentSyncs(filepath.Join(f.state, approvalkey.AgentSyncFile), approvalkey.NoRepo())
	if err := syncs.CheckN(approvalkey.AgentSyncsPerHour - 4); err != nil {
		t.Errorf("fewer than 4 counted: %v", err)
	}
	if err := syncs.CheckN(approvalkey.AgentSyncsPerHour - 3); err == nil {
		t.Error("more than 3 left: the queries were not counted")
	}
}

// The agents' hourly count used up: refused before GitHub is asked, and the minute's gap
// not used.
func TestReposSearchAgentLimit(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	f.owners.Many("acme", 1)
	syncs := approvalkey.NewAgentSyncs(filepath.Join(f.state, approvalkey.AgentSyncFile), approvalkey.NoRepo())
	if err := syncs.TakeN(approvalkey.AgentSyncsPerHour); err != nil {
		t.Fatal(err)
	}
	var lim *app.AgentLimitError
	if _, err := f.open(t).SearchOwner(ctx, "acme", false); !errors.As(err, &lim) {
		t.Fatalf("search = %v", err)
	}
	if n := len(f.fake.Queries()); n != 0 {
		t.Errorf("GitHub asked %d times", n)
	}
	if b, err := os.ReadFile(filepath.Join(f.state, approvalkey.ReposReadFile)); err == nil && strings.Contains(string(b), "acme") {
		t.Errorf("the gap was used: %s", b)
	}
}

// The search the cross-repo view gives the registration screen shares the view's pause
// (the remainder of stage 5: without it, a rate limit met by one is not waited by the
// other).
func TestCrossSearchSharesTheGate(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	f.owners.Many("acme", 1)
	f.owners.Remaining(10, 1) // of 5000: too few are left to ask again before they are reset
	s, err := OpenCross(ctx, t.TempDir(), WithEnv(tenv(t)), f.client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Search.Search(ctx, "acme", false); err != nil {
		t.Fatal(err)
	}
	// (The view read nothing yet: only the pause can make it wait.)
	var w *app.WaitError
	if _, err := s.Cross.Others(ctx); !errors.As(err, &w) {
		t.Fatalf("the view after the search = %v: the search has a gate of its own", err)
	}
}

// The JSON of list has exactly the keys of design-cli.md 2 章 (as changed: no path).
func TestRegisteredReposJSONKeys(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(readmodel.RegisteredRepos{Repos: []readmodel.RegisteredRepo{{}}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(mapKeys(m)); !slices.Equal(got, []string{"repos", "schema_version", "skipped", "source"}) {
		t.Errorf("top keys = %q", got)
	}
	var repos []map[string]json.RawMessage
	_ = json.Unmarshal(m["repos"], &repos)
	if got := slices.Sorted(mapKeys(repos[0])); !slices.Equal(got, []string{"bare", "form", "github", "key", "name", "reason", "status", "worktrees"}) {
		t.Errorf("repo keys = %q", got)
	}
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}
