package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The record of the agents' waits (openspec/changes/archive/2026-12-22-agent-watch design-status.md 10 章).

// memWatchLog is a WatchLog in memory: skip answers false to the starts, fail fails.
type memWatchLog struct {
	mu    sync.Mutex
	marks []Watch
	ws    []Watch
	skip  bool
	fail  error
}

func (l *memWatchLog) Mark(w Watch) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail != nil {
		return false, l.fail
	}
	if l.skip && w.Ended.IsZero() {
		return false, nil
	}
	l.marks = append(l.marks, w)
	return true, nil
}

func (l *memWatchLog) Watches() []Watch {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Watch(nil), l.ws...)
}

func (l *memWatchLog) got() []Watch {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Watch(nil), l.marks...)
}

// watchScope is the fixture's repository's owner/name, made when it has none.
func watchScope(t *testing.T, f *sendFix) string {
	t.Helper()
	var scope string
	if err := f.query.store.View(context.Background(), func(tx ReadTx) error {
		m, _, err := tx.RepoMeta()
		scope = m.Repo()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if scope == "" {
		f.updateStore(t, func(tx Tx) error { return tx.InitRepoMeta(review.RepoMeta{Owner: "acme", Name: "api"}) })
		scope = "acme/api"
	}
	return scope
}

func TestWaitsMarkTheirStartAndEnd(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	scope := watchScope(t, f)
	log := &memWatchLog{}
	f.query.WithWatch(log, "prj-a")
	id := review.ChangeID(f.change)

	if _, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Lane: "prj-b"}, MinWait); err != nil {
		t.Fatal(err)
	}
	if _, err := f.query.Wait(ctx, pubMCP, f.change, MinWait, WaitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.query.WaitMessages(ctx, pubMCP, f.change, "", MinWait); err != nil {
		t.Fatal(err)
	}
	ms := log.got()
	if len(ms) != 6 {
		t.Fatalf("marks = %+v, want a start and an end of each of the 3 waits", ms)
	}
	want := []struct {
		via    string
		lane   review.Lane
		change review.ChangeID
	}{{WatchViaRequest, "prj-b", ""}, {WatchViaReview, "", id}, {WatchViaMessages, "", id}}
	for i, w := range want {
		start, end := ms[2*i], ms[2*i+1]
		if start.Via != w.via || start.Lane != w.lane || start.Change != w.change || start.Scope != scope ||
			start.Writer != string(pubMCP) || start.ServerLane != "prj-a" || !start.Ended.IsZero() {
			t.Errorf("start %d = %+v", i, start)
		}
		if start.Until.Sub(start.Since) != MinWait {
			t.Errorf("start %d: until - since = %v", i, start.Until.Sub(start.Since))
		}
		if end.Ended.IsZero() || !end.Since.Equal(start.Since) || end.Via != w.via {
			t.Errorf("end %d = %+v", i, end)
		}
	}
}

func TestWaitWatchThinnedOrFailedAnswersTheSame(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	watchScope(t, f)
	f.askReply(t)
	base, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Change: f.change}, MinWait)
	if err != nil {
		t.Fatal(err)
	}
	// A start not written writes no end; a log that fails changes nothing of the answer.
	skip := &memWatchLog{skip: true}
	f.query.WithWatch(skip, "")
	got, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Change: f.change}, MinWait)
	if err != nil || len(got.Requests) != len(base.Requests) || got.Status != base.Status {
		t.Errorf("thinned: %+v %v, want %+v", got, err, base)
	}
	if ms := skip.got(); len(ms) != 0 {
		t.Errorf("an end was written for a start not written: %+v", ms)
	}
	f.query.WithWatch(&memWatchLog{fail: errors.New("disk full")}, "")
	got, err = f.query.WaitRequests(ctx, pubMCP, RequestFilter{Change: f.change}, MinWait)
	if err != nil || len(got.Requests) != len(base.Requests) || got.Status != base.Status {
		t.Errorf("failing log: %+v %v, want %+v", got, err, base)
	}
	// The user's waits (not an agent's) are not written.
	user := &memWatchLog{}
	f.query.WithWatch(user, "")
	if _, err := f.query.WaitMessages(ctx, actor.UserTUI, f.change, "", MinWait); err != nil {
		t.Fatal(err)
	}
	if ms := user.got(); len(ms) != 0 {
		t.Errorf("a user's wait was written: %+v", ms)
	}
}

func TestWatchStateAndCovers(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	w := Watch{Since: now.Add(-time.Minute), Until: now.Add(time.Minute)}
	if s := WatchState(w, now); s != readmodel.WatchStateWatching {
		t.Errorf("waiting: %q", s)
	}
	w.Until = now
	if s := WatchState(w, now); s != "" {
		t.Errorf("past its until: %q", s)
	}
	w.Ended = now.Add(-WatchReplying)
	if s := WatchState(w, now); s != readmodel.WatchStateReplying {
		t.Errorf("ended 2 minutes ago: %q", s)
	}
	w.Ended = now.Add(-WatchReplying - time.Second)
	if s := WatchState(w, now); s != "" {
		t.Errorf("ended long ago: %q", s)
	}
	c, other := review.ChangeID("chg_a"), review.ChangeID("chg_b")
	for _, tc := range []struct {
		w    Watch
		lane review.Lane
		want bool
	}{
		{Watch{}, "", true},                    // the whole repository
		{Watch{}, "prj-a", true},               // the whole repository
		{Watch{Lane: "prj-a"}, "prj-a", true},  // its lane
		{Watch{Lane: "prj-a"}, "prj-b", false}, // another lane
		{Watch{Lane: "prj-a"}, "", false},      // a change with no lane
		{Watch{Change: c}, "prj-b", true},      // the change
		{Watch{Change: other}, "", false},      // another change
		{Watch{Change: other, Lane: "x"}, "x", false},
	} {
		if got := WatchCovers(tc.w, c, tc.lane); got != tc.want {
			t.Errorf("WatchCovers(%+v, lane %q) = %v", tc.w, tc.lane, got)
		}
	}
}

func TestChangeWatchers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	scope := watchScope(t, f)
	f.updateStore(t, func(tx Tx) error { return tx.SetChangeLane(review.ChangeID(f.change), "prj-a") })
	now := f.clock.Now()
	id := review.ChangeID(f.change)
	log := &memWatchLog{ws: []Watch{
		{Scope: scope, Writer: "agent:mcp:lane\x1b[31m", Lane: "prj-a", Since: now.Add(-12 * time.Second), Until: now.Add(time.Minute)},
		{Scope: strings.ToUpper(scope), Writer: "agent:cli", Change: id, Since: now.Add(-time.Minute), Until: now, Ended: now.Add(-time.Minute)},
		{Scope: scope, Writer: "agent:mcp:b", Lane: "prj-b", Since: now, Until: now.Add(time.Minute)},                 // another lane
		{Scope: "other/repo", Writer: "agent:mcp:c", Since: now, Until: now.Add(time.Minute)},                         // another repository
		{Scope: scope, Writer: "agent:mcp:old", Since: now.Add(-50 * time.Minute), Until: now.Add(-40 * time.Minute)}, // gone
	}}
	f.query.WithWatch(log, "")
	got, err := f.query.ChangeWatchers(ctx, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Watchers) != 2 || got.Watchers[0].State != readmodel.WatchStateWatching || got.Watchers[1].State != readmodel.WatchStateReplying {
		t.Fatalf("watchers = %+v", got.Watchers)
	}
	if w := got.Watchers[0].Writer; w != "agent:mcp:lane[31m" {
		t.Errorf("the writer is not cleaned: %q", w)
	}
	if !got.Last.Equal(now.Add(-40 * time.Minute)) {
		t.Errorf("last = %v", got.Last)
	}
	// None at all: an empty list, and nothing before an hour.
	f.query.WithWatch(&memWatchLog{}, "")
	if got, err := f.query.ChangeWatchers(ctx, f.change); err != nil || len(got.Watchers) != 0 || !got.Last.IsZero() {
		t.Errorf("none: %+v %v", got, err)
	}
}
