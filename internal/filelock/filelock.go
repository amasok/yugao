// Package filelock is a lock between yugao's processes on a file of its own folders
// (folders.lock, the locks of approvalkey). The lock is the system's lock on the open file
// (flock; LockFileEx on Windows), not the file's being there: the system lets it go when
// its holder dies, so a lock left by a dead yugao is free with no guessing from its age (a
// takeover by age let two waiters both remove the lock and both hold it: issues #39, #83).
package filelock

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// Lock takes the lock path, waiting up to wait; busy is the error's text when another
// holds it all that time. The file is opened not through a link and must be a regular
// one. A holder removes the file before it lets the lock go, so a waiter that locks a file
// no longer at path (or no longer the one there) tries again. What is at path is looked at
// with Lstat before it is opened (Windows opens through a link): a link or any other not
// regular file is refused.
func Lock(path string, wait time.Duration, busy string) (func(), error) {
	return LockOr(path, wait, errors.New(busy))
}

// LockOr is Lock returning busy itself when another holds the lock all the time of wait
// (an error of a pair, written in the language of whoever shows it).
func LockOr(path string, wait time.Duration, busy error) (func(), error) {
	return lockOr(path, wait, busy, tryLock)
}

// lockOr is LockOr taking the system's lock with try (tryLock, but for the tests).
func lockOr(path string, wait time.Duration, busy error, try func(*os.File) (bool, error)) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		unlock, err := tryLockFile(path, try)
		if unlock != nil || err != nil {
			return unlock, err
		}
		if time.Now().After(deadline) {
			return nil, busy
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// tryLockFile tries the lock once: nil and no error when another holds it, or the file at
// path changed while it was being opened (Lock waits and tries again).
func tryLockFile(path string, try func(*os.File) (bool, error)) (func(), error) {
	notRegular := i18n.Errorf(tNotRegular, filepath.Base(path))
	before, err := os.Lstat(path)
	switch {
	case err == nil && !before.Mode().IsRegular():
		return nil, notRegular
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	flag := os.O_RDWR | noFollow
	if before == nil {
		flag |= os.O_CREATE | os.O_EXCL
	}
	fd, err := os.OpenFile(path, flag, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) || errors.Is(err, fs.ErrNotExist) {
			return nil, nil // made or removed by another in between
		}
		return nil, err
	}
	fi, err := fd.Stat()
	if err == nil && !fi.Mode().IsRegular() {
		err = notRegular
	}
	if err != nil {
		fd.Close()
		return nil, err
	}
	if before != nil && !os.SameFile(before, fi) {
		fd.Close() // put in place of what was looked at (through a link on Windows)
		return nil, nil
	}
	locked, err := try(fd)
	if err != nil || !locked {
		if err != nil && before == nil && removeOnUnlock {
			// The file this call made (a file system without locks, say) is not left.
			if pi, perr := os.Lstat(path); perr == nil && os.SameFile(fi, pi) {
				os.Remove(path)
			}
		}
		fd.Close()
		return nil, err
	}
	if pi, err := os.Lstat(path); err != nil || !os.SameFile(fi, pi) {
		fd.Close() // the holder before removed it: lock the one at path next time
		return nil, nil
	}
	return func() {
		if removeOnUnlock {
			os.Remove(path)
		}
		fd.Close()
	}, nil
}
