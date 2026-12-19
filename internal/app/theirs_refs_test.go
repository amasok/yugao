package app

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The refs of other people's pull requests and the send lock (#43 item 6) on the ports'
// fakes: a fetch, a start that records its change, a close that removes the refs and the
// sync that keeps the commits do so only holding the lock, and every start lets go of it.

// Closing another person's pull request while someone holds the send lock (a fetch of the
// pull request may be running): the refs are not removed under it.
func TestTheirsCloseLeavesRefsWhileLocked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	a := f.startC(t)
	unlock, err := f.lock.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.review.Close(ctx, pubUser, string(a.ID)); err != nil {
		unlock()
		t.Fatal(err)
	}
	got := f.rgit.head(2)
	unlock()
	if got != f.head {
		t.Errorf("refs/yugao/pr/2/head = %q while the send lock was held, want %s", got, f.head)
	}
}

// The sync writes refs/yugao/pr/<n>/keep/ only holding the send lock: while someone holds
// it the keep refs are left as they are, and the next sync writes them.
func TestTheirsKeepRefsWaitForTheLock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	if !f.rgit.kept(2, c.HeadOID) {
		t.Fatal("the head is not kept after the start")
	}
	f.rgit.unkeep(2, c.HeadOID)
	unlock, err := f.lock.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true})
	got := f.rgit.kept(2, c.HeadOID)
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	if got {
		t.Error("keep ref written while the send lock was held")
	}
	f.syncTheirs(t, string(c.ID))
	if !f.rgit.kept(2, c.HeadOID) {
		t.Error("the head is not kept by the sync after the lock was let go")
	}
}

// Every way a start ends lets go of the send lock it took for the fetch: a missing pull
// request, refused past the limit.
func TestAttackTheirsStartReturnsTheLock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	if _, _, err := f.sync.StartTheirs(ctx, pubUser, "", 99, nil); err == nil {
		t.Fatal("started a pull request that is not there")
	}
	f.lockFree(t, "after a start of a missing pull request")
	fillTheirs(t, f.db(t), 0, review.MaxOpenTheirs)
	if _, _, err := f.sync.StartTheirs(ctx, pubUser, "", 2, nil); !errors.Is(err, review.ErrTooManyTheirs) {
		t.Fatalf("past the limit: %v", err)
	}
	f.lockFree(t, "after a start refused past the limit")
}

func TestAttackTheirsStartDoneAndAgainReturnTheLock(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	c := f.startC(t)
	f.lockFree(t, "after a start")
	if again := f.startC(t); again.ID != c.ID {
		t.Fatalf("again = %s, want %s", again.ID, c.ID)
	}
	f.lockFree(t, "after a second start")
	// The start's own keep step ran (not busy on its own lock).
	if !f.rgit.kept(2, c.HeadOID) {
		t.Error("the start's own keep ref is missing: the start's sync met its own lock")
	}
}

// A start while someone else holds the send lock does nothing and holds nothing.
func TestAttackTheirsStartWhileLockedWritesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	unlock, err := f.lock.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = f.sync.StartTheirs(ctx, pubUser, "", 2, nil)
	unlock()
	if !errors.Is(err, ErrSendBusy) {
		t.Fatalf("started while the lock was held: %v", err)
	}
	if f.rgit.fetched() != 0 || f.rgit.anyRefs() {
		t.Error("fetched while the lock was held")
	}
	if _, err := f.query.Detail(ctx, pubAgent, "pr:2"); err == nil {
		t.Error("a change was made while the lock was held")
	}
	f.lockFree(t, "after a refused start")
	f.startC(t)
}

// A close that met a held lock left the refs; once the lock is free, the next start or
// sync of another person's pull request removes them (the closed change is not synced).
func TestAttackTheirsCloseLockedThenSyncDropsRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	// Pull request #3, by octocat too, at the same head.
	f.hub.add(&hubPR{number: 3, head: "fix3", base: "main", headOID: f.head, baseOID: f.git.oid("main"), theirs: true,
		author: review.PRAuthor{Login: "octocat"}, headRepo: "octocat/hello", title: "Three"})
	unlock, err := f.lock.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.review.Close(ctx, pubUser, string(c.ID)); err != nil {
		unlock()
		t.Fatal(err)
	}
	unlock()
	if !f.rgit.refsOf(2) {
		t.Fatal("refs removed under the lock")
	}
	d, _, err := f.sync.StartTheirs(ctx, pubUser, "", 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	if f.rgit.refsOf(2) {
		t.Error("refs of the closed change left after another start")
	}
	if f.rgit.head(3) != f.head {
		t.Error("the live change's refs went")
	}
	// The same through a sync: refs of #2 written again (as a start that failed after its
	// fetch would leave them) go with the next sync of #3.
	f.rgit.lie(2, f.head, "")
	f.syncTheirs(t, string(d.ID))
	if f.rgit.refsOf(2) {
		t.Error("refs with no open change left after the sync")
	}
	if f.rgit.head(3) != f.head {
		t.Error("the live change's refs went with the sync")
	}
}

// Close, then a start of the same pull request: the live change's refs stay (the close
// of the old one sees the new one), and the lock is free.
func TestAttackTheirsCloseThenRestartKeepsLiveRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	a := f.startC(t)
	if err := f.review.Close(ctx, pubUser, string(a.ID)); err != nil {
		t.Fatal(err)
	}
	f.lockFree(t, "after a close")
	b := f.startC(t)
	if b.ID == a.ID {
		t.Fatal("restart gave the closed change")
	}
	if got := f.rgit.head(2); got != f.head {
		t.Errorf("head ref = %q, want %s", got, f.head)
	}
	// Closing the already closed one again must not remove the live one's refs.
	_ = f.review.Close(ctx, pubUser, string(a.ID))
	if got := f.rgit.head(2); got != f.head {
		t.Errorf("closing the old change removed the live one's refs: %q", got)
	}
	f.lockFree(t, "after the second close")
}

// Close, sync and start of the same pull request at once, again and again: whatever the
// order, a live change always has its head ref, and the lock is free at the end.
func TestAttackTheirsCloseSyncStartRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	cur := f.startC(t)
	for i := 0; i < 8; i++ {
		var wg sync.WaitGroup
		old := cur
		wg.Add(3)
		go func() { defer wg.Done(); _ = f.review.Close(ctx, pubUser, string(old.ID)) }()
		go func() {
			defer wg.Done()
			_, _ = f.sync.SyncPR(ctx, pubUser, string(old.ID), SyncOptions{Force: true})
		}()
		go func() { defer wg.Done(); _, _, _ = f.sync.StartTheirs(ctx, pubUser, "", 2, nil) }()
		wg.Wait()
		f.lockFree(t, "after a round of close, sync and start")
		// Make sure a live change exists; then its refs must too.
		live, _, err := f.sync.StartTheirs(ctx, pubUser, "", 2, nil)
		if err != nil {
			t.Fatalf("round %d: start: %v", i, err)
		}
		if got := f.rgit.head(2); got != f.head {
			t.Fatalf("round %d: a live change (%s) has head ref %q, want %s", i, live.ID, got, f.head)
		}
		cur = live
	}
}
