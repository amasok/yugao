//go:build !windows

package workspace

import "syscall"

// noFollow makes opening a link fail, and does not wait to open a FIFO (put in place of
// the file after it was looked at): the file opened is checked to be a regular one.
const noFollow = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// checkPerms is whether the permission bits are checked.
const checkPerms = true
