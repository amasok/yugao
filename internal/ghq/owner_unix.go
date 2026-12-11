//go:build !windows

package ghq

import (
	"io/fs"
	"os"
	"syscall"
)

// checkPerms is whether the permission bits are checked.
const checkPerms = true

// ownedByMe reports whether the file fi describes belongs to the current user.
func ownedByMe(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
