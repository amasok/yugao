//go:build windows

package workspace

// noFollow is nothing on Windows (the file is checked with Lstat first).
const noFollow = 0

// checkPerms is false on Windows, where the mode's permission bits say nothing of who may
// write.
const checkPerms = false
