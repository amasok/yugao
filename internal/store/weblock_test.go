package store

import (
	"errors"
	"path/filepath"
	"testing"
)

// One `yugao web` a repository (openspec/changes/archive/2026-12-07-web-approval design.md 1 章): web.lock is
// held apart from send.lock (the TUI sends while the Web server runs), and a second Web
// server, of this process or another, is refused.
func TestWebLock(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	a := openNew(t, path)
	b, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	unlock, err := a.LockWeb(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.LockWeb(ctx); !errors.Is(err, ErrWebLocked) {
		t.Errorf("a second Web server got the lock: %v", err)
	}
	if _, err := lockFile(ctx, filepath.Join(filepath.Dir(path), WebLockFile)); !errors.Is(err, ErrSendLocked) {
		t.Errorf("another process got the file lock: %v", err)
	}
	send, err := b.LockSend(ctx)
	if err != nil {
		t.Fatalf("the send lock waits for the Web lock: %v", err)
	}
	send()
	unlock()
	again, err := b.LockWeb(ctx)
	if err != nil {
		t.Fatalf("the lock was not let go: %v", err)
	}
	again()
}
