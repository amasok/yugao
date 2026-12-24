package await

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

func heldBack(mu *sync.Mutex, done chan struct{}) {
	mu.Lock()
	defer mu.Unlock()
	close(done)
}

func TestBlocked(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	mu.Lock()
	done := make(chan struct{})
	if Blocked("await.heldBack") {
		t.Error("blocked before it was called")
	}
	go heldBack(&mu, done)
	Until(t, "heldBack waits for the lock", func() bool { return Blocked("await.heldBack", "TestBlocked") })
	if Blocked("await.heldBack", "TestOther") {
		t.Error("a goroutine without one of the names was taken")
	}
	mu.Unlock()
	Closed(t, "heldBack's end", done)
	Until(t, "heldBack is gone", func() bool { return !Blocked("await.heldBack") })
}

func spin(began chan<- struct{}, stop *atomic.Bool) {
	close(began)
	for !stop.Load() {
		runtime.Gosched()
	}
}

// Running sees a goroutine that does not wait, one not begun yet too.
func TestRunning(t *testing.T) {
	t.Parallel()
	var stop atomic.Bool
	began := make(chan struct{})
	go spin(began, &stop)
	if !Running("created by github.com/amasok/yugao/internal/testsupport/await.TestRunning") {
		t.Error("not seen just after go")
	}
	Closed(t, "spin begun", began)
	if !Running("await.spin", "TestRunning") || Blocked("await.spin") || Running("await.spin", "TestOther") {
		t.Error("spinning: not seen, taken for a wait, or taken for another's")
	}
	stop.Store(true)
	Until(t, "spin is gone", func() bool { return !Running("await.spin") })
}

func TestBlockedStates(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]bool{
		"running": false, "runnable": false, "running, locked to thread": false, "runnable (scan)": false,
		"sync.Mutex.Lock": true, "chan receive, 2 minutes": true, "sleep": true, "IO wait": true, "syscall": true,
	} {
		if got := blocked("goroutine 7 ["+state+"]:\nx.f(...)\n\nother", []string{"x.f"}); got != want {
			t.Errorf("%s = %v", state, got)
		}
	}
}
