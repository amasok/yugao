package app

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// LookTolerant is lock for the use cases that take the send lock for something else than a
// send (a fast-forward, the refs of another person's pull request): held by another while a
// merge waits for GitHub, it may be only a look at that merge (FollowMerges), over soon, so
// it is tried a few times (busyTries, busyPause) before it is given up as busy. With no
// merge waiting it is lock.
func LookTolerant(store Store, lock SendLock) SendLock {
	return lookTolerant{store: store, lock: lock, pause: sleepCtx}
}

type lookTolerant struct {
	store Store
	lock  SendLock
	pause func(ctx context.Context, d time.Duration) error
}

func (l lookTolerant) LockSend(ctx context.Context) (func(), error) {
	for try := 1; ; try++ {
		unlock, err := l.lock.LockSend(ctx)
		if !errors.Is(err, ErrSendBusy) || try == busyTries {
			return unlock, err
		}
		waiting := false
		if rerr := l.store.View(ctx, func(tx ReadTx) error {
			ops, err := tx.OpsInState(outbox.Waiting)
			waiting = len(ops) > 0
			return err
		}); rerr != nil || !waiting {
			return nil, err
		}
		if err := l.pause(ctx, busyPause); err != nil {
			return nil, err
		}
	}
}
