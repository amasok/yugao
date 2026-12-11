package approvalkey

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Check makes no key, and refuses one that is not safe (`yugao web` does not start).
func TestCheck(t *testing.T) {
	k := NewOutsideRepo(filepath.Join(t.TempDir(), "yugao", FileName))
	if err := k.Check(); !errors.Is(err, ErrNoKey) {
		t.Fatalf("no key = %v", err)
	}
	if _, err := os.Stat(k.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Check made a key: %v", err)
	}
	if _, err := k.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	if err := k.Check(); err != nil {
		t.Fatalf("key = %v", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	os.Chmod(k.Path(), 0o644)
	if err := k.Check(); err == nil {
		t.Error("a key others may read passed")
	}
}
