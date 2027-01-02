package approvalkey

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/filelock"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// waitsForLock reports whether a goroutine started by the test name is waiting for a lock.
func waitsForLock(name string) bool {
	b := make([]byte, 1<<22)
	for g := range strings.SplitSeq(string(b[:runtime.Stack(b, true)]), "\n\n") {
		if strings.Contains(g, "filelock.lockOr") && strings.Contains(g, "approvalkey."+name) {
			return true
		}
	}
	return false
}

// What is set while a write waits is not taken as written: the next Save writes it.
func TestTUILayoutSetWhileSaving(t *testing.T) {
	t.Parallel()
	p := layoutFile(t, `{"version":1}`, 0o600)
	l := NewTUILayout(p, nil)
	l.SetOverviewLeft(55)
	l.SetDiffSide(true)
	unlock, err := filelock.Lock(p+".lock", 0, "busy")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- l.Save() }()
	await.Until(t, "the write waits for the lock", func() bool { return waitsForLock("TestTUILayoutSetWhileSaving") })
	l.SetOverviewLeft(70)
	l.SetDiffSide(false)
	if l.OverviewLeft() != 70 || l.DiffSide() {
		t.Error("not held in memory while writing")
	}
	unlock()
	if err := await.Recv(t, "the first write", done); err != nil {
		t.Fatal(err)
	}
	if err := l.Save(); err != nil {
		t.Fatal(err)
	}
	wantLayout(t, "set while saving", p, 70, false)
}

// Several TUIs writing and reading at once: the file always has both items.
func TestTUILayoutManyTUIs(t *testing.T) {
	t.Parallel()
	p := layoutFile(t, `{"version":1,"overview_left":55,"diff_side":true}`, 0o600)
	a, b := NewTUILayout(p, nil), NewTUILayout(p, nil)
	var wg sync.WaitGroup
	for i, l := range []*TUILayout{a, a, b, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range 40 {
				if l == a {
					l.SetOverviewLeft(20 + 5*((n+i)%13))
				} else {
					l.SetDiffSide((n+i)%2 == 0)
				}
				l.DiffSide()
				l.OverviewLeft()
				if err := l.Save(); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	// a wrote only the width, b only the side.
	wantLayout(t, "after all", p, a.OverviewLeft(), b.DiffSide())
	if es, _ := os.ReadDir(filepath.Dir(p)); len(es) != 1 {
		t.Errorf("left in the folder: %v", es)
	}
}

// Whatever is at the lock's path, the choice is written, the other item stays, nothing is
// followed and nothing hangs.
func TestTUILayoutOddLock(t *testing.T) {
	t.Parallel()
	for name, make := range map[string]func(t *testing.T, lock, other string){
		"left by a dead one": func(t *testing.T, lock, _ string) {
			if err := os.WriteFile(lock, []byte("123"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a folder": func(t *testing.T, lock, _ string) {
			if err := os.Mkdir(lock, 0o700); err != nil {
				t.Fatal(err)
			}
		},
		"a link": func(t *testing.T, lock, other string) {
			if err := os.Symlink(other, lock); err != nil {
				t.Fatal(err)
			}
		},
		"a link to nothing": func(t *testing.T, lock, other string) {
			if err := errors.Join(os.Remove(other), os.Symlink(other, lock)); err != nil {
				t.Fatal(err)
			}
		},
		"a FIFO": func(t *testing.T, lock, _ string) {
			if err := mkfifo(lock); err != nil {
				t.Skip(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := layoutFile(t, `{"version":1,"overview_left":55}`, 0o600)
			other := filepath.Join(t.TempDir(), "other")
			if err := os.WriteFile(other, []byte("kept"), 0o600); err != nil {
				t.Fatal(err)
			}
			make(t, p+".lock", other)
			done := openSave(p)
			if err := await.Recv(t, "the write", done); err != nil {
				t.Fatal(err)
			}
			wantLayout(t, name, p, 55, true)
			b, err := os.ReadFile(other)
			switch {
			case name == "a link to nothing":
				if !errors.Is(err, os.ErrNotExist) {
					t.Errorf("made through the link: %q %v", b, err)
				}
			case string(b) != "kept":
				t.Errorf("written through the link: %q %v", b, err)
			}
		})
	}
}

// openSave chooses side by side in a TUI of the file p and writes it behind.
func openSave(p string) <-chan error {
	done := make(chan error, 1)
	go func() {
		l := NewTUILayout(p, nil)
		l.SetDiffSide(true)
		done <- l.Save()
	}()
	return done
}

// A folder that may be read but not written: said once, and the later write does not undo
// what another TUI set meanwhile.
func TestTUILayoutReadOnlyFolderThenAgain(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("the permissions do not stop the write")
	}
	const old = `{"version":1,"overview_left":55}`
	p := layoutFile(t, old, 0o600)
	dir := filepath.Dir(p)
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	a := NewTUILayout(p, nil)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	a.SetDiffSide(true)
	err := a.Save()
	if err == nil {
		t.Fatal("written")
	}
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		if s := i18n.Message(lang, err); strings.Contains(s, filepath.Dir(dir)) {
			t.Errorf("the whole path: %q", s)
		}
	}
	a.SetDiffSide(true)
	if err := a.Save(); err != nil {
		t.Errorf("said twice: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != old || !a.DiffSide() {
		t.Errorf("file %s, in memory %v", b, a.DiffSide())
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	setLeft(t, NewTUILayout(p, nil), 60)
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	wantLayout(t, "the write again", p, 60, true)
}
