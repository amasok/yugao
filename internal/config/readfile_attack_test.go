//go:build unix

package config

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// config.toml may be a link to the user's file; the size limit is exact; a FIFO (also
// behind a link) is refused at once (#131).
func TestAttackReadFile(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.toml")
	if err := os.WriteFile(real, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.toml")
	os.Symlink(real, link)
	link2 := filepath.Join(dir, "link2.toml")
	os.Symlink(link, link2)
	for _, p := range []string{link, link2} {
		if b, _, err := readFile(p); err != nil || string(b) != "x" {
			t.Errorf("%s: %q, %v", p, b, err)
		}
	}
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	lf := filepath.Join(dir, "lfifo")
	os.Symlink(fifo, lf)
	for _, p := range []string{fifo, lf, dir} {
		done := make(chan error, 1)
		go func() { _, _, err := readFile(p); done <- err }()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), "is not a regular file") {
				t.Errorf("%s: err = %v", p, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: readFile waited", p)
		}
	}
	for n, ok := range map[int]bool{MaxFileSize: true, MaxFileSize + 1: false} {
		os.WriteFile(real, []byte(strings.Repeat("a", n)), 0o600)
		_, _, err := readFile(real)
		if (err == nil) != ok || (!ok && !strings.Contains(err.Error(), "is larger than")) {
			t.Errorf("%d bytes: %v", n, err)
		}
	}
	if _, _, err := readFile(filepath.Join(dir, "none")); !os.IsNotExist(err) {
		t.Errorf("missing: %v", err)
	}
	// A dangling link is "not exist", so the defaults are used (as a missing file).
	dang := filepath.Join(dir, "dang")
	os.Symlink(filepath.Join(dir, "gone"), dang)
	if _, _, err := readFile(dang); !os.IsNotExist(err) {
		t.Errorf("dangling: %v", err)
	}
}
