package await

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// failTB records a Fatalf, and ends the goroutine as a test's does.
type failTB struct {
	testing.TB
	said string
}

func (f *failTB) Helper() {}
func (f *failTB) Fatalf(format string, args ...any) {
	f.said = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// said is what fn's Fatalf said ("": it returned).
func said(fn func(tb testing.TB)) string {
	f := &failTB{}
	done := make(chan struct{})
	go func() { defer close(done); fn(f) }()
	<-done
	return f.said
}

func TestUntil(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		looks := 0
		if s := said(func(tb testing.TB) { Until(tb, "the third look", func() bool { looks++; return looks == 3 }) }); s != "" || looks != 3 {
			t.Errorf("%d looks, %q", looks, s)
		}
		// True at the first look: no time passes.
		start := time.Now()
		Until(t, "now", func() bool { return true })
		if d := time.Since(start); d != 0 {
			t.Errorf("waited %v", d)
		}
		// Never: it fails at Max, with what it waited for.
		if s := said(func(tb testing.TB) { Until(tb, "the moon", func() bool { return false }) }); !strings.Contains(s, "the moon") {
			t.Errorf("said %q", s)
		}
		if d := time.Since(start); d < Max || d > Max+lastGap {
			t.Errorf("gave up after %v", d)
		}
	})
}

// What becomes true just before Max is seen, though the last sleep went past it.
func TestPollLooksOnceMoreAtTheEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if !Poll(func() bool { return time.Since(start) >= Max-time.Nanosecond }) {
			t.Error("not seen")
		}
	})
}

func TestRecvAndClosed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ch := make(chan int, 1)
		ch <- 7
		if v := Recv(t, "seven", ch); v != 7 {
			t.Errorf("= %d", v)
		}
		if s := said(func(tb testing.TB) { Recv(tb, "a value", ch) }); !strings.Contains(s, "a value") {
			t.Errorf("nothing came: %q", s)
		}
		close(ch)
		Closed(t, "the channel", ch)
		if s := said(func(tb testing.TB) { Recv(tb, "a value", ch) }); !strings.Contains(s, "closed") {
			t.Errorf("closed: %q", s)
		}
	})
}
