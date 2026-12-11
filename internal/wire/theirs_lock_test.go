package wire

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
)

// Closing another person's pull request while someone holds the send lock (a fetch of the
// pull request may be running): the refs are not removed under it (#43 item 6).
func TestTheirsCloseLeavesRefsWhileLocked(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	a := w.start(t)
	unlock, err := w.s.store.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.Review.Close(ctx, user, a.ID); err != nil {
		unlock()
		t.Fatal(err)
	}
	got := w.ref(t, "refs/yugao/pr/2/head")
	unlock()
	if got != w.head {
		t.Errorf("refs/yugao/pr/2/head = %q while the send lock was held, want %s", got, w.head)
	}
}

// The sync writes refs/yugao/pr/<n>/keep/ only holding the send lock (#43 item 6): while
// someone holds it the keep refs are left as they are, and the next sync writes them.
func TestTheirsKeepRefsWaitForTheLock(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	keep := "refs/yugao/pr/2/keep/" + c.HeadOID
	if w.ref(t, keep) != c.HeadOID {
		t.Fatal("the head is not kept after the start")
	}
	gitRun(t, w.repo.Dir, "update-ref", "-d", keep)
	unlock, err := w.s.store.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	_, err = w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true})
	got := w.ref(t, keep)
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Errorf("keep ref written while the send lock was held: %s", got)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if w.ref(t, keep) != c.HeadOID {
		t.Error("the head is not kept by the sync after the lock was let go")
	}
}
