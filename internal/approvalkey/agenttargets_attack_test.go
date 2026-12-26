//go:build unix

package approvalkey

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A FIFO or a folder where the file should be does not hold the reader, and a folder others
// can write is not trusted.
func TestAttackAgentTargetsOddPlaces(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(p string) error{
		"a FIFO":   func(p string) error { return syscall.Mkfifo(p, 0o600) },
		"a folder": func(p string) error { return os.Mkdir(p, 0o700) },
		"a lock that is a link": func(p string) error {
			return os.Symlink(filepath.Join(filepath.Dir(p), "elsewhere"), p+".lock")
		},
		"a lock that is a FIFO": func(p string) error { return syscall.Mkfifo(p+".lock", 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, p := newTargets(t)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := prepare(p); err != nil {
				t.Fatal(err)
			}
			if _, ok, _ := a.Target(changeID(1)); ok {
				t.Error("read a target")
			}
			err := a.Set(aTarget(1))
			if _, ok, _ := a.Target(changeID(1)); ok != (err == nil) {
				t.Errorf("Set said %v, read back %v", err, ok)
			}
			if _, err := os.Lstat(filepath.Join(filepath.Dir(p), "elsewhere")); err == nil {
				t.Error("a link was followed")
			}
		})
	}
	a, p := newTargets(t)
	if err := a.Set(aTarget(1)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := a.Target(changeID(1)); ok || err == nil {
		t.Error("read from a folder others can write")
	}
	if err := a.Set(aTarget(2)); err == nil {
		t.Error("written to a folder others can write")
	}
}
