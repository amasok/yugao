package tui

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/wire"
)

// The tests under -race (#202): the waits grow by raceSlow, and the tests that draw every
// size of screen one after another draw fewer sizes.

// slow is d, raceSlow times longer under -race: a wait that only bounds how long a test
// that fails takes.
func slow(d time.Duration) time.Duration { return d * raceSlow }

// openCross is wire.OpenCross with the cross view's own waits (a reading of a store, a
// sync, the others' pull requests on the fake GitHub) raceSlow times longer: under -race
// beside other packages a reading ran out of its 5 seconds (読めません: 時間切れ) and the
// fake GitHub of its 20 (#202). e is the test's own environment (wire.WithEnv).
func openCross(ctx context.Context, folder string, e env.Env, opts ...wire.Option) (*wire.CrossServices, error) {
	cs, err := wire.OpenCross(ctx, folder, append([]wire.Option{wire.WithEnv(e)}, opts...)...)
	if err == nil {
		cs.Cross.WithWaitsForTests(raceSlow)
	}
	return cs, err
}

// raceThin is xs without -race; under it, the first, the last and every raceSlow-th in
// between. The tests that draw screens of every size (most of them serial: they change the
// process's glyphs or colours) take minutes under -race, during which no parallel test
// runs, and they look at drawing, not at goroutines: the run without -race (CI) draws every
// size.
func raceThin[T any](xs []T) []T {
	if raceSlow == 1 || len(xs) <= 2 {
		return xs
	}
	out := make([]T, 0, len(xs)/raceSlow+2)
	for i := 0; i < len(xs)-1; i += raceSlow {
		out = append(out, xs[i])
	}
	return append(out, xs[len(xs)-1])
}

// ints is from, from+1, ..., to.
func ints(from, to int) []int {
	out := make([]int, 0, to-from+1)
	for i := from; i <= to; i++ {
		out = append(out, i)
	}
	return out
}
