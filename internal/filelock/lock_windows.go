//go:build windows

package filelock

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// noFollow is nothing on Windows (the file is checked with Lstat first).
const noFollow = 0

// removeOnUnlock is false on Windows, where a file another has open cannot be removed:
// the lock's file is left, and the lock is only the system's lock on it.
const removeOnUnlock = false

// tryLock takes the system's lock on f without waiting: false when another holds it.
func tryLock(f *os.File) (bool, error) {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, new(windows.Overlapped))
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}
