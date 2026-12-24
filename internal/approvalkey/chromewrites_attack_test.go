package approvalkey

import (
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

// Many hosts counting at once make no more writes than the bound.
func TestAttackChromeWritesAtOnce(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ChromeWriteFile)
	var ok atomic.Int32
	var wg sync.WaitGroup
	for range 4 * ChromeWritesPerMinute {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := NewChromeWrites(path, NoRepo()).Take()
			var lim *ErrChromeWriteLimit
			switch {
			case err == nil:
				ok.Add(1)
			case !errors.As(err, &lim):
				t.Error(err)
			case lim.RetryAfter <= 0:
				t.Errorf("retry after %v", lim.RetryAfter)
			}
		}()
	}
	wg.Wait()
	if n := ok.Load(); n != ChromeWritesPerMinute {
		t.Errorf("%d writes taken", n)
	}
}
