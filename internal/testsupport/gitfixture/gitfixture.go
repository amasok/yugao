// Package gitfixture makes throwaway git repositories for tests (design.md 10 章): one
// per test, under t.TempDir(), with commits made by a fixed author at fixed times, and git
// kept away from the user's own settings (GIT_CONFIG_GLOBAL=/dev/null,
// GIT_CONFIG_NOSYSTEM=1, set in the test's environment so that the code under test runs
// git the same way), and with no maintenance or gc started after a commit
// (maintenance.auto=false, gc.auto=0 through GIT_CONFIG_COUNT).
//
// Only tests import it (archtest).
package gitfixture

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// gitEnv is the environment every git of a test runs with; unset are taken away.
var (
	gitEnv = map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		// No maintenance after a commit: git commit starts git maintenance run --auto
		// (detached on newer gits), which holds objects/maintenance.lock while the test
		// reads or copies .git, and is one more git each time. gc.auto=0 is for a git
		// without maintenance (before 2.29), whose commit starts gc --auto. The code under
		// test drops these (gitrepo.Environ): its fetches have --no-auto-maintenance, but
		// FastForward's merge --ff-only may still start maintenance in a test (left as it
		// is: the code under test runs as it does for the user).
		"GIT_CONFIG_COUNT":    "2",
		"GIT_CONFIG_KEY_0":    "maintenance.auto",
		"GIT_CONFIG_VALUE_0":  "false",
		"GIT_CONFIG_KEY_1":    "gc.auto",
		"GIT_CONFIG_VALUE_1":  "0",
		"GIT_AUTHOR_NAME":     "octocat",
		"GIT_AUTHOR_EMAIL":    "octocat@example.com",
		"GIT_COMMITTER_NAME":  "octocat",
		"GIT_COMMITTER_EMAIL": "octocat@example.com",
		"GIT_AUTHOR_DATE":     "2026-01-01T00:00:00Z",
		"GIT_COMMITTER_DATE":  "2026-01-01T00:00:00Z",
	}
	unset = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE"}
	// processWide: ProcessEnv set it for the whole process.
	processWide atomic.Bool
)

// Vars is a copy of the variables every git of a test runs with (the values Env sets), for
// an environment made for one test (internal/testsupport/testenv). The ones Env unsets are
// simply not in it.
func Vars() map[string]string {
	out := make(map[string]string, len(gitEnv))
	for k, v := range gitEnv {
		out[k] = v
	}
	return out
}

// ProcessEnv sets the environment every git of the tests runs with for the whole test
// binary, before the tests run: every package that uses gitfixture calls it, from an init
// in the file of its TestMain (TestMain's first statement must be testguard's). A test
// that changes one of these with t.Setenv is serial, and has it back after.
func ProcessEnv() error {
	for k, v := range gitEnv {
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	for _, k := range unset {
		if err := os.Unsetenv(k); err != nil {
			return err
		}
	}
	processWide.Store(true)
	return nil
}

// Env checks that ProcessEnv set the environment every git of the test runs with (the
// test fails when it did not: the package's TestMain file must call it), and skips the
// test when there is no git. It changes nothing, so the test may be parallel.
func Env(tb testing.TB) {
	tb.Helper()
	if !processWide.Load() {
		tb.Fatal("gitfixture: ProcessEnv was not called (call it from an init in the file of the package's TestMain)")
	}
	if _, err := exec.LookPath("git"); err != nil {
		tb.Skip("no git")
	}
}

// Repo is a repository with a working tree.
type Repo struct {
	tb  testing.TB
	Dir string // the working tree's root (its real path, without symbolic links)
	// Date, when set, is the author's and committer's date of the commits made from now on
	// (Git and Commit), instead of the fixed one: a test's own, so that it changes no other
	// test's git (the tests run in parallel).
	Date string
}

// cmd is git with args in the working tree, at r.Date when it is set.
func (r *Repo) cmd(args ...string) *exec.Cmd {
	c := exec.Command("git", args...)
	c.Dir = r.Dir
	if r.Date != "" {
		c.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+r.Date, "GIT_COMMITTER_DATE="+r.Date)
	}
	return c
}

// New makes a repository on branch main with one commit (README), after Env.
//
// It copies a template made once per environment (Issue #149: the tests make hundreds of
// these, and starting git for each was much of their time), and refreshes the copy's
// index; the repository is the same as one made with init, add and commit.
func New(tb testing.TB) *Repo {
	tb.Helper()
	Env(tb)
	dir, err := filepath.EvalSymlinks(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	dir = filepath.Join(dir, "repo")
	r := &Repo{tb: tb, Dir: dir}
	if src, ok := templateFor(); ok {
		if err := copyTree(src, dir); err != nil {
			tb.Fatal(err)
		}
		// The index has the template's file times and inode numbers: refresh it, so that
		// the working tree is clean to plumbing (git diff-files) too, whatever order the
		// files were copied in.
		r.Git("update-index", "-q", "--refresh")
		return r
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		tb.Fatal(err)
	}
	r.Git("init", "-q", "-b", "main")
	r.Write("README", "readme\n")
	r.Commit("init")
	return r
}

// At is the repository whose working tree is dir (a worktree or a submodule of another).
func At(tb testing.TB, dir string) *Repo { return &Repo{tb: tb, Dir: dir} }

// Git runs git in the working tree and returns its output (the test fails on an error).
func (r *Repo) Git(args ...string) string {
	r.tb.Helper()
	out, err := r.TryGit(args...)
	if err != nil {
		r.tb.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// TryGit runs git in the working tree and returns its output and error.
func (r *Repo) TryGit(args ...string) (string, error) {
	out, err := r.cmd(args...).CombinedOutput()
	return string(out), err
}

// Write writes content to the file at path (relative to the working tree), making its
// folders.
func (r *Repo) Write(path, content string) {
	r.tb.Helper()
	full := filepath.Join(r.Dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.tb.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.tb.Fatal(err)
	}
}

// Commit adds everything and commits it with msg, and returns the new head's oid.
func (r *Repo) Commit(msg string) string {
	r.tb.Helper()
	r.Git("add", "-A")
	// The message goes on stdin, not as an argument: Linux refuses one argument longer than
	// 128 KiB (MAX_ARG_STRLEN), and tests make messages with thousands of trailers.
	c := r.cmd("commit", "-q", "--allow-empty", "-F", "-")
	c.Stdin = strings.NewReader(msg)
	if out, err := c.CombinedOutput(); err != nil {
		r.tb.Fatalf("git commit (message of %d bytes): %v\n%s", len(msg), err, out)
	}
	return r.Head()
}

// Head is the oid HEAD points at.
func (r *Repo) Head() string {
	r.tb.Helper()
	return strings.TrimSpace(r.Git("rev-parse", "HEAD"))
}

// OID is the oid ref points at.
func (r *Repo) OID(ref string) string {
	r.tb.Helper()
	return strings.TrimSpace(r.Git("rev-parse", ref))
}

// Branch makes branch name at HEAD and checks it out.
func (r *Repo) Branch(name string) {
	r.tb.Helper()
	r.Git("switch", "-q", "-c", name)
}

// Switch checks out the branch name.
func (r *Repo) Switch(name string) {
	r.tb.Helper()
	r.Git("switch", "-q", name)
}

// CommonDir is the repository's .git (its real path).
func (r *Repo) CommonDir() string {
	r.tb.Helper()
	out := strings.TrimSpace(r.Git("rev-parse", "--path-format=absolute", "--git-common-dir"))
	p, err := filepath.EvalSymlinks(out)
	if err != nil {
		r.tb.Fatal(err)
	}
	return p
}

// Feature makes the branch name off main with one commit changing path to content, and
// leaves it checked out. It returns the commit's oid.
func (r *Repo) Feature(name, path, content string) string {
	r.tb.Helper()
	r.Branch(name)
	r.Write(path, content)
	return r.Commit("change " + path)
}
