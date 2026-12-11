//go:build !windows

package safefile

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO is refused at once, also one put in place of the file after it was looked at.
func TestFIFOIsNotWaitedOn(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("no FIFO:", err)
	}
	plain := filepath.Join(dir, "plain")
	write(t, plain, "x", 0o600)
	seen, err := os.Lstat(plain)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	go func() { _, _, err := Read(fifo, Policy{Max: 5}); done <- err }()
	go func() { _, _, err := ReadSeen(fifo, seen, Policy{Max: 5}); done <- err }()
	for _, want := range []error{ErrNotRegular, ErrSwapped} {
		select {
		case err := <-done:
			if !errors.Is(err, ErrNotRegular) && !errors.Is(err, ErrSwapped) {
				t.Errorf("err = %v, want %v", err, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a read waited on the FIFO")
		}
	}
}

// A link put in place of the file after it was looked at is not followed.
func TestLinkAtTheOpenIsSwapped(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain")
	write(t, plain, "x", 0o600)
	seen, err := os.Lstat(plain)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(plain, link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadSeen(link, seen, Policy{Max: 5}); !errors.Is(err, ErrSwapped) {
		t.Fatalf("err = %v, want ErrSwapped", err)
	}
}
