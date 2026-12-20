package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// #43 item 9: a push of another person's pull request fetched for a change that was closed
// meanwhile (a push with no change left to own it) moved refs/yugao/pr/<n>/head alone: the
// close had removed the refs, the fetch wrote them again for no change, and the sync's
// write, which refuses the closed change, left them so. The fetch now looks, holding the
// send lock, that the change it follows is still the pull request's open one.

// closeDuringRead closes change id while the sync reads the pull request (another process
// closing it meanwhile: the close removes the refs holding the send lock, which is free).
func (f *othersFix) closeDuringRead(t *testing.T, id review.ChangeID) {
	t.Helper()
	done := false
	f.reads.setEdit(func(*review.PRRead) {
		if done {
			return
		}
		done = true
		if err := f.review.Close(context.Background(), pubUser, string(id)); err != nil {
			t.Errorf("close: %v", err)
		}
	})
}

// The sync's follow of a push: the change closed while GitHub was read is not fetched for.
func TestTheirsPushOfAClosedChangeMovesNoRef(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	next := f.push(addedFile("b.go", 2))
	f.closeDuringRead(t, c.ID)
	_, _ = f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true})
	if got := f.rgit.head(2); got == next {
		t.Errorf("refs/yugao/pr/2/head moved to the push %s of a closed change", next)
	}
	if f.rgit.refsOf(2) {
		t.Error("refs of pull request #2 left after its only change was closed")
	}
	if cur, _ := f.query.Summary(ctx, pubUser, string(c.ID)); cur.HeadOID == next {
		t.Errorf("the closed change's head moved to %s", next)
	}
	f.lockFree(t, "after the sync")
}

// F (the user's fetch with the settings confirmed): the change closed while GitHub was read
// again is not fetched for either.
func TestTheirsFetchOfAClosedChangeMovesNoRef(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	next := f.push(addedFile("b.go", 2))
	f.closeDuringRead(t, c.ID)
	if _, err := f.sync.FetchTheirs(ctx, pubUser, string(c.ID), nil); err == nil {
		t.Error("F of a change closed meanwhile went on")
	}
	if got := f.rgit.head(2); got == next {
		t.Errorf("refs/yugao/pr/2/head moved to the push %s of a closed change", next)
	}
	if f.rgit.refsOf(2) {
		t.Error("refs of pull request #2 left after its only change was closed")
	}
	f.lockFree(t, "after F")
}

// closeDuringFetch closes change id while the fetch runs, the send lock held: the close
// changes the store, and its removal of the refs meets the lock and is left.
func (f *othersFix) closeDuringFetch(t *testing.T, id review.ChangeID) {
	t.Helper()
	done := false
	f.rgit.rmu.Lock()
	defer f.rgit.rmu.Unlock()
	f.rgit.onFetch = func(outbox.PRFetchRequest) error {
		if done {
			return nil
		}
		done = true
		if err := f.review.Close(context.Background(), pubUser, string(id)); err != nil {
			t.Errorf("close: %v", err)
		}
		return nil
	}
}

// Closed while the sync's follow fetches: the refs fetched for no change are removed as
// the lock is let go of.
func TestTheirsCloseDuringFollowFetchLeavesNoRef(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	f.push(addedFile("b.go", 2))
	f.closeDuringFetch(t, c.ID)
	_, _ = f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true})
	if f.rgit.refsOf(2) {
		t.Errorf("refs of pull request #2 left (head %s) after its only change was closed", f.rgit.head(2))
	}
	f.lockFree(t, "after the sync")
}

// The same with F.
func TestTheirsCloseDuringFFetchLeavesNoRef(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	f.push(addedFile("b.go", 2))
	f.closeDuringFetch(t, c.ID)
	_, _ = f.sync.FetchTheirs(ctx, pubUser, string(c.ID), nil)
	if f.rgit.refsOf(2) {
		t.Errorf("refs of pull request #2 left (head %s) after its only change was closed", f.rgit.head(2))
	}
	f.lockFree(t, "after F")
}

// The change still open: the push is fetched and recorded as before, the ref and the
// change's head on the same commit.
func TestTheirsPushOfAnOpenChangeMovesRefAndRecord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	next := f.push(addedFile("b.go", 2))
	f.syncTheirs(t, string(c.ID))
	cur, err := f.query.Summary(ctx, pubUser, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	if cur.HeadOID != next || f.rgit.head(2) != next {
		t.Errorf("head = %s, ref = %s, want both %s", cur.HeadOID, f.rgit.head(2), next)
	}
	f.lockFree(t, "after the sync")
}

// #232: a start whose ctx is cancelled while it fetches fails to record its change; the
// refs it fetched are removed as it lets go of the lock all the same (the removal does not
// run on the cancelled ctx).
func TestTheirsStartCancelledAfterFetchLeavesNoRef(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.rgit.rmu.Lock()
	f.rgit.onFetch = func(outbox.PRFetchRequest) error {
		cancel()
		return nil
	}
	f.rgit.rmu.Unlock()
	if _, _, err := f.sync.StartTheirs(ctx, pubUser, "", 2, nil); err == nil {
		t.Fatal("a start whose ctx was cancelled went on")
	}
	if f.rgit.refsOf(2) {
		t.Errorf("refs of pull request #2 left (head %s) after a start that recorded no change", f.rgit.head(2))
	}
	f.lockFree(t, "after the cancelled start")
}
