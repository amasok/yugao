//go:build windows

package ghq

import "io/fs"

// ownedByMe is always true on Windows, which has no owner in the file's mode.
func ownedByMe(fs.FileInfo) bool { return true }

// checkPerms is false on Windows, where the mode's permission bits say nothing of who may
// write.
const checkPerms = false
