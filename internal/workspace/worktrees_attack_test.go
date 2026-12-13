//go:build !windows

package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Attacks on the worktrees' place and the worktrees found under it (openspec/changes/
// cross-planned design.md 1・2・6・7 章), beyond worktrees_test.go.

func mustWrite(t *testing.T, p, s string) {
	t.Helper()
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustFifo(t *testing.T, p string) {
	t.Helper()
	os.Remove(p)
	if err := syscall.Mkfifo(p, 0o644); err != nil {
		t.Fatal(err)
	}
}

// scanIn runs Worktrees and fails if it does not come back within 5 seconds (a FIFO waited
// on).
func scanIn(t *testing.T, x *wtFixture, dir string) Worktrees {
	t.Helper()
	type res struct {
		w   Worktrees
		err error
	}
	ch := make(chan res, 1)
	go func() {
		w, err := x.f.Worktrees("repo", dir)
		ch <- res{w, err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			t.Fatal(r.err)
		}
		return r.w
	case <-time.After(5 * time.Second):
		t.Fatal("Worktrees did not come back (a FIFO was waited on?)")
	}
	return Worktrees{}
}

// Every file of a worktree's checking a FIFO, an oversized file, or with NUL / not UTF-8:
// the worktree is left out, the good one stays, and nothing waits.
func TestWorktreesAttackFilesOfTheCheck(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("x", 5000)
	cases := map[string]func(t *testing.T, w, rec string){
		"gitfile a FIFO": func(t *testing.T, w, rec string) { mustFifo(t, filepath.Join(w, ".git")) },
		"gitfile a directory": func(t *testing.T, w, rec string) {
			os.Remove(filepath.Join(w, ".git"))
			os.Mkdir(filepath.Join(w, ".git"), 0o755)
		},
		"gitfile missing":        func(t *testing.T, w, rec string) { os.Remove(filepath.Join(w, ".git")) },
		"gitfile with NUL":       func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(w, ".git"), "gitdir: "+rec+"\x00\n") },
		"gitfile not UTF-8":      func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(w, ".git"), "gitdir: "+rec+"\xff\n") },
		"gitfile no prefix":      func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(w, ".git"), rec+"\n") },
		"gitfile empty path":     func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(w, ".git"), "gitdir: \n") },
		"gitfile trailing blank": func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(w, ".git"), "gitdir: "+rec+" \n") },
		"gitfile record not there": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(w, ".git"), "gitdir: "+filepath.Join(filepath.Dir(rec), "nope")+"\n")
		},
		"gitfile names the worktrees folder": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(w, ".git"), "gitdir: "+filepath.Dir(rec)+"\n")
		},
		"commondir a FIFO":   func(t *testing.T, w, rec string) { mustFifo(t, filepath.Join(rec, "commondir")) },
		"commondir missing":  func(t *testing.T, w, rec string) { os.Remove(filepath.Join(rec, "commondir")) },
		"commondir too big":  func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(rec, "commondir"), big) },
		"commondir with NUL": func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(rec, "commondir"), "../..\x00\n") },
		"commondir two lines": func(t *testing.T, w, rec string) {
			b, _ := os.ReadFile(filepath.Join(rec, "commondir"))
			mustWrite(t, filepath.Join(rec, "commondir"), string(b)+"\n/etc\n")
		},
		"commondir the repository's worktree": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "commondir"), "../../..\n")
		},
		"gitdir a FIFO":  func(t *testing.T, w, rec string) { mustFifo(t, filepath.Join(rec, "gitdir")) },
		"gitdir missing": func(t *testing.T, w, rec string) { os.Remove(filepath.Join(rec, "gitdir")) },
		"gitdir too big": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "gitdir"), strings.Repeat("a", 5000))
		},
		"gitdir to a folder": func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(rec, "gitdir"), w+"\n") },
		"gitdir to its parent's .git": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "gitdir"), filepath.Join(filepath.Dir(w), ".git")+"\n")
		},
		"HEAD missing": func(t *testing.T, w, rec string) { os.Remove(filepath.Join(rec, "HEAD")) },
		"HEAD with NUL": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/a\x00b\n")
		},
		"HEAD not UTF-8": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/a\xffb\n")
		},
		"HEAD two lines": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/a\nref: refs/heads/b\n")
		},
		"HEAD empty":       func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(rec, "HEAD"), "") },
		"HEAD empty ref":   func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/\n") },
		"HEAD no refs/":    func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(rec, "HEAD"), "ref: heads/x\n") },
		"HEAD trailing sp": func(t *testing.T, w, rec string) { mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/x \n") },
		"HEAD short sha": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), strings.Repeat("a", 39)+"\n")
		},
		"HEAD upper sha": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), strings.Repeat("AB", 20)+"\n")
		},
		"HEAD a directory": func(t *testing.T, w, rec string) {
			os.Remove(filepath.Join(rec, "HEAD"))
			os.Mkdir(filepath.Join(rec, "HEAD"), 0o755)
		},
		"HEAD bidi override": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/a\u202eb\n")
		},
		"HEAD zero-width": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/a\u200bb\n")
		},
		"HEAD tag character": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/a\U000e0041b\n")
		},
		"HEAD C1 control": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/a\u009b31mb\n")
		},
		"HEAD OSC": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/a\x1b]0;x\x07\n")
		},
		"HEAD a branch with a space": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/a b\n")
		},
		"HEAD refs/heads/ twice": func(t *testing.T, w, rec string) {
			mustWrite(t, filepath.Join(rec, "HEAD"), "ref: refs/heads/../../x\n")
		},
	}
	for name, do := range cases {
		t.Run(name, func(t *testing.T) {
			x, w := newWTGoodBad(t)
			do(t, w, filepath.Join(x.git, "worktrees", "b-bad"))
			got := scanIn(t, x, ".worktrees")
			if b := branches(got); b != ".worktrees/a-good=good" || got.Excluded != 1 || got.NoBranch != 0 {
				t.Errorf("list = %s, counts = %+v", b, got)
			}
		})
	}
}

// A worktree's .git that is another worktree's, copied or hard linked: the record's own
// back-link names the other folder, so it is not this one.
func TestWorktreesAttackSharedGitfile(t *testing.T) {
	t.Parallel()
	for _, hard := range []bool{false, true} {
		t.Run(fmt.Sprintf("hard=%v", hard), func(t *testing.T) {
			x := newWT(t)
			a := x.add(t, "a", "alpha")
			b := filepath.Join(x.wts, "b")
			if err := os.Mkdir(b, 0o755); err != nil {
				t.Fatal(err)
			}
			if hard {
				if err := os.Link(filepath.Join(a, ".git"), filepath.Join(b, ".git")); err != nil {
					t.Fatal(err)
				}
			} else {
				bs, _ := os.ReadFile(filepath.Join(a, ".git"))
				mustWrite(t, filepath.Join(b, ".git"), string(bs))
			}
			w := x.scan(t)
			if got := branches(w); got != ".worktrees/a=alpha" || w.Excluded != 1 {
				t.Errorf("list = %s, counts = %+v", got, w)
			}
		})
	}
}

// A worktree folder moved: its record still names the old folder.
func TestWorktreesAttackMovedWorktree(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	x.add(t, "a", "alpha")
	if err := os.Rename(filepath.Join(x.wts, "a"), filepath.Join(x.wts, "moved")); err != nil {
		t.Fatal(err)
	}
	if w := x.scan(t); len(w.List) != 0 || w.Excluded != 1 {
		t.Errorf("w = %+v", w)
	}
}

// The record the other way: a worktree whose record is in another repository (its gitfile
// and the record both there), and a record of the same repository under another id.
func TestWorktreesAttackRecordElsewhere(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	other := newWT(t)
	ow := other.add(t, "ow", "theirs")
	// ow is made a "worktree of repo" by being moved under repo's place.
	dst := filepath.Join(x.wts, "stolen")
	if err := os.MkdirAll(x.wts, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(ow, dst); err != nil {
		t.Fatal(err)
	}
	// Even with the gitfile and the back-link rewritten to follow, the record is not repo's.
	rec := filepath.Join(other.git, "worktrees", "ow")
	mustWrite(t, filepath.Join(rec, "gitdir"), filepath.Join(dst, ".git")+"\n")
	if w := x.scan(t); len(w.List) != 0 || w.Excluded != 1 {
		t.Errorf("w = %+v", w)
	}
	// The other repository's .git must not have been touched.
	if _, err := os.Lstat(filepath.Join(other.git, "yugao")); err == nil {
		t.Error("the other repository's yugao folder exists")
	}
}

// .git/worktrees a link or writable by others: no record is believed.
func TestWorktreesAttackRecordsFolder(t *testing.T) {
	t.Parallel()
	t.Run("link", func(t *testing.T) {
		x := newWT(t)
		x.add(t, "a", "alpha")
		wts := filepath.Join(x.git, "worktrees")
		moved := filepath.Join(t.TempDir(), "worktrees")
		if err := os.Rename(wts, moved); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(moved, wts); err != nil {
			t.Fatal(err)
		}
		if w := x.scan(t); len(w.List) != 0 || w.Excluded != 1 {
			t.Errorf("w = %+v", w)
		}
	})
	t.Run("group writable", func(t *testing.T) {
		x := newWT(t)
		x.add(t, "a", "alpha")
		if err := os.Chmod(filepath.Join(x.git, "worktrees"), 0o775); err != nil {
			t.Fatal(err)
		}
		if w := x.scan(t); len(w.List) != 0 || w.Excluded != 1 {
			t.Errorf("w = %+v", w)
		}
	})
}

// The place: a file, a missing middle name, a link in the middle of a deeper place, a
// FIFO; the repository's .git a link. Nothing is looked for; nothing waits.
func TestWorktreesAttackPlace(t *testing.T) {
	t.Parallel()
	t.Run("a file", func(t *testing.T) {
		x := newWT(t)
		mustWrite(t, x.wts, "x")
		if w := scanIn(t, x, ".worktrees"); len(w.List) != 0 || w.Excluded != 0 {
			t.Errorf("w = %+v", w)
		}
	})
	t.Run("a FIFO", func(t *testing.T) {
		x := newWT(t)
		mustFifo(t, x.wts)
		if w := scanIn(t, x, ".worktrees"); len(w.List) != 0 {
			t.Errorf("w = %+v", w)
		}
	})
	t.Run("missing", func(t *testing.T) {
		x := newWT(t)
		if w := scanIn(t, x, "a/b/c"); len(w.List) != 0 || w.Excluded != 0 || w.More != 0 {
			t.Errorf("w = %+v", w)
		}
	})
	t.Run("a link in the middle", func(t *testing.T) {
		x := newWT(t)
		real := filepath.Join(x.r.Dir, "real")
		if err := os.MkdirAll(filepath.Join(real, "wts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, filepath.Join(x.r.Dir, "ln")); err != nil {
			t.Fatal(err)
		}
		x.r.Git("worktree", "add", "-q", "-b", "m", filepath.Join("real", "wts", "m"))
		if w := scanIn(t, x, "real/wts"); len(w.List) != 1 {
			t.Fatalf("control: %+v", w)
		}
		if w := scanIn(t, x, "ln/wts"); len(w.List) != 0 || w.Excluded != 0 {
			t.Errorf("through a link: %+v", w)
		}
	})
	t.Run("a link at the end of a deeper place", func(t *testing.T) {
		x := newWT(t)
		if err := os.MkdirAll(filepath.Join(x.r.Dir, "p"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(x.r.Dir, filepath.Join(x.r.Dir, "p", "q")); err != nil {
			t.Fatal(err)
		}
		if w := scanIn(t, x, "p/q"); len(w.List) != 0 {
			t.Errorf("w = %+v", w)
		}
	})
	t.Run("place pointing out of the repository is refused", func(t *testing.T) {
		x := newWT(t)
		for _, bad := range []string{"../repo2", "/etc", ".git", ".git/worktrees", "a/.git", "", "a/b/c/d"} {
			if _, err := x.f.Worktrees("repo", bad); err == nil {
				t.Errorf("%q was not refused", bad)
			}
		}
	})
	t.Run("repository .git a link", func(t *testing.T) {
		x := newWT(t)
		x.add(t, "a", "alpha")
		moved := filepath.Join(t.TempDir(), "dotgit")
		if err := os.Rename(x.git, moved); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(moved, x.git); err != nil {
			t.Fatal(err)
		}
		if w, err := x.f.Worktrees("repo", ".worktrees"); err == nil && len(w.List) != 0 {
			t.Errorf("w = %+v", w)
		}
	})
	t.Run("an unregistered name", func(t *testing.T) {
		x := newWT(t)
		for _, n := range []string{"nope", "../repo", "", ".", "repo/../repo", "a/b"} {
			if w, err := x.f.Worktrees(n, ".worktrees"); err == nil || len(w.List) != 0 {
				t.Errorf("name %q: %+v, %v", n, w, err)
			}
		}
	})
}

// Names in the place: dotted left out, a name with control characters or a space, a FIFO,
// a file, a link to a good worktree, a link to elsewhere, an empty folder.
func TestWorktreesAttackNames(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	good := x.add(t, "good", "g")
	mustWrite(t, filepath.Join(x.wts, "afile"), "x")
	mustFifo(t, filepath.Join(x.wts, "afifo"))
	if err := os.Symlink(good, filepath.Join(x.wts, "alink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(x.wts, "etc")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nowhere", filepath.Join(x.wts, "dangling")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(x.wts, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(x.wts, ".dot"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A real worktree with a name no one should see (control character; right-to-left).
	for i, n := range []string{"ctl\x1b[2Jx", "rtl\u202ex"} {
		if err := os.Rename(good, filepath.Join(x.wts, n)); err != nil {
			t.Skipf("the file system takes no such name: %v", err)
		}
		// The record's back-link does not follow: it is left out either way.
		if err := os.Rename(filepath.Join(x.wts, n), good); err != nil {
			t.Fatal(err)
		}
		_ = i
	}
	w := scanIn(t, x, ".worktrees")
	if b := branches(w); b != ".worktrees/good=g" {
		t.Errorf("list = %s", b)
	}
	// afile, afifo, alink, etc, dangling, empty are the folders that did not check out.
	if w.Excluded != 6 {
		t.Errorf("excluded = %d, want 6 (%+v)", w.Excluded, w)
	}
}

// A real worktree under a name with a control character is not given even when its record
// is made to follow.
func TestWorktreesAttackControlCharacterName(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	w := x.add(t, "plain", "p")
	name := "ctl\x1b[2Jx"
	dst := filepath.Join(x.wts, name)
	if err := os.Rename(w, dst); err != nil {
		t.Skipf("the file system takes no such name: %v", err)
	}
	rec := filepath.Join(x.git, "worktrees", "plain")
	mustWrite(t, filepath.Join(rec, "gitdir"), filepath.Join(dst, ".git")+"\n")
	if got := x.scan(t); len(got.List) != 0 {
		t.Errorf("list = %+v", got.List)
	}
}

// One more than MaxWorktrees real worktrees: exactly MaxWorktrees are given, the rest
// counted as More, in the order of their names.
func TestWorktreesAttackExactBound(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	for i := range MaxWorktrees + 1 {
		x.add(t, fmt.Sprintf("w%03d", i), fmt.Sprintf("b%03d", i))
	}
	// The count bound is what is checked here; the time budget has its own test
	// (TestWorktreesAttackTimeout), so a loaded machine must not run it out.
	x.f.p.budget = time.Minute
	w := x.scan(t)
	if len(w.List) != MaxWorktrees || w.More != 1 || w.Excluded != 0 {
		t.Fatalf("list %d more %d excluded %d", len(w.List), w.More, w.Excluded)
	}
	if w.List[0].Dir != ".worktrees/w000" || w.List[MaxWorktrees-1].Dir != ".worktrees/w049" {
		t.Errorf("first %s last %s", w.List[0].Dir, w.List[MaxWorktrees-1].Dir)
	}
	// Exactly MaxWorktrees: no more.
	if err := os.RemoveAll(filepath.Join(x.wts, "w050")); err != nil {
		t.Fatal(err)
	}
	if w := x.scan(t); len(w.List) != MaxWorktrees || w.More != 0 {
		t.Errorf("exactly the bound: list %d more %d", len(w.List), w.More)
	}
}

// Detached and not-a-worktree entries count against the bound too.
func TestWorktreesAttackBoundCountsAll(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	os.MkdirAll(x.wts, 0o755)
	for i := range MaxWorktrees + 10 {
		if err := os.Mkdir(filepath.Join(x.wts, fmt.Sprintf("d%03d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	x.f.p.budget = time.Minute // see TestWorktreesAttackExactBound
	w := x.scan(t)
	if w.Excluded != MaxWorktrees || w.More != 10 {
		t.Errorf("w = %+v", w)
	}
}

// Out of time: the rest is counted as More and not looked at; an expired budget gives no
// row and no error.
func TestWorktreesAttackTimeout(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	for i := range 5 {
		x.add(t, fmt.Sprintf("w%d", i), fmt.Sprintf("b%d", i))
	}
	x.f.p.budget = -time.Hour
	w := x.scan(t)
	if len(w.List) != 0 || w.More != 5 || w.Excluded != 0 {
		t.Errorf("w = %+v", w)
	}
	x.f.p.budget = time.Minute
	if w := x.scan(t); len(w.List) != 5 || w.More != 0 {
		t.Errorf("w = %+v", w)
	}
}

// Many entries that are dotted: the real worktree is still found when it is among the
// first read; the dotted ones are never counted nor looked at.
func TestWorktreesAttackDottedAreNotCounted(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	x.add(t, "zz", "z")
	for i := range 20 {
		if err := os.Mkdir(filepath.Join(x.wts, fmt.Sprintf(".d%02d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w := x.scan(t)
	if branches(w) != ".worktrees/zz=z" || w.Excluded != 0 || w.More != 0 {
		t.Errorf("w = %+v", w)
	}
}

// A repository whose store is a FIFO or a directory with a decoy: the scan opens no store
// at all.
func TestWorktreesAttackOpensNoStore(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	x.add(t, "a", "alpha")
	dir := filepath.Join(x.git, "yugao")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	mustFifo(t, filepath.Join(dir, "yugao.db"))
	if w := scanIn(t, x, ".worktrees"); len(w.List) != 1 {
		t.Errorf("w = %+v", w)
	}
	// A worktree's own folder never gets a yugao folder.
	if _, err := os.Lstat(filepath.Join(x.wts, "a", ".git", "yugao")); err == nil {
		t.Error("a yugao folder under the worktree")
	}
}

// The scan writes nothing in the repository, the worktrees or the place.
func TestWorktreesAttackWritesNothing(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	x.add(t, "a", "alpha")
	x.add(t, "b", "beta")
	sum := func() string {
		var out []string
		filepath.Walk(x.r.Dir, func(p string, fi os.FileInfo, err error) error {
			if err != nil || strings.Contains(p, string(filepath.Separator)+"objects"+string(filepath.Separator)) {
				return nil
			}
			out = append(out, fmt.Sprintf("%s %v %d %d", p, fi.Mode(), fi.Size(), fi.ModTime().UnixNano()))
			return nil
		})
		return strings.Join(out, "\n")
	}
	before := sum()
	x.scan(t)
	x.scan(t)
	if after := sum(); after != before {
		t.Errorf("the repository changed:\n%s\n--\n%s", before, after)
	}
}

// Worktrees come and go and records are swapped for links while it is read many times
// at once: no panic, no race, and a row is only ever the good worktree's.
func TestWorktreesAttackSwapDuringRead(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	x.add(t, "a", "alpha")
	rec := filepath.Join(x.git, "worktrees", "a")
	decoy := filepath.Join(t.TempDir(), "decoy")
	if err := os.Mkdir(decoy, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(decoy, "HEAD"), "ref: refs/heads/evil\n")
	mustWrite(t, filepath.Join(decoy, "commondir"), "../..\n")
	mustWrite(t, filepath.Join(decoy, "gitdir"), filepath.Join(x.wts, "a", ".git")+"\n")
	held := filepath.Join(t.TempDir(), "held")
	if err := os.Rename(rec, held); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			os.RemoveAll(rec)
			switch i % 3 {
			case 0:
				os.Symlink(held, rec)
			case 1:
				os.Symlink(decoy, rec)
			default:
				os.Rename(held, rec+".tmp")
				os.Rename(rec+".tmp", held)
			}
		}
	}()
	var rd sync.WaitGroup
	for range 4 {
		rd.Add(1)
		go func() {
			defer rd.Done()
			for range 200 {
				w, err := x.f.Worktrees("repo", ".worktrees")
				if err != nil {
					t.Error(err)
					return
				}
				for _, r := range w.List {
					t.Errorf("a row through a swapped record: %+v", r)
					return
				}
			}
		}()
	}
	rd.Wait()
	close(stop)
	wg.Wait()
}

// ValidWorktrees and ValidBranch: more of the shapes.
func TestValidWorktreesAttack(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]bool{
		"a b": true, "a/b": true, ".git/x": false, "x/.Git": false, "x/.GIT/y": false,
		"a\x00": false, "a\n": false, "a\tb": false, "a\u202eb": false, "~": true, "..a": true,
		"a/./b": false, "a/..": false, "//a": false, "a/b/": false, "\\a": false, "C:\\a": false,
		strings.Repeat("a", 256): false, strings.Repeat("a", 255): true, " ": true,
		"a\xffb": false, ".git ": true, "a:b": true,
	} {
		if got := ValidWorktrees(s); got != want {
			t.Errorf("ValidWorktrees(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestValidBranchAttack(t *testing.T) {
	t.Parallel()
	for s, bad := range map[string]string{
		"a\u200bb": "zero width space", "a\ufeffb": "BOM", "a\u2028b": "line separator", "a\u2029b": "paragraph separator",
		"a\u0085b": "NEL", "a\u009bb": "CSI", "a\u202db": "LRO", "a\u2066b": "isolate", "a\U000e0041b": "tag",
		"a\u00a0b": "nbsp", "a\u3000b": "ideographic space", "a\x7fb": "DEL", "a\x00b": "NUL", "a\tb": "tab",
		"a\xffb": "invalid UTF-8", "a\x1b[31mb": "SGR", "refs/heads/..": "dotdot", "a/b.lock": "lock",
		"a/./b": "dot element", "@{u}": "at brace", "a\nb": "newline", "a\rb": "carriage return",
		"a\u180eb": "mongolian vowel separator",
		"a\u200eb": "LRM", "a\u061cb": "ALM",
	} {
		if ValidBranch(s) {
			t.Errorf("ValidBranch accepted %q (%s)", s, bad)
		}
	}
	for _, s := range []string{"feat/日本語", "release-1.2.3", "a-b_c", "x/y/z", "ü", "😀", "fix#12", "a+b", "a=b", "a,b", "a&b", "a;b", "a$b", "a`b", "a'b", `a"b`, "a<b>", "a|b", "a!b", "a(b)", "a{b}", "a%b", "a#"} {
		if !ValidBranch(s) {
			t.Errorf("ValidBranch refused %q", s)
		}
	}
	// The byte bound is bytes, not characters.
	if ValidBranch(strings.Repeat("あ", 86)) { // 258 bytes
		t.Error("258 bytes accepted")
	}
	if !ValidBranch(strings.Repeat("あ", 85)) { // 255 bytes
		t.Error("255 bytes refused")
	}
}

// SetWorktrees: the other folders' entries and the repositories stay; "" on nothing makes
// nothing; a broken folders.toml is neither used nor overwritten.
func TestSetWorktreesAttack(t *testing.T) {
	t.Parallel()
	t.Run("nothing registered, nothing set: no file", func(t *testing.T) {
		x := newFixture(t)
		if err := x.f.SetWorktrees(""); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(x.cfg, FoldersFile)); err == nil {
			b, _ := os.ReadFile(filepath.Join(x.cfg, FoldersFile))
			if strings.Contains(string(b), x.org) {
				t.Errorf("an entry was made for nothing:\n%s", b)
			}
		}
	})
	t.Run("another folder's entry is kept", func(t *testing.T) {
		x := newFixture(t)
		other := filepath.Join(filepath.Dir(x.org), "other")
		if err := os.Mkdir(other, 0o755); err != nil {
			t.Fatal(err)
		}
		of, err := New(x.cfg, other)
		if err != nil {
			t.Fatal(err)
		}
		if err := of.Add([]Repo{{Name: "o1", GitHub: "o/o1"}}); err != nil {
			t.Fatal(err)
		}
		if err := of.SetWorktrees("other-wts"); err != nil {
			t.Fatal(err)
		}
		if err := x.f.Add([]Repo{{Name: "api"}}); err != nil {
			t.Fatal(err)
		}
		if err := x.f.SetWorktrees(".worktrees"); err != nil {
			t.Fatal(err)
		}
		if err := x.f.SetWorktrees(""); err != nil {
			t.Fatal(err)
		}
		reg, err := of.Load()
		if err != nil || reg.Worktrees != "other-wts" || len(reg.Repos) != 1 || reg.Repos[0].GitHub != "o/o1" {
			t.Errorf("other = %+v, %v", reg, err)
		}
		reg, _ = x.f.Load()
		if reg.Worktrees != "" || len(reg.Repos) != 1 {
			t.Errorf("this = %+v", reg)
		}
	})
	t.Run("Add and Remove keep the place", func(t *testing.T) {
		x := newFixture(t)
		if err := x.f.Add([]Repo{{Name: "api"}}); err != nil {
			t.Fatal(err)
		}
		if err := x.f.SetWorktrees("w"); err != nil {
			t.Fatal(err)
		}
		if err := x.f.Add([]Repo{{Name: "web"}}); err != nil {
			t.Fatal(err)
		}
		if err := x.f.Remove("api"); err != nil {
			t.Fatal(err)
		}
		reg, _ := x.f.Load()
		if reg.Worktrees != "w" || len(reg.Repos) != 1 || reg.Repos[0].Name != "web" {
			t.Errorf("reg = %+v", reg)
		}
	})
	t.Run("a refused place writes nothing", func(t *testing.T) {
		x := newFixture(t)
		if err := x.f.Add([]Repo{{Name: "api"}}); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(filepath.Join(x.cfg, FoldersFile))
		for _, bad := range []string{"../x", "/tmp", ".git", "a/b/c/d", "a//b", "a\x00", "./a", "a/"} {
			if err := x.f.SetWorktrees(bad); err == nil {
				t.Errorf("%q was accepted", bad)
			}
		}
		after, _ := os.ReadFile(filepath.Join(x.cfg, FoldersFile))
		if string(before) != string(after) {
			t.Errorf("folders.toml changed:\n%s", after)
		}
	})
	t.Run("a broken folders.toml is not overwritten", func(t *testing.T) {
		x := newFixture(t)
		if err := x.f.Add([]Repo{{Name: "api"}}); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(x.cfg, FoldersFile)
		broken := "[[folder]\npath = \"" + x.org + "\"\nworktrees = ???\n"
		if err := os.WriteFile(p, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := x.f.SetWorktrees(".w"); err == nil {
			t.Error("a broken file was written over")
		}
		if b, _ := os.ReadFile(p); string(b) != broken {
			t.Errorf("folders.toml changed:\n%s", b)
		}
		if reg, err := x.f.Load(); err == nil && (reg.Worktrees != "" || len(reg.Repos) != 0) {
			t.Errorf("a broken file was used: %+v", reg)
		}
	})
	t.Run("worktrees of the wrong type in the file", func(t *testing.T) {
		x := newFixture(t)
		p := filepath.Join(x.cfg, FoldersFile)
		if err := os.MkdirAll(x.cfg, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, v := range []string{"worktrees = 5", "worktrees = [\"a\"]", "worktrees = \"a\\u001bb\"", "worktrees = \"" + strings.Repeat("a", 3000) + "\""} {
			toml := "[[folder]]\npath = \"" + x.org + "\"\n" + v + "\n[[folder.repo]]\nname = \"api\"\n"
			if err := os.WriteFile(p, []byte(toml), 0o600); err != nil {
				t.Fatal(err)
			}
			reg, err := x.f.Load()
			if err == nil && reg.Worktrees != "" {
				t.Errorf("%s: used %q", v, reg.Worktrees)
			}
		}
	})
	t.Run("a folders.toml that is a link is refused", func(t *testing.T) {
		x := newFixture(t)
		if err := x.f.Add([]Repo{{Name: "api"}}); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(x.cfg, FoldersFile)
		moved := filepath.Join(t.TempDir(), "folders.toml")
		if err := os.Rename(p, moved); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(moved, p); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(moved)
		_ = x.f.SetWorktrees(".w")
		if after, _ := os.ReadFile(moved); string(after) != string(before) {
			t.Errorf("written through the link:\n%s", after)
		}
	})
}

// Many SetWorktrees and Add at once: the file stays whole and the repositories stay.
func TestSetWorktreesAttackConcurrent(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	if err := x.f.Add([]Repo{{Name: "api"}}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 10 {
				if i%2 == 0 {
					if err := x.f.SetWorktrees(fmt.Sprintf("w%d", i)); err != nil {
						t.Error(err)
					}
				} else if err := x.f.Add([]Repo{{Name: fmt.Sprintf("r%d-%d", i, j)}}); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	reg, err := x.f.Load()
	if err != nil || !strings.HasPrefix(reg.Worktrees, "w") || len(reg.Repos) != 1+4*10 {
		t.Errorf("reg = %+v, %v", reg, err)
	}
}
