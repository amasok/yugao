package mdrender

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// growth is how many times larger assertLinear makes the input, and growthLimit how many
// times longer the work on it may take. Work that grows with the input takes about 8 times
// as long (a little more or less on a busy machine); work that grows with the square of it takes about 64 times as long.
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
	small() // the first run warms caches and grows the heap; it is not counted
	large()
	// Each timing repeats the work for about the same span on both inputs: the small one
	// reps times, at least window long (see below), and the large one 1/growth as many times. A run of
	// 1ms fits between two interruptions of a busy machine (and between two collections)
	// while a run of 30ms never does, so timing single runs made the large input look
	// slower than it was (#149, CI). Spans of the same length are disturbed alike.
	const window = 20 * time.Millisecond
	// timed returns the time of one run of f, the mean of k runs in a row.
	timed := func(f func(), k int) time.Duration {
		runtime.GC() // not the garbage of the run before
		start := time.Now()
		for range k {
			f()
		}
		return time.Since(start) / time.Duration(k)
	}
	// reps is found by timing as the rounds below do (after a collection), doubling it until
	// the span reaches the window, so that the garbage of the large run above does not make
	// the small one look slower and reps too few.
	reps := 1
	for timed(small, reps)*time.Duration(reps) < window {
		reps *= 2
	}
	repsLarge := max(1, (reps+growth-1)/growth)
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
			s, l := timed(small, reps), timed(large, repsLarge)
			if round == 0 || s < bestSmall {
				bestSmall = s
			}
			if round == 0 || l < bestLarge {
				bestLarge = l
			}
		}
		ratio = float64(bestLarge) / float64(max(bestSmall, 1))
		t.Logf("%s: %v for n=%d (%d runs), %v for %dn (%d runs): %.1f times",
			what, bestSmall, n, reps, bestLarge, growth, repsLarge, ratio)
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

// Link reference definitions that follow each other with no blank line between them take
// NewDoc time growing with their number, not with its square (#150: goldmark's parser of
// definitions took 3.9 seconds on 80,000 of them). Each input, at a quarter of the size the
// file may have and at a 32nd of it, ends with the definitions taken off, with a title on
// the next line, and with text after them.
func TestNewDocDefinitionsGrowth(t *testing.T) {
	for _, tt := range []struct {
		name string
		unit int // the bytes of one definition, about
		src  func(n int) string
	}{
		{"definitions", 30, func(n int) string {
			var b strings.Builder
			for i := range n {
				fmt.Fprintf(&b, "[d%d]: https://x.example/%d\n", i, i)
			}
			return b.String()
		}},
		{"definitions with titles on the next line", 36, func(n int) string {
			var b strings.Builder
			for i := range n {
				fmt.Fprintf(&b, "[d%d]: https://x.example/%d\n\"t\"\n", i, i)
			}
			return b.String()
		}},
		{"definitions each with a title of 40 lines", 100, func(n int) string {
			var b strings.Builder
			for i := range n {
				fmt.Fprintf(&b, "[d%d]: https://x.example/%d \"\n%s\"\n", i, i, strings.Repeat("a\n", 40))
			}
			return b.String()
		}},
		{"definitions then text", 30, func(n int) string {
			var b strings.Builder
			for i := range n {
				fmt.Fprintf(&b, "[d%d]: https://x.example/%d\n", i, i)
			}
			return b.String() + "text\n"
		}},
	} {
		assertLinear(t, tt.name, MaxFileBytes/tt.unit/4/growth, func(n int) func() {
			src := []byte(tt.src(n))
			d, err := NewDoc(src)
			if err != nil {
				t.Fatal(err)
			}
			if d.Blocks[0].Kind != KindDefinition || len(d.defs) != n {
				t.Fatalf("%s: blocks %v, %d definitions of %d", tt.name, d.Blocks[:min(len(d.Blocks), 3)], len(d.defs), n)
			}
			return func() { _, _ = NewDoc(src) }
		})
	}
	// One definition with a title of n lines took goldmark time growing with the square of
	// n; a definition longer than defMaxWindow lines is text.
	assertLinear(t, "a title of many lines", MaxFileBytes/2/4/growth, func(n int) func() {
		src := []byte("[d]: https://x.example \"\n" + strings.Repeat("a\n", n) + "\"\n")
		d, err := NewDoc(src)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.defs) != 0 || len(d.Blocks) != 1 || d.Blocks[0].Kind != KindParagraph {
			t.Fatalf("a title of %d lines: blocks %v, %d definitions", n, d.Blocks, len(d.defs))
		}
		return func() { _, _ = NewDoc(src) }
	})
}
