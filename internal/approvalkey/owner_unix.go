//go:build !windows

package approvalkey

import "syscall"

// noFollow makes opening a link fail.
const noFollow = syscall.O_NOFOLLOW

// checkPerms is whether the permission bits are checked.
const checkPerms = true
