//go:build unix

package workspace

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

const ghConfig = "[remote \"origin\"]\n\turl = https://github.com/o/r.git\n"

// A .git/config replaced between the look and the open (another file, a link, a FIFO) is
// not read: no GitHub name comes of it, and nothing waits.
func TestAttackReadGitHubSwapped(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"file", "link", "fifo"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "config")
			os.WriteFile(p, []byte("[core]\n"), 0o600)
			pr := osProbe()
			if got := pr.readGitHub(p); got != "" {
				t.Fatalf("no remote: %q", got)
			}
			os.WriteFile(p, []byte(ghConfig), 0o600)
			if got := pr.readGitHub(p); got != "o/r" {
				t.Fatalf("plain: %q", got)
			}
			pr.opening = func(path string) {
				if name == "file" {
					// Made before the old one goes, so the new file cannot reuse its inode
					// number (Linux may give a just-freed one back, and then it is the same file).
					other := filepath.Join(dir, "other")
					os.WriteFile(other, []byte(ghConfig), 0o600)
					os.Rename(other, path)
					return
				}
				os.Remove(path)
				switch name {
				case "link":
					real := filepath.Join(dir, "real")
					os.WriteFile(real, []byte(ghConfig), 0o600)
					os.Symlink(real, path)
				case "fifo":
					syscall.Mkfifo(path, 0o600)
				}
			}
			done := make(chan string, 1)
			go func() { done <- pr.readGitHub(p) }()
			select {
			case got := <-done:
				if got != "" {
					t.Errorf("read %q after a swap", got)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("readGitHub waited")
			}
		})
	}
}

// A FIFO as folders.toml is refused at once.
func TestAttackFoldersTomlFIFO(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "yugao"), 0o700); err != nil {
		t.Fatal(err)
	}
	pr := osProbe()
	p := filepath.Join(dir, "yugao", "folders.toml")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := pr.readFile(p); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a FIFO was read")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("readFile waited on a FIFO")
	}
	// Exact limit and a group-writable file.
	os.Remove(p)
	os.WriteFile(p, make([]byte, MaxFile), 0o600)
	if _, err := pr.readFile(p); err != nil {
		t.Errorf("MaxFile: %v", err)
	}
	os.WriteFile(p, make([]byte, MaxFile+1), 0o600)
	if _, err := pr.readFile(p); err == nil {
		t.Error("MaxFile+1 was read")
	}
	os.WriteFile(p, []byte("x"), 0o600)
	os.Chmod(p, 0o660)
	if _, err := pr.readFile(p); err == nil {
		t.Error("a group-writable file was read")
	}
	os.Chmod(p, 0o600)
	pr.uid++
	if _, err := pr.readFile(p); err == nil {
		t.Error("another user's file was read")
	}
}
