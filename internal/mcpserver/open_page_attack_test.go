package mcpserver

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The page gate of open_in_tui's web: true: one a minute, however many ask at once.
func TestOpenPageAttackGateConcurrent(t *testing.T) {
	t.Parallel()
	var g pageGate
	now := time.Now()
	var ok atomic.Int32
	var wg sync.WaitGroup
	for range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if g.take(now) {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Fatalf("%d pages taken at once", ok.Load())
	}
}

// The edge of the minute: 1 ns short is refused, the whole minute is taken.
func TestOpenPageAttackGateEdge(t *testing.T) {
	t.Parallel()
	var g pageGate
	now := time.Now()
	if !g.take(now) {
		t.Fatal("first refused")
	}
	if g.take(now.Add(OpenPageGap - time.Nanosecond)) {
		t.Error("taken 1 ns short of the minute")
	}
	if !g.take(now.Add(OpenPageGap)) {
		t.Error("refused at the minute")
	}
	// A refused ask does not push the next one off.
	if g.take(now.Add(OpenPageGap + time.Second)) {
		t.Error("taken within the new minute")
	}
	if !g.take(now.Add(2 * OpenPageGap)) {
		t.Error("a refused ask moved the minute")
	}
}
