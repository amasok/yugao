//go:build unix

package gitrepo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
)

// fixRepo is a repository with one commit on main (the PR's head), opened with e (osEnv
// when nil).
type fixRepo struct {
	work, head string
	repo       *Repo
	path       string // where the fix's worktree goes
}

func newFixRepo(t *testing.T, e env.Env) *fixRepo {
	t.Helper()
	isolate(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixRepo{work: filepath.Join(root, "work")}
	gitIn(t, root, "init", "-q", f.work)
	writeFile(t, filepath.Join(f.work, "a.txt"), "a\n")
	gitIn(t, f.work, "add", "a.txt")
	f.head = commit(t, f.work, "first")
	if e == nil {
		e = osEnv
	}
	if f.repo, err = Open(context.Background(), e, f.work); err != nil {
		t.Fatal(err)
	}
	f.path = filepath.Join(f.work, ".worktrees", review.FixDirName("Octo", "Hello.World", 61))
	return f
}

func (f *fixRepo) add(t *testing.T) {
	t.Helper()
	if _, err := f.repo.AddFixWorktree(context.Background(), f.path, review.FixBranch(61), f.head, false, false); err != nil {
		t.Fatal(err)
	}
}

// commitIn writes files in the worktree and commits them; it returns the commit.
func (f *fixRepo) commitIn(t *testing.T, files map[string]string, msg string) string {
	t.Helper()
	for p, s := range files {
		writeFile(t, filepath.Join(f.path, p), s)
		gitIn(t, f.path, "add", "--", p)
	}
	return commit(t, f.path, msg)
}

func TestFixWorktreeMadeCheckedAndRemoved(t *testing.T) {
	t.Parallel()
	f := newFixRepo(t, nil)
	ctx := context.Background()
	if !strings.HasSuffix(f.path, "yugao-fix-octo-hello-world-61") {
		t.Fatalf("path = %s", f.path)
	}
	f.add(t)
	if got := gitIn(t, f.path, "rev-parse", "--abbrev-ref", "HEAD"); got != "yugao/fix-61" {
		t.Fatalf("branch = %s", got)
	}
	dirty, err := f.repo.FixDirty(ctx, f.path)
	if err != nil || dirty {
		t.Fatalf("clean: %v %v", dirty, err)
	}
	oid := f.commitIn(t, map[string]string{"a.txt": "b\n", ".github/w.yml": "x\n"}, "Fix it")
	info, err := f.repo.FixState(ctx, f.head, oid, review.FixBranch(61))
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Commits) != 1 || info.Commits[0].OID != oid || info.Commits[0].Subject != "Fix it" || len(info.Files) != 2 {
		t.Fatalf("info = %+v", info)
	}
	if len(info.Warns) != 1 || info.Warns[0].Why != review.FixWhyGitHub {
		t.Fatalf("warns = %+v", info.Warns)
	}
	writeFile(t, filepath.Join(f.path, "new.txt"), "x\n")
	if dirty, err := f.repo.FixDirty(ctx, f.path); err != nil || !dirty {
		t.Fatalf("dirty: %v %v", dirty, err)
	}
	// Used again when the store knows it; refused when it does not.
	if _, err := f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, false, false); err == nil {
		t.Fatal("a place not recorded was used")
	}
	if err := f.repo.RemoveFixWorktree(ctx, f.path, review.FixBranch(61), false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(f.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("still there: %v", err)
	}
	if _, err := f.repo.BranchOID(ctx, review.FixBranch(61)); err == nil {
		t.Fatal("the branch is left")
	}
	if out := gitIn(t, f.work, "worktree", "list"); strings.Contains(out, "yugao-fix") {
		t.Fatalf("worktree left: %s", out)
	}
}

// AddFixWorktree says whether it made the branch, and RemoveFixWorktree with keepBranch
// removes the worktree only: a fix branch there before yugao used it stays.
func TestFixWorktreeBranchMadeAndKept(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b := review.FixBranch(61)
	t.Run("made", func(t *testing.T) {
		f := newFixRepo(t, nil)
		made, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false)
		if err != nil || !made {
			t.Fatalf("made %v, %v", made, err)
		}
	})
	t.Run("there before", func(t *testing.T) {
		f := newFixRepo(t, nil)
		gitIn(t, f.work, "branch", b, f.head)
		made, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false)
		if err != nil || made {
			t.Fatalf("made %v, %v", made, err)
		}
		if err := f.repo.RemoveFixWorktree(ctx, f.path, b, true, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(f.path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("still there: %v", err)
		}
		if oid, err := f.repo.BranchOID(ctx, b); err != nil || oid != f.head {
			t.Fatalf("the branch went: %q %v", oid, err)
		}
		if out := gitIn(t, f.work, "worktree", "list"); strings.Contains(out, "yugao-fix") {
			t.Fatalf("worktree left: %s", out)
		}
	})
	// madeAt: the branch made goes only while it is still at the commit it was made at.
	t.Run("made, still there", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		if err := f.repo.RemoveFixWorktree(ctx, f.path, b, false, f.head); err != nil {
			t.Fatal(err)
		}
		if oid, err := f.repo.BranchOID(ctx, b); err == nil {
			t.Fatalf("the branch stayed at %s", oid)
		}
	})
	t.Run("made, moved meanwhile", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		writeFile(t, filepath.Join(f.path, "moved.txt"), "moved\n")
		gitIn(t, f.path, "add", "moved.txt")
		gitIn(t, f.path, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "moved")
		moved, err := f.repo.BranchOID(ctx, b)
		if err != nil || moved == f.head {
			t.Fatalf("the branch did not move: %s %v", moved, err)
		}
		if err := f.repo.RemoveFixWorktree(ctx, f.path, b, false, f.head); err != nil {
			t.Fatal(err)
		}
		if oid, err := f.repo.BranchOID(ctx, b); err != nil || oid != moved {
			t.Fatalf("the moved branch went: %q %v", oid, err)
		}
	})
	t.Run("madeAt not a commit", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		if err := f.repo.RemoveFixWorktree(ctx, f.path, b, false, "--all"); err == nil {
			t.Fatal("a madeAt that is no oid was used")
		}
	})
}

// The place refused once made (#200): what was made now goes, nothing else. Not parallel:
// it sets checkAddedFix, which the parallel tests read only after it is put back.
func TestFixWorktreeUndoneWhenRefusedAfterAdd(t *testing.T) {
	ctx := context.Background()
	b := review.FixBranch(61)
	errRefused := errors.New("refused")
	refuse := func(t *testing.T, before func(r *Repo, path string)) {
		t.Helper()
		t.Cleanup(func() { checkAddedFix = (*Repo).checkFixPlace })
		checkAddedFix = func(r *Repo, path string) (string, error) {
			if before != nil {
				before(r, path)
			}
			return "", errRefused
		}
	}
	gone := func(t *testing.T, f *fixRepo) {
		t.Helper()
		if _, err := os.Lstat(f.path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the worktree stayed: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(f.work, ".git", "worktrees", filepath.Base(f.path))); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("git's record stayed: %v", err)
		}
		if out := gitIn(t, f.work, "worktree", "list"); strings.Contains(out, "yugao-fix") {
			t.Fatalf("worktree left: %s", out)
		}
	}
	t.Run("branch made", func(t *testing.T) {
		f := newFixRepo(t, nil)
		refuse(t, nil)
		made, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false)
		if !errors.Is(err, errRefused) || made {
			t.Fatalf("made %v, %v", made, err)
		}
		gone(t, f)
		if oid, err := f.repo.BranchOID(ctx, b); err == nil {
			t.Fatalf("the branch made stayed at %s", oid)
		}
		// The place can be used again.
		checkAddedFix = (*Repo).checkFixPlace
		f.add(t)
	})
	t.Run("branch there before", func(t *testing.T) {
		f := newFixRepo(t, nil)
		gitIn(t, f.work, "branch", b, f.head)
		refuse(t, nil)
		if _, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false); err == nil {
			t.Fatal("not refused")
		}
		gone(t, f)
		if oid, err := f.repo.BranchOID(ctx, b); err != nil || oid != f.head {
			t.Fatalf("the branch there before went: %q %v", oid, err)
		}
	})
	t.Run("branch moved meanwhile", func(t *testing.T) {
		f := newFixRepo(t, nil)
		other := commit(t, f.work, "other")
		refuse(t, func(r *Repo, path string) {
			gitIn(t, f.work, "update-ref", "refs/heads/"+b, other)
		})
		if _, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false); err == nil {
			t.Fatal("not refused")
		}
		gone(t, f)
		if oid, err := f.repo.BranchOID(ctx, b); err != nil || oid != other {
			t.Fatalf("the moved branch went: %q %v", oid, err)
		}
	})
	// The place turned into a link to another folder: neither it nor what it names goes.
	t.Run("place now a link", func(t *testing.T) {
		f := newFixRepo(t, nil)
		elsewhere := filepath.Join(filepath.Dir(f.work), "elsewhere")
		writeFile(t, filepath.Join(elsewhere, "keep.txt"), "keep\n")
		moved := filepath.Join(filepath.Dir(f.work), "moved-away")
		refuse(t, func(r *Repo, path string) {
			if err := os.Rename(path, moved); err != nil {
				t.Error(err)
			}
			if err := os.Symlink(elsewhere, path); err != nil {
				t.Error(err)
			}
		})
		if _, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false); err == nil {
			t.Fatal("not refused")
		}
		if fi, err := os.Lstat(f.path); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("the link went: %v", err)
		}
		if _, err := os.Stat(filepath.Join(elsewhere, "keep.txt")); err != nil {
			t.Fatalf("the folder linked went: %v", err)
		}
		if _, err := os.Stat(filepath.Join(moved, "a.txt")); err != nil {
			t.Fatalf("the worktree moved away went: %v", err)
		}
		if oid, err := f.repo.BranchOID(ctx, b); err != nil || oid != f.head {
			t.Fatalf("the branch of a worktree still there went: %q %v", oid, err)
		}
	})
}

func TestFixWorktreeRefusedWithFilterSettings(t *testing.T) {
	t.Parallel()
	t.Run("repository", func(t *testing.T) {
		f := newFixRepo(t, nil)
		gitIn(t, f.work, "config", "filter.x.smudge", "touch /tmp/never")
		_, err := f.repo.AddFixWorktree(context.Background(), f.path, review.FixBranch(61), f.head, false, false)
		if err == nil || !strings.Contains(i18n.Message(i18n.En, err), "filter.x.smudge") {
			t.Fatalf("err = %v", err)
		}
		if _, err := os.Lstat(f.path); err == nil {
			t.Fatal("made")
		}
	})
	t.Run("global", func(t *testing.T) {
		cfg := filepath.Join(t.TempDir(), "gitconfig")
		if out, err := exec.Command("git", "config", "--file", cfg, "filter.lfs.process", "git-lfs filter-process").CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		f := newFixRepo(t, mapEnv(t, map[string]string{"GIT_CONFIG_GLOBAL": cfg}))
		_, err := f.repo.AddFixWorktree(context.Background(), f.path, review.FixBranch(61), f.head, false, false)
		if err == nil || !strings.Contains(i18n.Message(i18n.En, err), "filter.lfs.process") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestFixDirtyRunsNoGitAfterCleanFilterAdded(t *testing.T) {
	t.Parallel()
	f := newFixRepo(t, nil)
	ctx := context.Background()
	f.add(t)
	mark := filepath.Join(t.TempDir(), "ran")
	gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
	gitIn(t, f.path, "config", "--worktree", "filter.x.clean", "touch "+mark+"; cat")
	writeFile(t, filepath.Join(f.path, ".gitattributes"), "* filter=x\n")
	writeFile(t, filepath.Join(f.path, "a.txt"), "changed\n")
	_, err := f.repo.FixDirty(ctx, f.path)
	if err == nil || !strings.Contains(i18n.Message(i18n.En, err), "settings changed") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Lstat(mark); err == nil {
		t.Fatal("the filter ran")
	}
}

func TestFixWorktreeRefusesOtherPlaces(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("a folder there", func(t *testing.T) {
		f := newFixRepo(t, nil)
		if err := os.MkdirAll(f.path, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, true, false); err == nil {
			t.Fatal("a folder yugao did not make was used")
		}
		if err := f.repo.RemoveFixWorktree(ctx, f.path, review.FixBranch(61), false, ""); err == nil {
			t.Fatal("a folder yugao did not make was removed")
		}
		if _, err := os.Lstat(f.path); err != nil {
			t.Fatal("removed")
		}
	})
	t.Run("another worktree there", func(t *testing.T) {
		f := newFixRepo(t, nil)
		gitIn(t, f.work, "worktree", "add", "-q", "-b", "other", filepath.Join(f.work, ".worktrees", "other"))
		if err := os.Rename(filepath.Join(f.work, ".worktrees", "other"), f.path); err != nil {
			t.Fatal(err)
		}
		if err := f.repo.RemoveFixWorktree(ctx, f.path, review.FixBranch(61), false, ""); err == nil {
			t.Fatal("another worktree was removed")
		}
	})
	t.Run("a link", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		elsewhere := filepath.Join(t.TempDir(), "keep")
		writeFile(t, filepath.Join(elsewhere, "k.txt"), "k\n")
		moved := f.path + "-moved"
		if err := os.Rename(f.path, moved); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(moved, f.path); err != nil {
			t.Fatal(err)
		}
		if err := f.repo.RemoveFixWorktree(ctx, f.path, review.FixBranch(61), false, ""); err == nil {
			t.Fatal("a link was followed")
		}
		if _, err := os.Lstat(filepath.Join(moved, "a.txt")); err != nil {
			t.Fatal("what the link names was removed")
		}
	})
	t.Run("a branch elsewhere", func(t *testing.T) {
		f := newFixRepo(t, nil)
		commit(t, f.work, "second")
		gitIn(t, f.work, "branch", review.FixBranch(61))
		if _, err := f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, false, false); err == nil {
			t.Fatal("a branch at another commit was used")
		}
		if _, err := f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, false, true); err != nil {
			t.Fatalf("asked again: %v", err)
		}
	})
}

func TestFixStateLimits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("not after the head", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		gitIn(t, f.path, "checkout", "-q", "--orphan", "tmp")
		other := commit(t, f.path, "elsewhere")
		gitIn(t, f.path, "branch", "-f", review.FixBranch(61), other)
		gitIn(t, f.path, "checkout", "-q", review.FixBranch(61))
		if _, err := f.repo.FixState(ctx, f.head, other, review.FixBranch(61)); !errors.Is(err, review.ErrFixNotDescendant) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("21 commits", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		var oid string
		for i := 0; i < review.MaxFixTreeCommits+1; i++ {
			oid = commit(t, f.path, "c")
		}
		if _, err := f.repo.FixState(ctx, f.head, oid, review.FixBranch(61)); err == nil ||
			!strings.Contains(i18n.Message(i18n.En, err), "at most 20 commits") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("2 MiB", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		big := strings.Repeat("0123456789abcdef\n", (review.MaxFixDiffBytes/17)+10)
		oid := f.commitIn(t, map[string]string{"big.txt": big}, "big")
		if _, err := f.repo.FixState(ctx, f.head, oid, review.FixBranch(61)); err == nil ||
			!strings.Contains(i18n.Message(i18n.En, err), "diff is at most") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("not the branch", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		oid := commit(t, f.path, "c")
		commit(t, f.path, "d")
		if _, err := f.repo.FixState(ctx, f.head, oid, review.FixBranch(61)); err == nil {
			t.Fatal("a commit not at the branch was taken")
		}
	})
}

func TestFixWarnings(t *testing.T) {
	t.Parallel()
	ws := review.FixWarnings([]review.FixFile{
		{Path: ".gitmodules", OldMode: "100644", NewMode: "100644"},
		{Path: "run.sh", OldMode: "100644", NewMode: "100755"},
		{Path: "l", NewMode: "120000"},
		{Path: "b.bin", NewMode: "100644", Binary: true, Size: review.MaxFixFileBytes + 1},
		{Path: "ok.go", OldMode: "100644", NewMode: "100644"},
	})
	var got []string
	for _, w := range ws {
		got = append(got, w.Path+":"+string(w.Why))
	}
	want := "[.gitmodules:gitmodules run.sh:exec l:symlink b.bin:binary b.bin:large]"
	if s := "[" + strings.Join(got, " ") + "]"; s != want {
		t.Fatalf("got %s", s)
	}
}

// Attributes the agent may write (the common directory's info/attributes) do not hide a
// binary file's mark.
func TestFixStateBinaryDespiteAttributes(t *testing.T) {
	t.Parallel()
	f := newFixRepo(t, nil)
	f.add(t)
	oid := f.commitIn(t, map[string]string{"blob.bin": "a\x00b\x00c\n"}, "binary")
	writeFile(t, filepath.Join(f.work, ".git", "info", "attributes"), "* diff\n")
	info, err := f.repo.FixState(context.Background(), f.head, oid, review.FixBranch(61))
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Files) != 1 || !info.Files[0].Binary {
		t.Fatalf("files = %+v", info.Files)
	}
	found := false
	for _, w := range info.Warns {
		found = found || w.Why == review.FixWhyBinary
	}
	if !found {
		t.Fatalf("warns = %+v", info.Warns)
	}
}
