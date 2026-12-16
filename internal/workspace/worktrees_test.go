//go:build !windows

package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The worktrees' place in folders.toml and the worktrees found under it
// (openspec/changes/cross-planned design.md 1・2・6・8 章), with real worktrees made by
// git worktree add in a temporary folder.

// wtFixture is a repository "repo" (a gitfixture) in a temporary folder, registered with
// a settings' folder of its own.
type wtFixture struct {
	r    *gitfixture.Repo
	f    *Folder
	git  string // the repository's .git
	wts  string // the repository's .worktrees
	base string
}

func newWT(t *testing.T) *wtFixture {
	t.Helper()
	r := gitfixture.New(t)
	base := filepath.Dir(r.Dir)
	f, err := New(filepath.Join(t.TempDir(), "yugao"), base)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Add([]Repo{{Name: "repo"}}); err != nil {
		t.Fatal(err)
	}
	return &wtFixture{r: r, f: f, git: filepath.Join(r.Dir, ".git"), wts: filepath.Join(r.Dir, ".worktrees"), base: base}
}

// add makes the worktree .worktrees/<dir> on a new branch.
func (x *wtFixture) add(t *testing.T, dir, branch string) string {
	t.Helper()
	x.r.Git("worktree", "add", "-q", "-b", branch, filepath.Join(".worktrees", dir))
	return filepath.Join(x.wts, dir)
}

// newWTGoodBad is newWT with x.add(t, "a-good", "good") and x.add(t, "b-bad", "bad"),
// built once and copied for each test (Issue #149: dozens of cases made the same two
// worktrees with git). The copy's worktree records and .git files name its own folders,
// as git would have written them there. Its indexes are not refreshed (the copy's file
// times are new): Worktrees reads no index and runs no git, nor do the tests after this.
// It returns the fixture and the worktree b-bad.
func newWTGoodBad(t *testing.T) (*wtFixture, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "repo")
	gitfixture.PreparedDir(t, "workspace.goodbad", root,
		[]string{"repo/.git/worktrees/", "repo/.worktrees/a-good/.git", "repo/.worktrees/b-bad/.git"}, func() string {
			r := gitfixture.New(t)
			if err := os.Rename(r.Dir, dir); err != nil {
				t.Fatal(err)
			}
			r = gitfixture.At(t, dir)
			r.Git("worktree", "add", "-q", "-b", "good", filepath.Join(".worktrees", "a-good"))
			r.Git("worktree", "add", "-q", "-b", "bad", filepath.Join(".worktrees", "b-bad"))
			return ""
		})
	f, err := New(filepath.Join(t.TempDir(), "yugao"), root)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Add([]Repo{{Name: "repo"}}); err != nil {
		t.Fatal(err)
	}
	x := &wtFixture{r: gitfixture.At(t, dir), f: f, git: filepath.Join(dir, ".git"), wts: filepath.Join(dir, ".worktrees"), base: root}
	return x, filepath.Join(x.wts, "b-bad")
}

func (x *wtFixture) scan(t *testing.T) Worktrees {
	t.Helper()
	w, err := x.f.Worktrees("repo", ".worktrees")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func branches(w Worktrees) string {
	var out []string
	for _, t := range w.List {
		out = append(out, t.Dir+"="+t.Branch)
	}
	return strings.Join(out, ",")
}

func TestValidWorktrees(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]bool{
		".worktrees": true, "wt": true, "a/b/c": true, "a/b/c/d": false, "": false, "/abs": false,
		"../x": false, "a/../b": false, "a//b": false, "a/": false, "./a": false, ".git": false, "a/.GIT": false,
		"a\\b": false, "a\x1bb": false, ".": false, "..": false,
	} {
		if got := ValidWorktrees(s); got != want {
			t.Errorf("ValidWorktrees(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestValidBranch(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]bool{
		"main": true, "feat/login": true, "fix-1.2": true, "日本語": true,
		"": false, "-x": false, "/x": false, "x/": false, "a..b": false, "a@{b": false, "a//b": false,
		"x.lock": false, "a/.b": false, ".a": false, "a b": false, "a~b": false, "a^b": false, "a:b": false,
		"a?b": false, "a*b": false, "a[b": false, "a\\b": false, "a\x1b[31mb": false, "a‮b": false,
		"x.": false, "@": false, strings.Repeat("a", 256): false, strings.Repeat("a", 255): true,
	} {
		if got := ValidBranch(s); got != want {
			t.Errorf("ValidBranch(%q) = %v, want %v", s, got, want)
		}
	}
}

// SetWorktrees writes the place, keeps the repositories, and "" takes it out; a place of
// the wrong form is refused when written and skipped when read.
func TestSetWorktrees(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	if err := x.f.Add([]Repo{{Name: "api", GitHub: "acme/api"}, {Name: "web"}}); err != nil {
		t.Fatal(err)
	}
	if err := x.f.SetWorktrees(".worktrees"); err != nil {
		t.Fatal(err)
	}
	reg, err := x.f.Load()
	if err != nil {
		t.Fatal(err)
	}
	if reg.Worktrees != ".worktrees" || len(reg.Repos) != 2 || reg.Repos[0].GitHub != "acme/api" {
		t.Fatalf("reg = %+v", reg)
	}
	for _, bad := range []string{"../x", "/tmp", ".git", "a/b/c/d"} {
		if err := x.f.SetWorktrees(bad); err == nil {
			t.Errorf("SetWorktrees(%q) was not refused", bad)
		}
	}
	if err := x.f.SetWorktrees(""); err != nil {
		t.Fatal(err)
	}
	reg, _ = x.f.Load()
	if reg.Worktrees != "" || len(reg.Repos) != 2 {
		t.Fatalf("reg = %+v", reg)
	}
	b, _ := os.ReadFile(filepath.Join(x.cfg, FoldersFile))
	if strings.Contains(string(b), "worktrees") {
		t.Errorf("folders.toml still has worktrees:\n%s", b)
	}
	// Written by hand, of the wrong form: not used, counted.
	toml := "[[folder]]\npath = \"" + x.f.Path() + "\"\nworktrees = \"../../etc\"\n[[folder.repo]]\nname = \"api\"\n"
	if err := os.WriteFile(filepath.Join(x.cfg, FoldersFile), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, _ = x.f.Load()
	if reg.Worktrees != "" || reg.Skipped != 1 || len(reg.Repos) != 1 {
		t.Fatalf("reg = %+v", reg)
	}
}

// Real worktrees are found in the order of their folders, detached ones counted, dotted
// ones left out; no place is no worktree.
func TestWorktreesFound(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	if w := x.scan(t); len(w.List) != 0 || w.Excluded != 0 {
		t.Fatalf("no place: %+v", w)
	}
	x.add(t, "c", "feat/c")
	x.add(t, "a", "add-cache")
	x.add(t, ".hidden", "hidden")
	x.r.Git("worktree", "add", "-q", "--detach", filepath.Join(".worktrees", "d"))
	if err := os.Mkdir(filepath.Join(x.wts, "plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	w := x.scan(t)
	if got := branches(w); got != ".worktrees/a=add-cache,.worktrees/c=feat/c" {
		t.Errorf("list = %s", got)
	}
	if w.NoBranch != 1 || w.Excluded != 1 || w.More != 0 {
		t.Errorf("counts = %+v", w)
	}
}

// A fix's worktree (yugao/fix-<PR>, tui-redesign design-agent.md 5.1) is no planned PR.
func TestWorktreesLeaveFixesOut(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	x.add(t, "a", "feat/a")
	x.add(t, "yugao-fix-octo-hello-61", "yugao/fix-61")
	w := x.scan(t)
	if got := branches(w); got != ".worktrees/a=feat/a" {
		t.Errorf("list = %s", got)
	}
	if w.NoBranch != 0 || w.Excluded != 0 {
		t.Errorf("counts = %+v", w)
	}
}

// A relative gitdir (git's worktree.useRelativePaths) checks out too.
func TestWorktreesRelativePaths(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	w := x.add(t, "rel", "rel")
	id := filepath.Join(x.git, "worktrees", "rel")
	if err := os.WriteFile(filepath.Join(w, ".git"), []byte("gitdir: ../../.git/worktrees/rel\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(id, "gitdir"), []byte("../../../.worktrees/rel/.git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := branches(x.scan(t)); got != ".worktrees/rel=rel" {
		t.Errorf("list = %s", got)
	}
}

// Attacks (design.md 8 章の 3): none of them is listed, the others still are.
func TestWorktreesAttacks(t *testing.T) {
	t.Parallel()
	other := gitfixture.New(t)
	other.Git("worktree", "add", "-q", "-b", "o", filepath.Join(other.Dir, "ow"))
	otherRecord := filepath.Join(other.Dir, ".git", "worktrees", "ow")

	write := func(t *testing.T, p, s string) {
		t.Helper()
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(t *testing.T, target, p string) {
		t.Helper()
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
	}
	cases := map[string]struct {
		do       func(t *testing.T, x *wtFixture, w, rec string)
		noBranch bool
	}{
		"gitfile to another repository": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			write(t, filepath.Join(w, ".git"), "gitdir: "+otherRecord+"\n")
		}},
		"gitfile with .. out of the record": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			write(t, filepath.Join(w, ".git"), "gitdir: "+x.git+"/worktrees/../../../"+filepath.Base(other.Dir)+"/.git/worktrees/ow\n")
		}},
		"gitfile a link": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			b, _ := os.ReadFile(filepath.Join(w, ".git"))
			p := filepath.Join(t.TempDir(), "gitfile")
			write(t, p, string(b))
			link(t, p, filepath.Join(w, ".git"))
		}},
		"gitfile too large": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			write(t, filepath.Join(w, ".git"), "gitdir: "+rec+strings.Repeat(" ", 2000)+"\n")
		}},
		"gitfile of two lines": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			write(t, filepath.Join(w, ".git"), "gitdir: "+rec+"\nx\n")
		}},
		"commondir to another repository": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			write(t, filepath.Join(rec, "commondir"), filepath.Join(other.Dir, ".git")+"\n")
		}},
		"gitdir back elsewhere": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			write(t, filepath.Join(rec, "gitdir"), filepath.Join(other.Dir, "ow", ".git")+"\n")
		}},
		"HEAD a link": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			p := filepath.Join(t.TempDir(), "HEAD")
			write(t, p, "ref: refs/heads/main\n")
			link(t, p, filepath.Join(rec, "HEAD"))
		}},
		"HEAD a FIFO": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			os.Remove(filepath.Join(rec, "HEAD"))
			if err := syscall.Mkfifo(filepath.Join(rec, "HEAD"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		"HEAD of 1 MiB": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			write(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/"+strings.Repeat("a", 1<<20)+"\n")
		}},
		"HEAD with control characters": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			write(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/a\x1b[31mb\n")
		}},
		"HEAD a tag": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			write(t, filepath.Join(rec, "HEAD"), "ref: refs/tags/x\n")
		}},
		"HEAD detached": {noBranch: true, do: func(t *testing.T, x *wtFixture, w, rec string) {
			write(t, filepath.Join(rec, "HEAD"), strings.Repeat("ab", 20)+"\n")
		}},
		"record a link": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			moved := filepath.Join(t.TempDir(), "rec")
			if err := os.Rename(rec, moved); err != nil {
				t.Fatal(err)
			}
			link(t, moved, rec)
		}},
		"record writable by others": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			if err := os.Chmod(rec, 0o777); err != nil {
				t.Fatal(err)
			}
		}},
		"worktree a link": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			moved := filepath.Join(t.TempDir(), "w")
			if err := os.Rename(w, moved); err != nil {
				t.Fatal(err)
			}
			link(t, moved, w)
		}},
		"worktree of another user": {do: func(t *testing.T, x *wtFixture, w, rec string) {
			x.f.p.uid++
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			x, w := newWTGoodBad(t)
			rec := filepath.Join(x.git, "worktrees", "b-bad")
			c.do(t, x, w, rec)
			got, err := x.f.Worktrees("repo", ".worktrees")
			if name == "worktree of another user" {
				// The repository itself is then refused (CheckRepo): nothing is read.
				if err == nil {
					t.Fatalf("not refused: %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if b := branches(got); b != ".worktrees/a-good=good" {
				t.Errorf("list = %s", b)
			}
			if c.noBranch && (got.NoBranch != 1 || got.Excluded != 0) || !c.noBranch && (got.Excluded != 1 || got.NoBranch != 0) {
				t.Errorf("counts = %+v", got)
			}
		})
	}
}

// The place a link, or a file: nothing is looked for there.
func TestWorktreesPlaceALink(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	x.add(t, "a", "a")
	moved := filepath.Join(t.TempDir(), "wts")
	if err := os.Rename(x.wts, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, x.wts); err != nil {
		t.Fatal(err)
	}
	if w := x.scan(t); len(w.List) != 0 || w.Excluded != 0 {
		t.Errorf("w = %+v", w)
	}
}

// A thousand children: at most MaxWorktrees are looked at (of at most worktreesRead read),
// the rest counted, those beyond worktreesRead too.
func TestWorktreesBounds(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	x.add(t, "000", "zero")
	for i := range 1000 {
		if err := os.Mkdir(filepath.Join(x.wts, fmt.Sprintf("d%04d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w := x.scan(t)
	if len(w.List)+w.Excluded+w.NoBranch != MaxWorktrees || w.More != 1001-MaxWorktrees {
		t.Errorf("counts = list %d excluded %d more %d", len(w.List), w.Excluded, w.More)
	}
}
