//go:build unix

package approvalkey

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestAttackOthersGateRejectsFIFOAndGroupWritableDir(t *testing.T) {
	t.Run("fifo does not hang and is refused", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), OthersReadFile)
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		called := false
		go func() {
			done <- NewOthersGate(p, NoRepo()).Update(func(*OthersRecord) bool {
				called = true
				return true
			})
		}()
		select {
		case err := <-done:
			if err == nil || called {
				t.Fatalf("fifo allowed: err=%v called=%v", err, called)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("fifo Update hung")
		}
	})

	t.Run("group writable directory is refused", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "shared")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o770); err != nil {
			t.Fatal(err)
		}
		called := false
		err := NewOthersGate(filepath.Join(dir, OthersReadFile), NoRepo()).Update(func(*OthersRecord) bool {
			called = true
			return true
		})
		if err == nil || called {
			t.Fatalf("group-writable dir allowed: err=%v called=%v", err, called)
		}
	})
}
