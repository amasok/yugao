//go:build unix

package env

import (
	"os"
	"path/filepath"
	"testing"
)

// A file with an execute bit only for others is passed over, as exec.LookPath does: the
// current user may not run it, and the next PATH element's is found.
func TestLookPathSkipsWhatTheUserMayNotRun(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may run anything")
	}
	a, b := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(a, "tool"), []byte("#!/bin/sh\n"), 0o611); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(a, "tool"), 0o611); err != nil { // past the umask
		t.Fatal(err)
	}
	want := filepath.Join(b, "tool")
	if err := os.WriteFile(want, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := LookPath(Map(map[string]string{"PATH": a + string(os.PathListSeparator) + b}), "tool")
	if err != nil || got != want {
		t.Errorf("LookPath = %q, %v; want %q", got, err, want)
	}
}
