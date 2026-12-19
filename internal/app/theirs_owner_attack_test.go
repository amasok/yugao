package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on #43 item 9: the fetch of another person's push is for the change that is the
// pull request's open one while the send lock is held, and the lock is let go of however
// the follow ends.

// failGit is refsGit whose merge base or diff can be made to fail (a follow that stops
// after its fetch).
type failGit struct {
	*refsGit
	mbErr, diffErr error
}

func (g *failGit) MergeBaseOf(ctx context.Context, a, b string) (string, error) {
	if g.mbErr != nil {
		return "", g.mbErr
	}
	return g.refsGit.MergeBaseOf(ctx, a, b)
}

func (g *failGit) Diff(ctx context.Context, base, head string) ([]anchor.File, error) {
	if g.diffErr != nil {
		return nil, g.diffErr
	}
	return g.refsGit.Diff(ctx, base, head)
}

// syncOn is a sync of the TUI over git (the fixture's, with the failures of git).
func (f *othersFix) syncOn(git *failGit) *Sync {
	links := fakeLinks{}
	return NewSync(testStore{f.st}, git, f.clock, f.reads, links).WithSigner(links).WithTheirs(git, f.reads, links, f.lock)
}

func (f *othersFix) headOf(t *testing.T, id review.ChangeID) string {
	t.Helper()
	cur, err := f.query.Summary(context.Background(), pubUser, string(id))
	if err != nil {
		t.Fatal(err)
	}
	return cur.HeadOID
}

// swapDuringRead closes change old while the sync reads, pushes once more and starts a new
// change of the same pull request (which fetches that newest push). It returns the push.
func (f *othersFix) swapDuringRead(t *testing.T, old review.ChangeID) (newest *string, started *review.Change) {
	t.Helper()
	newest, started = new(string), new(review.Change)
	done := false
	f.reads.setEdit(func(*review.PRRead) {
		if done {
			return
		}
		done = true
		if err := f.review.Close(context.Background(), pubUser, string(old)); err != nil {
			t.Errorf("close: %v", err)
		}
		*newest = f.push(addedFile("c.go", 3))
		c, _, err := f.sync.StartTheirs(context.Background(), pubUser, "", 2, nil)
		if err != nil {
			t.Errorf("start again: %v", err)
			return
		}
		*started = c
	})
	return newest, started
}

// 1. The old change's sync reads a head the new change's start has since passed: the old one
// moves neither ref nor the new change's record.
func TestAttackStaleSyncOfReopenedPRMovesNoRef(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	old := f.startC(t)
	stale := f.push(addedFile("b.go", 2))
	newest, started := f.swapDuringRead(t, old.ID)
	_, _ = f.sync.SyncPR(ctx, pubUser, string(old.ID), SyncOptions{Force: true})
	if started.ID == "" || started.ID == old.ID {
		t.Fatalf("no new change was started: %q", started.ID)
	}
	if got := f.rgit.head(2); got != *newest {
		t.Errorf("ref = %s, want the new change's head %s (stale push %s)", got, *newest, stale)
	}
	if got := f.headOf(t, started.ID); got != *newest {
		t.Errorf("new change head = %s, want %s", got, *newest)
	}
	f.lockFree(t, "after the stale sync")
}

func TestAttackStaleFetchOfReopenedPRMovesNoRef(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	old := f.startC(t)
	f.push(addedFile("b.go", 2))
	newest, started := f.swapDuringRead(t, old.ID)
	if _, err := f.sync.FetchTheirs(ctx, pubUser, string(old.ID), nil); err == nil {
		t.Error("F of a closed change went on")
	}
	if got := f.rgit.head(2); got != *newest {
		t.Errorf("ref = %s, want the new change's head %s", got, *newest)
	}
	if got := f.headOf(t, started.ID); got != *newest {
		t.Errorf("new change head = %s, want %s", got, *newest)
	}
	f.lockFree(t, "after the stale F")
}

// The new change after a close still follows: ref and record move together.
func TestAttackReopenedPRFollowsItsPush(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	old := f.startC(t)
	if err := f.review.Close(ctx, pubUser, string(old.ID)); err != nil {
		t.Fatal(err)
	}
	c := f.startC(t)
	if c.ID == old.ID {
		t.Fatal("same change id")
	}
	next := f.push(addedFile("b.go", 2))
	f.syncTheirs(t, string(c.ID))
	if f.rgit.head(2) != next || f.headOf(t, c.ID) != next {
		t.Errorf("ref = %s, record = %s, want %s", f.rgit.head(2), f.headOf(t, c.ID), next)
	}
	// F too, after a second push.
	next2 := f.push(addedFile("d.go", 4))
	if _, err := f.sync.FetchTheirs(ctx, pubUser, string(c.ID), nil); err != nil {
		t.Fatal(err)
	}
	if f.rgit.head(2) != next2 || f.headOf(t, c.ID) != next2 {
		t.Errorf("after F: ref = %s, record = %s, want %s", f.rgit.head(2), f.headOf(t, c.ID), next2)
	}
	f.lockFree(t, "after F")
}

// 2. Every ending of the follow lets go of the send lock.
func TestAttackFollowEndingsReleaseLock(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(f *othersFix, g *failGit)
	}{
		{"merge base fails", func(_ *othersFix, g *failGit) { g.mbErr = errors.New("no base") }},
		{"refresh fails", func(_ *othersFix, g *failGit) { g.diffErr = errors.New("diff failed") }},
		{"needs confirm", func(f *othersFix, _ *failGit) { f.rgit.runs = []outbox.PushRun{inRepoSetting} }},
		{"remote moved", func(f *othersFix, _ *failGit) {
			f.reads.setEdit(func(r *review.PRRead) { r.Snapshot.HeadOID = strings.Repeat("e", 40) })
		}},
		{"fetch errors", func(f *othersFix, _ *failGit) {
			f.rgit.onFetch = func(outbox.PRFetchRequest) error { return errors.New("network down") }
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newOthersFix(t)
			c := f.startC(t)
			f.push(addedFile("b.go", 2))
			g := &failGit{refsGit: f.rgit}
			tc.setup(f, g)
			res, err := f.syncOn(g).SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true})
			if err != nil {
				t.Logf("sync: %v", err)
			}
			_ = res
			f.lockFree(t, "after the follow ("+tc.name+")")
		})
	}
}

// 3. Another process holds the lock: neither the ref nor the record moves, a warning says so.
func TestAttackFollowWithLockHeldMovesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	refBefore, recBefore := f.rgit.head(2), f.headOf(t, c.ID)
	f.push(addedFile("b.go", 2))
	unlock, err := f.lock.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, serr := f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true})
	if serr != nil {
		t.Logf("sync: %v", serr)
	}
	unlock()
	if got := f.rgit.head(2); got != refBefore {
		t.Errorf("ref moved to %s with the lock held by another", got)
	}
	if got := f.headOf(t, c.ID); got != recBefore {
		t.Errorf("record moved to %s with the lock held by another", got)
	}
	if serr == nil && len(res.Warnings) == 0 {
		t.Error("no warning although the push could not be fetched")
	}
	f.lockFree(t, "after the sync")
	// Once free again, the next sync follows.
	f.syncTheirs(t, string(c.ID))
	if f.rgit.head(2) != f.headOf(t, c.ID) || f.headOf(t, c.ID) == recBefore {
		t.Errorf("not followed after the lock was free: ref %s record %s", f.rgit.head(2), f.headOf(t, c.ID))
	}
}

// F with the lock held by another: nothing moves.
func TestAttackFetchWithLockHeldMovesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	refBefore, recBefore := f.rgit.head(2), f.headOf(t, c.ID)
	f.push(addedFile("b.go", 2))
	unlock, err := f.lock.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, ferr := f.sync.FetchTheirs(ctx, pubUser, string(c.ID), nil)
	unlock()
	if ferr == nil {
		t.Error("F went on with the lock held by another")
	}
	if f.rgit.head(2) != refBefore || f.headOf(t, c.ID) != recBefore {
		t.Errorf("moved: ref %s record %s", f.rgit.head(2), f.headOf(t, c.ID))
	}
}

// Closing and following at once: whichever wins, the lock is free after and an open change
// has its ref and record on the same commit.
func TestAttackCloseRacesFollow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		f := newOthersFix(t)
		c := f.startC(t)
		f.push(addedFile("b.go", 2))
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true})
		}()
		go func() {
			defer wg.Done()
			_ = f.review.Close(ctx, pubUser, string(c.ID))
		}()
		wg.Wait()
		f.lockFree(t, "after the race")
		cur, err := f.query.Summary(ctx, pubUser, string(c.ID))
		if err != nil {
			t.Fatal(err)
		}
		if cur.State == "open" && f.rgit.refsOf(2) && f.rgit.head(2) != cur.HeadOID {
			t.Fatalf("round %d: open change at %s, ref at %s", i, cur.HeadOID, f.rgit.head(2))
		}
	}
}
