package app

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// countSource counts the calls a follow makes while nothing happens.
type countSource struct {
	memSource
	reads, versions *atomic.Int64
}

func (c countSource) ReadEvents(ctx context.Context, limit int, from func(EventMeta) int64) (EventBatch, error) {
	c.reads.Add(1)
	return c.memSource.ReadEvents(ctx, limit, from)
}

func (c countSource) DataVersion(ctx context.Context) (int64, error) {
	c.versions.Add(1)
	return c.memSource.DataVersion(ctx)
}

type countStores struct {
	m               *memEvents
	reads, versions *atomic.Int64
	loads           atomic.Int64
	broken          bool
}

func (s *countStores) Load(context.Context) (EventStoreSet, error) {
	s.loads.Add(1)
	return EventStoreSet{Whole: true, Entries: []EventEntry{{Scope: "acme/api", Open: func(context.Context) (EventSource, error) {
		if s.broken {
			return nil, &StoreStateError{Status: "newer"}
		}
		return countSource{memSource{s.m}, s.reads, s.versions}, nil
	}}}}, nil
}

// A follow with nothing to read does not spin: at most about one look a second, also when
// the store cannot be read (it is opened again each look, not in a loop) and when its rows
// do not read as events.
func TestEventsAttackIdleFollowDoesNotSpin(t *testing.T) {
	t.Parallel()
	for _, c := range []string{"quiet", "unreadable", "only unreadable rows"} {
		t.Run(c, func(t *testing.T) {
			m := &memEvents{epoch: "0123456789ab"}
			st := &countStores{m: m, reads: new(atomic.Int64), versions: new(atomic.Int64)}
			switch c {
			case "unreadable":
				st.broken = true
			case "only unreadable rows":
				m.broken = errors.New("rows") // reads fail: a store that cannot be read at all
			}
			ev := NewEvents(st, evClock{})
			f, err := ev.Follow("", 500)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Stop()
			ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
			defer cancel()
			pages := 0
			for {
				if _, err := f.Next(ctx); err != nil {
					break
				}
				pages++
				if pages > 20 {
					t.Fatalf("%d pages in under 3 seconds: a busy loop", pages)
				}
			}
			if n := st.reads.Load() + st.versions.Load(); n > 12 {
				t.Errorf("%d reads and version looks in 2.5 seconds", n)
			}
			if n := st.loads.Load(); n > 2 {
				t.Errorf("the registration was read %d times in 2.5 seconds", n)
			}
		})
	}
}

// Wait ends at its timeout and does not return early or wait longer.
func TestEventsAttackWaitTimeoutIsTheTimeout(t *testing.T) {
	t.Parallel()
	m := &memEvents{epoch: "0123456789ab"}
	m.add(evT0, review.EventApprovalQueued)
	st := &memStores{}
	st.set("acme/api", m)
	ev := NewEvents(st, evClock{})
	p0, _ := ev.Read(context.Background(), "", 10)
	start := time.Now()
	p, err := ev.Wait(context.Background(), p0.Cursor, 10, 1200*time.Millisecond)
	d := time.Since(start)
	if err != nil || len(p.Lines) != 0 || p.Cursor != p0.Cursor || d < time.Second || d > 2500*time.Millisecond {
		t.Fatalf("wait: %v %v %q after %v", err, p.Lines, p.Cursor, d)
	}
	// A canceled context is the context's error, not an empty page.
	c, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ev.Wait(c, p0.Cursor, 10, 5*time.Second); err == nil {
		t.Error("a canceled wait gave a page")
	}
	// Bounds: 600 is taken, -1 and 601 are not.
	if _, err := ev.Wait(context.Background(), p0.Cursor, 10, -time.Second); err == nil {
		t.Error("wait -1 taken")
	}
	if _, err := ev.Read(context.Background(), p0.Cursor, MaxEventLimit+1); err == nil {
		t.Error("limit 10001 taken")
	}
	if _, err := ev.Read(context.Background(), p0.Cursor, MaxEventLimit); err != nil {
		t.Errorf("limit 10000: %v", err)
	}
}
