package gitfixture

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The forms of a bare repository with worktrees (openspec/changes/archive/2026-12-14-ghq-anywhere
// design-bare.md 0 章).
const (
	// FormDotGit: P/.git is a bare repository (core.bare = true), its worktrees right
	// under P.
	FormDotGit = 1
	// FormDotBare: P/.bare is a bare repository and P/.git the gitfile "gitdir: ./.bare",
	// its worktrees right under P.
	FormDotBare = 2
	// FormNameGit: P (name.git) is itself a bare repository (ghq get --bare), its
	// worktrees elsewhere (WorktreeDir).
	FormNameGit = 3
)

// Bare is a bare repository of one of the forms, cloned with git clone --bare as it is
// (no fetch refspec is added, so there are no refs/remotes/origin/*), with two worktrees.
type Bare struct {
	tb testing.TB
	// Form is FormDotGit, FormDotBare or FormNameGit.
	Form int
	// Dir is P (the folder registered): the project's folder, or the name.git itself.
	Dir string
	// Common is the bare repository (git's common directory): P/.git, P/.bare or P.
	Common string
	// WorktreeDir is the folder the worktrees are right under: P, or for FormNameGit a
	// folder next to it.
	WorktreeDir string
	// Origin is the repository it was cloned from (its remote origin, a local path).
	Origin *Repo
	// Main and Feature are its worktrees: Main on main, Feature on feat/x (at main).
	Main, Feature *Repo
}

// NewBare makes a bare repository of form (FormDotGit, FormDotBare, FormNameGit) cloned
// from a New repository, with its worktrees "main" (on main) and "feat" (on a new branch
// feat/x), after Env. Every path is a real path.
func NewBare(tb testing.TB, form int) *Bare {
	tb.Helper()
	origin := New(tb)
	root, err := filepath.EvalSymlinks(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	b := &Bare{tb: tb, Form: form, Origin: origin}
	switch form {
	case FormDotGit:
		b.Dir = filepath.Join(root, "proj")
		b.Common = filepath.Join(b.Dir, ".git")
		b.WorktreeDir = b.Dir
	case FormDotBare:
		b.Dir = filepath.Join(root, "proj")
		b.Common = filepath.Join(b.Dir, ".bare")
		b.WorktreeDir = b.Dir
	case FormNameGit:
		b.Dir = filepath.Join(root, "proj.git")
		b.Common = b.Dir
		b.WorktreeDir = filepath.Join(root, "proj-worktrees")
	default:
		tb.Fatalf("gitfixture: no form %d", form)
	}
	if err := os.MkdirAll(b.Dir, 0o755); err != nil {
		tb.Fatal(err)
	}
	b.gitIn(root, "clone", "-q", "--bare", origin.Dir, b.Common)
	if form == FormDotBare {
		if err := os.WriteFile(filepath.Join(b.Dir, ".git"), []byte("gitdir: ./.bare\n"), 0o644); err != nil {
			tb.Fatal(err)
		}
	}
	b.Main = b.AddWorktree("main", "main", false)
	b.Feature = b.AddWorktree("feat", "feat/x", true)
	return b
}

// AddWorktree adds the worktree WorktreeDir/name on branch (made at main when create).
func (b *Bare) AddWorktree(name, branch string, create bool) *Repo {
	b.tb.Helper()
	if err := os.MkdirAll(b.WorktreeDir, 0o755); err != nil {
		b.tb.Fatal(err)
	}
	dir := filepath.Join(b.WorktreeDir, name)
	args := []string{"--git-dir=" + b.Common, "worktree", "add", "-q"}
	if create {
		args = append(args, "-b", branch, dir, "main")
	} else {
		args = append(args, dir, branch)
	}
	b.gitIn(b.Dir, args...)
	return At(b.tb, dir)
}

// Git runs git on the bare repository (--git-dir) and returns its output.
func (b *Bare) Git(args ...string) string {
	b.tb.Helper()
	return b.gitIn(b.Dir, append([]string{"--git-dir=" + b.Common}, args...)...)
}

func (b *Bare) gitIn(dir string, args ...string) string {
	b.tb.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		b.tb.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}
