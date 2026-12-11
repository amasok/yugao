//go:build windows

package ghq

// checkPerms is false on Windows, where the mode's permission bits say nothing of who may
// write.
const checkPerms = false
