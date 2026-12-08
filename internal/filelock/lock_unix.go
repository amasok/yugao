//go:build !windows

package filelock

import (
	"errors"
	"os"
	"syscall"
)

// noFollow makes opening a link fail, and does not wait to open a FIFO (put in place of
// the file after it was looked at): the file opened is checked to be a regular one.
const noFollow = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// removeOnUnlock: the holder removes the lock's file before it lets the lock go (a waiter
// that locked the removed file sees it is no longer at the path and tries again).
const removeOnUnlock = true

// tryLock takes the system's lock on f without waiting: false when another holds it.
func tryLock(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return false, nil
	}
	return err == nil, err
}
