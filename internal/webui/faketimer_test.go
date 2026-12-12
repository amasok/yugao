package webui

import (
	"sync"
	"testing"
	"time"
)

// fakeTimers is a time.AfterFunc (Options.afterFunc, RegisterOptions.afterFunc) whose time
// moves only by advance: the idle stop and the registration's timeout are checked against
// it, not against a wall clock that a loaded machine slows (#149). The default
// (time.AfterFunc) is checked by TestIdleStops and TestRegistrationTimesOutOnTheWallClock.
type fakeTimers struct {
	mu     sync.Mutex
	now    time.Duration
	timers []*fakeTimer
	fired  int
}

type fakeTimer struct {
	ft *fakeTimers
	at time.Duration
	on bool
	f  func()
}

func (ft *fakeTimers) afterFunc(d time.Duration, f func()) stopTimer {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	t := &fakeTimer{ft: ft, at: ft.now + d, on: true, f: f}
	ft.timers = append(ft.timers, t)
	return t
}

func (t *fakeTimer) Reset(d time.Duration) bool {
	t.ft.mu.Lock()
	defer t.ft.mu.Unlock()
	was := t.on
	t.at, t.on = t.ft.now+d, true
	return was
}

func (t *fakeTimer) Stop() bool {
	t.ft.mu.Lock()
	defer t.ft.mu.Unlock()
	was := t.on
	t.on = false
	return was
}

// advance moves the time by d and runs, in this goroutine, the timers that are due.
func (ft *fakeTimers) advance(d time.Duration) {
	ft.mu.Lock()
	ft.now += d
	var due []func()
	for _, t := range ft.timers {
		if t.on && t.at <= ft.now {
			t.on = false
			ft.fired++
			due = append(due, t.f)
		}
	}
	ft.mu.Unlock()
	for _, f := range due {
		f()
	}
}

// firedCount is how many timers ran.
func (ft *fakeTimers) firedCount() int {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	return ft.fired
}

// withFakeIdle sets the server's idle and its timer to ft.
func withFakeIdle(ft *fakeTimers, idle time.Duration) func(*Options) {
	return func(o *Options) {
		o.Idle = idle
		o.afterFunc = ft.afterFunc
	}
}

// mustNotHaveFired fails when a timer of ft ran (the server's idle stop: it stops).
func mustNotHaveFired(t *testing.T, ft *fakeTimers, why string) {
	t.Helper()
	if n := ft.firedCount(); n != 0 {
		t.Fatalf("the idle stop ran %s", why)
	}
}

// TestFakeTimers checks the fake itself: a timer runs at its time, not before; Reset
// moves it from now; Stop keeps it from running.
func TestFakeTimers(t *testing.T) {
	t.Parallel()
	ft := &fakeTimers{}
	ran := 0
	tm := ft.afterFunc(time.Second, func() { ran++ })
	ft.advance(time.Second - time.Nanosecond)
	if ran != 0 {
		t.Fatal("ran before its time")
	}
	tm.Reset(time.Second)
	ft.advance(time.Second - time.Nanosecond)
	if ran != 0 {
		t.Fatal("Reset did not move it from now")
	}
	ft.advance(time.Nanosecond)
	if ran != 1 || ft.firedCount() != 1 {
		t.Fatalf("ran %d times at its time", ran)
	}
	ft.advance(time.Hour)
	if ran != 1 {
		t.Fatal("ran twice")
	}
	tm.Reset(time.Second)
	tm.Stop()
	ft.advance(time.Hour)
	if ran != 1 {
		t.Fatal("ran after Stop")
	}
}
