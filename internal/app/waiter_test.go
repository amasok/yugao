package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// WaitMessages is WaitThreadMessages of the whole conversation, as the entry points ask for
// it when no thread is given.
func (q *Query) WaitMessages(ctx context.Context, viewer actor.Actor, changeRef, after string, timeout time.Duration) (readmodel.Messages, error) {
	return q.WaitThreadMessages(ctx, viewer, changeRef, "", after, timeout)
}

// waiter is a wait of a Query (Wait, WaitMessages, WaitRequests) that runs in a goroutine
// and tells when it looked at the store, so that a test need not guess with time (ADR 0123).
type waiter[T any] struct {
	looks *atomic.Int64
	ended chan struct{}
	res   T // the answer, once it ended (end)
	err   error
}

// lookStore is a Query's store that says its version, as wire's does (DataVersioner), and
// counts how often it was asked: a wait asks once before each of its looks.
type lookStore struct {
	Store
	st    *store.Store
	looks *atomic.Int64
}

func (s lookStore) DataVersion(ctx context.Context) (int64, error) {
	s.looks.Add(1)
	return s.st.DataVersion(ctx)
}

// startWait runs wait on a copy of q (whose store is on st) and returns once it looked at
// the store for the first time, or ended.
func startWait[T any](t *testing.T, q *Query, st *store.Store, wait func(q *Query) (T, error)) *waiter[T] {
	t.Helper()
	w := &waiter[T]{looks: &atomic.Int64{}, ended: make(chan struct{})}
	own := *q
	own.store, own.waitPoll = lookStore{q.store, st, w.looks}, 10*time.Millisecond
	go func() {
		defer close(w.ended)
		w.res, w.err = wait(&own)
	}()
	w.looked(t)
	return w
}

// looked returns once the wait has looked at the store as it is now, and gone on waiting;
// or once it ended. The next question of the version is after what is written now, and its
// look is over when the one after it comes.
func (w *waiter[T]) looked(t *testing.T) {
	t.Helper()
	from := w.looks.Load()
	await.Until(t, "a look of the wait at the store", func() bool { return w.looks.Load() >= from+2 || !w.running() })
}

// running is whether the wait has not ended.
func (w *waiter[T]) running() bool {
	select {
	case <-w.ended:
		return false
	default:
		return true
	}
}

// end returns w once the wait has ended: res and err are its answer.
func (w *waiter[T]) end(t *testing.T) *waiter[T] {
	t.Helper()
	await.Closed(t, "the end of the wait", w.ended)
	return w
}
