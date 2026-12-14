package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// Every git of the tests runs with gitfixture's environment, the process's, set before any
// test runs (openspec/changes/archive/2026-12-14-test-env design-tests.md 6 章).
func init() {
	if err := gitfixture.ProcessEnv(); err != nil {
		panic(err)
	}
}

func needGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
}

func TestTopLevelAndRepoName(t *testing.T) {
	needGit(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "my-repo")
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	top, err := TopLevel(ctx, osEnv, sub)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(root)
	got, _ := filepath.EvalSymlinks(top)
	if got != want {
		t.Errorf("TopLevel = %q, want %q", top, root)
	}
	if name := RepoName(ctx, osEnv, sub); name != "my-repo" {
		t.Errorf("RepoName = %q", name)
	}
}

// Outside a repository: an error with git's message, terminal-safe, and no name.
func TestOutsideARepository(t *testing.T) {
	needGit(t)
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	_, err := TopLevel(ctx, osEnv, dir)
	if err == nil || !strings.Contains(err.Error(), "git rev-parse --show-toplevel") || !termsafe.Safe(err.Error()) {
		t.Errorf("TopLevel = %v", err)
	}
	if name := RepoName(ctx, osEnv, dir); name != "" {
		t.Errorf("RepoName = %q", name)
	}
}
