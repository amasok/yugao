// Package ratewindow counts calls in a sliding window: at most so many in the last minute
// (hour, second), the same way at every entry (Issue #354). The numbers, the words of a
// refusal and what is counted stay the entry's.
//
// A clock that is set back never lets more through: a call counted at a time that is now in
// the future still counts, until its own time and the window have passed. With the time of
// time.Now a Window does not see the clock set at all (the monotonic reading). Times kept in
// a file do, and would hold the entry up for as long as the clock was set back by; the owner
// of such a file brings them to now before it asks Room (approvalkey.AgentSyncs).
//
// The standard library only.
package ratewindow

import (
	"slices"
	"sync"
	"time"
)

// Limit is at most N calls within Per.
type Limit struct {
	N   int
	Per time.Duration
}

// Window counts calls in memory. Its zero value is ready to use, by goroutines at once.
type Window struct {
	mu    sync.Mutex
	calls []time.Time
}

// Take counts a call at now and returns true, or, when l is used up, counts nothing and
// returns false with how long until a call may fit (at most l.Per).
func (w *Window) Take(now time.Time, l Limit) (retry time.Duration, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = Recent(w.calls, now, l.Per)
	if retry, ok := Room(w.calls, now, 1, l); !ok {
		return retry, false
	}
	w.calls = append(w.calls, now)
	return 0, true
}

// Recent is the times of calls less than per before now, those after now among them. It
// uses calls' own array.
func Recent(calls []time.Time, now time.Time, per time.Duration) []time.Time {
	return slices.DeleteFunc(calls, func(t time.Time) bool { return now.Sub(t) >= per })
}

// Room reports whether n more calls at now fit in every one of limits after calls, and if
// not, how long until they may: until enough of calls have left (at most the limit's Per,
// which is also the answer for an n that never fits).
func Room(calls []time.Time, now time.Time, n int, limits ...Limit) (retry time.Duration, ok bool) {
	calls = slices.Clone(calls)
	slices.SortFunc(calls, time.Time.Compare)
	ok = true
	for _, l := range limits {
		if n > l.N {
			retry, ok = max(retry, l.Per), false
			continue
		}
		// The newest of the calls that must have left for n more to fit.
		i := len(calls) + n - l.N - 1
		if i < 0 {
			continue
		}
		// A call after now is of now (and its distance, however far, overflows nothing).
		if wait := l.Per - max(now.Sub(calls[i]), 0); wait > 0 {
			retry, ok = max(retry, wait), false
		}
	}
	return retry, ok
}
