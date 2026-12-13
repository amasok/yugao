//go:build unix

package wire

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// #54 (second round): malformed .git files, special files, linked worktree records that
// are links, and spellings of the usual paths.

// notOpened: none of Open / OpenMCP / OpenStatus opens a store (any error; git itself may
// already refuse a malformed .git before the check).
func notOpened(t *testing.T, dir string) {
	t.Helper()
	if s, err := Open(ctx, dir, WithEnv(tenv(t))); err == nil {
		s.Close()
		t.Errorf("Open opened a store in %s", dir)
	}
	if s, err := OpenMCP(ctx, dir, WithEnv(tenv(t)), func(o *options) { o.stateDir = t.TempDir() }); err == nil {
		s.Close()
		t.Errorf("OpenMCP opened a store in %s", dir)
	}
	// OpenStatus of a folder git finds no repository in is the cross-repo view's status
	// (no store of this folder), so it is not asserted here.
}

func TestAttackMalformedGitfile(t *testing.T) {
	t.Parallel()
	v := victim(t) // only named by the gitfiles; nothing changes it
	for name, body := range map[string]func(v string) string{
		"empty":           func(v string) string { return "" },
		"prefix only":     func(v string) string { return "gitdir: \n" },
		"prefix no space": func(v string) string { return "gitdir:" + filepath.Join(v, ".git") + "\n" },
		"NUL in path":     func(v string) string { return "gitdir: " + filepath.Join(v, ".git") + "\x00junk\n" },
		"huge padding": func(v string) string {
			return "gitdir: " + strings.Repeat(" ", 8<<10) + filepath.Join(v, ".git") + "\n"
		},
		"huge path": func(v string) string {
			return "gitdir: " + strings.Repeat("a/../", 4<<10) + filepath.Join(v, ".git") + "\n"
		},
		"two lines, second real": func(v string) string { return "gitdir: /nonexistent\ngitdir: " + filepath.Join(v, ".git") + "\n" },
		"CR only separator":      func(v string) string { return "gitdir: /nonexistent\rgitdir: " + filepath.Join(v, ".git") + "\n" },
		"leading junk line":      func(v string) string { return "junk\ngitdir: " + filepath.Join(v, ".git") + "\n" },
		"path with trailing slash dots": func(v string) string {
			return "gitdir: " + filepath.Join(v, ".git") + "/./\n"
		},
	} {
		t.Run(name, func(t *testing.T) {
			sb := sandboxRepo(t)
			write(t, filepath.Join(sb, ".git"), body(v))
			notOpened(t, sb)
		})
	}
}

// A relative gitfile that climbs out of the sandbox to the victim, from a nested sandbox.
func TestAttackRelativeGitfileClimbs(t *testing.T) {
	t.Parallel()
	v := victim(t)
	sb := filepath.Join(v, "..", "deep", "er", "sandbox")
	mkRepo(t, sb)
	if err := os.RemoveAll(filepath.Join(sb, ".git")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(sb, ".git"), "gitdir: ../../../victim/.git\n")
	refusedEverywhere(t, sb)
}

func TestAttackGitIsFIFO(t *testing.T) {
	t.Parallel()
	sb := sandboxRepo(t)
	if err := syscall.Mkfifo(filepath.Join(sb, ".git"), 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		notOpened(t, sb)
	}()
	<-done // must not hang on opening the FIFO
}

func TestAttackGitIsSocket(t *testing.T) {
	t.Parallel()
	sb := sandboxRepo(t)
	// sun_path is short: bind in a short dir, then move it.
	short, err := os.MkdirTemp("/tmp", "ys")
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(short)
	l, err := net.Listen("unix", filepath.Join(short, "s"))
	if err != nil {
		t.Skip(err)
	}
	defer l.Close()
	if err := os.Rename(filepath.Join(short, "s"), filepath.Join(sb, ".git")); err != nil {
		t.Skip(err)
	}
	notOpened(t, sb)
}

// A linked worktree's record (<common>/worktrees/<n>/gitdir) that is a link to a file
// naming the work tree's .git back: not followed.
func TestAttackWorktreeRecordIsLink(t *testing.T) {
	t.Parallel()
	r := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, r)
	wt := filepath.Join(realTempDir(t), "wt")
	gitRun(t, r, "worktree", "add", "-q", "-b", "wt", wt)
	rec := filepath.Join(r, ".git", "worktrees", "wt", "gitdir")
	real := filepath.Join(realTempDir(t), "gitdir.copy")
	b, err := os.ReadFile(rec)
	if err != nil {
		t.Fatal(err)
	}
	write(t, real, string(b))
	if err := os.Remove(rec); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, rec); err != nil {
		t.Fatal(err)
	}
	refusedEverywhere(t, wt)
}

// The record names a different file (the sandbox's own .git copy), not the work tree's.
func TestAttackWorktreeRecordNamesOtherFile(t *testing.T) {
	t.Parallel()
	r := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, r)
	wt := filepath.Join(realTempDir(t), "wt")
	gitRun(t, r, "worktree", "add", "-q", "-b", "wt", wt)
	rec := filepath.Join(r, ".git", "worktrees", "wt", "gitdir")
	write(t, rec, filepath.Join(r, ".git")+"\n") // names a folder that is not wt/.git
	refusedEverywhere(t, wt)
}

// A worktree record that is huge, NUL-laden or empty: refused, not a crash.
func TestAttackWorktreeRecordMalformed(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"empty": "",
		"NUL":   "x\x00y\n",
		"huge":  strings.Repeat("a", 8<<10),
	} {
		t.Run(name, func(t *testing.T) {
			r := filepath.Join(realTempDir(t), "repo")
			mkRepo(t, r)
			wt := filepath.Join(realTempDir(t), "wt")
			gitRun(t, r, "worktree", "add", "-q", "-b", "wt", wt)
			write(t, filepath.Join(r, ".git", "worktrees", "wt", "gitdir"), body)
			refusedEverywhere(t, wt)
		})
	}
}

// A gitfile naming a linked worktree's admin dir of the same repository, while its record
// names another work tree: the sandbox borrows a sibling worktree's identity.
func TestAttackBorrowSiblingWorktreeAdminDir(t *testing.T) {
	t.Parallel()
	r := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, r)
	wt := filepath.Join(realTempDir(t), "wt")
	gitRun(t, r, "worktree", "add", "-q", "-b", "wt", wt)
	sb := sandboxRepo(t)
	write(t, filepath.Join(sb, ".git"), "gitdir: "+filepath.Join(r, ".git", "worktrees", "wt")+"\n")
	refusedEverywhere(t, sb)
}

// A gitfile naming the repository's own .git (same repository, other work tree): the
// submodule branch must not accept it without a core.worktree naming this tree.
func TestAttackGitfileNamesSameRepoGitDir(t *testing.T) {
	t.Parallel()
	r := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, r)
	sb := sandboxRepo(t)
	write(t, filepath.Join(sb, ".git"), "gitdir: "+filepath.Join(r, ".git")+"\n")
	refusedEverywhere(t, sb)
}

// A borrowed submodule git directory whose core.worktree is relative and names a folder
// that is not the sandbox.
func TestAttackSubmoduleBorrowedRelativeWorktree(t *testing.T) {
	t.Parallel()
	parent, _ := withSubmodule(t)
	gd := filepath.Join(parent, ".git", "modules", "mod")
	sb := sandboxRepo(t)
	write(t, filepath.Join(sb, ".git"), "gitdir: "+gd+"\n")
	// The sandbox is where core.worktree points only if it were written by the victim; a
	// relative setting resolved against gitdir must not land on the sandbox either.
	gitRun(t, "", "--git-dir="+gd, "config", "core.worktree", "../../../../nowhere")
	notOpened(t, sb) // git itself may fail on the missing work tree; either way no store
}

// A submodule opened by a relative core.worktree and relative gitfile (what git writes).
func TestOwnTreeSubmoduleSubfolder(t *testing.T) {
	t.Parallel()
	_, mod := withSubmodule(t)
	sub := filepath.Join(mod, "d", "e")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, sub, WithEnv(tenv(t)))
	if err != nil {
		t.Fatalf("Open = %v", err)
	}
	s.Close()
}

// A worktree's subfolder opens (inside the repository's tree and outside).
func TestOwnTreeLinkedWorktreeSubfolder(t *testing.T) {
	t.Parallel()
	r := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, r)
	for _, wt := range []string{filepath.Join(r, ".worktrees", "in"), filepath.Join(realTempDir(t), "out")} {
		gitRun(t, r, "worktree", "add", "-q", "-b", filepath.Base(wt), wt)
		sub := filepath.Join(wt, "a", "b")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		s, err := Open(ctx, sub, WithEnv(tenv(t)))
		if err != nil {
			t.Fatalf("Open(%s) = %v", sub, err)
		}
		s.Close()
		if _, err := OpenStatus(ctx, sub, WithEnv(tenv(t))); err != nil {
			t.Fatalf("OpenStatus(%s) = %v", sub, err)
		}
	}
}

// The path as the shell gives it, not resolved: t.TempDir() on macOS is under /var, a
// link to /private/var.
func TestOwnTreeUnresolvedTempPath(t *testing.T) {
	t.Parallel()
	r := filepath.Join(t.TempDir(), "repo")
	mkRepo(t, r)
	wt := filepath.Join(t.TempDir(), "wt")
	gitRun(t, r, "worktree", "add", "-q", "-b", "u", wt)
	for _, dir := range []string{r, wt, wt + "/"} {
		s, err := Open(ctx, dir, WithEnv(tenv(t)))
		if err != nil {
			t.Fatalf("Open(%s) = %v", dir, err)
		}
		s.Close()
		if _, err := OpenStatus(ctx, dir, WithEnv(tenv(t))); err != nil {
			t.Fatalf("OpenStatus(%s) = %v", dir, err)
		}
	}
}

// A relative path (the process's cwd).
func TestOwnTreeRelativeDir(t *testing.T) {
	r := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, r)
	if err := os.MkdirAll(filepath.Join(r, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(r)
	for _, dir := range []string{".", "x", "../repo/x"} {
		s, err := Open(ctx, dir, WithEnv(tenv(t)))
		if err != nil {
			t.Fatalf("Open(%s) = %v", dir, err)
		}
		s.Close()
	}
}

// A path whose case differs from the folder's (macOS APFS is case-insensitive by default).
func TestOwnTreeCaseDifferentPath(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("case-insensitive file system assumed on darwin only")
	}
	base := realTempDir(t)
	r := filepath.Join(base, "Repo")
	mkRepo(t, r)
	if _, err := os.Stat(filepath.Join(base, "rEPO")); err != nil {
		t.Skip("file system is case-sensitive")
	}
	wt := filepath.Join(base, "WT")
	gitRun(t, r, "worktree", "add", "-q", "-b", "c", wt)
	for _, dir := range []string{filepath.Join(base, "rEPO"), filepath.Join(base, "wt")} {
		s, err := Open(ctx, dir, WithEnv(tenv(t)))
		if err != nil {
			t.Fatalf("Open(%s) = %v", dir, err)
		}
		s.Close()
		if _, err := OpenStatus(ctx, dir, WithEnv(tenv(t))); err != nil {
			t.Fatalf("OpenStatus(%s) = %v", dir, err)
		}
	}
}

// A work tree reached through a link to a folder above, with the sandbox's .git a link to
// the same repository's own .git (a link is refused even to itself).
func TestAttackGitLinkToOwnGitDir(t *testing.T) {
	t.Parallel()
	r := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, r)
	real := filepath.Join(realTempDir(t), "real.git")
	if err := os.Rename(filepath.Join(r, ".git"), real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(r, ".git")); err != nil {
		t.Fatal(err)
	}
	refusedEverywhere(t, r)
}

// Under a parent folder that is itself a repository: a sandbox folder with no .git of its
// own opens the parent's store only as the parent's own work tree (git's own rule).
func TestOwnTreeFolderUnderParentRepo(t *testing.T) {
	t.Parallel()
	r := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, r)
	dir := filepath.Join(r, "nested", "deeper")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatalf("Open = %v", err)
	}
	s.Close()
}
