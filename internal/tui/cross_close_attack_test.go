package tui

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Attacks on the lock of the cross view (#97).

// within fails the test when f does not return in d (a deadlock).
func within(t *testing.T, d time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s did not return in %v (deadlock)", what, d)
	}
}

// Close, View, Update and Init at once on many goroutines while the screen gone into is
// open: no data race (-race), no deadlock, and the repository's store is closed once.
func TestCrossCloseAttackHammer(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	cf.register(t, "repo", "web")
	var closed atomic.Int32
	opt := cf.options()
	opt.Enter = func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
		o, c, err := cf.enter(ctx, name, migrate, from)
		if err != nil {
			return o, c, err
		}
		return o, func() error { closed.Add(1); return c() }, nil
	}
	r := startCross(t, opt)
	r.waitFor("feat/x → main")
	r.key("home", "enter")
	r.waitFor("›")

	within(t, 30*time.Second, "the hammer", func() {
		var wg sync.WaitGroup
		for i := range 6 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range 200 {
					switch (i + j) % 3 {
					case 0:
						r.c.View()
					case 1:
						r.c.Update(tea.WindowSizeMsg{Width: 100 + j%7, Height: 30})
					default:
						if j == 100 {
							r.c.Close()
						}
					}
				}
			}()
		}
		wg.Wait()
		r.c.Close()
	})
	if n := closed.Load(); n != 1 {
		t.Errorf("the repository's store was closed %d times, want 1", n)
	}
}

// Keys sent to the model after Close (the program still draws for a moment) neither panic
// nor open anything.
func TestCrossCloseAttackKeysAfterClose(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	cf.register(t, "repo", "web")
	r := startCross(t, cf.options())
	r.waitFor("feat/x → main")
	r.key("home", "enter")
	r.waitFor("›")
	r.c.Close()
	within(t, 10*time.Second, "keys after Close", func() {
		for _, k := range []string{"esc", "esc", "enter", "j", "q", "a", "p", "esc"} {
			r.c.Update(tea.KeyPressMsg{Text: k, Code: rune(k[0])})
			r.c.View()
		}
	})
}

// The repository finished opening after Close (the program is still running when Close is
// called on another goroutine): the store opened is closed, not kept open for good.
func TestCrossCloseAttackLateEntered(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	cf.register(t, "repo", "web")
	var closed atomic.Int32
	opening, release := make(chan struct{}), make(chan struct{})
	opt := cf.options()
	opt.Enter = func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
		close(opening)
		<-release // Close is called while the repository is being opened
		o, c, err := cf.enter(context.Background(), name, migrate, from)
		if err != nil {
			return o, c, err
		}
		return o, func() error { closed.Add(1); return c() }, nil
	}
	r := startCross(t, opt)
	r.waitFor("feat/x → main")
	r.key("home", "enter")
	<-opening
	r.c.Close()
	close(release)
	// The program handles the opened repository: its screen shows. (A second on the clock
	// was too short for opening the store on a busy machine, #149: the count was then 0
	// because Close ran before the repository was gone into.)
	r.waitFor(filepath.Base(cf.folder) + " ›")
	r.c.Close()
	if closed.Load() != 1 {
		t.Errorf("a store opened after Close was closed %d times, want 1 (it stays open)", closed.Load())
	}
}

// Update from inside the screen gone into (esc to go back, which closes the store) does
// not block on the lock it holds: going in and back many times does not hang.
func TestCrossCloseAttackEnterAndBackDoesNotHang(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	cf.register(t, "repo", "web")
	r := startCross(t, cf.options())
	r.waitFor("feat/x → main")
	for range 5 {
		r.key("home", "enter")
		r.waitFor("›")
		r.key("esc")
		r.waitFor("yugao ─ レビュー")
		r.key("esc")
		r.waitFor("yugao ─ 横断")
	}
	within(t, 10*time.Second, "Close after going in and back", r.c.Close)
}
