//go:build unix && !linux

package main

import "syscall"

// getsid is the session id of this process.
func getsid() (int, error) { return syscall.Getsid(0) }
