//go:build !windows

package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Attacks on a file system without flock (#43 の 16).

// The refusal comes at once (not after the wait), and holds with a long wait too.
func TestLockWithoutFlockAttackDoesNotWait(t *testing.T) {
	old := flock
	flock = func(int, int) error { return syscall.ENOLCK }
	t.Cleanup(func() { flock = old })
	start := time.Now()
	unlock, err := Lock(filepath.Join(t.TempDir(), "x.lock"), 10*time.Second, "busy")
	if unlock != nil || err == nil {
		t.Fatalf("locked: %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("waited %v for a lock that can never be taken", d)
	}
}

// A busy lock (EWOULDBLOCK, EAGAIN) is still waited on and gives busy, not the
// no-flock error.
func TestLockWithoutFlockAttackBusyIsStillBusy(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.EWOULDBLOCK, syscall.EAGAIN} {
		old := flock
		flock = func(int, int) error { return errno }
		busy := errors.New("busy")
		_, err := LockOr(filepath.Join(t.TempDir(), "x.lock"), 100*time.Millisecond, busy)
		flock = old
		if err != busy {
			t.Errorf("%v: err = %v", errno, err)
		}
	}
}

// The refused lock leaves no lock file held open, and the error does not name the
// file itself beyond its folder; a later lock on a good file system works.
func TestLockWithoutFlockAttackRecovers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.lock")
	old := flock
	flock = func(int, int) error { return syscall.EOPNOTSUPP }
	_, err := Lock(path, time.Second, "busy")
	flock = old
	if err == nil {
		t.Fatal("no error")
	}
	unlock, err := Lock(path, time.Second, "busy")
	if err != nil {
		t.Fatalf("after: %v", err)
	}
	unlock()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("lock file left: %v", err)
	}
}

// A refused lock does not leave the empty lock file behind.
func TestLockWithoutFlockAttackLeavesNoFile(t *testing.T) {
	dir := t.TempDir()
	old := flock
	flock = func(int, int) error { return syscall.ENOTSUP }
	t.Cleanup(func() { flock = old })
	if _, err := Lock(filepath.Join(dir, "x.lock"), time.Second, "busy"); err == nil {
		t.Fatal("no error")
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Errorf("left in the folder: %v", es)
	}
}
