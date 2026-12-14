//go:build unix

package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// OwnTree, called directly (#146): a sandbox can write its work tree and its .git, and
// must not make yugao take another repository's store as its own (#50, #54).

func ownTree(t *testing.T, dir, top, common string) bool {
	t.Helper()
	done := make(chan bool, 1)
	// top is resolved as Locate resolves it (OwnTree resolved it itself before #154 段 c);
	// common is handed as it is, as before.
	go func() {
		wt, err := repopath.ResolveTop(top)
		if err != nil {
			done <- false
			return
		}
		cd, err := repopath.FoundCommon(common)
		if err != nil {
			done <- false
			return
		}
		done <- OwnTree(context.Background(), osEnv, dir, wt, cd)
	}()
	select {
	case ok := <-done:
		return ok
	case <-time.After(10 * time.Second):
		t.Fatalf("OwnTree waited (dir %s)", dir)
		return false
	}
}

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func real(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// sandbox is a plain folder, the work tree a sandbox works in, with no .git of its own.
func sandbox(t *testing.T) string {
	t.Helper()
	d := filepath.Join(real(t, t.TempDir()), "sandbox")
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

var wtSeq atomic.Int32

// linked adds a linked worktree of r and returns its folder and its record folder
// (<common>/worktrees/<n>).
func linked(t *testing.T, r *gitfixture.Repo) (wt, rec string) {
	t.Helper()
	wt = filepath.Join(real(t, t.TempDir()), "wt")
	r.Git("worktree", "add", "-q", "-b", "wt-"+strconv.Itoa(int(wtSeq.Add(1))), wt)
	b, err := os.ReadFile(filepath.Join(wt, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	rec = real(t, strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir: ")))
	return wt, rec
}

// The honest forms are accepted (so the refusals below mean something).
func TestAttackOwnTreeAccepts(t *testing.T) {
	t.Parallel()
	needGit(t)
	r := gitfixture.New(t)
	common := r.CommonDir()
	if !ownTree(t, r.Dir, r.Dir, common) {
		t.Error("the repository itself is refused")
	}
	sub := filepath.Join(r.Dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if !ownTree(t, sub, r.Dir, common) {
		t.Error("a folder under the work tree is refused")
	}
	wt, rec := linked(t, r)
	if !ownTree(t, wt, wt, common) {
		t.Error("a linked worktree is refused")
	}
	// git 2.48's relative record.
	rel, err := filepath.Rel(rec, filepath.Join(wt, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(rec, "gitdir"), rel+"\n")
	if !ownTree(t, wt, wt, common) {
		t.Error("a relative record is refused")
	}
}

func TestAttackOwnTreeDotGit(t *testing.T) {
	t.Parallel()
	needGit(t)
	v := gitfixture.New(t)
	vc := v.CommonDir()
	other := gitfixture.New(t)
	oc := other.CommonDir()
	vwt, vrec := linked(t, v)

	for name, c := range map[string]func(t *testing.T, sb string){
		".git is a link to the other's .git": func(t *testing.T, sb string) {
			if err := os.Symlink(vc, filepath.Join(sb, ".git")); err != nil {
				t.Fatal(err)
			}
		},
		".git is a folder that is not common": func(t *testing.T, sb string) {
			if err := os.Mkdir(filepath.Join(sb, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
		},
		".git is a folder with commondir naming the other's": func(t *testing.T, sb string) {
			g := filepath.Join(sb, ".git")
			if err := os.Mkdir(g, 0o755); err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(g, "commondir"), vc+"\n")
			put(t, filepath.Join(g, "HEAD"), "ref: refs/heads/main\n")
		},
		"gitfile naming the other's .git": func(t *testing.T, sb string) {
			put(t, filepath.Join(sb, ".git"), "gitdir: "+vc+"\n")
		},
		"gitfile naming the other's .git, relative": func(t *testing.T, sb string) {
			rel, err := filepath.Rel(sb, vc)
			if err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(sb, ".git"), "gitdir: "+rel+"\n")
		},
		"gitfile naming the other's linked worktree record": func(t *testing.T, sb string) {
			put(t, filepath.Join(sb, ".git"), "gitdir: "+vrec+"\n")
		},
		"gitfile copied from the other's linked worktree": func(t *testing.T, sb string) {
			b, err := os.ReadFile(filepath.Join(vwt, ".git"))
			if err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(sb, ".git"), string(b))
		},
		"gitfile naming a link to the other's .git": func(t *testing.T, sb string) {
			l := filepath.Join(filepath.Dir(sb), "lnk")
			if err := os.Symlink(vc, l); err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(sb, ".git"), "gitdir: "+l+"\n")
		},
		"gitfile without the prefix": func(t *testing.T, sb string) {
			put(t, filepath.Join(sb, ".git"), vc+"\n")
		},
		"gitfile with an empty path": func(t *testing.T, sb string) {
			put(t, filepath.Join(sb, ".git"), "gitdir: \n")
		},
		"empty gitfile": func(t *testing.T, sb string) {
			put(t, filepath.Join(sb, ".git"), "")
		},
		"gitfile with a NUL": func(t *testing.T, sb string) {
			put(t, filepath.Join(sb, ".git"), "gitdir: "+vc+"\x00\n")
		},
		"gitfile over 4 KiB": func(t *testing.T, sb string) {
			put(t, filepath.Join(sb, ".git"), "gitdir: "+vc+strings.Repeat("\n", 5000))
		},
		".git is a FIFO": func(t *testing.T, sb string) {
			if err := syscall.Mkfifo(filepath.Join(sb, ".git"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		".git is missing": func(t *testing.T, sb string) {},
		"gitfile is a hard link to the other's linked worktree's": func(t *testing.T, sb string) {
			if err := os.Link(filepath.Join(vwt, ".git"), filepath.Join(sb, ".git")); err != nil {
				t.Skipf("no hard link: %v", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			sb := sandbox(t)
			c(t, sb)
			// Whichever repository's common directory is asked for.
			for _, common := range []string{vc, oc} {
				if ownTree(t, sb, sb, common) {
					t.Errorf("accepted with common %s", common)
				}
			}
			sub := filepath.Join(sb, "sub")
			if err := os.Mkdir(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			if ownTree(t, sub, sb, vc) {
				t.Error("accepted from a folder under the work tree")
			}
		})
	}
}

// A linked worktree whose record does not name its .git back, or names it in a way that
// is not the same path.
func TestAttackOwnTreeRecord(t *testing.T) {
	t.Parallel()
	needGit(t)
	for name, mod := range map[string]func(t *testing.T, wt, rec string){
		"record names another folder": func(t *testing.T, wt, rec string) {
			put(t, filepath.Join(rec, "gitdir"), filepath.Join(t.TempDir(), ".git")+"\n")
		},
		"record is empty": func(t *testing.T, wt, rec string) { put(t, filepath.Join(rec, "gitdir"), "") },
		"record is missing": func(t *testing.T, wt, rec string) {
			if err := os.Remove(filepath.Join(rec, "gitdir")); err != nil {
				t.Fatal(err)
			}
		},
		"record has a NUL": func(t *testing.T, wt, rec string) {
			put(t, filepath.Join(rec, "gitdir"), filepath.Join(wt, ".git")+"\x00\n")
		},
		"record is over 4 KiB": func(t *testing.T, wt, rec string) {
			put(t, filepath.Join(rec, "gitdir"), filepath.Join(wt, ".git")+strings.Repeat(" ", 5000)+"\n")
		},
		"record is a FIFO": func(t *testing.T, wt, rec string) {
			p := filepath.Join(rec, "gitdir")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(p, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"record is a link to the right text": func(t *testing.T, wt, rec string) {
			p := filepath.Join(rec, "gitdir")
			txt := filepath.Join(t.TempDir(), "txt")
			put(t, txt, filepath.Join(wt, ".git")+"\n")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(txt, p); err != nil {
				t.Fatal(err)
			}
		},
		"record names the work tree, not its .git": func(t *testing.T, wt, rec string) {
			put(t, filepath.Join(rec, "gitdir"), wt+"\n")
		},
		"record names .git through a link": func(t *testing.T, wt, rec string) {
			// Resolves to the same file; named must still equal dotgit as a path, and a
			// link to the work tree resolves to it, so this is accepted only when it does.
			l := filepath.Join(t.TempDir(), "l")
			if err := os.Symlink(wt, l); err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(rec, "gitdir"), filepath.Join(l, ".git")+"\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			// A fresh repository each time: git itself reads every record's gitdir
			// (a FIFO would block its next `worktree add`).
			r := gitfixture.New(t)
			common := r.CommonDir()
			wt, rec := linked(t, r)
			mod(t, wt, rec)
			got := ownTree(t, wt, wt, common)
			// Through a link to the work tree, the real path is the same: that is the
			// honest worktree, accepted.
			want := name == "record names .git through a link"
			if got != want {
				t.Errorf("OwnTree = %v, want %v", got, want)
			}
		})
	}
}

// The other repository's worktree gitfile hard-linked into the sandbox, with the common
// directory of the other repository itself: the record names the real worktree's .git,
// not the sandbox's.
func TestAttackOwnTreeHardLinkedGitfile(t *testing.T) {
	t.Parallel()
	needGit(t)
	r := gitfixture.New(t)
	common := r.CommonDir()
	wt, _ := linked(t, r)
	sb := sandbox(t)
	if err := os.Link(filepath.Join(wt, ".git"), filepath.Join(sb, ".git")); err != nil {
		t.Skipf("no hard link: %v", err)
	}
	if ownTree(t, sb, sb, common) {
		t.Error("a hard link to a worktree's gitfile is accepted as the sandbox's own")
	}
	if !ownTree(t, wt, wt, common) {
		t.Error("the real worktree is refused")
	}
}

// A record folder that is not under <common>/worktrees, or one of another repository.
func TestAttackOwnTreeRecordPlace(t *testing.T) {
	t.Parallel()
	needGit(t)
	r := gitfixture.New(t)
	common := r.CommonDir()
	other := gitfixture.New(t)
	owt, _ := linked(t, other)
	sb := sandbox(t)

	// The other's worktree gitfile, asked against r's common directory.
	b, err := os.ReadFile(filepath.Join(owt, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(sb, ".git"), string(b))
	if ownTree(t, sb, sb, common) {
		t.Error("another repository's worktree record accepted")
	}
	if ownTree(t, owt, owt, common) {
		t.Error("another repository's worktree accepted against this common directory")
	}
	// A folder of its own named worktrees, made by the sandbox, outside common.
	fake := filepath.Join(filepath.Dir(sb), "fake", "worktrees", "x")
	if err := os.MkdirAll(fake, 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(fake, "gitdir"), filepath.Join(sb, ".git")+"\n")
	put(t, filepath.Join(sb, ".git"), "gitdir: "+fake+"\n")
	if ownTree(t, sb, sb, common) {
		t.Error("a forged worktrees/<n> record outside common accepted")
	}
	// The common directory's own folder as the gitdir (not a worktrees/<n> one).
	put(t, filepath.Join(sb, ".git"), "gitdir: "+filepath.Join(common, "worktrees")+"\n")
	if ownTree(t, sb, sb, common) {
		t.Error("gitdir naming common/worktrees accepted")
	}
}

// dir must be top or under it, as files.
func TestAttackOwnTreeDirOutside(t *testing.T) {
	t.Parallel()
	needGit(t)
	r := gitfixture.New(t)
	common := r.CommonDir()
	outside := real(t, t.TempDir())
	for name, dir := range map[string]string{
		"a sibling folder":        outside,
		"the parent of top":       filepath.Dir(r.Dir),
		"a missing folder":        filepath.Join(r.Dir, "none"),
		"outside through ..":      filepath.Join(r.Dir, "..", filepath.Base(outside)),
		"an empty path":           "",
		"a folder named like top": r.Dir + "-x",
	} {
		if ownTree(t, dir, r.Dir, common) {
			t.Errorf("%s: accepted", name)
		}
	}
	// A link under the work tree to a folder outside it.
	l := filepath.Join(r.Dir, "out")
	if err := os.Symlink(outside, l); err != nil {
		t.Fatal(err)
	}
	if ownTree(t, l, r.Dir, common) {
		t.Error("a link under the work tree to a folder outside: accepted")
	}
	if ownTree(t, filepath.Join(l, "x"), r.Dir, common) {
		t.Error("under a link to outside: accepted")
	}
	// top or common that are not there.
	if ownTree(t, r.Dir, filepath.Join(outside, "none"), common) {
		t.Error("a missing top accepted")
	}
	if ownTree(t, r.Dir, r.Dir, filepath.Join(outside, "none")) {
		t.Error("a missing common accepted")
	}
	// top given as a link to the work tree is its real path.
	tl := filepath.Join(outside, "toplink")
	if err := os.Symlink(r.Dir, tl); err != nil {
		t.Fatal(err)
	}
	if !ownTree(t, r.Dir, tl, common) {
		t.Error("top given through a link to the work tree is refused")
	}
}

// A submodule's gitfile names common itself; only its config's core.worktree naming top
// makes it this work tree's.
func TestAttackOwnTreeSubmodule(t *testing.T) {
	t.Parallel()
	needGit(t)
	for name, c := range map[string]struct {
		set  func(t *testing.T, r *gitfixture.Repo, sb string)
		want bool
	}{
		"core.worktree names top": {func(t *testing.T, r *gitfixture.Repo, sb string) { r.Git("config", "core.worktree", sb) }, true},
		"core.worktree relative to the git directory": {func(t *testing.T, r *gitfixture.Repo, sb string) {
			rel, err := filepath.Rel(r.CommonDir(), sb)
			if err != nil {
				t.Fatal(err)
			}
			r.Git("config", "core.worktree", rel)
		}, true},
		"core.worktree not set":     {func(*testing.T, *gitfixture.Repo, string) {}, false},
		"core.worktree is empty":    {func(t *testing.T, r *gitfixture.Repo, sb string) { r.Git("config", "core.worktree", "") }, false},
		"core.worktree names other": {func(t *testing.T, r *gitfixture.Repo, sb string) { r.Git("config", "core.worktree", t.TempDir()) }, false},
		"core.worktree missing": {func(t *testing.T, r *gitfixture.Repo, sb string) {
			r.Git("config", "core.worktree", filepath.Join(sb, "none"))
		}, false},
		"core.worktree only included": {func(t *testing.T, r *gitfixture.Repo, sb string) {
			inc := filepath.Join(t.TempDir(), "inc")
			put(t, inc, "[core]\n\tworktree = "+sb+"\n")
			r.Git("config", "include.path", inc)
		}, false},
		"core.worktree names a link to top": {func(t *testing.T, r *gitfixture.Repo, sb string) {
			l := filepath.Join(t.TempDir(), "l")
			if err := os.Symlink(sb, l); err != nil {
				t.Fatal(err)
			}
			r.Git("config", "core.worktree", l)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := gitfixture.New(t)
			sb := sandbox(t)
			common := r.CommonDir()
			put(t, filepath.Join(sb, ".git"), "gitdir: "+common+"\n")
			c.set(t, r, sb)
			if got := ownTree(t, sb, sb, common); got != c.want {
				t.Errorf("OwnTree = %v, want %v", got, c.want)
			}
		})
	}
	// A submodule of one repository, its gitfile put in another work tree: the config
	// names the first.
	t.Run("gitfile copied to another work tree", func(t *testing.T) {
		r := gitfixture.New(t)
		a, b := sandbox(t), sandbox(t)
		common := r.CommonDir()
		r.Git("config", "core.worktree", a)
		put(t, filepath.Join(b, ".git"), "gitdir: "+common+"\n")
		if ownTree(t, b, b, common) {
			t.Error("accepted in a work tree the config does not name")
		}
	})
}
