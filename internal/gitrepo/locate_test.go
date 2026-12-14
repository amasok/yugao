package gitrepo

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Locate tells a folder in a repository (its common directory and root), one outside
// any (design.md 2 章), and refuses a bare repository and a git that does not run.
func TestLocate(t *testing.T) {
	r := gitfixture.New(t)
	sub := filepath.Join(r.Dir, "a")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	loc, err := Locate(ctx, osEnv, sub)
	if err != nil || loc.Outside || loc.Common.String() != r.CommonDir() || loc.Top.String() != r.Dir {
		t.Errorf("Locate(sub) = %+v, %v", loc, err)
	}

	out, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if loc, err := Locate(ctx, osEnv, out); err != nil || !loc.Outside {
		t.Errorf("Locate(outside) = %+v, %v", loc, err)
	}
	// Whatever the user's language, git's message is read in English.
	t.Setenv("LANG", "ja_JP.UTF-8")
	t.Setenv("LC_ALL", "ja_JP.UTF-8")
	if loc, err := Locate(ctx, osEnv, out); err != nil || !loc.Outside {
		t.Errorf("Locate(outside, ja) = %+v, %v", loc, err)
	}

	// A bare repository is told as Bare; a worktree of one is in a repository
	// (openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md 4.1).
	bare := filepath.Join(filepath.Dir(r.Dir), "bare.git")
	r.Git("clone", "-q", "--bare", r.Dir, bare)
	if loc, err := Locate(ctx, osEnv, bare); err != nil || !loc.Bare || loc.Common.String() != bare || loc.Top.String() != "" || loc.Outside {
		t.Errorf("Locate(bare) = %+v, %v", loc, err)
	}
	wt := filepath.Join(filepath.Dir(r.Dir), "bare-wt")
	gitfixture.At(t, bare).Git("worktree", "add", "-q", wt, "main")
	if loc, err := Locate(ctx, osEnv, wt); err != nil || loc.Bare || loc.Common.String() != bare || loc.Top.String() != wt {
		t.Errorf("Locate(worktree of bare) = %+v, %v", loc, err)
	}
	// A plain repository's .git is outside the work tree but not bare: it fails as before.
	if loc, err := Locate(ctx, osEnv, filepath.Join(r.Dir, ".git")); err == nil || loc.Bare || errors.Is(err, ErrBare) {
		t.Errorf("Locate(.git) = %+v, %v", loc, err)
	}

	// No git: neither in nor outside a repository.
	t.Setenv("PATH", "")
	if loc, err := Locate(ctx, osEnv, out); err == nil || loc.Outside {
		t.Errorf("Locate(no git) = %+v, %v", loc, err)
	}
}
