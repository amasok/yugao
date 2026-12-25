package wire

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
)

// The merge of a GitHub stack pushed at its edges: processes at once, a process that ended
// between the asking and what it wrote, a sync that comes first.

// Several yugao send and follow at once: GitHub is asked once, and each layer is closed
// once.
func TestStackMergeAttackAtOnce(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	var all []*Services
	for range 3 {
		s := f.open(t)
		s.Publish.WithPauseForTests(func(ctx context.Context, _ time.Duration) error { return ctx.Err() })
		all = append(all, s)
	}
	at := func(run func(p *app.Publish) error) {
		var wg sync.WaitGroup
		for _, s := range all {
			wg.Go(func() {
				if err := run(s.Publish); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	send := func(p *app.Publish) error { _, err := p.Send(ctx); return err }
	at(send)
	if n := len(f.hub.Asks()); n != 1 {
		t.Fatalf("asked %d times", n)
	}
	f.wantOp(t, "waiting", "")
	f.hub.Finish()
	at(func(p *app.Publish) error { _, err := p.FollowMerges(ctx); return err })
	at(send)
	if got := f.layerStates(t); got != twoIn || len(f.hub.Asks()) != 1 {
		t.Errorf("changes = %s, asked %d times", got, len(f.hub.Asks()))
	}
	f.wantOp(t, "done", "")
}

// The process ended after GitHub took the asking and before its id was written: the row is
// left sending, and the next send takes the same request over.
func TestStackMergeAttackDiedBeforeTheID(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	f.rewrite(t, `UPDATE outbox SET state = 'sending', request_ref = NULL WHERE state = 'waiting'`)
	f.send(t)
	f.wantOp(t, "waiting", "")
	asks := f.hub.Asks()
	if len(asks) != 2 || asks[1].Existing == "" || asks[1].Existing != asks[0].AcceptedUUID {
		t.Fatalf("asks = %+v", asks)
	}
	f.hub.Finish()
	f.send(t)
	if got := f.layerStates(t); got != twoIn {
		t.Errorf("changes = %s", got)
	}
}

// A sync closes the merged changes before the merge is looked at: it still ends done.
func TestStackMergeAttackSyncedFirst(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	f.hub.Finish()
	for _, id := range f.ids[:2] {
		if _, err := f.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	res := f.send(t)
	if len(res.Waiting) != 0 || res.Stopped != "" {
		t.Errorf("%+v", res)
	}
	if got := f.layerStates(t); got != twoIn {
		t.Errorf("changes = %s", got)
	}
	f.wantOp(t, "done", "")
}
