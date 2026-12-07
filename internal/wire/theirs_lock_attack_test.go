package wire

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
)

// sendLockFree fails the test when the send lock cannot be taken (someone forgot to let
// go of it), and lets go of it again.
func sendLockFree(t *testing.T, w *theirsFixture, when string) {
	t.Helper()
	unlock, err := w.s.store.LockSend(ctx)
	if err != nil {
		t.Fatalf("the send lock is still held %s: %v", when, err)
	}
	unlock()
}

// Every way a start ends lets go of the send lock it took for the fetch (#43 item 6):
// done, again, refused past the limit after the fetch, refused for a missing pull request.
func TestAttackTheirsStartReturnsTheLock(t *testing.T) {
	w := newTheirs(t)
	if _, _, err := w.s.Sync.StartTheirs(ctx, user, 99, nil); err == nil {
		t.Fatal("started a pull request that is not there")
	}
	sendLockFree(t, w, "after a start of a missing pull request")

	fillTheirs(t, w.rawDB(t), 0, review.MaxOpenTheirs)
	if _, _, err := w.s.Sync.StartTheirs(ctx, user, 2, nil); !errors.Is(err, review.ErrTooManyTheirs) {
		t.Fatalf("past the limit: %v", err)
	}
	sendLockFree(t, w, "after a start refused past the limit")
	if got := w.ref(t, "refs/yugao/pr/2/head"); got == "" {
		t.Log("the refused start left no refs (fine)")
	}
}

func TestAttackTheirsStartDoneAndAgainReturnTheLock(t *testing.T) {
	w := newTheirs(t)
	c := w.start(t)
	sendLockFree(t, w, "after a start")
	again := w.start(t)
	if again.ID != c.ID {
		t.Fatalf("again = %s, want %s", again.ID, c.ID)
	}
	sendLockFree(t, w, "after a second start")
	// The start's own keep step ran (not busy on its own lock).
	if w.ref(t, "refs/yugao/pr/2/keep/"+c.HeadOID) != c.HeadOID {
		t.Error("the start's own keep ref is missing: the start's sync met its own lock")
	}
}

// A start while someone else holds the send lock does nothing and holds nothing.
func TestAttackTheirsStartWhileLockedWritesNothing(t *testing.T) {
	w := newTheirs(t)
	unlock, err := w.s.store.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = w.s.Sync.StartTheirs(ctx, user, 2, nil)
	unlock()
	if err == nil {
		t.Fatal("started while the lock was held")
	}
	if got := w.ref(t, "refs/yugao/pr/2/head"); got != "" {
		t.Errorf("fetched while the lock was held: %s", got)
	}
	sendLockFree(t, w, "after a refused start")
	w.start(t)
}

// A close that met a held lock left the refs; the sync of the closed change removes them
// once the lock is free (nothing else would).
func TestAttackTheirsCloseLockedThenSyncDropsRefs(t *testing.T) {
	w := newTheirs(t)
	c := w.start(t)
	unlock, err := w.s.store.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.Review.Close(ctx, user, c.ID); err != nil {
		unlock()
		t.Fatal(err)
	}
	unlock()
	if w.ref(t, "refs/yugao/pr/2/head") == "" {
		t.Fatal("refs removed under the lock")
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
		t.Logf("sync of the closed change: %v", err)
	}
	if out := gitRun(t, w.repo.Dir, "for-each-ref", "refs/yugao/pr/"); out != "" {
		t.Errorf("refs of a closed change left after the sync: %s", out)
	}
}

// Close, then a start of the same pull request: the live change's refs stay (the close
// of the old one sees the new one), and the lock is free.
func TestAttackTheirsCloseThenRestartKeepsLiveRefs(t *testing.T) {
	w := newTheirs(t)
	a := w.start(t)
	if err := w.s.Review.Close(ctx, user, a.ID); err != nil {
		t.Fatal(err)
	}
	sendLockFree(t, w, "after a close")
	b := w.start(t)
	if b.ID == a.ID {
		t.Fatal("restart gave the closed change")
	}
	if got := w.ref(t, "refs/yugao/pr/2/head"); got != w.head {
		t.Errorf("head ref = %q, want %s", got, w.head)
	}
	// Closing the already closed one again must not remove the live one's refs.
	_ = w.s.Review.Close(ctx, user, a.ID)
	if got := w.ref(t, "refs/yugao/pr/2/head"); got != w.head {
		t.Errorf("closing the old change removed the live one's refs: %q", got)
	}
	sendLockFree(t, w, "after the second close")
}

// Close, sync and start of the same pull request at once, again and again: whatever the
// order, a live change always has its head ref, and the lock is free at the end.
func TestAttackTheirsCloseSyncStartRace(t *testing.T) {
	w := newTheirs(t)
	cur := w.start(t)
	for i := 0; i < 8; i++ {
		var wg sync.WaitGroup
		old := cur
		wg.Add(3)
		go func() { defer wg.Done(); _ = w.s.Review.Close(ctx, user, old.ID) }()
		go func() {
			defer wg.Done()
			_, _ = w.s.Sync.SyncPR(ctx, user, old.ID, app.SyncOptions{Force: true})
		}()
		go func() { defer wg.Done(); _, _, _ = w.s.Sync.StartTheirs(ctx, user, 2, nil) }()
		wg.Wait()
		sendLockFree(t, w, "after a round of close, sync and start")
		// Make sure a live change exists; then its refs must too.
		live, _, err := w.s.Sync.StartTheirs(ctx, user, 2, nil)
		if err != nil {
			t.Fatalf("round %d: start: %v", i, err)
		}
		if got := w.ref(t, "refs/yugao/pr/2/head"); got != w.head {
			t.Fatalf("round %d: a live change (%s) has head ref %q, want %s", i, live.ID, got, w.head)
		}
		cur = live
	}
}
