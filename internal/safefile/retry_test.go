package safefile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// A file that changed between Lstat and the open (a writer's rename) is looked at again
// Retry more times before it is Swapped.
func TestRetryLooksAgain(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, a, "a", 0o600)
	write(t, b, "b", 0o600)
	// The first n looks see a, the open always gives b: n swaps, then a and b agree.
	run := func(swaps, retry int) ([]byte, error, int) {
		looks := 0
		lstat := func() (fs.FileInfo, error) {
			looks++
			if looks <= swaps {
				return os.Lstat(a)
			}
			return os.Lstat(b)
		}
		open := func() (*os.File, error) { return os.Open(b) }
		got, _, err := Policy{Max: 5, Retry: retry}.read(lstat, open)
		return got, err, looks
	}
	if got, err, looks := run(3, 3); err != nil || string(got) != "b" || looks != 4 {
		t.Fatalf("3 swaps, Retry 3: %q, %v after %d looks; want b after 4", got, err, looks)
	}
	if _, err, looks := run(4, 3); !errors.Is(err, ErrSwapped) || looks != 4 {
		t.Fatalf("4 swaps, Retry 3: %v after %d looks; want ErrSwapped after 4", err, looks)
	}
	if _, err, looks := run(1, 0); !errors.Is(err, ErrSwapped) || looks != 1 {
		t.Fatalf("no Retry: %v after %d looks; want ErrSwapped after 1", err, looks)
	}
}
