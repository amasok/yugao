package filelock

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testguard"
)

// TestMain keeps the tests away from the user's own folders.
func TestMain(m *testing.M) { testguard.Main(m) }

// A live holder's lock is not taken over however old its file looks; a file left by a
// dead holder is free at once; the holder removes the file when it lets the lock go.
func TestLockLiveAndLeftOver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := Lock(path, time.Second, "busy")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(path, old, old)
	if u, err := Lock(path, 200*time.Millisecond, "busy"); err == nil || err.Error() != "busy" {
		if u != nil {
			u()
		}
		t.Fatalf("a live lock was taken over: %v", err)
	}
	unlock()
	if runtime.GOOS != "windows" {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("lock's file left: %v", err)
		}
	}
	os.WriteFile(path, nil, 0o600)
	u, err := Lock(path, 200*time.Millisecond, "busy")
	if err != nil {
		t.Fatalf("a left-over file was not free: %v", err)
	}
	u()
}

// A link in the lock's place is refused and not followed.
func TestLockRefusesLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges on Windows")
	}
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	path := filepath.Join(dir, "x.lock")
	os.Symlink(victim, path)
	if u, err := Lock(path, 100*time.Millisecond, "busy"); err == nil {
		u()
		t.Fatal("locked through a link")
	}
	if _, err := os.Lstat(victim); !os.IsNotExist(err) {
		t.Errorf("the link's target was made: %v", err)
	}
}

// Many holders at once never overlap, with a left-over old file in place at the start.
func TestLockExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	os.WriteFile(path, nil, 0o600)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(path, old, old)
	var in, overlaps atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				u, err := Lock(path, 10*time.Second, "busy")
				if err != nil {
					t.Error(err)
					return
				}
				if in.Add(1) != 1 {
					overlaps.Add(1)
				}
				for range 200 {
					runtime.Gosched() // the others run while this one holds it
				}
				in.Add(-1)
				u()
			}
		}()
	}
	wg.Wait()
	if n := overlaps.Load(); n != 0 {
		t.Errorf("%d overlapping holders", n)
	}
}
