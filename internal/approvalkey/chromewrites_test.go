package approvalkey

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestChromeWritesBounds(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "yugao", ChromeWriteFile)
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	hosts := []*ChromeWrites{NewChromeWrites(path, NoRepo()), NewChromeWrites(path, NoRepo())}
	for _, h := range hosts {
		h.times.now = func() time.Time { return now }
	}
	limited := func(want time.Duration) {
		t.Helper()
		var lim *ErrChromeWriteLimit
		if err := hosts[0].Take(); !errors.As(err, &lim) || lim.RetryAfter != want {
			t.Fatalf("at %s: %v (%+v), want %s", now, err, lim, want)
		}
	}
	n := 0
	for ; n < ChromeWritesPerHour; now = now.Add(time.Minute) {
		for range ChromeWritesPerMinute {
			if err := hosts[n%2].Take(); err != nil {
				t.Fatalf("write %d: %v", n, err)
			}
			n++
		}
		if n == ChromeWritesPerMinute {
			limited(time.Minute)
		}
	}
	// 12 minutes on, the hour is full: until the first ten leave it.
	limited(48 * time.Minute)
	now = now.Add(48 * time.Minute)
	if err := hosts[1].Take(); err != nil {
		t.Errorf("an hour after the first: %v", err)
	}
}

// A count that cannot be read, or that is where a sandbox may write, lets nothing through.
func TestChromeWritesRefuse(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "yugao")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ChromeWriteFile)
	if err := NewChromeWrites(path, []Inside{{Top: dir, Common: dir}}).Take(); err == nil {
		t.Error("counted inside a repository")
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := NewChromeWrites(path, NoRepo()).Take(); err == nil {
		t.Error("counted over a broken file")
	}
}
