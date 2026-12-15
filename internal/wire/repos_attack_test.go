//go:build !windows

package wire

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/workspace"
)

// A name ghq would refuse (it begins with "-") is refused when planned, before anything
// is shown or confirmed: the command shown must not be an empty "ghq ".
func TestAttackReposPlanGetRefusesNameBeginningWithDash(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	g, err := f.open(t).PlanGet(ctx, "acme/-web")
	if err == nil {
		t.Fatalf("planned %+v (command %q)", g, g.Command)
	}
	var ue *app.UsageError
	if !errors.As(err, &ue) {
		t.Errorf("err = %v, want a usage error (exit code 2)", err)
	}
	if _, serr := os.Stat(f.log); serr == nil {
		t.Error("ghq ran")
	}
}

// Get called with a repository ghq would refuse registers nothing and runs nothing.
func TestAttackReposGetBadNameRegistersNothing(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	for _, gh := range []string{"acme/-web", "-acme/web", "acme/web.git", "acme/a b", "acme/web\n"} {
		err := s.Get(ctx, app.RepoGet{GitHub: gh, Shown: "x"}, nil, io.Discard, io.Discard, true)
		if err == nil {
			t.Errorf("Get(%q) succeeded", gh)
		}
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 0 {
		t.Errorf("registered without fetching: %+v", es.Repos)
	}
	if _, err := os.Stat(f.log); err == nil {
		t.Error("ghq ran")
	}
}

// PlanGet with odd owner/name forms is a usage error and writes nothing.
func TestAttackReposPlanArgsInjection(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	for _, gh := range []string{"", "acme", "acme/", "/web", "a/b/c", "acme//web", "acme/..", "acme/.", "ac me/web", "acme/we\x1bb",
		"acme/web\n", "--x/web", "acme/web.git", "acme/WEB.GIT", "acme/‮web", "../x/web", strings.Repeat("a", 40) + "/w"} {
		var ue *app.UsageError
		if _, err := s.PlanGet(ctx, gh); !errors.As(err, &ue) {
			t.Errorf("PlanGet(%q) = %v", gh, err)
		}
		if _, err := s.PlanAdd(ctx, []string{gh}, ""); !errors.As(err, &ue) {
			t.Errorf("PlanAdd(%q) = %v", gh, err)
		}
	}
	if n := len(f.fake.Queries()); n != 0 {
		t.Errorf("GitHub asked %d times for bad names", n)
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 0 {
		t.Errorf("registered: %+v", es.Repos)
	}
}

// ghq missing: PlanGet says so before the registration is written, and Get (called anyway)
// writes the registration only as it says (kept) with the ErrNoGhq text.
func TestAttackReposNoGhq(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	if err := os.Remove(filepath.Join(tget(t, "PATH"), "ghq")); err != nil {
		t.Fatal(err)
	}
	s := f.open(t)
	if _, err := s.PlanGet(ctx, "acme/web"); err == nil {
		t.Fatal("planned without ghq")
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 0 {
		t.Errorf("registered by a plan: %+v", es.Repos)
	}
}

// A ghq that exits 0 but made nothing, or two places, keeps the registration without a
// path and says where to look; nothing is removed.
func TestAttackReposGetFetchedNowhere(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	bin := tget(t, "PATH")
	script := "#!/bin/sh\ncase \"$1\" in root) echo \"" + f.root + "\";; get) exit 0;; esac\n"
	if err := os.WriteFile(filepath.Join(bin, "ghq"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s := f.open(t)
	g, err := s.PlanGet(ctx, "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Get(ctx, g, nil, io.Discard, io.Discard, true); err == nil {
		t.Fatal("no error though nothing was fetched")
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 1 || es.Repos[0].Path != "" {
		t.Errorf("registration = %+v", es.Repos)
	}
	// After a failed get the repository can be fetched again: PlanGet says Registered.
	g2, err := s.PlanGet(ctx, "acme/web")
	if err != nil || !g2.Registered {
		t.Fatalf("again: %+v, %v", g2, err)
	}
}

// The failed get's error carries the exit code only: not the folder yugao ran it in, nor a
// path of this computer.
func TestAttackReposGetErrorNoPath(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	if err := os.WriteFile(f.fail, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := f.open(t)
	g, _ := s.PlanGet(ctx, "acme/web")
	err := s.Get(ctx, g, nil, io.Discard, io.Discard, true)
	if err == nil {
		t.Fatal("no error")
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		msg := i18n.Message(l, err)
		if strings.Contains(msg, f.root) || strings.Contains(msg, os.TempDir()) {
			t.Errorf("%v: %s", l, msg)
		}
	}
}

// A search of a bad query asks GitHub nothing and uses no gap.
func TestAttackReposSearchBadQuery(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	f.owners.Many("acme", 1)
	s := f.open(t)
	for _, q := range []string{"", " ", "-acme", "acme/..", "acme/", "/web", "a b", "acme\nx", "acme/web/x", "acme/web.git", "ac\x1bme",
		strings.Repeat("a", 40), strings.Repeat("a", 39) + "/" + strings.Repeat("b", 101), "acme/we b", "acme/web\x00"} {
		if _, err := s.SearchOwner(ctx, q, false); err == nil {
			t.Errorf("SearchOwner(%q) succeeded", q)
		}
	}
	if n := len(f.fake.Queries()); n != 0 {
		t.Errorf("GitHub asked %d times", n)
	}
	if b, err := os.ReadFile(filepath.Join(f.state, "repos-read.json")); err == nil && strings.Contains(string(b), "{\"") && strings.Contains(string(b), "\"reads\"") && strings.Contains(string(b), "acme") {
		t.Errorf("gap used: %s", b)
	}
	if _, err := os.Stat(filepath.Join(f.state, "agent-sync.json")); err == nil {
		t.Error("an agent reading was counted for bad queries")
	}
}

// No token: the search fails, GitHub is not reached with one, and the minute's gap is not
// used up, so logging in and trying again works at once.
func TestAttackReposSearchNoTokenKeepsGap(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	f.owners.Many("acme", 3)
	var mu sync.Mutex
	login := false
	s := f.open(t, WithGitHubClient(func(context.Context) (*github.Client, error) {
		mu.Lock()
		defer mu.Unlock()
		if !login {
			return nil, outbox.ErrNotLoggedIn
		}
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	}))
	_, err := s.SearchOwner(ctx, "acme", false)
	if !errors.Is(err, outbox.ErrNotLoggedIn) {
		t.Fatalf("err = %v", err)
	}
	var w *app.WaitError
	if _, err2 := s.SearchOwner(ctx, "acme", false); errors.As(err2, &w) {
		t.Errorf("the gap was used by a search that had no token: %v", err2)
	}
	if n := len(f.fake.Queries()); n != 0 {
		t.Errorf("GitHub asked %d times with no token", n)
	}
	mu.Lock()
	login = true
	mu.Unlock()
	got, err := f.open(t, WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	})).SearchOwner(ctx, "acme", false)
	if err != nil || got.Read != 3 {
		t.Fatalf("after login: %+v, %v", got, err)
	}
}

// Many processes at once for one owner: exactly one reads GitHub, the others are told to
// wait, and only one reading is counted.
func TestAttackReposSearchConcurrentProcesses(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	f.owners.Many("acme", 1)
	const n = 8
	svcs := make([]*ReposServices, n)
	for i := range svcs {
		svcs[i] = f.open(t)
	}
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range svcs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = svcs[i].SearchOwner(ctx, "acme", false)
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		var w *app.WaitError
		switch {
		case err == nil:
			ok++
		case !errors.As(err, &w):
			t.Errorf("unexpected: %v", err)
		}
	}
	if ok != 1 {
		t.Errorf("%d searches read GitHub, want 1", ok)
	}
	if q := len(f.fake.Queries()); q != 1 {
		t.Errorf("%d queries, want 1", q)
	}
}

// Different owners in a row use up the agents' hourly readings: past the limit GitHub is
// no longer asked.
func TestAttackReposSearchHourlyLimitAcrossOwners(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	var lim *app.AgentLimitError
	reads := 0
	for i := 0; i < 40; i++ {
		login := "o" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		f.owners.Many(login, 1)
		_, err := f.open(t).SearchOwner(ctx, login, false)
		if errors.As(err, &lim) {
			break
		}
		if err != nil {
			t.Fatalf("%s: %v", login, err)
		}
		reads++
	}
	if lim == nil || reads == 0 || reads > 30 {
		t.Fatalf("reads %d, limit error %v", reads, lim)
	}
	before := len(f.fake.Queries())
	f.owners.Many("zzz", 1)
	if _, err := f.open(t).SearchOwner(ctx, "zzz", false); !errors.As(err, &lim) {
		t.Errorf("after the limit: %v", err)
	}
	if len(f.fake.Queries()) != before {
		t.Error("GitHub asked after the limit")
	}
}

// Neither search's JSON nor list's nor their errors hold a path of this computer, even
// with an absolute worktrees place and a repository found under the root.
func TestAttackReposJSONHasNoLocalPath(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	f.owners.Many("acme", 3)
	api := filepath.Join(f.root, "github.com", "acme", "r0001")
	mkRepo(t, api)
	s := f.open(t)
	adds, err := s.PlanAdd(ctx, []string{"acme/r0001", "acme/r0002"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterRepos(ctx, adds, true); err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(f.root, "wt")
	p, err := s.Pick(ctx, "acme/r0001")
	if err != nil {
		t.Fatal(err)
	}
	// An absolute place written by hand (a normal repository may not take one from p or
	// set-worktrees: openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 2 章): still not given.
	if err := s.reg.SetWorktrees(p.Key, workspace.Places{abs}, true); err != nil {
		t.Fatal(err)
	}
	l, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.SearchOwner(ctx, "acme", false)
	if err != nil {
		t.Fatal(err)
	}
	home := tget(t, "HOME")
	for name, v := range map[string]any{"list": l, "search": got} {
		b, _ := json.Marshal(v)
		for _, bad := range []string{f.root, home, f.state, "/private/var", "/var/folders"} {
			if bad != "" && strings.Contains(string(b), bad) {
				t.Errorf("%s JSON has %q: %s", name, bad, b)
			}
		}
	}
	if !l.Repos[0].WorktreesAbsolute || l.Repos[0].Worktrees != "" {
		t.Errorf("an absolute worktrees place: %+v", l.Repos[0])
	}
	// A search error (an owner GitHub does not know) has no path either.
	_, err = s.SearchOwner(ctx, "nobody", false)
	if err == nil {
		t.Fatal("unknown owner found")
	}
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		if m := i18n.Message(lang, err); strings.Contains(m, f.root) || strings.Contains(m, home) {
			t.Errorf("error has a path: %s", m)
		}
	}
}

// Errors of the plan (already there / duplicates) show the home as ~, never the absolute
// path; and the plan itself writes nothing.
func TestAttackReposPlanErrorsShowTilde(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	mkRepo(t, filepath.Join(f.root, "github.com", "acme", "web"))
	_, err := f.open(t).PlanGet(ctx, "acme/web")
	if err == nil {
		t.Fatal("not refused")
	}
	home := tget(t, "HOME")
	if home != "" && strings.Contains(i18n.Message(i18n.En, err), home+string(filepath.Separator)) {
		t.Errorf("the home folder is spelled out: %s", i18n.Message(i18n.En, err))
	}
	if es, _ := registryOf(t).Load(); len(es.Repos) != 0 {
		t.Errorf("registered: %+v", es.Repos)
	}
}

// remove/set-worktrees arguments: a name that is nothing, a path that is not registered,
// and the default place with a bad value are refused as usage errors.
func TestAttackReposPickAndPlaceBadArgs(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	if err := registryOf(t).Add(workspace.Entry{GitHub: "acme/web"}, true); err != nil {
		t.Fatal(err)
	}
	var ue *app.UsageError
	for _, arg := range []string{"", "nobody/none", "/no/such/path", "acme", "ACME/WEB/x", "../web", "web\n"} {
		if _, err := s.Pick(ctx, arg); !errors.As(err, &ue) {
			t.Errorf("Pick(%q) = %v", arg, err)
		}
	}
	for _, dir := range []string{"..", "../x", "a/../../b", "a\nb", "/"} {
		if err := s.SetPlace(ctx, nil, []string{dir}, true); err == nil {
			t.Errorf("SetPlace(%q) succeeded", dir)
		}
	}
}
