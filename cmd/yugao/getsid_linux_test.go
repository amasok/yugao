//go:build linux

package main

import "syscall"

// getsid is the session id of this process. Linux's syscall has no Getsid.
func getsid() (int, error) {
	sid, _, errno := syscall.RawSyscall(syscall.SYS_GETSID, 0, 0, 0)
	if errno != 0 {
		return 0, errno
	}
	return int(sid), nil
}
