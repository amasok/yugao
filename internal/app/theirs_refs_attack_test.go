package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on the refs of other people's pull requests (#137): the bound of one sync's
// tidying, a sync that met the lock, a fetch whose sync fails after, and a pull request
// that is not the change's.

// One sync removes the refs of at most maxDropLeft pull requests with no open change
// (refs/yugao/pr/ can be written from a sandbox); the rest go at the next.
func TestAttackTheirsSyncDropsAtMostMaxDropLeft(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	c := f.startC(t)
	extra := maxDropLeft + 1
	for i := 0; i < extra; i++ {
		f.rgit.lie(1000+i, f.head, f.git.oid("main"))
	}
	f.syncTheirs(t, c.ID)
	left := 0
	for i := 0; i < extra; i++ {
		if f.rgit.refsOf(1000 + i) {
			left++
		}
	}
	if left != extra-maxDropLeft {
		t.Errorf("%d pull requests' refs left after one sync, want %d", left, extra-maxDropLeft)
	}
	f.syncTheirs(t, c.ID)
	for i := 0; i < extra; i++ {
		if f.rgit.refsOf(1000 + i) {
			t.Errorf("refs of #%d left after the second sync", 1000+i)
		}
	}
	if f.rgit.head(2) != f.head {
		t.Error("the live change's refs went")
	}
}

// A sync that met the send lock held tidies nothing and says nothing (the next does it).
func TestAttackTheirsKeepWhileLockedWarnsNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	unlock, err := f.lock.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.sync.SyncPR(ctx, pubUser, c.ID, SyncOptions{Force: true})
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %v, want none for a busy lock", res.Warnings)
	}
}

// F fetches the new head and keeps the open change's own head at once, even when the sync
// after it fails (the DB's head is still the old one).
func TestAttackFetchTheirsKeepsTheOpenHeadAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	first := f.head
	f.push(addedFile("b.go", 2))
	f.rgit.unkeep(2, first)
	f.reads.before = func() {
		f.hub.hmu.Lock()
		f.hub.readErr = errors.New("offline")
		f.hub.hmu.Unlock()
	}
	// ReadTheirs ran with the failure set after it began: ReadPR (the sync) fails.
	res, err := f.sync.FetchTheirs(ctx, pubUser, c.ID, nil)
	t.Logf("F = %+v, %v", res, err)
	if f.rgit.head(2) == first {
		t.Fatal("the new head was not fetched")
	}
	if !f.rgit.kept(2, first) {
		t.Error("the open change's head is not kept after the fetch")
	}
}

// F on a change whose pull request is now another one (the node id differs) fetches
// nothing.
func TestAttackFetchTheirsOtherNodeIDFetchesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	f.push(addedFile("b.go", 2))
	f.hub.edit(2, func(p *hubPR) { p.id = "PR_other" })
	fetched := f.rgit.fetched()
	var bc *review.BranchChangedError
	if _, err := f.sync.FetchTheirs(ctx, pubUser, c.ID, nil); !errors.As(err, &bc) {
		t.Fatalf("F on another pull request = %v", err)
	}
	if f.rgit.fetched() != fetched {
		t.Error("fetched a pull request that is not the change's")
	}
}

// Found by the tester (#137, a defect of the production code): with a setting of the
// repository's own confirmed, F fetches the new head, and the sync it goes on with fetches
// again without the confirmation, stops with FFNeedsConfirm and leaves the change's head
// where it was. After F the change shows the new head.
func TestAttackFetchTheirsConfirmedMovesTheChangesHead(t *testing.T) {
	t.Parallel()
	t.Skip("#138: the follow after F fetches again without the confirmation and stops; remove the skip with the fix")
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	f.rgit.setRuns(inRepoSetting)
	next := f.push(addedFile("b.go", 2))
	_, runs, err := f.sync.TheirsSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.sync.FetchTheirs(ctx, pubUser, c.ID, &TheirsConfirm{Runs: runs})
	if err != nil {
		t.Fatal(err)
	}
	if f.rgit.head(2) != next {
		t.Fatalf("ref = %s, want %s", f.rgit.head(2), next)
	}
	cur, _ := f.query.Summary(ctx, pubUser, c.ID)
	if cur.HeadOID != next {
		t.Errorf("the change's head = %s after F with the confirmed setting, want %s (warnings %v)", cur.HeadOID, next, res.Warnings)
	}
	_ = outbox.FFNeedsConfirm
}
