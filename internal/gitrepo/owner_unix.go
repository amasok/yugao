//go:build unix

package gitrepo

import (
	"os"
	"syscall"
)

// ownedByMe is whether fi's file belongs to the user this process runs as: in a temporary
// folder shared by users (/tmp), another's folder is never swept.
func ownedByMe(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
