//go:build !windows

package wire

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/workspace"
)

// Attacks on the TUI's registration screen's wire (CrossServices.Repos, OpenNew,
// ReposServices.Look / SetFound / OwnerOf / GetCommand / GetRunner / Fetched), ghq-anywhere
// stage 7.

// openCrossRepos opens a CrossServices on the fixture's fake GitHub and its fake ghq.
func (f *reposFixture) openCrossRepos(t *testing.T) *CrossServices {
	t.Helper()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cs, err := OpenCross(ctx, folder, WithEnv(tenv(t)), WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	}))
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func ownerReadsOf(f *reposFixture) int {
	n := 0
	for _, q := range f.fake.Queries() {
		if q.Operation == "OwnerRepos" {
			n++
		}
	}
	return n
}

// The same owner within a minute is read from memory: GitHub is read once, however many
// times the screen asks, and a second Repos of the same view shares that memory.
func TestAttackCrossReposSearchKeptInMemory(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	f.owners.Owner("acme", "Organization", fakegithub.Repo{NameWithOwner: "acme/web"})
	cs := f.openCrossRepos(t)
	r1, err := cs.Repos(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := cs.Repos(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range []*ReposServices{r1, r2, r1} {
		got, err := r.Search(ctx, "acme", false)
		if err != nil || len(got.Repos) != 1 {
			t.Fatalf("search %d: %+v, %v", i, got, err)
		}
	}
	if n := ownerReadsOf(f); n != 1 {
		t.Fatalf("GitHub read %d times for one owner within a minute", n)
	}
	// Another owner is another reading.
	f.owners.Owner("beta", "User", fakegithub.Repo{NameWithOwner: "beta/x"})
	if _, err := r1.Search(ctx, "beta", false); err != nil {
		t.Fatal(err)
	}
	if n := ownerReadsOf(f); n != 2 {
		t.Fatalf("GitHub read %d times for two owners", n)
	}
}

// What the view reads is not counted as an agent's reading: no repos-read.json written
// by the TUI's search.
func TestAttackCrossReposSearchWritesNoGapFile(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	f.owners.Owner("acme", "Organization", fakegithub.Repo{NameWithOwner: "acme/web"})
	cs := f.openCrossRepos(t)
	r, err := cs.Repos(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Search(ctx, "acme", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.state); err == nil {
		ents, _ := os.ReadDir(f.state)
		if len(ents) != 0 {
			t.Errorf("the TUI's search wrote into the state folder: %v", ents)
		}
	}
}

func fakeGhqScript(t *testing.T, f *reposFixture, body string) {
	t.Helper()
	script := "#!/bin/sh\ncase \"$1\" in root) echo \"" + f.root + "\";; get)\n" + body + "\n;; esac\n"
	testenv.WriteScript(t, filepath.Join(tget(t, "PATH"), "ghq"), script)
}

// Look: not here, in one place, in two places, bad names; registered or not.
func TestAttackReposLook(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	one := filepath.Join(f.root, "github.com", "acme", "one")
	two := filepath.Join(f.root, "github.com", "acme", "two")
	mkRepo(t, one)
	mkRepo(t, two)
	// A second root is not made by the fixture: a duplicate place is one of ghq list -p's
	// own; here "Acme/Two" case differs only.
	s := f.open(t)
	if err := registryOf(t).Add(workspace.Entry{GitHub: "acme/one", Path: one}, true); err != nil {
		t.Fatal(err)
	}
	if err := registryOf(t).Add(workspace.Entry{GitHub: "acme/gone"}, true); err != nil {
		t.Fatal(err)
	}
	ghs := []string{"acme/one", "ACME/TWO", "acme/none", "acme/gone", "-x/web", "a/b/c", "", "acme/web\x1b[2J"}
	got, err := s.Look(ctx, ghs)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(ghs) {
		t.Fatalf("Look gave %d for %d", len(got), len(ghs))
	}
	by := map[string]app.RepoLook{}
	for _, l := range got {
		by[l.GitHub] = l
	}
	if l := by["acme/one"]; l.Local != readmodel.LocalOK || !l.Registered || len(l.Places) != 1 || l.Places[0].Path != one {
		t.Errorf("one = %+v", l)
	}
	if l := by["ACME/TWO"]; l.Local != readmodel.LocalOK || l.Registered || len(l.Places) != 1 {
		t.Errorf("two (found, not registered) = %+v", l)
	}
	if l := by["acme/none"]; l.Local != readmodel.LocalMissing || l.Registered || len(l.Places) != 0 {
		t.Errorf("none = %+v", l)
	}
	if l := by["acme/gone"]; l.Local != readmodel.LocalMissing || !l.Registered {
		t.Errorf("gone (registered without a place) = %+v", l)
	}
	for _, bad := range []string{"-x/web", "a/b/c", "", "acme/web\x1b[2J"} {
		l := by[bad]
		if l.Local != readmodel.LocalUnreadable || len(l.Places) != 0 {
			t.Errorf("%q = %+v", bad, l)
		}
		if strings.ContainsAny(l.Reason, "\x1b\x07") {
			t.Errorf("%q: the reason has a control character: %q", bad, l.Reason)
		}
	}
	// Nothing was written by looking.
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 2 {
		t.Errorf("Look wrote the registration: %+v", es.Repos)
	}
}

// Two places for one repository: both are given, in the order of the roots.
func TestAttackReposLookTwoPlaces(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	second := filepath.Join(filepath.Dir(f.root), "ghq2")
	mkRepo(t, filepath.Join(f.root, "github.com", "acme", "web"))
	mkRepo(t, filepath.Join(second, "github.com", "acme", "web"))
	script := "#!/bin/sh\ncase \"$1\" in root) echo \"" + f.root + "\"; echo \"" + second + "\";; esac\n"
	testenv.WriteScript(t, filepath.Join(tget(t, "PATH"), "ghq"), script)
	got, err := f.open(t).Look(ctx, []string{"acme/web"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0].Places) != 2 || got[0].Local != readmodel.LocalOK {
		t.Fatalf("Look = %+v", got)
	}
}

// A folder that is no repository at the place ghq would have it: unreadable, not OK.
func TestAttackReposLookEmptyFolderIsUnreadable(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	if err := os.MkdirAll(filepath.Join(f.root, "github.com", "acme", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := f.open(t).Look(ctx, []string{"acme/empty"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Local == readmodel.LocalOK || len(got[0].Places) != 0 {
		t.Fatalf("Look = %+v", got)
	}
}

// SetFound writes the place only for a repository of a known form, and a bad name or a
// plain folder writes nothing.
func TestAttackReposSetFound(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	repo := filepath.Join(f.root, "github.com", "acme", "web")
	mkRepo(t, repo)
	plain := filepath.Join(f.root, "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := registryOf(t).Add(workspace.Entry{GitHub: "acme/web"}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFound(ctx, "acme/web", plain, true); err == nil {
		t.Error("a plain folder was taken as the place")
	}
	if err := s.SetFound(ctx, "-x/web", repo, true); err == nil {
		t.Error("a bad name was accepted")
	}
	if err := s.SetFound(ctx, "acme/web", filepath.Join(f.root, "nope"), true); err == nil {
		t.Error("a missing folder was accepted")
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 1 || es.Repos[0].Path != "" {
		t.Fatalf("registration after refusals = %+v", es.Repos)
	}
	if err := s.SetFound(ctx, "acme/web", repo, true); err != nil {
		t.Fatal(err)
	}
	es, _ = registryOf(t).Load()
	if len(es.Repos) != 1 || es.Repos[0].Path != repo {
		t.Fatalf("registration = %+v", es.Repos)
	}
}

// OwnerOf: only an owner of a place under <root>/github.com/<owner>.
func TestAttackReposOwnerOf(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	gh := filepath.Join(f.root, "github.com")
	cases := map[string]string{
		filepath.Join(gh, "acme"):                       "acme",
		filepath.Join(gh, "acme", "web"):                "acme",
		filepath.Join(gh, "acme", "web", "sub", "deep"): "acme",
		gh:     "",
		f.root: "",
		filepath.Join(f.root, "gitlab.com", "acme"): "",
		filepath.Join(gh, "-bad", "web"):            "",
		filepath.Join(gh, "ac me"):                  "",
		filepath.Join(gh, "..", "x"):                "",
		filepath.Dir(f.root):                        "",
		"":                                          "",
		"relative/github.com/acme":                  "",
	}
	for dir, want := range cases {
		if got := s.OwnerOf(ctx, dir); got != want {
			t.Errorf("OwnerOf(%q) = %q, want %q", dir, got, want)
		}
	}
}

// No ghq roots: OwnerOf gives "" (and does not panic).
func TestAttackReposOwnerOfNoGhq(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	if err := os.Remove(filepath.Join(tget(t, "PATH"), "ghq")); err != nil {
		t.Fatal(err)
	}
	if got := f.open(t).OwnerOf(ctx, filepath.Join(f.root, "github.com", "acme")); got != "" {
		t.Errorf("OwnerOf without ghq = %q", got)
	}
}

// Fetched: a non-zero exit gives the code and registers no place; a plain error is -1.
func TestAttackReposFetchedFailure(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	if err := registryOf(t).Add(workspace.Entry{GitHub: "acme/web"}, true); err != nil {
		t.Fatal(err)
	}
	exit3 := exec.Command("/bin/sh", "-c", "exit 3").Run()
	var ee *exec.ExitError
	if !errors.As(exit3, &ee) {
		t.Fatalf("setup: %v", exit3)
	}
	_, err := s.Fetched(ctx, app.RepoGet{GitHub: "acme/web"}, exit3)
	var gf *app.GetFailedError
	if !errors.As(err, &gf) || gf.Code != 3 {
		t.Fatalf("Fetched = %v", err)
	}
	_, err = s.Fetched(ctx, app.RepoGet{GitHub: "acme/web"}, errors.New("signal: killed"))
	if !errors.As(err, &gf) || gf.Code != -1 {
		t.Fatalf("Fetched (no exit status) = %v", err)
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 1 || es.Repos[0].Path != "" {
		t.Fatalf("registration = %+v", es.Repos)
	}
}

// Fetched writes the place when ghq made it in one place; two usable places (or none)
// write nothing.
func TestAttackReposFetchedWritesPlace(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	if err := registryOf(t).Add(workspace.Entry{GitHub: "acme/web"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Fetched(ctx, app.RepoGet{GitHub: "acme/web"}, nil); err == nil {
		t.Fatal("Fetched without a place gave no error")
	}
	place := filepath.Join(f.root, "github.com", "acme", "web")
	mkRepo(t, place)
	got, err := s.Fetched(ctx, app.RepoGet{GitHub: "acme/web"}, nil)
	if err != nil || got != place {
		t.Fatalf("Fetched = %q, %v", got, err)
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 1 || es.Repos[0].Path != place {
		t.Fatalf("registration = %+v", es.Repos)
	}
	// Two places: refused, the entry as it was.
	second := filepath.Join(filepath.Dir(f.root), "ghq2")
	mkRepo(t, filepath.Join(second, "github.com", "acme", "api"))
	mkRepo(t, filepath.Join(f.root, "github.com", "acme", "api"))
	script := "#!/bin/sh\ncase \"$1\" in root) echo \"" + f.root + "\"; echo \"" + second + "\";; esac\n"
	testenv.WriteScript(t, filepath.Join(tget(t, "PATH"), "ghq"), script)
	if err := registryOf(t).Add(workspace.Entry{GitHub: "acme/api"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.open(t).Fetched(ctx, app.RepoGet{GitHub: "acme/api"}, nil); err == nil {
		t.Fatal("two places were taken")
	}
	es, _ = registryOf(t).Load()
	for _, e := range es.Repos {
		if e.GitHub == "acme/api" && e.Path != "" {
			t.Errorf("a place was written for two: %+v", e)
		}
	}
}

// GetCommand: where it would go got a folder since the plan: refused, nothing registered,
// ghq not run.
func TestAttackReposGetCommandDestAppeared(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	g, err := s.PlanGet(ctx, "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(g.Dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.GetCommand(ctx, g, true); err == nil {
		t.Fatal("GetCommand ran over an existing folder")
	}
	if _, err := s.GetRunner(ctx, g, true); err == nil {
		t.Fatal("GetRunner ran over an existing folder")
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 0 {
		t.Errorf("registered though refused: %+v", es.Repos)
	}
	if _, err := os.Stat(f.log); err == nil {
		t.Error("ghq get ran")
	}
	// A dangling symlink at Dest is also something there.
	g2, err := f.open(t).PlanGet(ctx, "acme/api")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(g2.Dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/nonexistent-target", g2.Dest); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.GetCommand(ctx, g2, true); err == nil {
		t.Fatal("GetCommand ran over a dangling symlink")
	}
	if _, err := os.Stat(f.log); err == nil {
		t.Error("ghq get ran")
	}
}

// GetCommand with a bad name made up by a plan struct (not from PlanGet): refused before
// anything is registered.
func TestAttackReposGetCommandBadName(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	for _, gh := range []string{"-x/web", "a/b/c", "acme", "", "acme/web --bare", "acme/web\n"} {
		if _, _, err := s.GetCommand(ctx, app.RepoGet{GitHub: gh}, true); err == nil {
			t.Errorf("GetCommand(%q) accepted", gh)
		}
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 0 {
		t.Errorf("registered: %+v", es.Repos)
	}
	if _, err := os.Stat(f.log); err == nil {
		t.Error("ghq get ran")
	}
}

// What ghq writes to the terminal goes through termsafe, on both outputs.
func TestAttackGetRunOutputIsTermsafe(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	fakeGhqScript(t, f, `printf 'out \033]0;title\007\033[2Jclear \033[31mred\n'
printf 'err \033]52;c;ZXZpbA==\007\342\200\256rtl \033[?1049h\n' >&2
p="`+f.root+`/github.com/acme/web"; /bin/mkdir -p "$p" && git init -q "$p"`)
	s := f.open(t)
	g, err := s.PlanGet(ctx, "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.GetRunner(ctx, g, true)
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	run.SetStdin(strings.NewReader(""))
	run.SetStdout(&out)
	run.SetStderr(&errOut)
	if err := run.Run(); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string]string{"stdout": out.String(), "stderr": errOut.String()} {
		if strings.ContainsAny(b, "\x1b\x07‮") {
			t.Errorf("%s has a control or direction character: %q", name, b)
		}
		if !strings.Contains(b, "out") && !strings.Contains(b, "err") {
			t.Errorf("%s lost its text: %q", name, b)
		}
	}
	place, err := s.Fetched(ctx, g, nil)
	if err != nil || place != g.Dest {
		t.Fatalf("Fetched = %q, %v", place, err)
	}
}

// The registration made by GetRunner is the entry without a path; run, then Fetched
// writes the place (the TUI's whole flow, on the fake ghq).
func TestAttackGetRunnerThenFetched(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	g, err := s.PlanGet(ctx, "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.GetRunner(ctx, g, true)
	if err != nil {
		t.Fatal(err)
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 1 || es.Repos[0].GitHub != "acme/web" || es.Repos[0].Path != "" {
		t.Fatalf("registration before run = %+v", es.Repos)
	}
	var out bytes.Buffer
	run.SetStdout(&out)
	run.SetStderr(&out)
	runErr := run.Run()
	place, err := s.Fetched(ctx, g, runErr)
	if err != nil || place != g.Dest {
		t.Fatalf("Fetched = %q, %v", place, err)
	}
	es, _ = registryOf(t).Load()
	if len(es.Repos) != 1 || es.Repos[0].Path != g.Dest {
		t.Fatalf("registration after = %+v", es.Repos)
	}
}

// ghq get failing with 128 through the runner: the code is in the error, the entry kept
// without a place.
func TestAttackGetRunnerFailureCode(t *testing.T) {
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
	run, err := s.GetRunner(ctx, g, true)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	run.SetStdout(&out)
	run.SetStderr(&out)
	runErr := run.Run()
	_, err = s.Fetched(ctx, g, runErr)
	var gf *app.GetFailedError
	if !errors.As(err, &gf) || gf.Code != 128 {
		t.Fatalf("Fetched = %v", err)
	}
	es, _ := registryOf(t).Load()
	if len(es.Repos) != 1 || es.Repos[0].Path != "" {
		t.Fatalf("registration = %+v", es.Repos)
	}
}

// OpenNew: a registered repository with no store gets one (design-tui.md 2 章, y), and
// the store folder is not there until it is called (n makes nothing: the TUI does not call).
func TestAttackOpenNewMakesTheStore(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	dir := filepath.Join(f.root, "github.com", "acme", "web")
	mkRepo(t, dir)
	if err := registryOf(t).Add(workspace.Entry{GitHub: "acme/web", Path: dir}, true); err != nil {
		t.Fatal(err)
	}
	cs := f.openCrossRepos(t)
	store := filepath.Join(dir, ".git", "yugao")
	if _, err := os.Stat(store); err == nil {
		t.Fatal("a store exists before OpenNew")
	}
	rows, _, err := cs.Cross.Rows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var key string
	for _, r := range rows {
		if r.Name == "web" || strings.HasSuffix(r.Key, "/web") {
			key = r.Key
		}
	}
	if key == "" {
		t.Fatalf("no row for web: %+v", rows)
	}
	if _, err := os.Stat(store); err == nil {
		t.Fatal("reading the rows made a store")
	}
	s, err := cs.OpenNew(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := os.Stat(filepath.Join(store, "yugao.db")); err != nil {
		t.Fatalf("no store after OpenNew: %v", err)
	}
	// A key not registered is refused.
	if _, err := cs.OpenNew(ctx, filepath.Join(f.root, "elsewhere")); err == nil {
		t.Error("OpenNew of an unregistered key")
	}
}

// OpenNew of a registered path whose git common dir is another repository's (a
// .git file / worktree swapped after the view read it) makes no store.
func TestAttackOpenNewOtherCommonDirMakesNoStore(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	dir := filepath.Join(f.root, "github.com", "acme", "web")
	other := filepath.Join(f.root, "github.com", "acme", "other")
	mkRepo(t, dir)
	mkRepo(t, other)
	if err := registryOf(t).Add(workspace.Entry{GitHub: "acme/web", Path: dir}, true); err != nil {
		t.Fatal(err)
	}
	cs := f.openCrossRepos(t)
	rows, _, err := cs.Cross.Rows(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	key := rows[0].Key
	// Swap the repository for a .git file pointing to the other's.
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+filepath.Join(other, ".git")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := cs.OpenNew(ctx, key)
	if err == nil {
		s.Close()
		t.Fatal("OpenNew opened a repository other than the one the view read")
	}
	if _, err := os.Stat(filepath.Join(other, ".git", "yugao")); err == nil {
		t.Error("a store was made in the other repository")
	}
}

// A store put there after the user was shown there was none is not opened by OpenNew
// (store.ErrNotNew), nor changed.
func TestOpenNewRefusesAStorePutAfterTheCheck(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	dir := filepath.Join(f.root, "github.com", "acme", "web")
	mkRepo(t, dir)
	if err := registryOf(t).Add(workspace.Entry{GitHub: "acme/web", Path: dir}, true); err != nil {
		t.Fatal(err)
	}
	cs := f.openCrossRepos(t)
	rows, _, err := cs.Cross.Rows(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	db := filepath.Join(dir, ".git", "yugao", "yugao.db")
	if err := os.MkdirAll(filepath.Dir(db), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db, []byte("planted"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := cs.OpenNew(ctx, rows[0].Key)
	if err == nil {
		s.Close()
		t.Fatal("OpenNew opened a store put after the check")
	}
	if !errors.Is(err, store.ErrNotNew) {
		t.Errorf("err = %v, want store.ErrNotNew", err)
	}
	if b, _ := os.ReadFile(db); string(b) != "planted" {
		t.Error("the store put there was changed")
	}
}
