package app

import (
	"context"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The events read with a cursor (#197, openspec/changes/archive/2026-12-17-external-tools design.md 3.3),
// on stores made in memory.

// memEvents is one store's events.
type memEvents struct {
	mu     sync.Mutex
	epoch  string
	events []review.Event // in the order of seq
	max    int64
	dv     int64
	broken error // ReadEvents fails with it
}

func (m *memEvents) add(at time.Time, kind review.EventKind) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.max++
	e := review.Event{Seq: m.max, At: at, Kind: kind, ChangeID: "c_x", By: review.EventByUser}
	switch kind {
	case review.EventThreadHanded:
		e.Count = 2
	default:
		e.Approval = review.EventPublishPR
	}
	m.events = append(m.events, e)
	m.dv++
}

// drop deletes the events up to seq.
func (m *memEvents) drop(seq int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var kept []review.Event
	for _, e := range m.events {
		if e.Seq > seq {
			kept = append(kept, e)
		}
	}
	m.events = kept
	m.dv++
}

// remake is the store made again: another epoch, no events.
func (m *memEvents) remake(epoch string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.epoch, m.events, m.max = epoch, nil, 0
	m.dv++
}

type memSource struct{ m *memEvents }

func (s memSource) ReadEvents(_ context.Context, limit int, from func(EventMeta) int64) (EventBatch, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if s.m.broken != nil {
		return EventBatch{}, s.m.broken
	}
	meta := EventMeta{Epoch: s.m.epoch, Max: s.m.max}
	if len(s.m.events) > 0 {
		meta.Oldest = s.m.events[0].Seq
	}
	after := from(meta)
	out := EventBatch{EventMeta: meta, Last: after}
	for _, e := range s.m.events {
		if e.Seq <= after {
			continue
		}
		if len(out.Events) == limit {
			out.More = true
			break
		}
		out.Events = append(out.Events, e)
		out.Last = e.Seq
	}
	return out, nil
}
func (s memSource) DataVersion(context.Context) (int64, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	return s.m.dv, nil
}
func (memSource) Replaced() bool { return false }
func (memSource) Close() error   { return nil }

// memStores are the stores in range, by owner/name.
type memStores struct {
	mu     sync.Mutex
	stores map[string]*memEvents
	order  []string
}

func (s *memStores) set(scope string, m *memEvents) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stores == nil {
		s.stores = map[string]*memEvents{}
	}
	if _, ok := s.stores[scope]; !ok {
		s.order = append(s.order, scope)
	}
	s.stores[scope] = m
}

func (s *memStores) Load(context.Context) (EventStoreSet, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := EventStoreSet{Whole: true}
	for _, sc := range s.order {
		m := s.stores[sc]
		out.Entries = append(out.Entries, EventEntry{Scope: sc, Open: func(context.Context) (EventSource, error) {
			return memSource{m}, nil
		}})
	}
	return out, nil
}

var evT0 = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

// evClock is the clock of the readings (the computer's: a follow reads the registration
// again every 10 seconds of it).
type evClock struct{}

func (evClock) Now() time.Time { return time.Now() }

func evKinds(p EventPage) []string {
	var out []string
	for _, l := range p.Lines {
		out = append(out, l.Repo+":"+l.Kind)
	}
	return out
}

func TestEventsFirstReadIsTheCursorOnly(t *testing.T) {
	t.Parallel()
	api := &memEvents{epoch: "0123456789ab"}
	for range 50 {
		api.add(evT0, review.EventApprovalQueued)
	}
	st := &memStores{}
	st.set("acme/api", api)
	ev := NewEvents(st, evClock{})
	p, err := ev.Read(context.Background(), "", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Lines) != 0 || p.More {
		t.Fatalf("first read: %v more %v", evKinds(p), p.More)
	}
	c, err := readmodel.ParseCursor(p.Cursor)
	if err != nil || c[readmodel.EventKey("acme/api")].Seq != 50 {
		t.Fatalf("cursor %q %v", p.Cursor, err)
	}
}

func TestEventsSameSecondAndTwoStores(t *testing.T) {
	t.Parallel()
	api := &memEvents{epoch: "0123456789ab"}
	web := &memEvents{epoch: "ba9876543210"}
	st := &memStores{}
	st.set("acme/api", api)
	st.set("acme/web", web)
	ev := NewEvents(st, evClock{})
	ctx := context.Background()
	p0, _ := ev.Read(ctx, "", 200)
	api.add(evT0, review.EventApprovalSent)
	p1, err := ev.Read(ctx, p0.Cursor, 200)
	if err != nil || len(p1.Lines) != 1 {
		t.Fatalf("one: %v %v", evKinds(p1), err)
	}
	api.add(evT0, review.EventApprovalSent) // the same second
	web.add(evT0.Add(-time.Second), review.EventThreadHanded)
	p2, err := ev.Read(ctx, p1.Lines[0].Cursor, 200)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(evKinds(p2), ","); got != "acme/web:thread_handed,acme/api:approval_sent" {
		t.Fatalf("got %s", got)
	}
	p3, _ := ev.Read(ctx, p2.Lines[len(p2.Lines)-1].Cursor, 200)
	if len(p3.Lines) != 0 {
		t.Errorf("read again: %v", evKinds(p3))
	}
}

func TestEventsClockBackKeepsSeqOrder(t *testing.T) {
	t.Parallel()
	api := &memEvents{epoch: "0123456789ab"}
	st := &memStores{}
	st.set("acme/api", api)
	ev := NewEvents(st, evClock{})
	ctx := context.Background()
	p0, _ := ev.Read(ctx, "", 1)
	api.add(evT0, review.EventApprovalQueued)                   // seq 1
	api.add(evT0.Add(-time.Hour), review.EventApprovalRejected) // seq 2, earlier at
	p1, err := ev.Read(ctx, p0.Cursor, 1)
	if err != nil || len(p1.Lines) != 1 || p1.Lines[0].Kind != "approval_queued" || !p1.More {
		t.Fatalf("limit 1: %v more %v %v", evKinds(p1), p1.More, err)
	}
	p2, _ := ev.Read(ctx, p1.Cursor, 1)
	if len(p2.Lines) != 1 || p2.Lines[0].Kind != "approval_rejected" {
		t.Fatalf("next: %v", evKinds(p2))
	}
}

func TestEventsGaps(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		after func(m *memEvents)
		want  string
	}{
		{"made again", func(m *memEvents) {
			m.remake("ffffffffffff")
			m.add(evT0, review.EventApprovalQueued)
			m.add(evT0, review.EventApprovalQueued)
		}, "acme/api:gap,acme/api:approval_queued,acme/api:approval_queued"},
		{"deleted between", func(m *memEvents) {
			for range 5 {
				m.add(evT0, review.EventApprovalQueued)
			}
			m.drop(m.max - 1)
		}, "acme/api:gap,acme/api:approval_queued"},
		{"restored from a copy", func(m *memEvents) {
			m.mu.Lock()
			m.max, m.events = 0, nil
			m.mu.Unlock()
		}, "acme/api:gap"},
	} {
		t.Run(c.name, func(t *testing.T) {
			api := &memEvents{epoch: "0123456789ab"}
			api.add(evT0, review.EventApprovalQueued)
			st := &memStores{}
			st.set("acme/api", api)
			ev := NewEvents(st, evClock{})
			p0, _ := ev.Read(ctx, "", 200)
			c.after(api)
			p, err := ev.Read(ctx, p0.Cursor, 200)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(evKinds(p), ","); got != c.want {
				t.Fatalf("got %s, want %s", got, c.want)
			}
			if p.Lines[0].Cursor == "" || p.Lines[0].Cursor == p0.Cursor {
				t.Errorf("gap's cursor %q", p.Lines[0].Cursor)
			}
			again, _ := ev.Read(ctx, p.Cursor, 200)
			if len(again.Lines) != 0 {
				t.Errorf("again: %v", evKinds(again))
			}
		})
	}
}

func TestEventsStoreRegisteredLater(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api := &memEvents{epoch: "0123456789ab"}
	st := &memStores{}
	st.set("acme/api", api)
	ev := NewEvents(st, evClock{})
	p0, _ := ev.Read(ctx, "", 200)
	web := &memEvents{epoch: "ba9876543210"}
	web.add(evT0, review.EventApprovalQueued) // its past: not read
	st.set("acme/web", web)
	p1, _ := ev.Read(ctx, p0.Cursor, 200)
	if len(p1.Lines) != 0 || p1.Cursor == p0.Cursor {
		t.Fatalf("registered later: %v cursor moved %v", evKinds(p1), p1.Cursor != p0.Cursor)
	}
	web.add(evT0, review.EventThreadHanded)
	p2, _ := ev.Read(ctx, p1.Cursor, 200)
	if got := strings.Join(evKinds(p2), ","); got != "acme/web:thread_handed" {
		t.Fatalf("got %s", got)
	}
}

func TestEventsUnreadableCarriesItsPosition(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api := &memEvents{epoch: "0123456789ab"}
	api.add(evT0, review.EventApprovalQueued)
	st := &memStores{}
	st.set("acme/api", api)
	ev := NewEvents(st, evClock{})
	p0, _ := ev.Read(ctx, "", 200)
	api.broken = &StoreStateError{Status: "newer", Reason: termsafe.TextOf("newer")}
	p1, err := ev.Read(ctx, p0.Cursor, 200)
	if err != nil || p1.Cursor != p0.Cursor || len(p1.Notes) != 1 {
		t.Fatalf("unreadable: cursor kept %v notes %v %v", p1.Cursor == p0.Cursor, p1.Notes, err)
	}
	api.broken = nil
	api.add(evT0, review.EventApprovalSent)
	p2, _ := ev.Read(ctx, p1.Cursor, 200)
	if got := strings.Join(evKinds(p2), ","); got != "acme/api:approval_sent" {
		t.Fatalf("got %s", got)
	}
}

func TestEventsRefuseInput(t *testing.T) {
	t.Parallel()
	ev := NewEvents(&memStores{}, evClock{})
	ctx := context.Background()
	for _, since := range []string{"../x", "e1_/", strings.Repeat("e", 9000)} {
		if _, err := ev.Read(ctx, since, 10); err == nil {
			t.Errorf("since %.20q taken", since)
		}
	}
	if _, err := ev.Read(ctx, "", 0); err == nil {
		t.Error("limit 0 taken")
	}
	if _, err := ev.Wait(ctx, "", 10, 601*time.Second); err == nil {
		t.Error("wait 601 taken")
	}
}

func TestEventsWaitAndFollow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api := &memEvents{epoch: "0123456789ab"}
	st := &memStores{}
	st.set("acme/api", api)
	ev := NewEvents(st, evClock{})
	ev.poll = 10 * time.Millisecond
	var p EventPage
	var err error
	synctest.Test(t, func(t *testing.T) {
		done := make(chan struct{})
		go func() { defer close(done); p, err = ev.Wait(ctx, "", 10, 5*time.Second) }()
		synctest.Sleep(5 * ev.poll) // it has looked, and waits
		api.add(evT0, review.EventApprovalQueued)
		<-done
	})
	if err != nil || len(p.Lines) != 1 {
		t.Fatalf("wait: %v %v", evKinds(p), err)
	}
	// A follow sees the store made again.
	f, err := ev.Follow(p.Cursor, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Stop()
	if _, err := f.Next(ctx); err != nil {
		t.Fatal(err)
	}
	api.remake("ffffffffffff")
	api.add(evT0, review.EventThreadHanded)
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	p2, err := f.Next(wctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(evKinds(p2), ","); got != "acme/api:gap,acme/api:thread_handed" {
		t.Fatalf("follow: %s", got)
	}
	// Nothing comes: the wait ends with the position and no line.
	empty, err := ev.Wait(ctx, p2.Cursor, 10, time.Second)
	if err != nil || len(empty.Lines) != 0 || empty.Cursor != p2.Cursor {
		t.Fatalf("timeout: %v %q %v", evKinds(empty), empty.Cursor, err)
	}
}
