package await

import (
	"sync"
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
