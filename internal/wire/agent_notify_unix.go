//go:build unix

package wire

import "syscall"

// ownGroup is this process's group.
func ownGroup() int { return syscall.Getpgrp() }
