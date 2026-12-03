package storefile

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// writeBuild is a build that writes data at its path and counts its calls.
func writeBuild(n *atomic.Int32, data string) func(string) error {
	return func(path string) error {
		n.Add(1)
		return os.WriteFile(path, []byte(data), 0o600)
	}
}

// Copy builds once per key and gives every path the same bytes, with 0600.
func TestCopyBuildsOncePerKey(t *testing.T) {
	var n atomic.Int32
	dir := t.TempDir()
	for i, p := range []string{"a/store.db", "b/store.db", "c.db"} {
		path := filepath.Join(dir, p)
		Copy(t, t.Name(), path, writeBuild(&n, "template"))
		b, err := os.ReadFile(path)
		if err != nil || string(b) != "template" {
			t.Fatalf("copy %d = %q, %v", i, b, err)
		}
		if runtime.GOOS != "windows" {
			if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
				t.Errorf("mode = %v", fi.Mode().Perm())
			}
		}
	}
	if n.Load() != 1 {
		t.Errorf("build ran %d times", n.Load())
	}
	// another key builds again
	Copy(t, t.Name()+"-other", filepath.Join(dir, "d.db"), writeBuild(&n, "other"))
	if b, _ := os.ReadFile(filepath.Join(dir, "d.db")); string(b) != "other" || n.Load() != 2 {
		t.Errorf("other key = %q, builds %d", b, n.Load())
	}
}

// Ensure leaves what is at the path as it is, and fills only a missing path.
func TestEnsureKeepsWhatIsThere(t *testing.T) {
	var n atomic.Int32
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.db")
	if err := os.WriteFile(existing, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	Ensure(t, t.Name(), existing, writeBuild(&n, "template"))
	if b, _ := os.ReadFile(existing); string(b) != "mine" {
		t.Errorf("existing file changed to %q", b)
	}
	missing := filepath.Join(dir, "new", "store.db")
	Ensure(t, t.Name(), missing, writeBuild(&n, "template"))
	if b, _ := os.ReadFile(missing); string(b) != "template" {
		t.Errorf("missing path = %q", b)
	}
	// no temporary file is left beside it
	entries, _ := os.ReadDir(filepath.Dir(missing))
	if len(entries) != 1 {
		t.Errorf("left beside it: %v", entries)
	}
}

// Many Ensure at once on the same path: all succeed, and the path holds the whole copy.
func TestEnsureConcurrent(t *testing.T) {
	var n atomic.Int32
	path := filepath.Join(t.TempDir(), "store.db")
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- EnsureErr(t.Name(), path, writeBuild(&n, "template"))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if b, _ := os.ReadFile(path); string(b) != "template" {
		t.Errorf("path = %q", b)
	}
}

// A build that fails, leaves a write-ahead log or an empty file is reported.
func TestBadBuildsAreReported(t *testing.T) {
	for name, build := range map[string]func(string) error{
		"error": func(string) error { return errors.New("boom") },
		"wal": func(p string) error {
			if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
				return err
			}
			return os.WriteFile(p+"-wal", []byte("log"), 0o600)
		},
		"empty": func(p string) error { return os.WriteFile(p, nil, 0o600) },
	} {
		if err := EnsureErr(t.Name()+name, filepath.Join(t.TempDir(), "s.db"), build); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
