package gitfixture_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// buildTwo is a build for Prepared: a commit on main and a branch with one more.
func buildTwo(r *gitfixture.Repo) {
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\ntwo\n3\n")
}

// Prepared gives the repository its build makes (Issue #149): the same files under .git,
// the same branches and head, a clean working tree even to plumbing; and after the first,
// it runs git only to refresh the copy's index.
func TestPreparedIsTheBuild(t *testing.T) {
	gitfixture.Env(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "git.log")
	testenv.WriteScript(t, filepath.Join(bin, "git"), "#!/bin/sh\necho \"$1\" >> '"+log+"'\nexec '"+real+"' \"$@\"\n")
	// A PATH of its own gives this test repositories of its own.
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	built := gitfixture.New(t)
	buildTwo(built)
	first := gitfixture.Prepared(t, "two", buildTwo)
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	r := gitfixture.Prepared(t, "two", buildTwo)
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(string(b)); len(got) != 1 || got[0] != "update-index" {
		t.Errorf("the second Prepared ran git %q, want only update-index", got)
	}
	for _, p := range []*gitfixture.Repo{first, r} {
		if p.Dir == built.Dir || p.Dir == first.Dir && p != first {
			t.Fatalf("not a repository of its own: %s", p.Dir)
		}
		if !slices.Equal(gitTree(t, p), gitTree(t, built)) {
			t.Errorf("%s/.git differs from the build's:\n%q\n%q", p.Dir, gitTree(t, p), gitTree(t, built))
		}
		if p.Git("rev-parse", "HEAD", "main", "feat/x") != built.Git("rev-parse", "HEAD", "main", "feat/x") {
			t.Error("other commits")
		}
		if out, err := p.TryGit("diff-files", "--quiet"); err != nil {
			t.Errorf("the working tree is not clean to plumbing: %v %s", err, out)
		}
		if strings.TrimSpace(p.Git("status", "--porcelain")) != "" {
			t.Error("the working tree is not clean")
		}
	}
}

// A copy's change reaches neither the next copy nor another name's repository.
func TestPreparedCopiesAreTheirOwn(t *testing.T) {
	a := gitfixture.Prepared(t, "own", buildTwo)
	a.Write("b.go", "x\n")
	a.Commit("more")
	b := gitfixture.Prepared(t, "own", buildTwo)
	if b.Dir == a.Dir || b.Head() == a.Head() {
		t.Errorf("the second copy has the first's commit")
	}
	if _, err := os.Stat(filepath.Join(b.Dir, "b.go")); err == nil {
		t.Error("the second copy has the first's file")
	}
	other := gitfixture.Prepared(t, "other", func(r *gitfixture.Repo) { r.Write("c.go", "c\n"); r.Commit("c") })
	if _, err := os.Stat(filepath.Join(other.Dir, "a.go")); err == nil {
		t.Error("another name's repository has this one's file")
	}
}
