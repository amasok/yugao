package wire

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// Attacks on wire.Locate (openspec/changes/archive/2026-12-14-ghq-anywhere/design.md 2.1): bare repositories
// and their subdirectories across all 3 forms, normal .git internals, dotfiles home, /tmp,
// symlinks, missing/unreadable paths, and safe.directory refusals.

func TestAttackLocateBareFormsAndSubdirs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		form int
	}{
		{"FormDotGit", gitfixture.FormDotGit},
		{"FormDotBare", gitfixture.FormDotBare},
		{"FormNameGit", gitfixture.FormNameGit},
	} {
		form := tc.form
		t.Run(tc.name, func(t *testing.T) {
			b := gitfixture.NewBare(t, form)
			plainSub := filepath.Join(b.Dir, "plain-sub")
			if form != gitfixture.FormNameGit {
				if err := os.MkdirAll(plainSub, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			// Bare dir itself, common dir, and subdirs inside common/bare must all return ErrBare
			// and never open Cross or create a store.
			bareDirs := []string{
				b.Dir,
				b.Common,
				filepath.Join(b.Common, "refs"),
				filepath.Join(b.Common, "objects"),
			}
			if form != gitfixture.FormNameGit {
				bareDirs = append(bareDirs, plainSub)
			}
			for _, d := range bareDirs {
				p, err := Locate(ctx, d, WithEnv(tenv(t)))
				if !errors.Is(err, gitrepo.ErrBare) || p.Cross {
					t.Errorf("Locate(%s) = %+v, %v; want ErrBare and Cross=false", d, p, err)
				}
			}
			// Worktree attached to the bare repo (Form 4) and its nested subdir open the repo screen.
			wtSub := filepath.Join(b.Feature.Dir, "nested", "pkg")
			if err := os.MkdirAll(wtSub, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, d := range []string{b.Feature.Dir, wtSub} {
				p, err := Locate(ctx, d, WithEnv(tenv(t)))
				if err != nil || p.Cross || p.Folder != d {
					t.Errorf("Locate(worktree %s) = %+v, %v; want repo screen", d, p, err)
				}
			}
			// Worktree subdir that has a direct child repo opens Cross with Upper = worktree dir name.
			childParent := filepath.Join(b.Feature.Dir, "children")
			mkRepo(t, filepath.Join(childParent, "child"))
			p, err := Locate(ctx, childParent, WithEnv(tenv(t)))
			if err != nil || !p.Cross || p.Folder != childParent || p.Upper != filepath.Base(b.Feature.Dir) {
				t.Errorf("Locate(worktree childParent) = %+v, %v", p, err)
			}
			if _, err := os.Lstat(filepath.Join(b.Common, "yugao")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("Locate created store in bare common dir %s: %v", b.Common, err)
			}
		})
	}
}

func TestAttackLocateInsideNormalGitDir(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Git("worktree", "add", "-q", "-b", "feat/wt", filepath.Join(filepath.Dir(r.Dir), "wt"), "main")
	gitEntries, err := os.ReadDir(filepath.Join(r.Dir, ".git", "worktrees"))
	if err != nil || len(gitEntries) == 0 {
		t.Fatalf("worktrees dir: %v", err)
	}
	wtGitDir := filepath.Join(r.Dir, ".git", "worktrees", gitEntries[0].Name())

	for _, d := range []string{
		filepath.Join(r.Dir, ".git"),
		filepath.Join(r.Dir, ".git", "objects"),
		filepath.Join(r.Dir, ".git", "hooks"),
		wtGitDir,
	} {
		p, err := Locate(ctx, d, WithEnv(tenv(t)))
		if err == nil || errors.Is(err, gitrepo.ErrBare) || p.Cross {
			t.Errorf("Locate(%s) = %+v, %v; want non-bare error and Cross=false", d, p, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(r.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("store created in .git: %v", err)
	}
}

func TestAttackLocateDotfilesAndSymlinksAndOutside(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// Outside any repository (including /tmp itself or a subdir inside temp).
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if p, err := Locate(ctx, outside, WithEnv(tenv(t))); err != nil || !p.Cross || p.Folder != outside || p.Upper != "" {
		t.Errorf("Locate(outside) = %+v, %v", p, err)
	}
	if realTmp, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		if p, err := Locate(ctx, os.TempDir(), WithEnv(tenv(t))); err != nil || !p.Cross || p.Folder != realTmp || p.Upper != "" {
			t.Errorf("Locate(TempDir) = %+v, %v", p, err)
		}
	}

	// Dotfiles home with direct repos under a subdir, symlinks, hidden dirs, and bare direct repo.
	dotfiles := filepath.Join(base, "dot\x1b[31mfiles\u202e")
	mkRepo(t, dotfiles)
	// Even if dotfiles root has a repo directly under it, dotfiles root opens itself.
	mkRepo(t, filepath.Join(dotfiles, "direct-under-root"))
	if p, err := Locate(ctx, dotfiles, WithEnv(tenv(t))); err != nil || p.Cross || p.Folder != dotfiles {
		t.Errorf("Locate(dotfiles root) = %+v, %v", p, err)
	}

	// Subdir with ONLY a symlink to a repo and a dot-prefixed hidden repo must NOT trigger Cross.
	onlyLinks := filepath.Join(dotfiles, "links-only")
	if err := os.MkdirAll(onlyLinks, 0o755); err != nil {
		t.Fatal(err)
	}
	targetRepo := filepath.Join(base, "target-repo")
	mkRepo(t, targetRepo)
	if err := os.Symlink(targetRepo, filepath.Join(onlyLinks, "linked")); err != nil {
		t.Fatal(err)
	}
	mkRepo(t, filepath.Join(onlyLinks, ".hidden-repo"))
	if p, err := Locate(ctx, onlyLinks, WithEnv(tenv(t))); err != nil || p.Cross || p.Folder != onlyLinks {
		t.Errorf("Locate(onlyLinks) = %+v, %v; expected repo screen (symlinks/dotfiles ignored)", p, err)
	}

	// Subdir with a direct bare Form 3 repo triggers Cross and sanitizes Upper.
	bareSub := filepath.Join(dotfiles, "bare-holder")
	if err := os.MkdirAll(bareSub, 0o755); err != nil {
		t.Fatal(err)
	}
	bare3 := gitfixture.NewBare(t, gitfixture.FormNameGit)
	// Clone a bare repo directly inside bareSub.
	if out, err := exec.Command("git", "clone", "-q", "--bare", targetRepo, filepath.Join(bareSub, "my.git")).CombinedOutput(); err != nil {
		t.Fatalf("clone bare: %v %s", err, out)
	}
	_ = bare3
	p, err := Locate(ctx, bareSub, WithEnv(tenv(t)))
	if err != nil || !p.Cross || p.Folder != bareSub {
		t.Fatalf("Locate(bareSub) = %+v, %v", p, err)
	}
	if strings.Contains(p.Upper, "\x1b") || strings.Contains(p.Upper, "\u202e") {
		t.Errorf("Upper contains unsanitized control/bidi: %q", p.Upper)
	}
	if !strings.Contains(p.Upper, "⟨U+202E⟩") {
		t.Errorf("Upper did not mark bidi visibly: %q", p.Upper)
	}
	if _, err := os.Lstat(filepath.Join(dotfiles, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dotfiles/.git/yugao created: %v", err)
	}

	// Launching via symlinks resolves to real path and obeys the target's rules.
	linkOutside := filepath.Join(base, "link-outside")
	linkRepo := filepath.Join(base, "link-repo")
	linkBare := filepath.Join(base, "link-bare")
	linkBareSub := filepath.Join(base, "link-bare-sub")
	linkBroken := filepath.Join(base, "link-broken")
	if err := os.Symlink(outside, linkOutside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(targetRepo, linkRepo); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bare3.Dir, linkBare); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bareSub, linkBareSub); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "does-not-exist"), linkBroken); err != nil {
		t.Fatal(err)
	}

	if p, err := Locate(ctx, linkOutside, WithEnv(tenv(t))); err != nil || !p.Cross || p.Folder != outside {
		t.Errorf("Locate(linkOutside) = %+v, %v", p, err)
	}
	if p, err := Locate(ctx, linkRepo, WithEnv(tenv(t))); err != nil || p.Cross || p.Folder != targetRepo {
		t.Errorf("Locate(linkRepo) = %+v, %v", p, err)
	}
	if p, err := Locate(ctx, linkBare, WithEnv(tenv(t))); !errors.Is(err, gitrepo.ErrBare) || p.Cross {
		t.Errorf("Locate(linkBare) = %+v, %v; want ErrBare", p, err)
	}
	if p, err := Locate(ctx, linkBareSub, WithEnv(tenv(t))); err != nil || !p.Cross || p.Folder != bareSub || p.Upper == "" {
		t.Errorf("Locate(linkBareSub) = %+v, %v", p, err)
	}
	if p, err := Locate(ctx, linkBroken, WithEnv(tenv(t))); err == nil || p.Cross {
		t.Errorf("Locate(linkBroken) = %+v, %v; want error", p, err)
	}
}

func TestAttackLocateMissingFilePermissionAndSafeDirectory(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// Nonexistent path.
	if p, err := Locate(ctx, filepath.Join(base, "missing"), WithEnv(tenv(t))); err == nil || p.Cross {
		t.Errorf("Locate(missing) = %+v, %v", p, err)
	}

	// Regular file path.
	regFile := filepath.Join(base, "file.txt")
	if err := os.WriteFile(regFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := Locate(ctx, regFile, WithEnv(tenv(t))); err == nil || p.Cross {
		t.Errorf("Locate(file) = %+v, %v", p, err)
	}

	// Unreadable directory (skip if running as root).
	if os.Geteuid() != 0 {
		noPerm := filepath.Join(base, "noperm")
		if err := os.MkdirAll(noPerm, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(noPerm, 0o755) })
		if p, err := Locate(ctx, noPerm, WithEnv(tenv(t))); err == nil || p.Cross {
			t.Errorf("Locate(0000) = %+v, %v", p, err)
		}
	}

	// Simulated safe.directory refusal via fake git on PATH.
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeGit := "#!/bin/sh\necho \"fatal: detected dubious ownership in repository at '$PWD'\" >&2\nexit 128\n"
	testenv.WriteScript(t, filepath.Join(bin, "git"), fakeGit)
	setVar(t, "PATH", bin)
	repoDir := filepath.Join(base, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if p, err := Locate(ctx, repoDir, WithEnv(tenv(t))); err == nil || p.Cross {
		t.Errorf("Locate(safe.directory refusal) = %+v, %v; want error and Cross=false", p, err)
	}
}
