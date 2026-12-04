//go:build !windows

package workspace

import (
	"io/fs"
	"os"
	"syscall"
)

// currentUID is the current user's id (a variable so that a test can pretend to be
// another user).
var currentUID = os.Getuid

// noFollow makes opening a link fail, and does not wait to open a FIFO (put in place of
// the file after it was looked at): the file opened is checked to be a regular one.
const noFollow = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// checkPerms is whether the permission bits are checked.
const checkPerms = true

// ownedByMe reports whether the file fi describes belongs to the current user.
func ownedByMe(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == currentUID()
}
