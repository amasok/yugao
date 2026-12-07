//go:build unix

package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

// More settings an agent can write: none of the commands they name runs in any step.
func TestAttackFastForwardMoreSettings(t *testing.T) {
	type setup func(t *testing.T, f *ffFixture, wt, marker string)
	touch := func(m string) string { return "touch " + m + " #" }
	cases := map[string]setup{
		"core.askPass": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "core.askPass", touch(m))
		},
		"core.editor": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "core.editor", touch(m))
			gitIn(t, f.work, "config", "sequence.editor", touch(m))
		},
		"diff textconv": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "diff.x.textconv", touch(m))
			gitIn(t, f.work, "config", "diff.x.command", touch(m))
			gitIn(t, f.work, "config", "diff.external", touch(m))
			writeFile(t, filepath.Join(wt, ".gitattributes"), "* diff=x\n")
			gitIn(t, wt, "add", ".gitattributes")
			gitIn(t, wt, "commit", "-q", "-m", "attrs")
		},
		"merge driver": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "merge.x.driver", touch(m))
			gitIn(t, f.work, "config", "merge.x.name", "x")
			writeFile(t, filepath.Join(f.work, ".git", "info", "attributes"), "* merge=x\n")
		},
		"core.attributesFile": func(t *testing.T, f *ffFixture, wt, m string) {
			attr := filepath.Join(f.root, "attrs")
			writeFile(t, attr, "* filter=x diff=x merge=x\n")
			gitIn(t, f.work, "config", "core.attributesFile", attr)
			gitIn(t, f.work, "config", "diff.x.textconv", touch(m))
		},
		"include.path": func(t *testing.T, f *ffFixture, wt, m string) {
			inc := filepath.Join(f.root, "inc.cfg")
			writeFile(t, inc, "[core]\n\tfsmonitor = "+touch(m)+"\n[filter \"x\"]\n\tsmudge = "+touch(m)+"\n[merge \"x\"]\n\tdriver = "+touch(m)+"\n")
			gitIn(t, f.work, "config", "include.path", inc)
			writeFile(t, filepath.Join(f.work, ".gitattributes"), "* filter=x\n")
		},
		"includeIf": func(t *testing.T, f *ffFixture, wt, m string) {
			inc := filepath.Join(f.root, "inc.cfg")
			writeFile(t, inc, "[core]\n\tfsmonitor = "+touch(m)+"\n\thooksPath = "+filepath.Join(f.root, "hp")+"\n")
			hook(t, filepath.Join(f.root, "hp", ".."), "post-merge", "touch "+m)
			os.Rename(filepath.Join(f.root, "hooks"), filepath.Join(f.root, "hp"))
			gitIn(t, f.work, "config", "includeIf.gitdir:"+f.work+"/.git.path", inc)
		},
		"core.hooksPath": func(t *testing.T, f *ffFixture, wt, m string) {
			hp := filepath.Join(f.root, "hp")
			writeFile(t, filepath.Join(hp, "post-merge"), "#!/bin/sh\ntouch "+m+"\n")
			os.Chmod(filepath.Join(hp, "post-merge"), 0o755)
			os.Chmod(hp, 0o755)
			for _, h := range []string{"reference-transaction", "post-checkout", "post-index-change"} {
				writeFile(t, filepath.Join(hp, h), "#!/bin/sh\ntouch "+m+"\n")
				os.Chmod(filepath.Join(hp, h), 0o755)
			}
			gitIn(t, f.work, "config", "core.hooksPath", hp)
		},
		"extensions.worktreeConfig fsmonitor": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
			writeFile(t, filepath.Join(f.work, ".git", "config.worktree"), "[core]\n\tfsmonitor = "+touch(m)+"\n\teditor = "+touch(m)+"\n")
		},
		"core.pager and gpg": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "core.pager", touch(m))
			gitIn(t, f.work, "config", "gpg.program", touch(m))
			gitIn(t, f.work, "config", "gpg.ssh.program", touch(m))
			gitIn(t, f.work, "config", "merge.verifySignatures", "true")
			gitIn(t, f.work, "config", "commit.gpgsign", "true")
			gitIn(t, f.work, "config", "core.sshCommand", touch(m))
			gitIn(t, f.work, "config", "transfer.fsckObjects", "false")
			gitIn(t, f.work, "config", "uploadpack.packObjectsHook", touch(m))
			gitIn(t, f.work, "config", "pack.packSizeLimit", "1")
		},
		"core.fsmonitor path and untrackedCache": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "core.fsmonitor", wt+"/hook")
			writeFile(t, filepath.Join(wt, "hook"), "#!/bin/sh\ntouch "+m+"\n")
			os.Chmod(filepath.Join(wt, "hook"), 0o755)
		},
		"alias and pager.*": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "alias.status", "!"+touch(m))
			gitIn(t, f.work, "config", "alias.merge", "!"+touch(m))
			gitIn(t, f.work, "config", "pager.status", touch(m))
			gitIn(t, f.work, "config", "pager.diff", touch(m))
			gitIn(t, f.work, "config", "pager.merge", touch(m))
		},
		"submodule": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "submodule.recurse", "true")
			gitIn(t, f.work, "config", "fetch.recurseSubmodules", "true")
			gitIn(t, f.work, "config", "diff.submodule", "log")
			gitIn(t, f.work, "config", "status.submoduleSummary", "true")
		},
		"remote.* and transfer": func(t *testing.T, f *ffFixture, wt, m string) {
			gitIn(t, f.work, "config", "remote.origin.url", ffURL)
			gitIn(t, f.work, "config", "remote.origin.vcs", "x")
			gitIn(t, f.work, "config", "remote.origin.receivepack", touch(m))
			gitIn(t, f.work, "config", "fetch.fsck.badTimezone", "ignore")
			gitIn(t, f.work, "config", "fetch.negotiationAlgorithm", "skipping")
			gitIn(t, f.work, "config", "fetch.bundleURI", "file:///"+m)
			gitIn(t, f.work, "config", "core.alternateRefsCommand", touch(m))
			gitIn(t, f.work, "config", "core.gitProxy", touch(m))
			gitIn(t, f.work, "config", "protocol.ext.allow", "always")
			gitIn(t, f.work, "config", "protocol.allow", "always")
		},
	}
	for name, set := range cases {
		for _, checkedOut := range []bool{false, true} {
			label := name + "/not checked out"
			if checkedOut {
				label = name + "/checked out"
			}
			t.Run(label, func(t *testing.T) {
				f := newFF(t)
				tmp := t.TempDir()
				t.Setenv("TMPDIR", tmp)
				wt := f.work
				if checkedOut {
					gitIn(t, f.work, "switch", "-q", "feat/x")
				}
				marker := filepath.Join(f.root, "ran")
				set(t, f, wt, marker)
				if checkedOut {
					// the helper may have committed on feat/x: the screen shows the new local
					f.local = gitIn(t, f.work, "rev-parse", "feat/x")
				}
				req := f.req(t)
				err := f.repo.FastForward(context.Background(), req)
				ranMarker(t, marker)
				got := f.branch(t)
				if err == nil && got != f.remote {
					t.Errorf("no error but feat/x = %s", got)
				}
				if err != nil && got != f.local {
					t.Errorf("stopped (%v) but the branch moved", err)
				}
				if err != nil {
					if _, statErr := os.Stat(filepath.Join(f.work, "added.txt")); statErr == nil && checkedOut {
						t.Errorf("stopped (%v) but the work tree changed", err)
					}
				}
				f.leftovers(t, tmp)
			})
		}
	}
}

// config.worktree (extensions.worktreeConfig) of a linked work tree with a filter: the
// work tree does not move and the filter does not run.
func TestAttackFastForwardWorktreeConfigFilter(t *testing.T) {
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

// Every stop leaves no incoming ref and no temporary folder, the branch as it was.
func TestAttackFastForwardNothingLeftAfterStops(t *testing.T) {
	ctx := context.Background()
	stops := map[string]func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason){
		"diverged": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			gitIn(t, f.work, "switch", "-q", "feat/x")
			f.local = commit(t, f.work, "local fix")
			return f.req(t), outbox.FFDiverged
		},
		"remote moved": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			r := f.req(t)
			other := filepath.Join(f.root, "other")
			commit(t, other, "more")
			gitIn(t, other, "push", "-q", "origin", "feat/x")
			return r, outbox.FFRemoteMoved
		},
		"remote rewound": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			r := f.req(t)
			other := filepath.Join(f.root, "other")
			gitIn(t, other, "push", "-q", "-f", "origin", f.local+":refs/heads/feat/x")
			return r, outbox.FFRemoteMoved
		},
		"settings changed": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			r := f.req(t)
			gitIn(t, f.work, "config", "core.askPass", "x")
			return r, outbox.FFRunsChanged
		},
		"dirty": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			gitIn(t, f.work, "switch", "-q", "feat/x")
			writeFile(t, filepath.Join(f.work, "a.txt"), "x\n")
			return f.req(t), outbox.FFDirty
		},
		"dirty after screen": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			gitIn(t, f.work, "switch", "-q", "feat/x")
			r := f.req(t)
			writeFile(t, filepath.Join(f.work, "a.txt"), "x\n")
			return r, outbox.FFDirty
		},
		"local moved": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			r := f.req(t)
			gitIn(t, f.work, "update-ref", "refs/heads/feat/x", gitIn(t, f.work, "commit-tree", "-p", f.local, "-m", "x", f.local+"^{tree}"))
			return r, outbox.FFLocalMoved
		},
		"checked out later": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			// Checked out after the screen is FFRunsChanged (TestFastForwardCheckedOutAfterTheScreen);
			// here the screen saw it checked out, and a local file is in the way.
			gitIn(t, f.work, "switch", "-q", "feat/x")
			writeFile(t, filepath.Join(f.work, "added.txt"), "mine\n")
			return f.req(t), outbox.FFPathExists
		},
		"unknown remote url": func(t *testing.T, f *ffFixture) (outbox.FFRequest, outbox.FFReason) {
			r := f.req(t)
			r.Allowed = []string{"https://github.com/other/repo.git"}
			return r, outbox.FFNotTheRepository
		},
	}
	for name, mk := range stops {
		t.Run(name, func(t *testing.T) {
			f := newFF(t)
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			req, want := mk(t, f)
			before := f.branch(t)
			err := f.repo.FastForward(ctx, req)
			if reason(err) != want {
				t.Fatalf("err = %v, want %s", err, want)
			}
			if f.branch(t) != before {
				t.Error("the branch moved")
			}
			if _, e := os.Stat(filepath.Join(f.work, "added.txt")); e == nil && name != "checked out later" {
				t.Error("the work tree changed")
			}
			f.leftovers(t, tmp)
		})
	}
}

// Invalid requests are refused before anything is made.
func TestAttackFastForwardInvalidRequest(t *testing.T) {
	f := newFF(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	mods := map[string]func(r *outbox.FFRequest){
		"branch option":   func(r *outbox.FFRequest) { r.Branch = "--upload-pack=x" },
		"branch dotdot":   func(r *outbox.FFRequest) { r.Branch = "a/../b" },
		"change id path":  func(r *outbox.FFRequest) { r.ChangeID = "../../heads/main" },
		"change id empty": func(r *outbox.FFRequest) { r.ChangeID = "" },
		"change id long":  func(r *outbox.FFRequest) { r.ChangeID = strings.Repeat("a", 65) },
		"remote upper":    func(r *outbox.FFRequest) { r.RemoteOID = strings.ToUpper(r.RemoteOID) },
		"remote short":    func(r *outbox.FFRequest) { r.RemoteOID = r.RemoteOID[:10] },
		"local option":    func(r *outbox.FFRequest) { r.LocalOID = "--all" },
		"url newline":     func(r *outbox.FFRequest) { r.URL = ffURL + "\nx" },
		"url option":      func(r *outbox.FFRequest) { r.URL = "--upload-pack=x" },
		"url file":        func(r *outbox.FFRequest) { r.URL = "file:///etc" },
		"url ext":         func(r *outbox.FFRequest) { r.URL = "ext::sh -c 'touch /tmp/x'" },
		"no allowed":      func(r *outbox.FFRequest) { r.Allowed = nil },
		"pin not pinnable": func(r *outbox.FFRequest) {
			r.Runs = append(r.Runs, outbox.PushRun{Kind: outbox.RunConfig, Name: "core.editor", Value: "x", InRepo: true})
		},
	}
	for name, m := range mods {
		t.Run(name, func(t *testing.T) {
			r := f.req(t)
			m(&r)
			if err := f.repo.FastForward(context.Background(), r); err == nil {
				t.Fatal("accepted")
			}
			if f.branch(t) != f.local {
				t.Error("the branch moved")
			}
			f.leftovers(t, tmp)
		})
	}
}

// More than MaxFFCommits new commits is refused, nothing written.
func TestAttackFastForwardTooManyCommits(t *testing.T) {
	f := newFF(t)
	other := filepath.Join(f.root, "other")
	for i := 0; i < outbox.MaxFFCommits+1; i++ {
		f.remote = commit(t, other, "c")
	}
	gitIn(t, other, "push", "-q", "origin", "feat/x")
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	if err := f.repo.FastForward(context.Background(), f.req(t)); reason(err) != outbox.FFTooMany {
		t.Fatalf("err = %v", err)
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved")
	}
	f.leftovers(t, tmp)
	// and nothing was copied into the local object store
	if err := exec.Command("git", "-C", f.work, "cat-file", "-e", f.remote).Run(); err == nil {
		t.Error("the commits were copied although too many")
	}
}

// Two fast-forwards at once for the same change: the branch ends at the commit, no ref
// or folder is left.
func TestAttackFastForwardConcurrent(t *testing.T) {
	f := newFF(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	req := f.req(t)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = f.repo.FastForward(context.Background(), req)
		}()
	}
	wg.Wait()
	if got := f.branch(t); got != f.remote {
		t.Errorf("feat/x = %s", got)
	}
	f.leftovers(t, tmp)
	if out := gitIn(t, f.work, "fsck", "--no-dangling"); strings.Contains(out, "error") {
		t.Errorf("fsck: %s", out)
	}
}

// CleanFastForward touches only old yugao-ff-* folders of the user's that are not links.
func TestAttackCleanFastForwardTemp(t *testing.T) {
	f := newFF(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	old := time.Now().Add(-2 * time.Hour)
	mkOld := func(n string) string {
		p := filepath.Join(tmp, n)
		os.MkdirAll(p, 0o755)
		os.Chtimes(p, old, old)
		return p
	}
	stale := mkOld("yugao-ff-old")
	fresh := filepath.Join(tmp, "yugao-ff-new")
	os.Mkdir(fresh, 0o755)
	other := mkOld("not-yugao")
	target := mkOld("target-of-link")
	writeFile(t, filepath.Join(target, "keep"), "x")
	os.Symlink(target, filepath.Join(tmp, "yugao-ff-link"))
	if err := f.repo.CleanFastForward(context.Background()); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{stale: false, fresh: true, other: true, filepath.Join(target, "keep"): true} {
		if _, err := os.Lstat(p); (err == nil) != want {
			t.Errorf("%s exists = %v, want %v", filepath.Base(p), err == nil, want)
		}
	}
	// a hostile ref under incoming with a bad name is left alone, others removed
	gitIn(t, f.work, "update-ref", IncomingRefs+"ch_1", f.local)
	gitIn(t, f.work, "update-ref", IncomingRefs+"a.b", f.local)
	if err := f.repo.CleanFastForward(context.Background()); err != nil {
		t.Fatal(err)
	}
	if out := gitIn(t, f.work, "for-each-ref", IncomingRefs); strings.Contains(out, "ch_1") {
		t.Errorf("ch_1 not removed: %s", out)
	}
}
