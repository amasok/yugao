//go:build !windows

package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// lockFlockFails is Lock on a file system whose flock fails with errno.
func lockFlockFails(path string, wait time.Duration, errno syscall.Errno) (func(), error) {
	return lockOrFlockFails(path, wait, errors.New("busy"), errno)
}

// lockOrFlockFails is LockOr on a file system whose flock fails with errno.
func lockOrFlockFails(path string, wait time.Duration, busy error, errno syscall.Errno) (func(), error) {
	return lockOr(path, wait, busy, func(f *os.File) (bool, error) {
		return tryFlock(f, func(int, int) error { return errno })
	})
}

// #43 の 16: a file system without flock is refused, not gone on without the lock, with an
// error that says so, where, and what to do (in both languages).
func TestLockWithoutFlock(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.ENOLCK, syscall.ENOTSUP, syscall.EOPNOTSUPP} {
		t.Run(errno.Error(), func(t *testing.T) {
			dir := t.TempDir()
			unlock, err := lockFlockFails(filepath.Join(dir, "x.lock"), time.Second, errno)
			if unlock != nil {
				unlock()
				t.Fatal("locked without flock")
			}
			if !errors.Is(err, errno) {
				t.Fatalf("err = %v", err)
			}
			ja, en := i18n.Message(i18n.Ja, err), i18n.Message(i18n.En, err)
			for _, s := range []string{ja, en} {
				if !strings.Contains(s, dir) || !strings.Contains(s, "XDG_CONFIG_HOME") || !strings.Contains(s, "flock") {
					t.Errorf("%q", s)
				}
			}
			if !i18n.HasJapanese(ja) || i18n.HasJapanese(en) {
				t.Errorf("Japanese %q, English %q", ja, en)
			}
		})
	}
}

// Another error of flock is given as it is.
func TestLockOtherFlockError(t *testing.T) {
	_, err := lockFlockFails(filepath.Join(t.TempDir(), "x.lock"), time.Second, syscall.EBADF)
	if err != syscall.EBADF {
		t.Fatalf("err = %v", err)
	}
}
