//go:build !windows

package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// The CachedBook's kept Load (#146) must never answer from a registration that has
// changed under it, nor keep one that may not be used.

func repoKeys(es Entries) []string {
	var out []string
	for _, e := range es.Repos {
		out = append(out, e.Key())
	}
	return out
}

// repos.toml replaced from outside by another file (rename over it), a symlink, or
// removed: the next Load/Lookup reflects it.
func TestAttackBookExternalReplace(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	b := NewBook(x.r, nil)
	if err := b.Add(Entry{GitHub: "acme/one"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup("acme/one"); !ok {
		t.Fatal("Lookup after Add")
	}
	p := filepath.Join(x.cfg, ReposFile)

	// Replaced by rename with another registration.
	other := NewRegistry(filepath.Join(x.base, "other", "yugao"), "")
	if err := other.Add(Entry{GitHub: "acme/two"}, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(x.base, "other", "yugao", ReposFile), p); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup("acme/one"); ok {
		t.Error("replaced: the old entry is still found")
	}
	if _, ok := b.Lookup("acme/two"); !ok {
		t.Error("replaced: the new entry is not found")
	}

	// Replaced by a symlink to a good file: refused (a link), not served from the cache.
	real := filepath.Join(x.base, "real.toml")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, p); err != nil {
		t.Fatal(err)
	}
	if es, err := b.Load(); err != nil || es.Refused == "" || len(es.Repos) != 0 {
		t.Errorf("symlinked repos.toml: %+v %v", es, err)
	}
	if _, ok := b.Lookup("acme/two"); ok {
		t.Error("symlinked: Lookup answered from the cache")
	}

	// Removed: no registration at all.
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if es, err := b.Load(); err != nil || es.Refused != "" || len(es.Repos) != 0 {
		t.Errorf("removed repos.toml: %+v %v", es, err)
	}
	if _, ok := b.Lookup("acme/two"); ok {
		t.Error("removed: Lookup answered from the cache")
	}
}

// A same-size rewrite with the old modification time restored (cp -p, a coarse clock) is
// what the stamp (mode, size, mtime) cannot tell. It must not answer with the old entry.
func TestAttackBookSameSizeSameMtime(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	b := NewBook(x.r, nil)
	if err := b.Add(Entry{GitHub: "acme/aaa"}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(x.cfg, ReposFile)
	if _, ok := b.Lookup("acme/aaa"); !ok {
		t.Fatal("Lookup")
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	swapped := []byte(string(data))
	for i := 0; i+8 <= len(swapped); i++ {
		if string(swapped[i:i+8]) == "acme/aaa" {
			copy(swapped[i:], "acme/bbb")
		}
	}
	if string(swapped) == string(data) {
		t.Fatal("fixture: nothing swapped")
	}
	tmp := p + ".new"
	if err := os.WriteFile(tmp, swapped, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tmp, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup("acme/aaa"); ok {
		t.Error("a same-size same-mtime replacement is not seen: the old entry is still found")
	}
	if _, ok := b.Lookup("acme/bbb"); !ok {
		t.Error("a same-size same-mtime replacement is not seen: the new entry is not found")
	}
}

// What Load returns must not be the cache itself: a caller that edits it cannot change
// what the next Load or Lookup says.
func TestAttackBookReturnedEntriesAreCopies(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	b := NewBook(x.r, nil)
	if err := b.Add(Entry{GitHub: "acme/one"}); err != nil {
		t.Fatal(err)
	}
	es, err := b.Load()
	if err != nil || len(es.Repos) != 1 {
		t.Fatalf("Load: %+v %v", es, err)
	}
	es.Repos[0].GitHub = "evil/changed"
	es.Repos[0].Duplicate = true
	es.Planned = "changed"
	again, _ := b.Load()
	if len(again.Repos) != 1 || again.Repos[0].GitHub != "acme/one" || again.Repos[0].Duplicate {
		t.Errorf("a caller's edit reached the cache: %+v", again.Repos)
	}
	if _, ok := b.Lookup("acme/one"); !ok {
		t.Error("Lookup lost the entry after a caller's edit")
	}
}

// While only folders.toml exists (FromFolders), Lookup follows its changes, and the
// first Add moves it into repos.toml.
func TestAttackBookFromFolders(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	dir := x.folder(t, "work", "", Repo{Name: "web", GitHub: "acme/web"})
	b := NewBook(x.r, nil)
	web := filepath.Join(dir, "web")
	es, err := b.Load()
	if err != nil || !es.FromFolders || len(es.Repos) != 1 {
		t.Fatalf("Load: %+v %v", es, err)
	}
	if _, ok := b.Lookup(web); !ok {
		t.Fatal("Lookup from folders.toml")
	}
	// Load alone never writes repos.toml.
	if _, err := os.Lstat(filepath.Join(x.cfg, ReposFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load wrote repos.toml: %v", err)
	}

	// Another process adds a repository to folders.toml.
	f, err := New(x.cfg, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Add([]Repo{{Name: "api", GitHub: "acme/api"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup(filepath.Join(dir, "api")); !ok {
		t.Error("an entry added to folders.toml is not seen")
	}
	// And removes one.
	if err := f.Remove("web"); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup(web); ok {
		t.Error("an entry removed from folders.toml is still found")
	}
	if err := f.Add([]Repo{{Name: "web", GitHub: "acme/web"}}); err != nil {
		t.Fatal(err)
	}

	// The first Add (through the Book) moves what folders.toml holds, under the lock.
	if err := b.Add(Entry{GitHub: "acme/new"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(x.cfg, ReposFile)); err != nil {
		t.Fatalf("repos.toml after the first Add: %v", err)
	}
	es, err = b.Load()
	if err != nil || es.FromFolders {
		t.Fatalf("after Add: %+v %v", es, err)
	}
	got := map[string]bool{}
	for _, k := range repoKeys(es) {
		got[k] = true
	}
	for _, want := range []string{web, filepath.Join(dir, "api"), "acme/new"} {
		if !got[want] {
			t.Errorf("after the move %q is missing: %v", want, repoKeys(es))
		}
	}
	// folders.toml is left as it is (Registry.change).
	if _, err := os.Lstat(filepath.Join(x.cfg, FoldersFile)); err != nil {
		t.Errorf("folders.toml gone: %v", err)
	}
	// Once repos.toml exists, a later change of folders.toml no longer shows.
	if err := f.Remove("api"); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup(filepath.Join(dir, "api")); !ok {
		t.Error("folders.toml is read again after repos.toml exists")
	}
}

// The first Add that cannot move all of folders.toml is refused (*UnmovableError), writes
// nothing, and leaves nothing kept.
func TestAttackBookFirstAddUnmovable(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	dir := x.folder(t, "work", "", Repo{Name: "web", GitHub: "acme/web"})
	// A second folder entry with a bad name makes something unmovable.
	fp := filepath.Join(x.cfg, FoldersFile)
	data, err := os.ReadFile(fp)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, []byte("\n[[folder]]\npath = \"relative/path\"\n[[folder.repo]]\nname = \"x\"\n")...)
	if err := os.WriteFile(fp, data, 0o600); err != nil {
		t.Fatal(err)
	}
	b := NewBook(x.r, nil)
	es, err := b.Load()
	if err != nil || !es.Unmovable.Any() {
		t.Fatalf("Load: %+v %v", es, err)
	}
	err = b.Add(Entry{GitHub: "acme/new"})
	var ue *UnmovableError
	if !errors.As(err, &ue) {
		t.Fatalf("Add = %v, want *UnmovableError", err)
	}
	if _, err := os.Lstat(filepath.Join(x.cfg, ReposFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("repos.toml written by a refused Add: %v", err)
	}
	if _, ok := b.Lookup(filepath.Join(dir, "web")); !ok {
		t.Error("the good entry is gone after a refused Add")
	}
	if _, ok := b.Lookup("acme/new"); ok {
		t.Error("the refused entry is found")
	}
}

// A folders.toml that may not be used (Unmovable.Unusable) is not kept: once mended, it is
// read; and the same for a registration made Refused by a link.
func TestAttackBookDoesNotKeepUnusableFolders(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	dir := x.folder(t, "work", "", Repo{Name: "web", GitHub: "acme/web"})
	fp := filepath.Join(x.cfg, FoldersFile)
	good, err := os.ReadFile(fp)
	if err != nil {
		t.Fatal(err)
	}
	b := NewBook(x.r, nil)
	if _, ok := b.Lookup(filepath.Join(dir, "web")); !ok {
		t.Fatal("Lookup")
	}
	if err := os.WriteFile(fp, []byte("not = [toml"), 0o600); err != nil {
		t.Fatal(err)
	}
	es, err := b.Load()
	if err != nil || es.Unmovable.Unusable == "" || len(es.Repos) != 0 {
		t.Fatalf("broken folders.toml: %+v %v", es, err)
	}
	// Asked twice: the second answer is also not from a kept copy of a good one, and the
	// unusable state is still reported (not kept, so read again, and still unusable).
	if es, _ := b.Load(); es.Unmovable.Unusable == "" {
		t.Error("the unusable state was lost on the second Load")
	}
	// Mended with the same size and a later mtime.
	if err := os.WriteFile(fp, good, 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(fp, later, later); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup(filepath.Join(dir, "web")); !ok {
		t.Error("the mended folders.toml is not read")
	}
	// folders.toml replaced by a link: unusable again, not served from the cache.
	real := filepath.Join(x.base, "folders.real")
	if err := os.WriteFile(real, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(fp); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, fp); err != nil {
		t.Fatal(err)
	}
	if es, _ := b.Load(); es.Unmovable.Unusable == "" || len(es.Repos) != 0 {
		t.Errorf("symlinked folders.toml is used: %+v", es)
	}
	if _, ok := b.Lookup(filepath.Join(dir, "web")); ok {
		t.Error("symlinked folders.toml: Lookup answered from the cache")
	}
}

// A registered path that is a link, retargeted over the settings' folder (a sandbox can
// do that) and back: the registration is Refused while it covers the settings' folder, and
// the files' stamps do not change at all, so a Refused answer must not be kept.
func TestAttackBookRetargetedLinkRefusedNotKept(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	good := filepath.Join(x.base, "good")
	if err := os.Mkdir(good, 0o755); err != nil {
		t.Fatal(err)
	}
	lnk := filepath.Join(x.base, "lnk")
	if err := os.Symlink(good, lnk); err != nil {
		t.Fatal(err)
	}
	b := NewBook(x.r, nil)
	if err := b.Add(Entry{Path: lnk}); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup(lnk); !ok {
		t.Fatal("Lookup")
	}
	retarget := func(to string) {
		if err := os.Remove(lnk); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, lnk); err != nil {
			t.Fatal(err)
		}
	}
	retarget(x.base)
	if es, _ := x.r.Load(); es.Refused == "" {
		t.Fatalf("fixture: the Registry itself does not refuse: %+v", es)
	}
	if es, _ := b.Load(); es.Refused == "" {
		t.Fatalf("a path covering the settings' folder is used: %+v", es)
	}
	if _, ok := b.Lookup(lnk); ok {
		t.Error("Lookup in a refused registration")
	}
	retarget(good)
	if es, _ := b.Load(); es.Refused != "" {
		t.Errorf("a Refused answer was kept after the link went back: %q", es.Refused)
	}
	if _, ok := b.Lookup(lnk); !ok {
		t.Error("Lookup after the link went back")
	}
}

// The settings' folder itself replaced by a link to another settings' folder.
func TestAttackBookSettingsFolderReplaced(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	b := NewBook(x.r, nil)
	if err := b.Add(Entry{GitHub: "acme/one"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup("acme/one"); !ok {
		t.Fatal("Lookup")
	}
	elsewhere := filepath.Join(x.base, "elsewhere", "yugao")
	if err := NewRegistry(elsewhere, "").Add(Entry{GitHub: "acme/evil"}, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(x.cfg, x.cfg+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, x.cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup("acme/one"); ok {
		t.Error("the settings' folder is a link now: the old entry is still found")
	}
	if _, ok := b.Lookup("acme/evil"); ok {
		t.Error("an entry of a linked settings' folder is found")
	}
}

// Many readers and writers at once, through one Book and through several Registries on the
// same folder (other processes). Run with -race.
func TestAttackBookConcurrent(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	b := NewBook(x.r, nil)
	var wg sync.WaitGroup
	const n = 8
	for i := range n {
		wg.Add(3)
		go func() {
			defer wg.Done()
			if err := b.Add(Entry{GitHub: fmt.Sprintf("acme/r%d", i)}); err != nil {
				t.Errorf("Add %d: %v", i, err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := NewRegistry(x.cfg, "").Add(Entry{GitHub: fmt.Sprintf("acme/p%d", i)}, false); err != nil {
				t.Errorf("other Add %d: %v", i, err)
			}
		}()
		go func() {
			defer wg.Done()
			for range 20 {
				if _, err := b.Load(); err != nil {
					t.Errorf("Load: %v", err)
				}
				b.Lookup(fmt.Sprintf("acme/r%d", i))
				_, _ = b.Scan()
				_ = b.Folder()
			}
		}()
	}
	wg.Wait()
	for i := range n {
		for _, p := range []string{"r", "p"} {
			if _, ok := b.Lookup(fmt.Sprintf("acme/%s%d", p, i)); !ok {
				t.Errorf("acme/%s%d is lost", p, i)
			}
		}
	}
	// Removals together with reads.
	for i := range n {
		wg.Add(2)
		go func() { defer wg.Done(); _ = b.Remove(fmt.Sprintf("acme/r%d", i)) }()
		go func() { defer wg.Done(); b.Lookup(fmt.Sprintf("acme/r%d", i)) }()
	}
	wg.Wait()
	for i := range n {
		if _, ok := b.Lookup(fmt.Sprintf("acme/r%d", i)); ok {
			t.Errorf("acme/r%d is still found after Remove", i)
		}
	}
}

// A change through the Book is seen at once even when the same-size rewrite lands within
// the file system's mtime granularity (add then remove then add).
func TestAttackBookOwnChangesAlwaysSeen(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	b := NewBook(x.r, nil)
	for i := range 30 {
		k := "acme/same"
		if err := b.Add(Entry{GitHub: k}); err != nil {
			t.Fatal(err)
		}
		if _, ok := b.Lookup(k); !ok {
			t.Fatalf("round %d: not found after Add", i)
		}
		if err := b.Remove(k); err != nil {
			t.Fatal(err)
		}
		if _, ok := b.Lookup(k); ok {
			t.Fatalf("round %d: found after Remove", i)
		}
	}
}
