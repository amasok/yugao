package approvalkey

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// Since when [agent] auto_request is on: kept from the first reading, forgotten when it is
// off, and from then when it is on again (design-respond.md 2.2 の 3).
func TestAutoRequestSince(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "state", AutoRequestFile)
	g := NewOthersGate(p, NoRepo())
	t0 := time.Date(2026, 12, 22, 9, 0, 0, 123456789, time.UTC)

	// Off with no file: none is made.
	if err := ClearAutoRequest(g); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Dir(p)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("off made the folder: %v", err)
	}
	for _, d := range []time.Duration{0, time.Hour} {
		if got, err := AutoRequestSince(g, t0.Add(d)); err != nil || !got.Equal(t0) {
			t.Errorf("since after %v = %v, %v", d, got, err)
		}
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("file mode: %v %v", fi, err)
		}
	}
	// The clock set back: from now, not from a time to come.
	back := t0.Add(-time.Hour)
	if got, err := AutoRequestSince(g, back); err != nil || !got.Equal(back) {
		t.Errorf("clock set back = %v, %v", got, err)
	}
	if err := ClearAutoRequest(g); err != nil {
		t.Fatal(err)
	}
	again := t0.Add(2 * time.Hour)
	if got, err := AutoRequestSince(g, again); err != nil || !got.Equal(again) {
		t.Errorf("on again = %v, %v", got, err)
	}
}

// The file is refused inside the repository (a sandbox could set the time back there).
func TestAutoRequestSinceInsideRefused(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	g := NewOthersGate(filepath.Join(top, "state", AutoRequestFile), []Inside{{Top: top, Common: filepath.Join(top, ".git")}})
	if _, err := AutoRequestSince(g, time.Now()); err == nil {
		t.Error("kept inside the repository")
	}
}
