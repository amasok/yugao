//go:build !windows

package store

import (
	"io/fs"
	"os"
	"syscall"
)

// currentUID is the current user's id (a variable so that a test can pretend to be
// another user).
var currentUID = os.Getuid

// noFollow makes opening a link fail.
const noFollow = syscall.O_NOFOLLOW

// checkPerms is whether the permission bits are checked.
const checkPerms = true

// ownedByMe reports whether the file fi describes belongs to the current user.
func ownedByMe(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == currentUID()
}

// singleLink reports whether the file fi describes has one name only (no hard link to it
// elsewhere: another user's file linked into the store's folder, say).
func singleLink(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Nlink == 1
}
