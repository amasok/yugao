package wire

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// Waiting for the merge of a GitHub stack (app.Publish.FollowMerges,
// openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.3): the looks, when it ends, and that
// other changes are sent meanwhile. No test waits by the clock.

// waits are the pauses f's use cases ask for; at runs what the test does in the nth.
func (f *stackFixture) waits(at func(n int)) *[]time.Duration {
	var ds []time.Duration
	f.s.Publish.WithPauseForTests(func(ctx context.Context, d time.Duration) error {
		ds = append(ds, d)
		if at != nil {
			at(len(ds))
		}
		return ctx.Err()
	})
	return &ds
}

func (f *stackFixture) follow(t *testing.T) readmodel.SendResult {
	t.Helper()
	res, err := f.s.Publish.FollowMerges(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestFollowMergesUntilDone(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	ds := f.waits(func(n int) {
		if n == 3 {
			f.hub.Finish()
		}
	})
	res := f.follow(t)
	if !slices.Equal(res.Merged, f.ids[:2]) || len(res.Made) != 2 || len(res.Waiting) != 0 || len(f.hub.Asks()) != 1 {
		t.Errorf("%+v, asked %d times", res, len(f.hub.Asks()))
	}
	if want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}; !slices.Equal(*ds, want) {
		t.Errorf("waited %v, want %v", *ds, want)
	}
	if got := f.layerStates(t); got != twoIn {
		t.Errorf("changes = %s", got)
	}
}

func TestFollowMergesFailed(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	f.waits(func(int) { f.hub.FailMerge("a check failed") })
	if res := f.follow(t); res.Stopped == "" || len(res.Merged) != 0 || len(res.Waiting) != 0 {
		t.Errorf("%+v", res)
	}
	if got := f.layerStates(t); got != noneIn {
		t.Errorf("changes = %s", got)
	}
}

// After two minutes it gives up looking, and says what still waits; so does a cancelled
// one, at once.
func TestFollowMergesGivesUp(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	ds := f.waits(nil)
	res := f.follow(t)
	var sum time.Duration
	for _, d := range *ds {
		sum += d
		if d > 10*time.Second {
			t.Errorf("a wait of %v", d)
		}
	}
	if !slices.Equal(res.Waiting, f.ids[:2]) || sum < 2*time.Minute || sum > 130*time.Second {
		t.Errorf("%+v after %v", res, sum)
	}
	f.wantOp(t, "waiting", "")
	looks := f.hub.Gets()
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.s.Publish.FollowMerges(stopped); err == nil || f.hub.Gets() != looks {
		t.Errorf("a cancelled one looked: %v, %d looks", err, f.hub.Gets()-looks)
	}
}

// The send lock is not held between the looks: another change is approved and sent then.
func TestFollowMergesLetsOthersSend(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	f.repo.Git("checkout", "-q", "-b", "feat/w", "main")
	f.repo.Write("w.txt", "a\n")
	f.repo.Commit("add w")
	f.repo.Git("checkout", "-q", "main")
	c, err := f.s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/w", Title: "別の変更"})
	if err != nil {
		t.Fatal(err)
	}
	other := f.open(t)
	f.waits(func(n int) {
		if n != 2 {
			if n == 3 {
				f.hub.Finish()
			}
			return
		}
		pv, err := other.Publish.Prepare(ctx, user, string(c.ID), false)
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := other.Publish.Approve(ctx, user, approveInput(pv)); err != nil {
			t.Error(err)
			return
		}
		if res, err := other.Publish.Send(ctx); err != nil || res.Busy || res.PRNumber == 0 || len(res.Waiting) != 2 {
			t.Errorf("the other change: %+v, %v", res, err)
		}
	})
	if res := f.follow(t); !slices.Equal(res.Merged, f.ids[:2]) {
		t.Errorf("%+v", res)
	}
}

// A send that comes while a look has the lock is tried again, not given up as busy.
func TestSendWaitsForALook(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	f.waits(nil)
	looking, release, followed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	f.hub.OnGet(func(int) {
		once.Do(func() {
			close(looking)
			<-release
		})
	})
	free := sync.OnceFunc(func() { close(release) })
	defer free() // (a test that stops early leaves no look behind)
	other := f.open(t)
	tries := 0
	other.Publish.WithPauseForTests(func(context.Context, time.Duration) error {
		if tries++; tries == 2 {
			f.hub.Finish()
			free()
			<-followed
		}
		return nil
	})
	go func() {
		defer close(followed)
		if _, err := f.s.Publish.FollowMerges(ctx); err != nil {
			t.Error(err)
		}
	}()
	await.Closed(t, "the look", looking)
	res, err := other.Publish.Send(ctx)
	if err != nil || res.Busy || tries != 2 {
		t.Errorf("%+v, %v after %d tries", res, err, tries)
	}
	if got := f.layerStates(t); got != twoIn {
		t.Errorf("changes = %s", got)
	}
}
