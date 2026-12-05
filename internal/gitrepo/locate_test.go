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
	loc, err := Locate(ctx, sub)
	if err != nil || loc.Outside || loc.Common != r.CommonDir() || loc.Top != r.Dir {
		t.Errorf("Locate(sub) = %+v, %v", loc, err)
	}

	out, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if loc, err := Locate(ctx, out); err != nil || !loc.Outside {
		t.Errorf("Locate(outside) = %+v, %v", loc, err)
	}
	// Whatever the user's language, git's message is read in English.
	t.Setenv("LANG", "ja_JP.UTF-8")
	t.Setenv("LC_ALL", "ja_JP.UTF-8")
	if loc, err := Locate(ctx, out); err != nil || !loc.Outside {
		t.Errorf("Locate(outside, ja) = %+v, %v", loc, err)
	}

	bare := filepath.Join(filepath.Dir(r.Dir), "bare.git")
	r.Git("clone", "-q", "--bare", r.Dir, bare)
	if _, err := Locate(ctx, bare); !errors.Is(err, ErrBare) {
		t.Errorf("Locate(bare) = %v", err)
	}
	wt := filepath.Join(filepath.Dir(r.Dir), "bare-wt")
	gitfixture.At(t, bare).Git("worktree", "add", "-q", wt, "main")
	if _, err := Locate(ctx, wt); !errors.Is(err, ErrBare) {
		t.Errorf("Locate(worktree of bare) = %v", err)
	}

	// No git: neither in nor outside a repository.
	t.Setenv("PATH", "")
	if loc, err := Locate(ctx, out); err == nil || loc.Outside {
		t.Errorf("Locate(no git) = %+v, %v", loc, err)
	}
}
