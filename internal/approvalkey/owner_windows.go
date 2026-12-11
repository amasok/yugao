//go:build windows

package approvalkey

import "io/fs"

// ownedByMe is always true on Windows, which has no owner in the file's mode.
func ownedByMe(fs.FileInfo, int) bool { return true }

// noFollow is nothing on Windows (the file is checked with Lstat first).
const noFollow = 0

// checkPerms is false on Windows, where the mode's permission bits say nothing of who may
// read.
const checkPerms = false
