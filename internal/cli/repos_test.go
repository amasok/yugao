package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/spf13/cobra"
)

// fakeRepos records what yugao repos asked of it.
type fakeRepos struct {
	calls   []string
	plan    []app.RepoAdd
	get     app.RepoGet
	planErr error
	added   bool
	leave   bool
	fetched bool
	// now are the places PlanPlace says are set, mcpOff what it says of [mcp] repos; set
	// are those SetPlace was given.
	now, set []string
	mcpOff   bool
	// stores is what Stores reads, storesErr its error; ended how MigrateStore ends each,
	// by key (none: migrated, with the copy "copy-<key>"). migrated are the keys asked.
	stores    []readmodel.StoreMigration
	storesErr error
	ended     map[string]readmodel.StoreMigration
	migrated  []string
	skipped   int // the entries Stores says could not be read
}

func (f *fakeRepos) Stores(context.Context) (readmodel.StoreMigrations, error) {
	f.calls = append(f.calls, "stores")
	return readmodel.StoreMigrations{SchemaVersion: 1, Version: 35, Repos: slices.Clone(f.stores), Skipped: f.skipped}, f.storesErr
}

func (f *fakeRepos) MigrateStore(_ context.Context, m readmodel.StoreMigration) readmodel.StoreMigration {
	f.calls = append(f.calls, "migrate")
	f.migrated = append(f.migrated, m.Key)
	if e, ok := f.ended[m.Key]; ok {
		e.Key, e.Scope, e.Name = m.Key, m.Scope, m.Name
		return e
	}
	m.Result, m.Backup, m.Old = readmodel.StoreMigrated, "copy-"+m.Key, false
	return m
}

func (f *fakeRepos) List(context.Context) (readmodel.RegisteredRepos, error) {
	f.calls = append(f.calls, "list")
	return readmodel.RegisteredRepos{SchemaVersion: 1, Source: readmodel.ReposToml,
		Repos: []readmodel.RegisteredRepo{{Key: "acme/api", GitHub: "acme/api", Name: "api", Status: "ok", Form: "normal"}}}, nil
}
func (f *fakeRepos) SearchOwner(context.Context, string, bool) (readmodel.OwnerRepos, error) {
	f.calls = append(f.calls, "search")
	return readmodel.OwnerRepos{Owner: "acme", Total: 1, Read: 1, Repos: []readmodel.OwnerRepo{{GitHub: "acme/api", Local: "ok"}}}, nil
}
func (f *fakeRepos) PlanAdd(context.Context, []string, string) ([]app.RepoAdd, error) {
	f.calls = append(f.calls, "planadd")
	return f.plan, f.planErr
}
func (f *fakeRepos) Unmovable() error { return nil }
func (f *fakeRepos) RegisterRepos(_ context.Context, _ []app.RepoAdd, leave bool) error {
	f.calls = append(f.calls, "add")
	f.added, f.leave = true, leave
	return nil
}
func (f *fakeRepos) Pick(context.Context, string) (app.RepoPick, error) {
	f.calls = append(f.calls, "pick")
	return app.RepoPick{Key: "/k", Shown: "acme/api"}, nil
}
func (f *fakeRepos) UnregisterRepo(context.Context, app.RepoPick, bool) error {
	f.calls = append(f.calls, "remove")
	return nil
}
func (f *fakeRepos) PlanPlace(_ context.Context, _ app.RepoPick, places []string, add bool) (app.PlacePlan, error) {
	f.calls = append(f.calls, "planplace")
	next := slices.Clone(places)
	if add {
		next = append(slices.Clone(f.now), places...)
	}
	return app.PlacePlan{Now: f.now, Next: next, PlaceCheck: app.PlaceCheck{MCPOff: f.mcpOff}}, nil
}
func (f *fakeRepos) SetPlace(_ context.Context, _ *app.RepoPick, places []string, _ bool) error {
	f.calls = append(f.calls, "setworktrees")
	f.set = places
	return nil
}
func (f *fakeRepos) PlanGet(context.Context, string) (app.RepoGet, error) {
	f.calls = append(f.calls, "planget")
	return f.get, nil
}
func (f *fakeRepos) Get(_ context.Context, _ app.RepoGet, _ io.Reader, out io.Writer, errOut io.Writer, _ bool) error {
	f.calls = append(f.calls, "get")
	f.fetched = true
	_, _ = io.WriteString(out, "git: cloning\x1b]0;title\x07")
	_, _ = io.WriteString(errOut, "ghq: an error of ghq\x1b[2J")
	return nil
}

// What ghq and git write reaches the terminal through termsafe (as the TUI's GetRun).
func TestReposGetGhqOutputTermsafe(t *testing.T) {
	f := &fakeRepos{get: app.RepoGet{GitHub: "acme/web", Command: "ghq get"}}
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(ReposCommand(func(context.Context) (Repos, error) { return f, nil }, func() bool { return true }, StoreMigrateGate{}))
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetIn(strings.NewReader("y\n"))
	root.SetArgs([]string{"repos", "get", "acme/web"})
	if err := root.Execute(); err != nil || !f.fetched {
		t.Fatalf("fetched %v, %v", f.fetched, err)
	}
	if strings.ContainsAny(out.String(), "\x1b\x07") || strings.ContainsAny(errOut.String(), "\x1b\x07") {
		t.Errorf("out = %q, errOut = %q", out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "git: cloning") || !strings.Contains(errOut.String(), "ghq: an error of ghq") {
		t.Errorf("out = %q, errOut = %q", out.String(), errOut.String())
	}
}

// ghq's errors go to the standard error, not into the standard output.
func TestReposGetGivesGhqTheStandardError(t *testing.T) {
	f := &fakeRepos{get: app.RepoGet{GitHub: "acme/web", Command: "ghq get"}}
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(ReposCommand(func(context.Context) (Repos, error) { return f, nil }, func() bool { return true }, StoreMigrateGate{}))
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetIn(strings.NewReader("y\n"))
	root.SetArgs([]string{"repos", "get", "acme/web"})
	if err := root.Execute(); err != nil || !f.fetched {
		t.Fatalf("fetched %v, %v", f.fetched, err)
	}
	if strings.Contains(out.String(), "an error of ghq") || !strings.Contains(errOut.String(), "an error of ghq") {
		t.Errorf("out:\n%s\nerr:\n%s", out.String(), errOut.String())
	}
}

// runRepos runs yugao repos args with in as the standard input, terminal as the terminal
// check.
func runRepos(t *testing.T, f *fakeRepos, terminal bool, in string, args ...string) (string, error) {
	t.Helper()
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(ReposCommand(func(context.Context) (Repos, error) { return f, nil }, func() bool { return terminal }, StoreMigrateGate{}))
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(in))
	root.SetArgs(append([]string{"repos"}, args...))
	err := root.Execute()
	return out.String(), err
}

// Off a terminal, the commands that change something stop with exit code 2 before
// anything is opened, planned, written or fetched (design-cli.md 1.2).
func TestReposWritesOnlyOnATerminal(t *testing.T) {
	for _, args := range [][]string{
		{"add", "acme/api"},
		{"remove", "acme/api"},
		{"set-worktrees", ".worktrees"},
		{"get", "acme/web"},
	} {
		f := &fakeRepos{plan: []app.RepoAdd{{GitHub: "acme/api"}}}
		_, err := runRepos(t, f, false, "y\n", args...)
		if ExitCode(err) != ExitUsage || len(f.calls) != 0 {
			t.Errorf("%v: exit %d, calls %v (%v)", args, ExitCode(err), f.calls, err)
		}
	}
	// list and search only read: they run anywhere.
	f := &fakeRepos{}
	if _, err := runRepos(t, f, false, "", "list", "--json"); err != nil {
		t.Fatal(err)
	}
	if _, err := runRepos(t, f, false, "", "search", "acme"); err != nil {
		t.Fatal(err)
	}
}

// On a terminal, nothing is written unless y is typed.
func TestReposConfirms(t *testing.T) {
	for _, in := range []string{"n\n", "\n", "", "yy\n"} {
		f := &fakeRepos{plan: []app.RepoAdd{{GitHub: "acme/api", Local: readmodel.LocalMissing}}}
		out, err := runRepos(t, f, true, in, "add", "acme/api")
		if err != nil || f.added {
			t.Errorf("%q: added %v, %v\n%s", in, f.added, err, out)
		}
	}
	f := &fakeRepos{plan: []app.RepoAdd{{GitHub: "acme/api", Local: readmodel.LocalMissing}}}
	out, err := runRepos(t, f, true, "y\n", "add", "acme/api")
	if err != nil || !f.added || !f.leave || !strings.Contains(out, "acme/api") {
		t.Fatalf("y: added %v leave %v, %v\n%s", f.added, f.leave, err, out)
	}
	// Registered already: nothing asked or written.
	f = &fakeRepos{plan: []app.RepoAdd{{GitHub: "acme/api", Registered: true}}}
	if _, err := runRepos(t, f, true, "y\n", "add", "acme/api"); err != nil || f.added {
		t.Errorf("registered: added %v, %v", f.added, err)
	}
	// A refused argument is exit code 2.
	f = &fakeRepos{planErr: &app.UsageError{Err: errors.New("bad")}}
	if _, err := runRepos(t, f, true, "y\n", "add", "x"); ExitCode(err) != ExitUsage {
		t.Errorf("usage: exit %d", ExitCode(err))
	}
}

// get beyond a GiB asks twice; each n stops it.
func TestReposGetAsksTwiceWhenBig(t *testing.T) {
	big := app.RepoGet{GitHub: "acme/big", SizeKnown: true, DiskKiB: 3 << 20, BigConfirmation: true, Command: "ghq get --no-recursive https://github.com/acme/big"}
	f := &fakeRepos{get: big}
	out, err := runRepos(t, f, true, "y\nn\n", "get", "acme/big")
	if err != nil || f.fetched {
		t.Fatalf("y n: fetched %v, %v\n%s", f.fetched, err, out)
	}
	if !strings.Contains(out, "3.0 GB") || !strings.Contains(out, big.Command) {
		t.Errorf("out:\n%s", out)
	}
	f = &fakeRepos{get: big}
	if _, err := runRepos(t, f, true, "y\ny\n", "get", "acme/big"); err != nil || !f.fetched {
		t.Fatalf("y y: fetched %v, %v", f.fetched, err)
	}
	f = &fakeRepos{get: app.RepoGet{GitHub: "acme/web", Command: "ghq get"}}
	if out, err := runRepos(t, f, true, "y\n", "get", "acme/web"); err != nil || !f.fetched || !strings.Contains(out, "大きさは分かりません") {
		t.Fatalf("small: fetched %v, %v\n%s", f.fetched, err, out)
	}
}

// set-worktrees --repo takes several places (openspec/changes/archive/2026-12-15-mcp-repos-bare
// design-mcp.md 4.2): the confirmation shows the places now and after, whole, says an
// older yugao cannot read 2 or more and when [mcp] repos stops, and writes what it showed.
func TestReposSetWorktreesPlaces(t *testing.T) {
	f := &fakeRepos{now: []string{"."}, mcpOff: true}
	out, err := runRepos(t, f, true, "y\n", "set-worktrees", "--repo", "acme/infra", "--add", "/u/ghq/acme")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"今: .", "次: . , /u/ghq/acme", "古い yugao", "[mcp] repos"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if !slices.Equal(f.set, []string{".", "/u/ghq/acme"}) {
		t.Errorf("set %q", f.set)
	}
	// One place: no line of the older yugao nor of [mcp] repos.
	f = &fakeRepos{}
	out, err = runRepos(t, f, true, "n\n", "set-worktrees", "--repo", "acme/api", ".wt")
	if err != nil || strings.Contains(out, "古い yugao") || strings.Contains(out, "[mcp]") || f.set != nil {
		t.Errorf("one place: %v, set %q\n%s", err, f.set, out)
	}
}

// Without --repo, one place only, and no --add: a usage error, nothing opened.
func TestReposSetWorktreesUsage(t *testing.T) {
	for _, args := range [][]string{
		{"set-worktrees", ".a", ".b"},
		{"set-worktrees", "--add", ".a"},
	} {
		f := &fakeRepos{}
		_, err := runRepos(t, f, true, "y\n", args...)
		if ExitCode(err) != ExitUsage || len(f.calls) != 0 {
			t.Errorf("%v: exit %d, calls %v (%v)", args, ExitCode(err), f.calls, err)
		}
	}
	f := &fakeRepos{}
	if _, err := runRepos(t, f, true, "y\n", "set-worktrees", ".wt"); err != nil || !slices.Equal(f.set, []string{".wt"}) {
		t.Errorf("the default: %v, set %q", err, f.set)
	}
}

// list --json prints the read model as it is.
func TestReposListJSON(t *testing.T) {
	out, err := runRepos(t, &fakeRepos{}, false, "", "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"key": "acme/api"`) || !strings.Contains(out, `"schema_version": 1`) || !strings.Contains(out, `"source": "repos.toml"`) {
		t.Errorf("out:\n%s", out)
	}
}
