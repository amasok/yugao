package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The ends of the three waits that give the agent nothing are idle: a change published or
// closed, and a wait stopped (#260).
func TestAttackWatchIdleEnds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	watchScope(t, f)
	log := &memWatchLog{}
	f.query.WithWatch(log, "")
	idle := func(name string) {
		t.Helper()
		ms := log.got()
		if len(ms) < 2 {
			t.Fatalf("%s: marks = %+v", name, ms)
		}
		if e := ms[len(ms)-1]; e.Ended.IsZero() || !e.Idle {
			t.Errorf("%s: the end is %+v, want idle", name, e)
		}
	}
	for _, state := range []string{"published", "closed"} {
		f.exec(t, `UPDATE changes SET state = '`+state+`', turn = 'user'`)
		got, err := f.query.Wait(ctx, pubMCP, f.change, MinWait, WaitOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != readmodel.WaitPublished && got.Status != readmodel.WaitClosed {
			t.Fatalf("%s: status %q", state, got.Status)
		}
		idle(state)
	}
	f.exec(t, `UPDATE changes SET state = 'open', turn = 'user'`)
	for name, wait := range map[string]func(context.Context) error{
		"review stopped": func(c context.Context) error {
			_, err := f.query.Wait(c, pubMCP, f.change, MinWait, WaitOptions{})
			return err
		},
		"requests stopped": func(c context.Context) error {
			_, err := f.query.WaitRequests(c, pubMCP, RequestFilter{Change: f.change}, MinWait)
			return err
		},
	} {
		stop, cancel := context.WithCancel(ctx)
		h := &hookLog{onStart: cancel}
		f.query.WithWatch(h, "")
		_ = wait(stop)
		cancel()
		if ms := h.got(); len(ms) != 2 || !ms[1].Idle {
			t.Errorf("%s: %+v", name, ms)
		}
	}
}
