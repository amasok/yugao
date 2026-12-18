//go:build unix

package main

import "syscall"

// mkfifo makes a FIFO at path; the tests that refuse one skip it where there is none.
func mkfifo(path string) (bool, error) {
	return true, syscall.Mkfifo(path, 0o600)
}
