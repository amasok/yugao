package gitfixture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every way the fixtures make commits (New, Write and Commit, Feature, Commits, NewBare,
// Prepared) starts no git maintenance or gc, and leaves no objects/maintenance.lock behind:
// git's trace of the whole run has no such command. (Not parallel: GIT_TRACE is the
// process's for the test.)
func TestAttackNoMaintenanceFromAnyFixture(t *testing.T) {
	Env(t)
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)

	var repos []*Repo
	r := New(t)
	r.Write("a", "a\n")
	r.Commit("a")
	r.Feature("feat/y", "a", "b\n")
	repos = append(repos, r)

	c := New(t)
	c.Commits(Change{Msg: "one", Files: []File{{Path: "x", Content: "x\n"}}})
	repos = append(repos, c)

	b := NewBare(t, FormDotGit)
	b.Main.Write("m", "m\n")
	b.Main.Commit("m")
	repos = append(repos, b.Main, b.Feature, b.Origin)

	repos = append(repos, Prepared(t, "attack-maintenance", func(p *Repo) {
		p.Write("p", "p\n")
		p.Commit("p")
	}))

	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "commit") {
		t.Fatalf("no trace of any commit: %q", data)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, "run_command:") && (strings.Contains(line, " maintenance") || strings.Contains(line, " gc")) {
			t.Errorf("a fixture started %q", line)
		}
		if strings.Contains(line, "built-in:") && (strings.Contains(line, " maintenance") || strings.Contains(line, " gc")) {
			t.Errorf("a fixture ran %q", line)
		}
	}
	for _, p := range repos {
		for _, dir := range []string{filepath.Join(p.Dir, ".git"), b.Common} {
			if _, err := os.Stat(filepath.Join(dir, "objects", "maintenance.lock")); err == nil {
				t.Errorf("%s has objects/maintenance.lock", dir)
			}
		}
	}
}
