package gitrepo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/xdg"
)

// A diff of the same base and head, read again within a short while, is shown from the
// copy already checked (#179): objects forged after the check do not reach it, and are not
// checked again. Any other pair is checked anew, and refused.
func TestCheckedStoreReusedForSamePair(t *testing.T) {
	t.Parallel()
	o := newObjRepo(t)
	if _, err := o.repo.Diff(ctx, o.base, o.head); err != nil {
		t.Fatal(err)
	}
	forgeLooseKept(t, o.r.CommonDir(), o.headBlob, "blob", "harmless\n")
	files, err := o.repo.Diff(ctx, o.base, o.head)
	if err != nil {
		t.Fatalf("Diff again = %v, want the checked copy reused", err)
	}
	if s := fmt.Sprint(files); !strings.Contains(s, "change") || strings.Contains(s, "harmless") {
		t.Errorf("Diff again = %s, want the checked content", s)
	}
	if _, err := o.repo.Diff(ctx, o.head, o.base); !errors.Is(err, ErrObjectMismatch) {
		t.Errorf("Diff of another pair = %v, want it checked anew (ErrObjectMismatch)", err)
	}
}

// A check that failed is not remembered: once the objects are right again, the diff reads.
func TestCheckedStoreFailureNotKept(t *testing.T) {
	t.Parallel()
	o := newObjRepo(t)
	p := filepath.Join(o.r.CommonDir(), "objects", o.headBlob[:2], o.headBlob[2:])
	orig, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	forgeLoose(t, o.r.CommonDir(), o.headBlob, "blob", "harmless\n")
	if _, err := o.repo.Diff(ctx, o.base, o.head); !errors.Is(err, ErrObjectMismatch) {
		t.Fatalf("Diff = %v, want ErrObjectMismatch", err)
	}
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, orig, 0o444); err != nil {
		t.Fatal(err)
	}
	if _, err := o.repo.Diff(ctx, o.base, o.head); err != nil {
		t.Errorf("Diff after the objects are right = %v, want it read", err)
	}
}

func exists(t *testing.T, p string) bool {
	t.Helper()
	_, err := os.Lstat(p)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

func newStoreDir(t *testing.T, name string) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

// A kept copy is handed out until its time is up, then no more; its folder is removed
// once its last user is through, and not before.
func TestStoreCacheExpires(t *testing.T) {
	t.Parallel()
	synctest.Test(t, testStoreCacheExpires)
}

func testStoreCacheExpires(t *testing.T) {
	c := newStoreCache(time.Minute, 4)
	k := storeKey{common: "c", base: "b", head: "h"}
	dir := newStoreDir(t, "s")
	_, done1 := c.put(k, dir)
	got, done2, ok := c.get(k)
	if !ok || got != dir {
		t.Fatalf("get = %q, %v, want %q", got, ok, dir)
	}
	if _, _, ok := c.get(storeKey{common: "c", base: "b", head: "x"}); ok {
		t.Error("get of another key = ok, want nothing")
	}
	done2()
	done2() // twice is once
	synctest.Sleep(time.Minute - time.Second)
	if _, done, ok := c.get(k); !ok {
		t.Error("get before the time = nothing")
	} else {
		done()
	}
	synctest.Sleep(time.Second)
	if _, _, ok := c.get(k); ok {
		t.Error("get after the time = ok, want nothing")
	}
	if !exists(t, dir) {
		t.Fatal("the copy was removed while in use")
	}
	done1()
	if exists(t, dir) {
		t.Error("the copy is left after its last user")
	}
}

// A copy kept longer than its time by the wall clock (the computer slept, so the timer has
// not fired) is not handed out, and is removed as no one uses it.
func TestStoreCacheWallClock(t *testing.T) {
	t.Parallel()
	c := newStoreCache(time.Hour, 4)
	k := storeKey{base: "b"}
	dir := newStoreDir(t, "s")
	_, done := c.put(k, dir)
	done()
	c.mu.Lock()
	c.entries[k].made = time.Now().Add(-2 * time.Hour)
	c.mu.Unlock()
	if _, _, ok := c.get(k); ok {
		t.Error("get of a copy past its time by the wall clock = ok")
	}
	if exists(t, dir) {
		t.Error("the copy past its time is left")
	}
}

// Past the most kept, the oldest is let go (removed, as no one uses it); dropAll removes
// what is kept.
func TestStoreCacheLimitAndDropAll(t *testing.T) {
	t.Parallel()
	c := newStoreCache(time.Hour, 1)
	k1, k2 := storeKey{base: "1"}, storeKey{base: "2"}
	d1, d2 := newStoreDir(t, "1"), newStoreDir(t, "2")
	_, done := c.put(k1, d1)
	done()
	_, done = c.put(k2, d2)
	done()
	if exists(t, d1) {
		t.Error("the oldest copy is left past the most kept")
	}
	if _, _, ok := c.get(k1); ok {
		t.Error("the oldest copy is still handed out")
	}
	if !exists(t, d2) {
		t.Fatal("the newest copy was removed")
	}
	c.dropAll()
	if exists(t, d2) {
		t.Error("dropAll left a copy")
	}
	// A copy made for a key kept meanwhile is not kept: removed when its caller is through.
	d3, d4 := newStoreDir(t, "3"), newStoreDir(t, "4")
	_, done3 := c.put(k1, d3)
	_, done4 := c.put(k1, d4)
	done4()
	if exists(t, d4) {
		t.Error("the copy not kept is left")
	}
	done3()
	if !exists(t, d3) {
		t.Error("the kept copy was removed")
	}
	c.dropAll()
}

// Only a leftover copy is swept: a folder of yugao's name holding the mark, old enough
// that no process uses it. A young one, one without the mark, one of another name, and a
// link to an old one (and what it points to) are left.
func TestSweepStaleStores(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	now := time.Now()
	old := now.Add(-2 * staleStoreAge)
	mk := func(parent, name string, mark bool, at time.Time) string {
		t.Helper()
		d := filepath.Join(parent, name)
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "x"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if mark {
			m := filepath.Join(d, storeMark)
			if err := os.WriteFile(m, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(m, at, at); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chtimes(d, at, at); err != nil {
			t.Fatal(err)
		}
		return d
	}
	stale := mk(root, storePrefix+"stale", true, old)
	young := mk(root, storePrefix+"young", true, now.Add(-staleStoreAge/2))
	unmarked := mk(root, storePrefix+"unmarked", false, old)
	// The folder old, its mark young: the mark is written as the copy is made.
	youngMark := mk(root, storePrefix+"youngmark", true, old)
	if err := os.Chtimes(filepath.Join(youngMark, storeMark), now, now); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(youngMark, old, old); err != nil {
		t.Fatal(err)
	}
	other := mk(root, "other-objects-old", true, old)
	target := mk(t.TempDir(), "target", true, old)
	link := filepath.Join(root, storePrefix+"link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	sweepStaleStores(root, now)

	if exists(t, stale) {
		t.Error("the leftover copy was not swept")
	}
	for _, p := range []string{young, unmarked, youngMark, other, link, target, filepath.Join(target, "x")} {
		if !exists(t, p) {
			t.Errorf("%s was swept", filepath.Base(p))
		}
	}
}

// objRepoIn is newObjRepo's repository opened with e (its home and XDG folders).
func objRepoIn(t *testing.T, vars map[string]string) objRepo {
	t.Helper()
	o := newObjRepo(t)
	repo, err := Open(ctx, env.Map(vars), o.r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	o.repo = repo
	return o
}

// #232: the checked copies are made in yugao's cache folder, in a folder of the user's
// own that no one else can open (not the temporary folder, which TMPDIR may point into a
// workspace a sandbox writes), and handed out again from there.
func TestCheckedStoreInPrivateCacheFolder(t *testing.T) {
	t.Parallel()
	vars := testenv.Vars(t)
	o := objRepoIn(t, vars)
	root := filepath.Join(vars["XDG_CACHE_HOME"], xdg.AppName, storeRootName)
	gitDir, done, err := o.repo.checkedStore(ctx, o.base, o.head)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if filepath.Dir(gitDir) != root {
		t.Errorf("checked copy at %s, want it in %s", gitDir, root)
	}
	fi, err := os.Lstat(root)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Errorf("%s mode = %v, want a 0700 folder", root, fi.Mode())
	}
	again, done2, err := o.repo.checkedStore(ctx, o.base, o.head)
	if err != nil {
		t.Fatal(err)
	}
	defer done2()
	if again != gitDir {
		t.Errorf("asked again = %s, want the copy %s handed out again", again, gitDir)
	}
}

// #232: with no home folder (the cache folder not known), or a cache folder others can
// write, or a copies' folder others can open, nothing is kept: each diff checks a copy of
// its own in the temporary folder, removed when it is through.
func TestCheckedStoreNotKeptWithoutPrivateFolder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		set  func(t *testing.T, vars map[string]string)
	}{
		{"no home", func(_ *testing.T, vars map[string]string) {
			delete(vars, "HOME")
			delete(vars, "XDG_CACHE_HOME")
		}},
		{"cache folder writable by others", func(t *testing.T, vars map[string]string) {
			d := filepath.Join(vars["XDG_CACHE_HOME"], xdg.AppName)
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(d, 0o777); err != nil {
				t.Fatal(err)
			}
		}},
		{"copies' folder open to others", func(t *testing.T, vars map[string]string) {
			d := filepath.Join(vars["XDG_CACHE_HOME"], xdg.AppName, storeRootName)
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{"copies' folder a link", func(t *testing.T, vars map[string]string) {
			d := filepath.Join(vars["XDG_CACHE_HOME"], xdg.AppName)
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), filepath.Join(d, storeRootName)); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			vars := testenv.Vars(t)
			c.set(t, vars)
			o := objRepoIn(t, vars)
			first, done, err := o.repo.checkedStore(ctx, o.base, o.head)
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Dir(first) != filepath.Clean(os.TempDir()) {
				t.Errorf("checked copy at %s, want it in the temporary folder", first)
			}
			second, done2, err := o.repo.checkedStore(ctx, o.base, o.head)
			if err != nil {
				t.Fatal(err)
			}
			if second == first {
				t.Errorf("the copy %s was handed out again", first)
			}
			done()
			done2()
			if exists(t, first) || exists(t, second) {
				t.Error("a one-off copy was left after its diff was through")
			}
		})
	}
}
