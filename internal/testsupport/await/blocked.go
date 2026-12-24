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
// taken for it. A state can be a name too ("[select", "[sleep"), of a wait written in Go
// only: SQLite's (C made into Go) sleeps in Go on one system and in a system call on another.
func Blocked(names ...string) bool {
	return blocked(traces(), names)
}

// Running reports whether there is a goroutine with all of names in its trace, waiting or
// not: for a test that waits until none is left (!Blocked is not that). One not begun yet has
// not the function's name, only "created by " and the function with the go statement.
func Running(names ...string) bool {
	return slices.ContainsFunc(strings.Split(traces(), "\n\n"), func(g string) bool { return hasAll(g, names) })
}

func hasAll(g string, names []string) bool {
	return !slices.ContainsFunc(names, func(n string) bool { return !strings.Contains(g, n) })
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
		return hasAll(g, names)
	})
}
