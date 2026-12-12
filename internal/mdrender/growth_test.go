package mdrender

import (
	"runtime"
	"testing"
	"time"
)

// growth is how many times larger assertLinear makes the input, and growthLimit how many
// times longer the work on it may take. Work that grows with the input takes about 8 times
// as long (a little more on a busy machine: the longer run is more often interrupted);
// work that grows with the square of it takes about 64 times as long.
const (
	growth      = 8
	growthLimit = 20
)

// assertLinear fails t when the work prepare(growth*n) returns takes more than growthLimit
// times the work prepare(n) returns (#149). It compares two times taken one after the other
// on a machine as busy for both, not a time against a budget, so other processes running at
// the same time (go test ./...) do not fail it; work that grows with the square of the input
// fails it however fast the machine is. prepare builds the input (not timed) and returns the
// work to time.
func assertLinear(t *testing.T, what string, n int, prepare func(n int) func()) {
	t.Helper()
	small, large := prepare(n), prepare(growth*n)
	// Repeat the work so that the small input takes long enough to be timed.
	reps := 0
	for start := time.Now(); time.Since(start) < 2*time.Millisecond; reps++ {
		small()
	}
	timed := func(f func()) time.Duration {
		runtime.GC() // not the garbage of the run before
		start := time.Now()
		for range reps {
			f()
		}
		return time.Since(start)
	}
	var ratio float64
	// Each try times the small and the large input in turn, many rounds, and keeps the
	// fastest of each: the rounds least disturbed by other processes (and, on a machine with
	// fast and slow cores, run on a fast one). A try that still loses against the load is
	// tried again, while work growing with the square of the input loses every try. A try
	// that has taken 10 seconds stops at the end of its round, and one twice over the limit
	// is not tried again, so that such work fails without hanging.
	for range 3 {
		var bestSmall, bestLarge time.Duration
		start := time.Now()
		for round := 0; round < 25 && (round < 5 || time.Since(start) < time.Second); round++ {
			if round > 0 && time.Since(start) > 10*time.Second {
				break
			}
			s, l := timed(small), timed(large)
			if round == 0 || s < bestSmall {
				bestSmall = s
			}
			if round == 0 || l < bestLarge {
				bestLarge = l
			}
		}
		ratio = float64(bestLarge) / float64(max(bestSmall, 1))
		t.Logf("%s: %v for n=%d, %v for %dn (%d runs each): %.1f times", what, bestSmall, n, bestLarge, growth, reps, ratio)
		if ratio <= growthLimit {
			return
		}
		if ratio > 2*growthLimit {
			break
		}
	}
	t.Errorf("%s: %d times the input took %.1f times as long (linear work takes about %d, at most %d)",
		what, growth, ratio, growth, growthLimit)
}
