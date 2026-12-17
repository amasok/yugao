package app

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// waitStore is a store with one change whose turn is the user's.
type waitStore struct{ Store }

type waitTx struct {
	ReadTx
}

func (waitStore) View(_ context.Context, fn func(ReadTx) error) error { return fn(waitTx{}) }
func (waitTx) LiveTheirs(int) (review.Change, bool, error) {
	return review.Change{ID: "c1", State: review.StateOpen, Turn: review.TurnUser}, true, nil
}
func (waitTx) Requests(review.ChangeID) ([]review.Request, error) { return nil, nil }
func (waitTx) Change(review.ChangeID) (review.Change, error) {
	return review.Change{ID: "c1", State: review.StateOpen, Turn: review.TurnUser}, nil
}

// A Query that was not made by New (waitPoll 0 or negative) still waits, at the default
// pace, instead of a ticker panicking.
func TestQueryWaitUnsetPollDoesNotPanic(t *testing.T) {
	t.Parallel()
	for _, poll := range []time.Duration{0, -time.Second} {
		q := &Query{deps: deps{store: waitStore{}}, waitPoll: poll}
		res, err := q.Wait(context.Background(), actor.AgentCLI, "pr:5", MinWait, WaitOptions{})
		if err != nil || res.Status != readmodel.WaitTimeout {
			t.Errorf("poll %v: %+v, %v", poll, res, err)
		}
	}
}

func TestNewSetsTheWaitPoll(t *testing.T) {
	t.Parallel()
	_, q := New(nil, nil, nil, NoLinkKey{})
	if q.waitPoll != time.Second {
		t.Errorf("waitPoll = %v", q.waitPoll)
	}
}

// PlannedReads that is nil, zero or negative waits the default.
func TestPlannedReadsRepoWaitDefaults(t *testing.T) {
	t.Parallel()
	var nilReads *PlannedReads
	for name, r := range map[string]*PlannedReads{
		"nil": nilReads, "zero": {}, "negative": {wait: -time.Second},
	} {
		if got := r.repoWait(); got != plannedRepoWait {
			t.Errorf("%s: %v, want %v", name, got, plannedRepoWait)
		}
	}
	if got := (&PlannedReads{wait: time.Millisecond}).repoWait(); got != time.Millisecond {
		t.Errorf("set: %v", got)
	}
}
