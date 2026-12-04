//go:build !windows

package gitrepo

import (
	"io/fs"
	"os"
	"syscall"
)

// currentUID is the current user's id (a variable so that a test can pretend to be
// another user).
var currentUID = os.Getuid

// ownedByMe reports whether the file fi describes belongs to the current user.
func ownedByMe(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == currentUID()
}
