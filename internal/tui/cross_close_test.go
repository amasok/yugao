package tui

import (
	"path/filepath"
	"sync"
	"testing"
)

// #97: Close called on another goroutine while the program still draws the repository's
// screen gone into is no data race (run with -race), and the cross view is drawn after.
func TestCrossCloseWhileDrawingTheScreenGoneInto(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	cf.register(t, "repo", "web")
	r := startCross(t, cf.options())
	r.waitFor("feat/x → main")
	r.key("home", "enter")
	r.waitFor(filepath.Base(cf.folder) + " ›")

	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				r.c.View()
			}
		}
	}()
	r.c.Close()
	close(stop)
	wg.Wait()
	r.waitFor("yugao ─ 横断")
}
