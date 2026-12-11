//go:build windows

package store

import "io/fs"

// ownedByMe is always true on Windows, which has no owner in the file's mode (the store's
// folder is under the user's own repository).
func ownedByMe(fs.FileInfo, int) bool { return true }

// singleLink is always true on Windows (the mode says nothing of hard links).
func singleLink(fs.FileInfo) bool { return true }

// noFollow is nothing on Windows (the file is checked with Lstat first).
const noFollow = 0

// checkPerms is false on Windows, where the mode's permission bits say nothing of who may
// write.
const checkPerms = false
