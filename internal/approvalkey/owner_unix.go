//go:build !windows

package approvalkey

import (
	"io/fs"
	"syscall"
)

// noFollow makes opening a link fail.
const noFollow = syscall.O_NOFOLLOW

// checkPerms is whether the permission bits are checked.
const checkPerms = true

// ownedByMe reports whether the file fi describes belongs to the user uid (the current
// user's, os.Getuid, but for the tests).
func ownedByMe(fi fs.FileInfo, uid int) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == uid
}
