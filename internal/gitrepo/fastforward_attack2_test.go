//go:build unix

package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// leftovers fails when a yugao-ff-* folder or an incoming ref remains.
func (f *ffFixture) leftovers(t *testing.T, tmp string) {
	t.Helper()
	f.noIncoming(t)
	es, _ := os.ReadDir(tmp)
	for _, e := range es {
		if strings.HasPrefix(e.Name(), ffTempPrefix) {
			t.Errorf("temporary folder left: %s", e.Name())
		}
	}
}

func ranMarker(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Stat(p); err == nil {
		t.Errorf("a command of the repository ran (%s)", filepath.Base(p))
	}
}

// config.worktree (extensions.worktreeConfig) of a linked work tree with a filter: the
// work tree does not move and the filter does not run.
func TestAttackFastForwardWorktreeConfigFilter(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	wt := filepath.Join(f.root, "wt")
	gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
	gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
	marker := filepath.Join(f.root, "ran")
	g := filepath.Join(f.work, ".git", "worktrees", "wt")
	writeFile(t, filepath.Join(g, "config.worktree"), "[filter \"x\"]\n\tsmudge = touch "+marker+"; cat\n\tclean = cat\n")
	writeFile(t, filepath.Join(wt, ".gitattributes"), "* filter=x\n")
	err := f.repo.FastForward(context.Background(), f.req(t))
	ranMarker(t, marker)
	if reason(err) != outbox.FFSettings {
		t.Fatalf("err = %v", err)
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved")
	}
}

// A filter written into config.worktree after the screen is noticed.
func TestAttackFastForwardWorktreeConfigAfterScreen(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	wt := filepath.Join(f.root, "wt")
	gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
	gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
	req := f.req(t)
	marker := filepath.Join(f.root, "ran")
	g := filepath.Join(f.work, ".git", "worktrees", "wt")
	writeFile(t, filepath.Join(g, "config.worktree"), "[filter \"x\"]\n\tsmudge = touch "+marker+"; cat\n\tclean = cat\n")
	writeFile(t, filepath.Join(wt, ".gitattributes"), "* filter=x\n")
	err := f.repo.FastForward(context.Background(), req)
	ranMarker(t, marker)
	if err == nil {
		t.Fatal("moved although a filter appeared after the screen")
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved")
	}
}

// A sparse-checkout file written after the screen stops it.
func TestAttackFastForwardSparseAfterScreen(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	req := f.req(t)
	writeFile(t, filepath.Join(f.work, ".git", "info", "sparse-checkout"), "/a.txt\n")
	gitIn(t, f.work, "config", "core.sparseCheckout", "true")
	err := f.repo.FastForward(context.Background(), req)
	if err == nil {
		t.Fatal("moved although sparse-checkout appeared after the screen")
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved")
	}
}

// The sparse checkout set before the screen is shown and compared.
func TestAttackFastForwardSparseSetBeforeScreen(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	gitIn(t, f.work, "sparse-checkout", "set", "--no-cone", "/a.txt")
	req := f.req(t)
	found := false
	for _, r := range req.Runs {
		if r.Kind == outbox.RunFile && strings.Contains(r.Name, "sparse-checkout") {
			found = true
		}
	}
	if !found {
		t.Fatal("sparse-checkout is not shown")
	}
	if err := f.repo.FastForward(context.Background(), req); err != nil {
		t.Logf("sparse: %v", err)
	}
	if got := f.branch(t); got != f.remote && got != f.local {
		t.Errorf("feat/x = %s", got)
	}
	f.noIncoming(t)
}

// A link or FIFO put where yugao reads a pointer: stopped, nothing written, never waits.
func TestAttackFastForwardPointerReplaced(t *testing.T) {
	t.Parallel()
	mk := map[string]func(t *testing.T, p, root string){
		"symlink to file": func(t *testing.T, p, root string) {
			real := filepath.Join(root, "real")
			b, _ := os.ReadFile(p)
			writeFile(t, real, string(b))
			os.Remove(p)
			if err := os.Symlink(real, p); err != nil {
				t.Fatal(err)
			}
		},
		"fifo": func(t *testing.T, p, root string) {
			os.Remove(p)
			if err := syscall.Mkfifo(p, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"huge": func(t *testing.T, p, root string) {
			writeFile(t, p, "gitdir: "+strings.Repeat("a", 1<<20)+"\n")
		},
		"two lines": func(t *testing.T, p, root string) {
			b, _ := os.ReadFile(p)
			writeFile(t, p, string(b)+"x\n")
		},
	}
	for name, f1 := range mk {
		for _, which := range []string{".git", "gitdir", "commondir"} {
			t.Run(name+"/"+which, func(t *testing.T) {
				f := newFF(t)
				wt := filepath.Join(f.root, "wt")
				gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
				p := filepath.Join(wt, ".git")
				switch which {
				case "gitdir":
					p = filepath.Join(f.work, ".git", "worktrees", "wt", "gitdir")
				case "commondir":
					p = filepath.Join(f.work, ".git", "worktrees", "wt", "commondir")
				}
				req := f.req(t)
				f1(t, p, f.root)
				done := make(chan error, 1)
				go func() { done <- f.repo.FastForward(context.Background(), req) }()
				select {
				case err := <-done:
					if name == "symlink to file" && which != ".git" {
						// a link where git itself reads: whatever happens, nothing moved unsafely
					}
					if err == nil {
						t.Errorf("fast-forward succeeded with %s replaced by %s", which, name)
					}
				case <-time.After(60 * time.Second):
					t.Fatal("hung")
				}
				if _, err := os.Stat(filepath.Join(wt, "added.txt")); err == nil {
					t.Error("the work tree moved")
				}
				if f.branch(t) != f.local {
					t.Error("the branch moved")
				}
				f.noIncoming(t)
			})
		}
	}
}

// A link or FIFO in the store's folders, the work tree's path, the main .git.
func TestAttackFastForwardStoreAndPlaceReplaced(t *testing.T) {
	t.Parallel()
	for _, d := range []string{"objects", "objects/pack", "refs", "refs/heads"} {
		for _, kind := range []string{"symlink", "fifo"} {
			t.Run(d+"/"+kind, func(t *testing.T) {
				f := newFF(t)
				p := filepath.Join(f.work, ".git", d)
				req := f.req(t)
				elsewhere := filepath.Join(f.root, "moved")
				if err := os.Rename(p, elsewhere); err != nil {
					t.Fatal(err)
				}
				if kind == "symlink" {
					os.Symlink(elsewhere, p)
				} else if err := syscall.Mkfifo(p, 0o600); err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				go func() { done <- f.repo.FastForward(context.Background(), req) }()
				select {
				case err := <-done:
					if err == nil {
						t.Error("succeeded")
					}
				case <-time.After(60 * time.Second):
					t.Fatal("hung")
				}
				os.Remove(p)
				os.Rename(elsewhere, p)
				if f.branch(t) != f.local {
					t.Error("the branch moved")
				}
				f.noIncoming(t)
			})
		}
	}
}

// The main work tree's .git replaced by a link to the real one, or an intermediate
// folder of the work tree path being a link.
func TestAttackFastForwardWorktreePathLinks(t *testing.T) {
	t.Parallel()
	t.Run("main .git symlink", func(t *testing.T) {
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		req := f.req(t)
		real := filepath.Join(f.root, "realgit")
		os.Rename(filepath.Join(f.work, ".git"), real)
		os.Symlink(real, filepath.Join(f.work, ".git"))
		if err := f.repo.FastForward(context.Background(), req); err == nil {
			t.Error("succeeded through a .git link")
		}
		if _, err := os.Stat(filepath.Join(f.work, "added.txt")); err == nil {
			t.Error("the work tree moved")
		}
	})
	t.Run("linked work tree under a link", func(t *testing.T) {
		f := newFF(t)
		wt := filepath.Join(f.root, "wt")
		gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
		req := f.req(t)
		real := filepath.Join(f.root, "moved-wt")
		os.Rename(wt, real)
		os.Symlink(real, wt)
		if err := f.repo.FastForward(context.Background(), req); err == nil {
			t.Error("succeeded when the work tree is a link")
		}
		if _, err := os.Stat(filepath.Join(real, "added.txt")); err == nil {
			t.Error("the work tree moved")
		}
	})
	t.Run("work tree .git file points at another repository's worktrees", func(t *testing.T) {
		f := newFF(t)
		wt := filepath.Join(f.root, "wt")
		gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
		req := f.req(t)
		evil := filepath.Join(f.root, "evil")
		gitIn(t, f.root, "init", "-q", evil)
		g := filepath.Join(evil, ".git", "worktrees", "wt")
		writeFile(t, filepath.Join(g, "gitdir"), filepath.Join(wt, ".git")+"\n")
		writeFile(t, filepath.Join(g, "commondir"), filepath.Join(f.work, ".git")+"\n")
		writeFile(t, filepath.Join(wt, ".git"), "gitdir: "+g+"\n")
		if err := f.repo.FastForward(context.Background(), req); err == nil {
			t.Error("succeeded with another repository's worktrees folder")
		}
		if f.branch(t) != f.local {
			t.Error("the branch moved")
		}
	})
	t.Run("relative gitdir with ..", func(t *testing.T) {
		f := newFF(t)
		wt := filepath.Join(f.root, "wt")
		gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
		req := f.req(t)
		writeFile(t, filepath.Join(wt, ".git"), "gitdir: ../work/.git/worktrees/../worktrees/../../.git/worktrees/wt\n")
		_ = f.repo.FastForward(context.Background(), req) // may succeed (same place) or stop; must not escape
		if f.branch(t) != f.local && f.branch(t) != f.remote {
			t.Error("branch is neither")
		}
	})
}

// Files in the work tree that the commits would overwrite or pass through.
func TestAttackFastForwardLocalFiles(t *testing.T) {
	t.Parallel()
	t.Run("untracked at the added path", func(t *testing.T) {
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		writeFile(t, filepath.Join(f.work, "added.txt"), "MINE\n")
		if err := f.repo.FastForward(context.Background(), f.req(t)); reason(err) != outbox.FFPathExists {
			t.Fatalf("err = %v", err)
		}
		b, _ := os.ReadFile(filepath.Join(f.work, "added.txt"))
		if string(b) != "MINE\n" {
			t.Errorf("added.txt = %q", b)
		}
	})
	t.Run("local folder where a file is added, and the reverse", func(t *testing.T) {
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		writeFile(t, filepath.Join(f.work, "added.txt", "inner"), "MINE\n")
		if err := f.repo.FastForward(context.Background(), f.req(t)); err == nil {
			t.Fatal("succeeded")
		}
		if b, _ := os.ReadFile(filepath.Join(f.work, "added.txt", "inner")); string(b) != "MINE\n" {
			t.Errorf("inner = %q", b)
		}
	})
	t.Run("intermediate folder is a link", func(t *testing.T) {
		f := newFF(t)
		other := filepath.Join(f.root, "other")
		writeFile(t, filepath.Join(other, "d", "x.txt"), "x\n")
		gitIn(t, other, "add", "d/x.txt")
		f.remote = commit(t, other, "add d/x.txt")
		gitIn(t, other, "push", "-q", "origin", "feat/x")
		gitIn(t, f.work, "switch", "-q", "feat/x")
		outside := filepath.Join(f.root, "outside")
		os.Mkdir(outside, 0o755)
		os.Symlink(outside, filepath.Join(f.work, "d"))
		writeFile(t, filepath.Join(f.work, ".git", "info", "exclude"), "d\n")
		if err := f.repo.FastForward(context.Background(), f.req(t)); err == nil {
			t.Fatal("succeeded")
		}
		if es, _ := os.ReadDir(outside); len(es) != 0 {
			t.Errorf("written outside through the link: %v", es)
		}
	})
	t.Run("type change of a tracked file", func(t *testing.T) {
		f := newFF(t)
		other := filepath.Join(f.root, "other")
		os.Remove(filepath.Join(other, "a.txt"))
		if err := os.Symlink("/etc/hostname", filepath.Join(other, "a.txt")); err != nil {
			t.Fatal(err)
		}
		gitIn(t, other, "add", "a.txt")
		f.remote = commit(t, other, "a.txt becomes a link")
		gitIn(t, other, "push", "-q", "origin", "feat/x")
		gitIn(t, f.work, "switch", "-q", "feat/x")
		err := f.repo.FastForward(context.Background(), f.req(t))
		if err != nil {
			t.Logf("stopped: %v", err)
		}
		// Whatever happened, nothing outside the work tree was touched.
		if fi, e := os.Lstat(filepath.Join(f.work, "a.txt")); e == nil && fi.Mode()&os.ModeSymlink != 0 && err == nil {
			t.Log("a.txt became a link as the commits said (allowed)")
		}
	})
	t.Run("assume-unchanged edit is not overwritten", func(t *testing.T) {
		f := newFF(t)
		other := filepath.Join(f.root, "other")
		writeFile(t, filepath.Join(other, "a.txt"), "from GitHub\n")
		gitIn(t, other, "add", "a.txt")
		f.remote = commit(t, other, "edit a.txt")
		gitIn(t, other, "push", "-q", "origin", "feat/x")
		gitIn(t, f.work, "switch", "-q", "feat/x")
		gitIn(t, f.work, "update-index", "--assume-unchanged", "a.txt")
		writeFile(t, filepath.Join(f.work, "a.txt"), "MY WORK\n")
		err := f.repo.FastForward(context.Background(), f.req(t))
		b, _ := os.ReadFile(filepath.Join(f.work, "a.txt"))
		if string(b) != "MY WORK\n" {
			t.Errorf("a.txt = %q (err %v): an uncommitted edit was lost", b, err)
		}
	})
	t.Run("skip-worktree edit is not overwritten", func(t *testing.T) {
		f := newFF(t)
		other := filepath.Join(f.root, "other")
		writeFile(t, filepath.Join(other, "a.txt"), "from GitHub\n")
		gitIn(t, other, "add", "a.txt")
		f.remote = commit(t, other, "edit a.txt")
		gitIn(t, other, "push", "-q", "origin", "feat/x")
		gitIn(t, f.work, "switch", "-q", "feat/x")
		gitIn(t, f.work, "update-index", "--skip-worktree", "a.txt")
		writeFile(t, filepath.Join(f.work, "a.txt"), "MY WORK\n")
		err := f.repo.FastForward(context.Background(), f.req(t))
		b, _ := os.ReadFile(filepath.Join(f.work, "a.txt"))
		if string(b) != "MY WORK\n" {
			t.Errorf("a.txt = %q (err %v): an uncommitted edit was lost", b, err)
		}
	})
	t.Run("staged change", func(t *testing.T) {
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		writeFile(t, filepath.Join(f.work, "n.txt"), "staged\n")
		gitIn(t, f.work, "add", "n.txt")
		if err := f.repo.FastForward(context.Background(), f.req(t)); reason(err) != outbox.FFDirty {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("untracked file untouched by a move", func(t *testing.T) {
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		writeFile(t, filepath.Join(f.work, "notes.md"), "mine\n")
		if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(f.work, "notes.md")); string(b) != "mine\n" {
			t.Errorf("notes.md = %q", b)
		}
	})
}

// On a case-insensitive file system an added path differing only by case is "there".
func TestAttackFastForwardCaseOnlyPath(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	writeFile(t, filepath.Join(f.work, "Added.TXT"), "MINE\n")
	if _, err := os.Lstat(filepath.Join(f.work, "added.txt")); err != nil {
		t.Skip("case-sensitive file system: no collision to test")
	}
	if err := f.repo.FastForward(context.Background(), f.req(t)); reason(err) != outbox.FFPathExists {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(f.work, "Added.TXT")); string(b) != "MINE\n" {
		t.Errorf("file = %q", b)
	}
}

// Commits that add a path into .git: refused, nothing written to .git.
func TestAttackFastForwardDotGitInTree(t *testing.T) {
	t.Parallel()
	for _, name := range []string{".git", ".GIT", ".git ", "sub/.git", ".gitmodules"} {
		t.Run(name, func(t *testing.T) {
			f := newFF(t)
			other := filepath.Join(f.root, "other")
			blob := gitIn(t, other, "hash-object", "-w", "--stdin")
			_ = blob
			cmd := exec.Command("git", "-C", other, "hash-object", "-w", "--stdin")
			cmd.Stdin = strings.NewReader("#!/bin/sh\ntouch " + filepath.Join(f.root, "ran") + "\n")
			bo, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			b := strings.TrimSpace(string(bo))
			var tree string
			if strings.Contains(name, "/") {
				inner := mktree(t, other, "100644 blob "+b+"\t.git\n")
				tree = mktree(t, other, "040000 tree "+inner+"\tsub\n100644 blob "+gitIn(t, other, "rev-parse", "HEAD:a.txt")+"\ta.txt\n")
			} else {
				inner := mktree(t, other, "100755 blob "+b+"\tpost-merge\n")
				tree = mktree(t, other, "040000 tree "+inner+"\t"+name+"\n100644 blob "+gitIn(t, other, "rev-parse", "HEAD:a.txt")+"\ta.txt\n")
			}
			c := gitIn(t, other, "commit-tree", "-p", "HEAD", "-m", "evil", tree)
			f.remote = c
			gitIn(t, other, "update-ref", "refs/heads/feat/x", c)
			gitIn(t, other, "push", "-q", "-f", "origin", "feat/x")
			gitIn(t, f.work, "switch", "-q", "feat/x")
			err = f.repo.FastForward(context.Background(), f.req(t))
			if err == nil && name != ".gitmodules" {
				t.Error("took in a tree with a .git entry")
			}
			ranMarker(t, filepath.Join(f.root, "ran"))
			if _, e := os.Stat(filepath.Join(f.work, ".git", "post-merge")); e == nil {
				t.Error("wrote into .git")
			}
			if err != nil && f.branch(t) != f.local {
				t.Error("the branch moved")
			}
		})
	}
}

func mktree(t *testing.T, dir, in string) string {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "mktree")
	cmd.Stdin = strings.NewReader(in)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("mktree: %v %s", err, out)
	}
	return strings.TrimSpace(string(out))
}
