//go:build !unix

package main

// mkfifo: no FIFO here, so the caller leaves that case out.
func mkfifo(string) (bool, error) {
	return false, nil
}
