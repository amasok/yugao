//go:build !windows

package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The host's registration repos.toml and its move from folders.toml
// (openspec/changes/ghq-anywhere design.md 1 章). The settings and the folders are
// temporary folders.

type regFixture struct {
	base, cfg string
	r         *Registry
}

func newReg(t *testing.T) *regFixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(base, "config", "yugao")
	return &regFixture{base: base, cfg: cfg, r: NewRegistry(cfg)}
}

// folder is a folder under base registered in folders.toml (as the old yugao does) with
// repos, its worktrees' place wt.
func (x *regFixture) folder(t *testing.T, name, wt string, repos ...Repo) string {
	t.Helper()
	dir := filepath.Join(x.base, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := New(x.cfg, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) > 0 {
		if err := f.Add(repos); err != nil {
			t.Fatal(err)
		}
	}
	if wt != "" {
		if err := f.SetWorktrees(wt); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func (x *regFixture) load(t *testing.T) Entries {
	t.Helper()
	es, err := x.r.Load()
	if err != nil {
		t.Fatal(err)
	}
	return es
}

func keys(es Entries) string {
	var out []string
	for _, e := range es.Repos {
		s := e.GitHub + "@" + e.Path
		if e.Worktrees != "" {
			s += "#" + e.Worktrees
		}
		out = append(out, s)
	}
	return strings.Join(out, ",")
}

func readOf(t *testing.T, p string) string {
	t.Helper()
	b, _ := os.ReadFile(p)
	return string(b)
}

func TestRegistryEmpty(t *testing.T) {
	x := newReg(t)
	es := x.load(t)
	if len(es.Repos) != 0 || es.Refused != "" || !es.FromFolders || es.Unmovable.Any() {
		t.Errorf("es = %+v", es)
	}
}

// While there is no repos.toml, folders.toml is read as it is: two folders, the same
// github at two paths as two entries, the folders' worktrees copied.
func TestRegistryFromFolders(t *testing.T) {
	x := newReg(t)
	a := x.folder(t, "acme", ".worktrees", Repo{Name: "api", GitHub: "acme/api"}, Repo{Name: "web"})
	b := x.folder(t, "work", "", Repo{Name: "api", GitHub: "acme/api"})
	before := readOf(t, filepath.Join(x.cfg, FoldersFile))
	es := x.load(t)
	want := "acme/api@" + a + "/api#.worktrees,@" + a + "/web#.worktrees,acme/api@" + b + "/api"
	if got := keys(es); got != want || !es.FromFolders || es.Unmovable.Any() {
		t.Fatalf("got %q (%+v), want %q", got, es, want)
	}
	if _, err := os.Lstat(filepath.Join(x.cfg, ReposFile)); !os.IsNotExist(err) {
		t.Fatalf("Load made repos.toml: %v", err)
	}
	// The first write makes repos.toml of them; folders.toml is left as it is.
	if err := x.r.Add(Entry{GitHub: "acme/infra"}, false); err != nil {
		t.Fatal(err)
	}
	if after := readOf(t, filepath.Join(x.cfg, FoldersFile)); after != before {
		t.Errorf("folders.toml changed:\n%s", after)
	}
	es = x.load(t)
	if got := keys(es); got != want+",acme/infra@" || es.FromFolders {
		t.Errorf("after the write: %q (%+v)", got, es)
	}
	fi, _ := os.Stat(filepath.Join(x.cfg, ReposFile))
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if !strings.HasPrefix(readOf(t, filepath.Join(x.cfg, ReposFile)), "# yugao") {
		t.Error("no header")
	}
	// Once repos.toml is there, folders.toml is not read.
	x.folder(t, "late", "", Repo{Name: "new"})
	if got := keys(x.load(t)); got != want+",acme/infra@" {
		t.Errorf("read folders.toml after the move: %q", got)
	}
}

// What an old yugao added to folders.toml before the lock is moved too: the move reads
// folders.toml again under the lock.
func TestRegistryMoveReadsAgain(t *testing.T) {
	x := newReg(t)
	a := x.folder(t, "acme", "", Repo{Name: "api"})
	x.load(t)
	x.folder(t, "acme", "", Repo{Name: "late"})
	if err := x.r.Remove("nothing", false); err != nil {
		t.Fatal(err)
	}
	if got := keys(x.load(t)); got != "@"+a+"/api,@"+a+"/late" {
		t.Errorf("got %q", got)
	}
}

// A repos.toml made by another yugao after Load is what is written to: nothing is moved.
func TestRegistryMoveNotWhenMadeMeanwhile(t *testing.T) {
	x := newReg(t)
	x.folder(t, "acme", "", Repo{Name: "api"})
	if es := x.load(t); len(es.Repos) != 1 {
		t.Fatal(es)
	}
	other := NewRegistry(x.cfg)
	if err := os.WriteFile(filepath.Join(x.cfg, ReposFile), []byte("version = 1\n[[repo]]\ngithub = \"acme/one\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := other.Add(Entry{GitHub: "acme/two"}, false); err != nil {
		t.Fatal(err)
	}
	if got := keys(x.load(t)); got != "acme/one@,acme/two@" {
		t.Errorf("got %q", got)
	}
}

// What cannot be moved is not left without asking: a folders.toml that may not be used,
// entries beyond 1,000, of the wrong form, at the same path.
func TestRegistryUnmovable(t *testing.T) {
	t.Run("unusable", func(t *testing.T) {
		x := newReg(t)
		x.folder(t, "acme", "", Repo{Name: "api"})
		os.Chmod(filepath.Join(x.cfg, FoldersFile), 0o666)
		es := x.load(t)
		if len(es.Repos) != 0 || es.Unmovable.Unusable == "" {
			t.Fatalf("es = %+v", es)
		}
		var ue *UnmovableError
		if err := x.r.Add(Entry{GitHub: "acme/x"}, false); !errors.As(err, &ue) || ue.Unmovable.Unusable == "" {
			t.Fatalf("Add = %v", err)
		}
		if _, err := os.Lstat(filepath.Join(x.cfg, ReposFile)); !os.IsNotExist(err) {
			t.Fatal("wrote repos.toml without asking")
		}
		if !strings.Contains(ue.Error(), "folders.toml を使えません") {
			t.Errorf("message %q", ue.Error())
		}
		if err := x.r.Add(Entry{GitHub: "acme/x"}, true); err != nil {
			t.Fatal(err)
		}
		if got := keys(x.load(t)); got != "acme/x@" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("over and bad", func(t *testing.T) {
		x := newReg(t)
		var b strings.Builder
		for i := range 11 {
			fmt.Fprintf(&b, "[[folder]]\npath = %q\n", filepath.Join(x.base, fmt.Sprintf("f%02d", i)))
			for j := range 100 {
				fmt.Fprintf(&b, "[[folder.repo]]\nname = \"r%03d\"\n", j)
			}
		}
		fmt.Fprintf(&b, "[[folder]]\npath = %q\n[[folder.repo]]\nname = \"x\"\ngithub = \"acme/x.git\"\n", filepath.Join(x.base, "g"))
		os.MkdirAll(x.cfg, 0o700)
		os.WriteFile(filepath.Join(x.cfg, FoldersFile), []byte(b.String()), 0o600)
		es := x.load(t)
		if len(es.Repos) != MaxRegistry || es.Unmovable.Over != 100 || es.Unmovable.Bad != 1 {
			t.Fatalf("repos %d, unmovable %+v", len(es.Repos), es.Unmovable)
		}
		var ue *UnmovableError
		if err := x.r.SetPlanned(".worktrees", false); !errors.As(err, &ue) || ue.Unmovable.Count() != 101 {
			t.Fatalf("SetPlanned = %v", err)
		}
		if !strings.Contains(ue.Error(), "101 件を移せません") {
			t.Errorf("message %q", ue.Error())
		}
		if _, err := os.Lstat(filepath.Join(x.cfg, ReposFile)); !os.IsNotExist(err) {
			t.Fatal("wrote repos.toml without asking")
		}
		if err := x.r.SetPlanned(".worktrees", true); err != nil {
			t.Fatal(err)
		}
		es = x.load(t)
		if len(es.Repos) != MaxRegistry || es.Planned != ".worktrees" || es.FromFolders {
			t.Errorf("repos %d planned %q", len(es.Repos), es.Planned)
		}
	})
}

func TestRegistryAddRemove(t *testing.T) {
	x := newReg(t)
	p := filepath.Join(x.base, "src", "api")
	steps := []struct {
		do   func() error
		want string
	}{
		{func() error { return x.r.Add(Entry{GitHub: "acme/api", Path: p}, false) }, "acme/api@" + p},
		{func() error { return x.r.Add(Entry{GitHub: "acme/api", Path: p}, false) }, "acme/api@" + p},
		{func() error { return x.r.Add(Entry{GitHub: "acme/api"}, false) }, "acme/api@" + p + ",acme/api@"},
		{func() error { return x.r.Add(Entry{GitHub: "ACME/API"}, false) }, "acme/api@" + p + ",acme/api@"},
		{func() error { return x.r.Add(Entry{Path: p + "2"}, false) }, "acme/api@" + p + ",acme/api@,@" + p + "2"},
		{func() error { return x.r.SetWorktrees(p, ".", false) }, "acme/api@" + p + "#.,acme/api@,@" + p + "2"},
		{func() error { return x.r.Remove("acme/api", false) }, "acme/api@" + p + "#.,@" + p + "2"},
		{func() error { return x.r.Remove(p, false) }, "@" + p + "2"},
	}
	for i, s := range steps {
		if err := s.do(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		if got := keys(x.load(t)); got != s.want {
			t.Fatalf("step %d: %q, want %q", i, got, s.want)
		}
	}
	for _, bad := range []Entry{{}, {GitHub: "acme/api.git"}, {GitHub: "acme/API.GIT"}, {Path: "relative"}, {Path: "/"}, {GitHub: "a/b", Worktrees: "../x"}} {
		if err := x.r.Add(bad, false); err == nil {
			t.Errorf("Add(%+v) accepted", bad)
		}
	}
	for _, bad := range []string{"../x", ".git", "a/b/c/d", "/"} {
		if err := x.r.SetWorktrees(p+"2", bad, false); err == nil {
			t.Errorf("SetWorktrees(%q) accepted", bad)
		}
	}
	if err := x.r.SetPlanned("/abs", false); err == nil {
		t.Error("SetPlanned of an absolute path accepted")
	}
}

// Two entries whose paths are the same repository are both refused (macOS: the same
// folder spelt in two normalizations).
func TestRegistrySameRepository(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("needs a file system that ignores the normalization")
	}
	r := gitfixture.New(t)
	nfc := filepath.Join(filepath.Dir(r.Dir), "café")
	if err := os.Rename(r.Dir, nfc); err != nil {
		t.Fatal(err)
	}
	nfd := filepath.Join(filepath.Dir(r.Dir), "café")
	x := newReg(t)
	if err := x.r.Add(Entry{Path: nfc}, false); err != nil {
		t.Fatal(err)
	}
	if err := x.r.Add(Entry{Path: nfd}, false); err == nil || !strings.Contains(err.Error(), "同じリポジトリ") {
		t.Fatalf("Add of the same repository = %v", err)
	}
	os.WriteFile(filepath.Join(x.cfg, ReposFile), []byte(fmt.Sprintf("version = 1\n[[repo]]\npath = %q\n[[repo]]\npath = %q\n", nfc, nfd)), 0o600)
	es := x.load(t)
	if len(es.Repos) != 2 || !es.Repos[0].Duplicate || !es.Repos[1].Duplicate {
		t.Errorf("es = %+v", es)
	}
}

func TestRegistryLoadSkipsBadEntries(t *testing.T) {
	x := newReg(t)
	home, _ := os.UserHomeDir()
	ok := filepath.Join(x.base, "ok")
	body := fmt.Sprintf(`version = 1
[planned]
worktrees = "../x"
[[repo]]
[[repo]]
github = "acme/x.git"
[[repo]]
github = "https://evil/x"
[[repo]]
path = "relative"
[[repo]]
path = "%[1]s/"
[[repo]]
path = "%[1]s/../ok"
[[repo]]
path = "/"
[[repo]]
path = %[2]q
[[repo]]
path = %[3]q
[[repo]]
path = %[4]q
[[repo]]
path = "%[1]s/esc\u001b"
[[repo]]
github = "acme/w"
worktrees = "../w"
[[repo]]
github = "acme/ok"
path = %[1]q
[[repo]]
github = "acme/again"
path = %[1]q
[[repo]]
github = "acme/gh"
[[repo]]
github = "ACME/GH"
`, ok, home, x.cfg, filepath.Join(x.cfg, "sub"))
	os.MkdirAll(x.cfg, 0o700)
	os.WriteFile(filepath.Join(x.cfg, ReposFile), []byte(body), 0o600)
	es := x.load(t)
	if got := keys(es); got != "acme/ok@"+ok+",acme/gh@" {
		t.Errorf("got %q", got)
	}
	if es.Skipped != 13 || es.Planned != "" || es.Refused != "" {
		t.Errorf("skipped %d planned %q refused %q", es.Skipped, es.Planned, es.Refused)
	}
}

func TestLocate(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	r1 := filepath.Join(base, "r1")
	r2 := filepath.Join(base, "r2")
	mk := func(p string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		n := gitfixture.New(t)
		if err := os.Rename(n.Dir, p); err != nil {
			t.Fatal(err)
		}
	}
	os.MkdirAll(r1, 0o755)
	mk(filepath.Join(r2, "github.com", "acme", "api"))
	got := Locate([]string{r1, r2, r2}, "acme/api")
	if len(got) != 1 || got[0].Path != filepath.Join(r2, "github.com", "acme", "api") || got[0].Err != nil {
		t.Fatalf("got %+v", got)
	}
	// name.git (ghq get --bare) in another root: two places.
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	nameGit := filepath.Join(r1, "github.com", "acme", "api.git")
	os.MkdirAll(filepath.Dir(nameGit), 0o755)
	if err := os.Rename(b.Dir, nameGit); err != nil {
		t.Fatal(err)
	}
	got = Locate([]string{r1, r2}, "acme/api")
	if len(got) != 2 || got[0].Path != nameGit || got[0].Found.Form != FormNameGit || got[1].Err != nil {
		t.Fatalf("two places: %+v", got)
	}
	// Spelt in another case: the folders' own spelling is given.
	mk(filepath.Join(r2, "github.com", "Octo", "Hello"))
	got = Locate([]string{r2}, "octo/hello")
	if len(got) != 1 || got[0].Path != filepath.Join(r2, "github.com", "Octo", "Hello") {
		t.Fatalf("case: %+v", got)
	}
	// A folder that is not a repository is given with why.
	os.MkdirAll(filepath.Join(r2, "github.com", "acme", "plain"), 0o755)
	got = Locate([]string{r2}, "acme/plain")
	if len(got) != 1 || got[0].Err == nil {
		t.Fatalf("plain: %+v", got)
	}
	// Nothing there, a bad name, a relative root.
	for _, gh := range []string{"acme/none", "acme/x.git", "../x"} {
		if got := Locate([]string{r1, r2}, gh); len(got) != 0 {
			t.Errorf("%s: %+v", gh, got)
		}
	}
	if got := Locate([]string{"relative"}, "acme/api"); len(got) != 0 {
		t.Errorf("relative root: %+v", got)
	}
}

// github.com or the owner's folder being a link is not followed.
func TestLocateLinks(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	real := filepath.Join(base, "real")
	n := gitfixture.New(t)
	os.MkdirAll(filepath.Join(real, "github.com", "acme"), 0o755)
	os.Rename(n.Dir, filepath.Join(real, "github.com", "acme", "api"))
	r1 := filepath.Join(base, "r1")
	os.MkdirAll(r1, 0o755)
	os.Symlink(filepath.Join(real, "github.com"), filepath.Join(r1, "github.com"))
	r2 := filepath.Join(base, "r2", "github.com")
	os.MkdirAll(r2, 0o755)
	os.Symlink(filepath.Join(real, "github.com", "acme"), filepath.Join(r2, "acme"))
	r3 := filepath.Join(base, "r3", "github.com", "acme")
	os.MkdirAll(r3, 0o755)
	os.Symlink(filepath.Join(real, "github.com", "acme", "api"), filepath.Join(r3, "api"))
	got := Locate([]string{r1, filepath.Dir(r2), filepath.Dir(filepath.Dir(r3))}, "acme/api")
	for _, l := range got {
		if l.Err == nil {
			t.Errorf("followed a link: %+v", l)
		}
	}
}

// More than 2,000 names: the spelling in another case is looked for in the first 2,000
// only, the exact one found anyway.
func TestLocateManyOwners(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	host := filepath.Join(base, "github.com")
	for i := range maxFoldRead + 5 {
		os.MkdirAll(filepath.Join(host, fmt.Sprintf("o%05d", i)), 0o755)
	}
	n := gitfixture.New(t)
	os.MkdirAll(filepath.Join(host, "zz-acme"), 0o755)
	os.Rename(n.Dir, filepath.Join(host, "zz-acme", "api"))
	if got := Locate([]string{base}, "zz-acme/api"); len(got) != 1 || got[0].Err != nil {
		t.Errorf("exact beyond 2,000: %+v", got)
	}
}
