package app

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// DataVersioner is a Store that says cheaply whether anyone wrote (SQLite's data_version):
// Wait reads the change again only when it changed.
type DataVersioner interface {
	DataVersion(ctx context.Context) (int64, error)
}

// The bounds of Wait's timeout (wait_for_review's timeout_sec).
const (
	MinWait     = time.Second
	MaxWait     = 1800 * time.Second
	DefaultWait = 300 * time.Second
)

var (
	errWaitRange     = i18n.Errorf(tWaitRange)
	tWaitRequestNext = i18n.New("ユーザーが agent に頼みました。wait_for_request で読み、take_request で受け取ってください",
		"the user asked the agents something: read it with wait_for_request and take it with take_request")
)

// WaitOptions change Wait.
type WaitOptions struct {
	// AfterPublish: on a published change whose turn is the user's, wait for the agent's
	// turn too, instead of answering published at once (design.md 7.1).
	AfterPublish bool
}

// Wait waits, at most timeout, until it is the agent's turn on the change changeRef names
// (spec agent-interface: 自分の番を待つ). It returns your_turn with the round and the open
// and addressed threads viewer may read, timeout when no one handed it over, and
// published (the user's turn on a published change, unless opt.AfterPublish) or closed.
// It holds no transaction while it waits, starts no goroutine, and stops when ctx is done.
func (q *Query) Wait(ctx context.Context, viewer actor.Actor, changeRef string, timeout time.Duration, opt WaitOptions) (out readmodel.WaitResult, err error) {
	if timeout < MinWait || timeout > MaxWait {
		return readmodel.WaitResult{}, inputErr("timeout_sec", errWaitRange)
	}
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.WaitResult{}, err
	}
	end := q.watchStart(ctx, viewer, WatchViaReview, "", id, timeout)
	defer func() {
		// (published and closed tell it nothing to answer)
		end(err != nil || out.Status != readmodel.WaitYourTurn && out.Status != readmodel.WaitRequest)
	}()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	poll := q.waitPoll
	if poll <= 0 {
		poll = time.Second
	}
	tick := time.NewTicker(poll)
	defer tick.Stop()
	dv, _ := q.store.(DataVersioner)
	var last int64
	seen := false
	known := &queuedSeen{ids: map[string]bool{}}
	for {
		look := true
		if dv != nil {
			if v, err := dv.DataVersion(ctx); err == nil {
				look = !seen || v != last
				last, seen = v, true
			}
		}
		if look {
			res, done, err := q.waitLook(ctx, viewer, id, opt, known)
			if err != nil || done {
				return res, err
			}
		}
		select {
		case <-ctx.Done():
			return readmodel.WaitResult{}, ctx.Err()
		case <-deadline.C:
			// Read once more, so that a hand-off in the last second is not missed.
			res, done, err := q.waitLook(ctx, viewer, id, opt, known)
			if err != nil || done {
				return res, err
			}
			res.Status = readmodel.WaitTimeout
			return res, nil
		case <-tick.C:
		}
	}
}

// queuedSeen are the requests queued that a wait has seen since it began.
type queuedSeen struct {
	ids     map[string]bool
	started bool
}

// waitLook reads the change once: done when Wait has its answer.
func (q *Query) waitLook(ctx context.Context, viewer actor.Actor, id review.ChangeID, opt WaitOptions, known *queuedSeen) (readmodel.WaitResult, bool, error) {
	// Threads is an empty list, not null, with every status (#42): a timeout, published or
	// closed result has no threads to read.
	res := readmodel.WaitResult{Threads: []readmodel.Thread{}}
	var done bool
	var links map[review.ThreadID][]review.FixLink
	err := q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		res.NextAction = readmodel.NextActionOf(readmodel.FromChange(c, "", readmodel.ThreadCounts{}))
		res.External = c.IsTheirs()
		res.ChangeState, res.Turn, res.ClosedBy = string(c.State), string(c.Turn), c.ClosedBy
		queued, err := queuedRequests(tx, id)
		if err != nil {
			return err
		}
		res.Requests = len(queued)
		// A request queued since the wait began ends it (those queued before do not, or a
		// wait would end at once forever).
		fresh := false
		for _, r := range queued {
			if known.started && !known.ids[r] {
				fresh = true
			}
			known.ids[r] = true
		}
		known.started = true
		switch {
		case c.State == review.StatePublished && c.Turn == review.TurnUser && !opt.AfterPublish:
			res.Status, done = readmodel.WaitPublished, true
		case c.State == review.StateClosed:
			res.Status, done = readmodel.WaitClosed, true
		case c.Turn == review.TurnAgent:
			v, err := loadView(tx, c)
			if err != nil {
				return err
			}
			links = v.links
			round := c.Round
			res.Status, res.Round, done = readmodel.WaitYourTurn, &round, true
			res.Threads = []readmodel.Thread{}
			for _, th := range v.visible(viewer) {
				if th.State != review.ThreadResolved {
					res.Threads = append(res.Threads, v.thread(th, viewer))
				}
			}
		case fresh:
			res.Status, done = readmodel.WaitRequest, true
			res.NextAction = tWaitRequestNext.In(i18n.Default())
		}
		return nil
	})
	if err == nil && links != nil {
		err = q.withFixes(ctx, res.Threads, links)
	}
	return res, done, err
}
