//go:build !windows

package safefile

import (
	"errors"
	"io/fs"
	"runtime"
	"syscall"
)

// openFlags make opening a link fail, and do not wait to open a FIFO (the file opened is
// checked to be a regular one).
const openFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// checkPerms is whether the permission bits are checked.
const checkPerms = true

// foldPaths is whether paths are compared without case (macOS's file systems).
var foldPaths = runtime.GOOS == "darwin"

// OwnedBy reports whether the file fi describes belongs to the user uid (os.Getuid, or
// another in the tests).
func OwnedBy(fi fs.FileInfo, uid int) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == uid
}

// isLinkErr is the error of opening a link with O_NOFOLLOW (ELOOP; EMLINK on FreeBSD).
func isLinkErr(err error) bool {
	return errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.EMLINK)
}
