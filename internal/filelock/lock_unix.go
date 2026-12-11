//go:build !windows

package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/amasok/yugao/internal/i18n"
)

// noFollow makes opening a link fail, and does not wait to open a FIFO (put in place of
// the file after it was looked at): the file opened is checked to be a regular one.
const noFollow = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// removeOnUnlock: the holder removes the lock's file before it lets the lock go (a waiter
// that locked the removed file sees it is no longer at the path and tries again).
const removeOnUnlock = true

// tryLock takes the system's lock on f without waiting: false when another holds it. A
// file system without flock (some network or FUSE ones) is an error saying so and where
// to move yugao's folders: going on without the lock is not done (#43 の 16).
func tryLock(f *os.File) (bool, error) { return tryFlock(f, syscall.Flock) }

// tryFlock is tryLock with flock for the system's call (syscall.Flock, but for the tests).
func tryFlock(f *os.File, flock func(fd int, how int) error) (bool, error) {
	err := flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return false, nil
	}
	if errors.Is(err, syscall.ENOLCK) || errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP) {
		return false, i18n.Errorf(tNoLocks, filepath.Dir(f.Name()), err)
	}
	return err == nil, err
}
