package wire

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// #54: a work tree whose .git was rewritten (by a sandbox that can write it) to name
// another repository's must not open that repository's store, from the MCP server, the
// CLI and TUI (Open), nor `yugao status` (OpenStatus).

// victim is a repository with a store (the user's other repository, outside the sandbox).
func victim(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(realTempDir(t), "victim")
	mkRepo(t, dir)
	s, err := Open(ctx, dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	return dir
}

// sandboxRepo is the repository the sandbox works in, its .git taken away for the attack
// to put another in its place: what is left of mkRepo's repository without its .git (the
// README of its work tree), made without running git.
func sandboxRepo(t *testing.T) string {
	t.Helper()
	gitfixture.Env(t)
	dir := filepath.Join(realTempDir(t), "sandbox")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func refusedEverywhere(t *testing.T, dir string) {
	t.Helper()
	if s, err := OpenMCP(ctx, dir, WithEnv(tenv(t)), func(o *options) { o.stateDir = t.TempDir() }); !errors.Is(err, ErrForeignGitDir) {
		if s != nil {
			s.Close()
		}
		t.Errorf("OpenMCP = %v, want ErrForeignGitDir", err)
	}
	if s, err := Open(ctx, dir, WithEnv(tenv(t))); !errors.Is(err, ErrForeignGitDir) {
		if s != nil {
			s.Close()
		}
		t.Errorf("Open = %v, want ErrForeignGitDir", err)
	}
	if _, err := OpenStatus(ctx, dir, WithEnv(tenv(t))); !errors.Is(err, ErrForeignGitDir) {
		t.Errorf("OpenStatus = %v, want ErrForeignGitDir", err)
	}
}

func TestAttackForeignGitDir(t *testing.T) {
	t.Parallel()
	// One victim for the cases that only name its .git (they change nothing in it); the
	// case that adds a worktree to the victim makes its own.
	shared := victim(t)
	for name, rewrite := range map[string]func(t *testing.T, sb, v string){
		".git is a link to another repository's .git": func(t *testing.T, sb, v string) {
			if err := os.Symlink(filepath.Join(v, ".git"), filepath.Join(sb, ".git")); err != nil {
				t.Fatal(err)
			}
		},
		".git is a gitfile naming another repository's .git": func(t *testing.T, sb, v string) {
			write(t, filepath.Join(sb, ".git"), "gitdir: "+filepath.Join(v, ".git")+"\n")
		},
		".git is a relative gitfile naming another repository's .git": func(t *testing.T, sb, v string) {
			rel, err := filepath.Rel(sb, filepath.Join(v, ".git"))
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(sb, ".git"), "gitdir: "+rel+"\n")
		},
		".git is a gitfile naming another repository's linked worktree": func(t *testing.T, sb, _ string) {
			v := victim(t)
			wt := filepath.Join(realTempDir(t), "wt")
			gitRun(t, v, "worktree", "add", "-q", "-b", "wt", wt)
			write(t, filepath.Join(sb, ".git"), "gitdir: "+filepath.Join(v, ".git", "worktrees", "wt")+"\n")
		},
		".git is a folder whose commondir names another repository's": func(t *testing.T, sb, v string) {
			g := filepath.Join(sb, ".git")
			if err := os.Mkdir(g, 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(g, "HEAD"), "ref: refs/heads/main\n")
			write(t, filepath.Join(g, "commondir"), filepath.Join(v, ".git")+"\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			sb := sandboxRepo(t)
			rewrite(t, sb, shared)
			refusedEverywhere(t, sb)
			// From a folder under the work tree too.
			sub := filepath.Join(sb, "sub")
			if err := os.Mkdir(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			refusedEverywhere(t, sub)
		})
	}
}

// A linked worktree's record (<common>/worktrees/<n>/gitdir) that does not name the work
// tree back: a sandbox's copy of a real worktree's gitfile is refused.
func TestAttackForeignLinkedWorktreeNotNamedBack(t *testing.T) {
	t.Parallel()
	v := victim(t)
	wt := filepath.Join(realTempDir(t), "wt")
	gitRun(t, v, "worktree", "add", "-q", "-b", "wt", wt)
	b, err := os.ReadFile(filepath.Join(wt, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	sb := sandboxRepo(t)
	write(t, filepath.Join(sb, ".git"), string(b))
	refusedEverywhere(t, sb)
}

// The sandbox's .git made a hard link to another repository's linked worktree's gitfile:
// the record names that worktree's .git, the same file but not this work tree's.
func TestAttackForeignWorktreeGitfileHardLink(t *testing.T) {
	t.Parallel()
	v := victim(t)
	wt := filepath.Join(realTempDir(t), "wt")
	gitRun(t, v, "worktree", "add", "-q", "-b", "wt", wt)
	sb := filepath.Join(filepath.Dir(wt), "sandbox")
	mkRepo(t, sb)
	if err := os.RemoveAll(filepath.Join(sb, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(wt, ".git"), filepath.Join(sb, ".git")); err != nil {
		t.Skipf("no hard link: %v", err)
	}
	refusedEverywhere(t, sb)
}

// A linked worktree whose record is relative (git 2.48's worktree.useRelativePaths):
// relative to the record's folder, it names the work tree back and opens.
func TestOwnTreeRelativeWorktreeRecord(t *testing.T) {
	t.Parallel()
	r := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, r)
	wt := filepath.Join(realTempDir(t), "wt")
	gitRun(t, r, "worktree", "add", "-q", "-b", "wt", wt)
	rec := filepath.Join(r, ".git", "worktrees", "wt")
	rel, err := filepath.Rel(rec, filepath.Join(wt, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(rec, "gitdir"), rel+"\n")
	if err := checkOwnTree(ctx, tenv(t), wt, resolvedTop(t, wt), resolvedCommon(t, filepath.Join(r, ".git"))); err != nil {
		t.Fatalf("checkOwnTree = %v", err)
	}
}

// core.worktree of the git directory names a work tree elsewhere (a submodule's git
// directory, borrowed): the folder the server runs in is not in git's work tree.
func TestAttackForeignGitDirWithCoreWorktree(t *testing.T) {
	t.Parallel()
	v := victim(t)
	other := filepath.Join(realTempDir(t), "other")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, v, "config", "core.worktree", other)
	sb := sandboxRepo(t)
	write(t, filepath.Join(sb, ".git"), "gitdir: "+filepath.Join(v, ".git")+"\n")
	refusedEverywhere(t, sb)
}

// The usual ways in still open: the repository, a folder under it, a linked worktree
// (one under the repository and one elsewhere), and through a link to the folder.
func TestOwnTreeUsualWaysOpen(t *testing.T) {
	t.Parallel()
	r := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, r)
	sub := filepath.Join(r, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(r, ".worktrees", "x")
	gitRun(t, r, "worktree", "add", "-q", "-b", "x", inner)
	outer := filepath.Join(realTempDir(t), "wt")
	gitRun(t, r, "worktree", "add", "-q", "-b", "y", outer)
	link := filepath.Join(realTempDir(t), "link")
	if err := os.Symlink(filepath.Dir(r), link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{r, sub, inner, outer, filepath.Join(inner, "."), filepath.Join(link, "repo"), filepath.Join(link, "repo", "a")} {
		t.Run(dir, func(t *testing.T) {
			s, err := Open(ctx, dir, WithEnv(tenv(t)))
			if err != nil {
				t.Fatalf("Open = %v", err)
			}
			s.Close()
			m, err := OpenMCP(ctx, dir, WithEnv(tenv(t)), func(o *options) { o.stateDir = t.TempDir() })
			if err != nil {
				t.Fatalf("OpenMCP = %v", err)
			}
			m.Close()
			if _, err := OpenStatus(ctx, dir, WithEnv(tenv(t))); err != nil {
				t.Fatalf("OpenStatus = %v", err)
			}
		})
	}
}

// withSubmodule is a repository with a submodule at mod (its git directory under
// .git/modules/mod, core.worktree naming mod), and the submodule's work tree.
func withSubmodule(t *testing.T) (parent, mod string) {
	t.Helper()
	sub := filepath.Join(realTempDir(t), "sub")
	mkRepo(t, sub)
	parent = filepath.Join(realTempDir(t), "parent")
	mkRepo(t, parent)
	gitRun(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "mod")
	return parent, filepath.Join(parent, "mod")
}

// A submodule opens its own store, from the MCP server, Open and OpenStatus.
func TestOwnTreeSubmoduleOpens(t *testing.T) {
	t.Parallel()
	_, mod := withSubmodule(t)
	for _, dir := range []string{mod, filepath.Join(mod, ".")} {
		s, err := Open(ctx, dir, WithEnv(tenv(t)))
		if err != nil {
			t.Fatalf("Open = %v", err)
		}
		s.Close()
		m, err := OpenMCP(ctx, dir, WithEnv(tenv(t)), func(o *options) { o.stateDir = t.TempDir() })
		if err != nil {
			t.Fatalf("OpenMCP = %v", err)
		}
		m.Close()
		if _, err := OpenStatus(ctx, dir, WithEnv(tenv(t))); err != nil {
			t.Fatalf("OpenStatus = %v", err)
		}
	}
}

// A gitfile naming another repository's submodule's git directory: git's work tree is
// that submodule's (its core.worktree), not the sandbox's.
func TestAttackForeignSubmoduleGitDir(t *testing.T) {
	t.Parallel()
	parent, _ := withSubmodule(t)
	sb := sandboxRepo(t)
	write(t, filepath.Join(sb, ".git"), "gitdir: "+filepath.Join(parent, ".git", "modules", "mod")+"\n")
	refusedEverywhere(t, sb)
}

// A submodule's git directory whose core.worktree was taken away: a gitfile naming it
// from elsewhere is not its work tree.
func TestAttackForeignSubmoduleGitDirWithoutWorktree(t *testing.T) {
	t.Parallel()
	parent, _ := withSubmodule(t)
	gd := filepath.Join(parent, ".git", "modules", "mod")
	gitRun(t, "", "--git-dir="+gd, "config", "--unset", "core.worktree")
	sb := sandboxRepo(t)
	write(t, filepath.Join(sb, ".git"), "gitdir: "+gd+"\n")
	refusedEverywhere(t, sb)
}

// The refusal says what happened in words the user reads.
func TestForeignGitDirMessage(t *testing.T) {
	t.Parallel()
	msg := ErrForeignGitDir.Error()
	for _, want := range []string{".git", "store", "worktree"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %q", msg, want)
		}
	}
}
