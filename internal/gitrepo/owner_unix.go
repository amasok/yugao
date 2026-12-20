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

// permDenies is whether fi's permission bits grant none of deny (0o022: no one else may
// write; 0o077: no one else may do anything).
func permDenies(fi os.FileInfo, deny os.FileMode) bool { return fi.Mode().Perm()&deny == 0 }
