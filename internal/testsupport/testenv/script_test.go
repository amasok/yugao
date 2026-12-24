package testenv_test

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

func TestWriteScript(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s")
	if err := os.WriteFile(p, []byte("old and longer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testenv.WriteScript(t, p, "#!/bin/sh\nexit 0\n")
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "#!/bin/sh\nexit 0\n" {
		t.Fatalf("%q %v", b, err)
	}
	q := filepath.Join(t.TempDir(), "new")
	testenv.WriteScript(t, q, "x")
	fi, err := os.Stat(q)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("not executable: %v", fi.Mode())
	}
	if err := testenv.WriteFile(filepath.Join(t.TempDir(), "no", "dir"), nil, 0o755); err == nil {
		t.Error("no error for a missing folder")
	}
}

// While a fork holds syscall.ForkLock, WriteFile does not open the file (Issue #127).
func TestWriteFileWaitsForAFork(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s")
	syscall.ForkLock.Lock()
	done := make(chan error, 1)
	go func() { done <- testenv.WriteFile(p, []byte("x"), 0o755) }()
	held := await.Poll(func() bool {
		return len(done) > 0 || await.Blocked("sync.(*RWMutex).RLock(", "testenv.WriteFile(", "TestWriteFileWaitsForAFork")
	})
	_, statErr := os.Lstat(p)
	syscall.ForkLock.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if statErr == nil || !held {
		t.Error("the file was made while ForkLock was held")
	}
}
