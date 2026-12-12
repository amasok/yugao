package app

import (
	"context"
	"testing"
	"time"
)

// The tests of the sync's gaps use syncGap and agentSyncGap themselves, so a gap changed
// to 1 second would pass them. These pin the values the design gives (10 and 60 seconds).

func TestSyncGapValuesPinned(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.reviewed()
	if _, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	f.clock.add(8 * time.Second)
	if res, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{}); err != nil || !res.Skipped {
		t.Errorf("the user's sync 8 seconds after = %+v, %v", res, err)
	}

	m := f.mcp(fakeLinks{})
	f.clock.add(time.Minute) // the user's gap is long past; the agent's counts from the last sync
	if res, err := m.SyncPR(ctx, syncMCP, f.change, SyncOptions{}); err != nil || !res.Fresh {
		t.Fatalf("agent sync = %+v, %v", res, err)
	}
	f.clock.add(50 * time.Second)
	res, err := f.mcp(fakeLinks{}).SyncPR(ctx, syncMCP, f.change, SyncOptions{})
	if err != nil || res.Fresh || res.RetryAfterSec < 9 || res.RetryAfterSec > 10 {
		t.Errorf("the agent's sync 50 seconds after = %+v, %v", res, err)
	}
}
