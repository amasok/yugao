//go:build windows

package safefile

import "io/fs"

// openFlags is nothing on Windows (the file is checked with Lstat first, and the open
// file is compared with it).
const openFlags = 0

// checkPerms is false on Windows, where the mode's permission bits say nothing of who may
// write.
const checkPerms = false

// foldPaths: Windows compares names without case.
var foldPaths = true

// OwnedBy is always true on Windows, which has no owner in the file's mode.
func OwnedBy(fs.FileInfo, int) bool { return true }

func isLinkErr(error) bool { return false }
