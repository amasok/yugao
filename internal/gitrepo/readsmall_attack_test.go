//go:build unix

package gitrepo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// readSmall: every refusal is os.ErrInvalid, a FIFO is not waited on, the limit is 4 KiB
// and a NUL is refused (#131).
func TestAttackReadSmall(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	w := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	plain := w("plain", "gitdir: x")
	link := filepath.Join(dir, "link")
	if err := os.Symlink(plain, link); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path string
		ok         bool
	}{
		{"plain", plain, true},
		{"4096", w("n4096", strings.Repeat("a", 4096)), true},
		{"4097", w("n4097", strings.Repeat("a", 4097)), false},
		{"nul", w("nul", "a\x00"), false},
		{"link", link, false},
		{"fifo", fifo, false},
		{"folder", dir, false},
	} {
		done := make(chan error, 1)
		go func() { _, err := readSmall(tc.path); done <- err }()
		select {
		case err := <-done:
			if tc.ok != (err == nil) || (!tc.ok && !errors.Is(err, os.ErrInvalid)) {
				t.Errorf("%s: err = %v", tc.name, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: readSmall waited", tc.name)
		}
	}
	if _, err := readSmall(filepath.Join(dir, "none")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}
