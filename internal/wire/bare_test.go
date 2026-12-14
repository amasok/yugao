package wire

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// In a worktree of a bare repository of every form (openspec/changes/archive/2026-12-14-ghq-anywhere
// design-bare.md 0 章), the repository opens (checkOwnTree passes for the linked
// worktree), the store is made in the bare repository (G/yugao/yugao.db), and the two
// worktrees read the same store (5 章「開く」).
func TestOpenBareWorktrees(t *testing.T) {
	t.Parallel()
	forms := map[string]int{"P/.git": gitfixture.FormDotGit, "P/.bare": gitfixture.FormDotBare, "name.git": gitfixture.FormNameGit}
	for name, form := range forms {
		t.Run(name, func(t *testing.T) {
			b := gitfixture.NewBare(t, form)
			b.Feature.Write("a.go", lines(30, map[int]string{10: "changed 10"}))
			b.Feature.Commit("change a.go")

			s := open(t, b.Feature.Dir)
			if _, err := os.Lstat(store.Path(b.Common)); err != nil {
				t.Fatalf("no store in the bare repository: %v", err)
			}
			c, err := s.Review.StartReview(ctx, agent, app.StartInput{Title: "X"})
			if err != nil {
				t.Fatal(err)
			}
			if c.BaseBranch != "main" {
				t.Errorf("base = %q, want main", c.BaseBranch)
			}
			other := open(t, b.Main.Dir)
			cs, err := other.Query.Changes(ctx, user)
			if err != nil || len(cs) != 1 || cs[0].ID != string(c.ID) {
				t.Errorf("Changes from the other worktree = %+v, %v", cs, err)
			}
			// A bare clone has no fetch refspec: the base is the local branch, said once.
			notice, mark := s.LocalBase(i18n.Ja)
			if !strings.Contains(notice, "git fetch origin <base>:<base>") || mark != "手元のブランチ" {
				t.Errorf("LocalBase = %q, %q", notice, mark)
			}
			if n, m := s.LocalBase(i18n.En); !strings.Contains(n, "remote-tracking") || m != "local branch" {
				t.Errorf("LocalBase(en) = %q, %q", n, m)
			}
		})
	}
}

// The bare repository itself (outside every worktree) is refused by the TUI's Locate, the
// CLI's status and Open alike, and no G/yugao is made (5 章).
func TestBareItselfRefused(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	if p, err := Locate(ctx, b.Common, WithEnv(tenv(t))); !errors.Is(err, gitrepo.ErrBare) || p.Cross {
		t.Errorf("Locate(bare) = %+v, %v", p, err)
	}
	if _, err := OpenStatus(ctx, b.Common, WithEnv(tenv(t))); !errors.Is(err, gitrepo.ErrBare) {
		t.Errorf("OpenStatus(bare) = %v", err)
	}
	if _, err := OpenApproval(ctx, b.Common, WithEnv(tenv(t))); !errors.Is(err, gitrepo.ErrBare) {
		t.Errorf("OpenApproval(bare) = %v", err)
	}
	if _, err := Open(ctx, b.Common, WithEnv(tenv(t))); !errors.Is(err, gitrepo.ErrBare) {
		t.Errorf("Open(bare) = %v", err)
	}
	if _, err := OpenMCP(ctx, b.Common, WithEnv(tenv(t))); !errors.Is(err, gitrepo.ErrBare) {
		t.Errorf("OpenMCP(bare) = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(b.Common, store.DirName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("G/yugao was made: %v", err)
	}
	// In a worktree, the status opens.
	if _, err := OpenStatus(ctx, b.Main.Dir, WithEnv(tenv(t))); err != nil {
		t.Errorf("OpenStatus(worktree) = %v", err)
	}
}

// A plain repository and a bare one with a fetch refspec have no LocalBase.
func TestLocalBaseNone(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	if n, m := s.LocalBase(i18n.Ja); n != "" || m != "" {
		t.Errorf("LocalBase(plain) = %q, %q", n, m)
	}
	b := gitfixture.NewBare(t, gitfixture.FormDotBare)
	b.Git("config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	if n, m := open(t, b.Main.Dir).LocalBase(i18n.Ja); n != "" || m != "" {
		t.Errorf("LocalBase(refspec) = %q, %q", n, m)
	}
}
