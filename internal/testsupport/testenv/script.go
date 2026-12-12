package testenv

import (
	"os"
	"syscall"
	"testing"
)

// WriteFile is os.WriteFile for a file the tests then run (a fake program, a hook): it
// opens, writes and closes the file holding syscall.ForkLock for reading, so that no other
// goroutine forks while the file is open for writing (Issue #127). A child forked then
// holds the open file until it execs, and running the file fails with ETXTBSY ("text file
// busy") on Linux in the meantime (Go issue 22315).
func WriteFile(path string, data []byte, perm os.FileMode) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err1 := f.Close(); err == nil {
		err = err1
	}
	return err
}

// WriteScript writes body to path as a program (mode 0755) with WriteFile, and stops the
// test if it cannot.
func WriteScript(tb testing.TB, path, body string) {
	tb.Helper()
	if err := WriteFile(path, []byte(body), 0o755); err != nil {
		tb.Fatal(err)
	}
}
