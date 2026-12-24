package ratewindow

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

var t0 = time.Unix(1_800_000_000, 0)

func TestWindow(t *testing.T) {
	t.Parallel()
	l := Limit{3, time.Minute}
	var w Window
	for _, c := range []struct {
		at    time.Duration
		retry time.Duration // 0: taken
	}{
		{0, 0}, {10 * time.Second, 0}, {20 * time.Second, 0},
		{30 * time.Second, 30 * time.Second},
		{time.Minute - 1, 1},
		{time.Minute, 0}, // the first has left; the refused were not counted
		{time.Minute, 10 * time.Second},
		// The clock set back: every call still counts, and the wait is no longer than Per.
		{time.Minute - 1, 10*time.Second + 1},
		{-time.Hour, time.Minute},
		// And back again: nothing was forgotten meanwhile.
		{time.Minute + 1, 10*time.Second - 1},
		{70 * time.Second, 0},
		{time.Hour, 0},
	} {
		retry, ok := w.Take(t0.Add(c.at), l)
		if ok != (c.retry == 0) || retry != c.retry {
			t.Errorf("at %s: %s %v, want %s", c.at, retry, ok, c.retry)
		}
	}
	var none Window
	if retry, ok := none.Take(t0, Limit{0, time.Minute}); ok || retry != time.Minute {
		t.Errorf("of a limit of 0: %s %v", retry, ok)
	}
}

func TestWindowAtOnce(t *testing.T) {
	t.Parallel()
	var w Window
	var taken atomic.Int64
	var wg sync.WaitGroup
	for i := range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Each read the clock before it had its turn: the times are not in order.
			if _, ok := w.Take(t0.Add(time.Duration(i%7)), Limit{50, time.Minute}); ok {
				taken.Add(1)
			}
		}()
	}
	wg.Wait()
	if taken.Load() != 50 {
		t.Errorf("%d taken, want 50", taken.Load())
	}
}

func TestRoom(t *testing.T) {
	t.Parallel()
	at := func(ds ...time.Duration) []time.Time {
		var out []time.Time
		for _, d := range ds {
			out = append(out, t0.Add(-d))
		}
		return out
	}
	minute, hour := Limit{2, time.Minute}, Limit{4, time.Hour}
	for name, c := range map[string]struct {
		calls  []time.Time
		n      int
		limits []Limit
		retry  time.Duration
	}{
		"none":                     {nil, 1, []Limit{minute, hour}, 0},
		"all at once":              {nil, 2, []Limit{minute}, 0},
		"never fits":               {nil, 3, []Limit{minute}, time.Minute},
		"in no order":              {at(10*time.Second, 50*time.Second), 1, []Limit{minute}, 10 * time.Second},
		"two must leave":           {at(10*time.Second, 50*time.Second), 2, []Limit{minute}, 50 * time.Second},
		"old for the minute":       {at(time.Minute, 5*time.Second), 1, []Limit{minute, hour}, 0},
		"the hour is full":         {at(30*time.Minute, 20*time.Minute, 10*time.Minute, 5*time.Minute), 1, []Limit{minute, hour}, 30 * time.Minute},
		"the longer of the waits":  {at(59*time.Minute, 2*time.Minute, 2*time.Second, time.Second), 1, []Limit{hour, minute}, time.Minute},
		"in a far future":          {[]time.Time{t0.AddDate(5000, 0, 0), t0.AddDate(5000, 0, 0)}, 1, []Limit{minute}, time.Minute},
		"a call in the future, on": {at(-time.Hour, 0), 1, []Limit{minute}, time.Minute},
	} {
		if retry, ok := Room(c.calls, t0, c.n, c.limits...); ok != (c.retry == 0) || retry != c.retry {
			t.Errorf("%s: %s %v, want %s", name, retry, ok, c.retry)
		}
	}
}
