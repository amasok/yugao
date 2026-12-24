package await

import (
	"runtime"
	"slices"
	"strings"
)

// Blocked reports whether a goroutine waits (for a lock, a channel, the network, a sleep)
// with all of names in its trace, as "(*Cleanup).Wait" and "TestCleanupHalfRemoved": for a
// test that something is held back, which nothing tells. It is a look, for Until and Poll.
//
// Name the function that waits, and the test (its goroutines' functions have its name), so
// that a goroutine of a test in parallel, or one that waits for something else, is not
// taken for it.
func Blocked(names ...string) bool {
	return blocked(traces(), names)
}

func traces() string {
	for n := 1 << 20; ; n *= 2 {
		b := make([]byte, n)
		if n := runtime.Stack(b, true); n < len(b) {
			return string(b[:n])
		}
	}
}

func blocked(all string, names []string) bool {
	return slices.ContainsFunc(strings.Split(all, "\n\n"), func(g string) bool {
		// "goroutine 7 [sync.Mutex.Lock, 2 minutes]:"
		_, state, _ := strings.Cut(g, "[")
		state, _, _ = strings.Cut(state, "]")
		state, _, _ = strings.Cut(state, ",")
		state, _, _ = strings.Cut(state, " (") // "running (scan)"
		if slices.Contains([]string{"", "idle", "running", "runnable", "copystack", "preempted"}, state) {
			return false
		}
		return !slices.ContainsFunc(names, func(n string) bool { return !strings.Contains(g, n) })
	})
}
