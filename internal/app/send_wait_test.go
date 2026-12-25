package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// waitingStore answers only whether a merge waits for GitHub.
type waitingStore struct {
	Store
	ops []outbox.Op
}

type waitingTx struct {
	ReadTx
	ops []outbox.Op
}

func (s waitingStore) View(_ context.Context, fn func(ReadTx) error) error {
	return fn(waitingTx{ops: s.ops})
}

func (t waitingTx) OpsInState(...outbox.State) ([]outbox.Op, error) { return t.ops, nil }

// Held by a look at a merge the lock is tried again, a few times; held with none waiting it
// is busy at once.
func TestLookTolerant(t *testing.T) {
	t.Parallel()
	merge := []outbox.Op{{ID: "op_1", State: outbox.Waiting}}
	for name, tt := range map[string]struct {
		ops    []outbox.Op
		freeAt int // the pause in which the holder lets go (0: never)
		stop   bool
		pauses int
		want   error
	}{
		"let go in time":  {ops: merge, freeAt: 2, pauses: 2},
		"never let go":    {ops: merge, pauses: busyTries - 1, want: ErrSendBusy},
		"no merge waits":  {want: ErrSendBusy},
		"the run stopped": {ops: merge, stop: true, pauses: 1, want: context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lock := &fakeLock{}
			free, err := lock.LockSend(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			l := lookTolerant{store: waitingStore{ops: tt.ops}, lock: lock, pause: func(context.Context, time.Duration) error {
				if n++; n == tt.freeAt {
					free()
				}
				if tt.stop {
					return context.Canceled
				}
				return nil
			}}
			unlock, err := l.LockSend(t.Context())
			if !errors.Is(err, tt.want) || n != tt.pauses || (unlock != nil) != (tt.want == nil) {
				t.Errorf("%v after %d pauses, want %v after %d", err, n, tt.want, tt.pauses)
			}
		})
	}
}
