//go:build unix

package gitrepo

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// readPointer opens without following a link, without waiting on a FIFO, and stops at
// maxPointer bytes (#131).
func TestAttackReadPointerRefuses(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, []byte("gitdir: /x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(plain, link); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := readPointer(plain); err != nil || got != "gitdir: /x" {
		t.Fatalf("plain = %q, %v", got, err)
	}
	for name, p := range map[string]string{"link": link, "fifo": fifo, "folder": dir} {
		done := make(chan error, 1)
		go func() { _, err := readPointer(p); done <- err }()
		select {
		case err := <-done:
			if err == nil || err.Error() != "not a small plain file" {
				t.Errorf("%s: err = %v", name, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: readPointer waited", name)
		}
	}
}

func TestAttackReadPointerSizeAndLines(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, "p")
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{strings.Repeat("a", maxPointer), true},
		{strings.Repeat("a", maxPointer+1), false},
		{strings.Repeat("a", maxPointer-1) + "\n", true},
		{"a\x00b", false},
		{"a\nb", false},
		{"a\r\n", true},
	} {
		if err := os.WriteFile(p, []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readPointer(p); (err == nil) != tc.ok {
			t.Errorf("%d bytes %q...: err = %v, want ok=%v", len(tc.body), tc.body[:min(3, len(tc.body))], err, tc.ok)
		}
	}
}
