package gitfixture_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// oldNew makes the repository the way New made every one before Issue #149: init, write,
// add and commit in the test's own folder.
func oldNew(t testing.TB) *gitfixture.Repo {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, "repo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := gitfixture.At(t, dir)
	r.Git("init", "-q", "-b", "main")
	r.Write("README", "readme\n")
	r.Commit("init")
	return r
}

// gitTree lists the files under the repository's .git (other than the index, whose file
// times differ) with their modes and contents.
func gitTree(t *testing.T, r *gitfixture.Repo) []string {
	t.Helper()
	root := filepath.Join(r.Dir, ".git")
	var out []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		info, err := d.Info()
		if err != nil {
			return err
		}
		line := rel + " " + info.Mode().String()
		if d.Type().IsRegular() && rel != "index" {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			line += " " + string(b)
		}
		out = append(out, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// New gives the repository init, add and commit gave (Issue #149): the same commit, branch,
// settings, hooks and files under .git, a clean working tree even to plumbing, and no path
// of the template in it.
func TestNewIsTheSameAsInitAndCommit(t *testing.T) {
	gitfixture.Env(t)
	got, want := gitfixture.New(t), oldNew(t)
	for _, args := range [][]string{
		{"rev-parse", "HEAD"},
		{"symbolic-ref", "HEAD"},
		{"log", "--format=%H %an <%ae> %aI %cn <%ce> %cI %B"},
		{"config", "--list", "--local"},
		{"ls-files", "--stage"},
		{"status", "--porcelain=v2", "--branch"},
	} {
		if g, w := got.Git(args...), want.Git(args...); g != w {
			t.Errorf("git %s:\n got %q\nwant %q", strings.Join(args, " "), g, w)
		}
	}
	if out, err := got.TryGit("diff-files", "--quiet"); err != nil {
		t.Errorf("git diff-files on the copy: %v %s", err, out)
	}
	g, w := gitTree(t, got), gitTree(t, want)
	if strings.Join(g, "\n---\n") != strings.Join(w, "\n---\n") {
		t.Errorf(".git differs:\n got %q\nwant %q", g, w)
	}
	b, err := os.ReadFile(filepath.Join(got.Dir, "README"))
	if err != nil || string(b) != "readme\n" {
		t.Errorf("README: %q %v", b, err)
	}
}

// New starts git once (to refresh the index) after the first repository of an environment,
// not init, add and commit again (Issue #149).
func TestNewStartsGitOnce(t *testing.T) {
	gitfixture.Env(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "git.log")
	testenv.WriteScript(t, filepath.Join(bin, "git"), "#!/bin/sh\necho \"$1\" >> '"+log+"'\nexec '"+real+"' \"$@\"\n")
	// A PATH of its own gives this test a template of its own.
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	gitfixture.New(t)
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	r := gitfixture.New(t)
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(string(b)); len(got) != 1 || got[0] != "update-index" {
		t.Errorf("the second New ran git %q, want only update-index", got)
	}
	if r.Head() == "" {
		t.Error("no head")
	}
}

// BenchmarkNew compares New with the init, add and commit it replaced (Issue #149).
func BenchmarkNew(b *testing.B) {
	gitfixture.Env(b)
	b.Run("copy", func(b *testing.B) {
		for b.Loop() {
			gitfixture.New(b)
		}
	})
	b.Run("init", func(b *testing.B) {
		for b.Loop() {
			oldNew(b)
		}
	})
}

// New called from many tests at once gives each its own repository, and a change in one
// reaches neither another nor the next New.
func TestNewInParallel(t *testing.T) {
	gitfixture.Env(t)
	const n = 16
	var (
		mu    sync.Mutex
		heads = map[string]int{}
		dirs  = map[string]bool{}
	)
	t.Run("group", func(t *testing.T) {
		for i := range n {
			t.Run("", func(t *testing.T) {
				t.Parallel()
				r := gitfixture.New(t)
				r.Write("README", "changed\n")
				r.Write(".git/hooks/pre-commit", "#!/bin/sh\nexit 0\n")
				r.Git("config", "user.name", "n"+string(rune('a'+i)))
				mu.Lock()
				heads[r.Head()]++
				dirs[r.Dir] = true
				mu.Unlock()
			})
		}
	})
	if len(heads) != 1 || len(dirs) != n {
		t.Fatalf("heads %v, %d folders, want one head and %d folders", heads, len(dirs), n)
	}
	r := gitfixture.New(t)
	if out := r.Git("status", "--porcelain"); out != "" {
		t.Errorf("a new repository after the changes: %q", out)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, ".git", "hooks", "pre-commit")); !os.IsNotExist(err) {
		t.Errorf("pre-commit reached the next repository: %v", err)
	}
	if out, _ := r.TryGit("config", "--local", "user.name"); out != "" {
		t.Errorf("user.name reached the next repository: %q", out)
	}
}
