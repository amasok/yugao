// Package await waits, in the tests, for something to happen, and fails with what did not
// (docs/design/adr/0123-no-sleep-in-tests.md). The tests do not call time.Sleep (archtest):
//   - what tells that it happened is waited for with Closed and Recv;
//   - what tells nobody (another process, a file's lock, the operating system) is looked at
//     again and again with Until or Poll: the one place that sleeps between the looks;
//   - a time that is itself the rule is passed on a clock the test gives, or with
//     testing/synctest.
//
// Only tests import it (archtest).
package await

import (
	"testing"
	"time"
)

// Max is how long each wait goes on before it fails. It only tells a failure: a test that
// passes does not wait for it, so it is long enough for a loaded machine under -race.
const Max = time.Minute

// The time between two looks of Poll: the first ones are quick, for what happens at once.
const (
	firstGap = time.Millisecond
	lastGap  = 20 * time.Millisecond
)

// Until waits until ok is true, and stops the test when it is not within Max; what is what
// was waited for ("the socket is gone"). Call it from the test's goroutine.
func Until(tb testing.TB, what string, ok func() bool) {
	tb.Helper()
	if !Poll(ok) {
		tb.Fatalf("waited %v, not yet: %s", Max, what)
	}
}

// Poll looks at ok until it is true, for Max at most, and reports whether it was: Until for
// a caller that has more to say when it was not, or that is not the test's goroutine.
func Poll(ok func() bool) bool { return PollFor(Max, ok) }

// PollFor is Poll for limit at most, for a package with a bound of its own (internal/tui's
// screenWait, longer under -race). A test that passes does not wait for it either.
func PollFor(limit time.Duration, ok func() bool) bool {
	end := time.Now().Add(limit)
	for gap := firstGap; ; gap = min(2*gap, lastGap) {
		if ok() {
			return true
		}
		if !time.Now().Before(end) {
			return false
		}
		time.Sleep(gap)
	}
}

// Closed waits until ch is closed (or gives a value), and stops the test when it is not
// within Max. Call it from the test's goroutine.
func Closed[T any](tb testing.TB, what string, ch <-chan T) {
	tb.Helper()
	recv(tb, Max, what, ch)
}

// Recv is the next value of ch, and stops the test when none comes within Max or ch is
// closed. Call it from the test's goroutine.
func Recv[T any](tb testing.TB, what string, ch <-chan T) T {
	tb.Helper()
	v, ok := recv(tb, Max, what, ch)
	if !ok {
		tb.Fatalf("closed without a value: %s", what)
	}
	return v
}

func recv[T any](tb testing.TB, limit time.Duration, what string, ch <-chan T) (T, bool) {
	tb.Helper()
	t := time.NewTimer(limit)
	defer t.Stop()
	select {
	case v, ok := <-ch:
		return v, ok
	case <-t.C:
		tb.Fatalf("waited %v, not yet: %s", limit, what)
		panic("not reached")
	}
}
