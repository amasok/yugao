package store

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/await"
)

// The send lock is held until its holder lets go of it, not until the holder is told to
// stop: it still records what it sent. Then it is free at once.
func TestSendLockHeldWhenStopped(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s := openNew(t, path)
	file := filepath.Join(filepath.Dir(path), LockFile)
	for range 5 {
		sctx, stop := context.WithCancel(ctx)
		unlock, err := s.LockSend(sctx)
		if err != nil {
			t.Fatal(err)
		}
		told := make(chan struct{})
		context.AfterFunc(sctx, func() { close(told) })
		stop()
		await.Closed(t, "what follows the stop", told)
		for range 200 { // another process, again and again after the stop
			if free, err := lockFile(ctx, file); !errors.Is(err, ErrSendLocked) {
				if err == nil {
					free()
				}
				t.Fatalf("another process got the lock of a sender told to stop: %v", err)
			}
			runtime.Gosched()
		}
		unlock()
		again, err := s.LockSend(ctx)
		if err != nil {
			t.Fatalf("the lock was not let go: %v", err)
		}
		again()
		if _, err := s.LockSend(sctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("a sender stopped before it began: %v", err)
		}
	}
}
