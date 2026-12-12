//go:build windows

package store

import "io/fs"

// singleLink is always true on Windows (the mode says nothing of hard links).
func singleLink(fs.FileInfo) bool { return true }

// noFollow is nothing on Windows (the file is checked with Lstat first).
const noFollow = 0

// checkPerms is false on Windows, where the mode's permission bits say nothing of who may
// write.
const checkPerms = false
