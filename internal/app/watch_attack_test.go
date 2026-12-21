package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the record of the agents' waits (openspec/changes/archive/2026-12-22-agent-watch design-status.md
// 10.2, 10.3, 10.6).

// hookLog is a WatchLog that runs onStart in a wait's start.
type hookLog struct {
	memWatchLog
	onStart func()
}

func (l *hookLog) Mark(w Watch) (bool, error) {
	if w.Ended.IsZero() && l.onStart != nil {
		l.onStart()
	}
	return l.memWatchLog.Mark(w)
}

func TestWatchAttackEndNeverBeforeStartWhenClockGoesBack(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	watchScope(t, f)
	log := &hookLog{}
	log.onStart = func() { f.clock.add(-time.Hour) }
	f.query.WithWatch(log, "")
	if _, err := f.query.WaitRequests(context.Background(), pubMCP, RequestFilter{Lane: "prj-a"}, MinWait); err != nil {
		t.Fatal(err)
	}
	ms := log.got()
	if len(ms) != 2 {
		t.Fatalf("marks = %+v", ms)
	}
	if ms[1].Ended.Before(ms[1].Since) {
		t.Errorf("end %v before start %v", ms[1].Ended, ms[1].Since)
	}
}

func TestWatchAttackEndWrittenWhenCancelled(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	watchScope(t, f)
	log := &memWatchLog{}
	f.query.WithWatch(log, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = f.query.WaitRequests(ctx, pubMCP, RequestFilter{Lane: "prj-a"}, MinWait)
	ms := log.got()
	if len(ms) == 1 || len(ms) > 2 {
		t.Fatalf("marks = %+v, want none or a start and an end", ms)
	}
	if len(ms) == 2 && ms[1].Ended.IsZero() {
		t.Errorf("end not an end: %+v", ms[1])
	}
}

func TestWatchAttackConcurrentWaits(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	watchScope(t, f)
	log := &memWatchLog{}
	f.query.WithWatch(log, "prj-a")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := f.query.WaitRequests(context.Background(), pubMCP, RequestFilter{Lane: "prj-a"}, MinWait); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	starts, ends := 0, 0
	for _, m := range log.got() {
		if m.Ended.IsZero() {
			starts++
		} else {
			ends++
		}
	}
	if starts != 8 || ends != 8 {
		t.Errorf("starts %d ends %d", starts, ends)
	}
}

func TestWatchAttackNoWriteWithoutRepository(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	var scope string
	_ = f.query.store.View(context.Background(), func(tx ReadTx) error {
		m, _, _ := tx.RepoMeta()
		scope = m.Repo()
		return nil
	})
	if scope != "" {
		t.Skip("the fixture has a repository")
	}
	log := &memWatchLog{}
	f.query.WithWatch(log, "")
	if _, err := f.query.WaitRequests(context.Background(), pubMCP, RequestFilter{Lane: "prj-a"}, MinWait); err != nil {
		t.Fatal(err)
	}
	if ms := log.got(); len(ms) != 0 {
		t.Errorf("written with no owner/name: %+v", ms)
	}
}

func TestWatchAttackChangeWatchersEdges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	watchScope(t, f)
	if _, err := f.query.ChangeWatchers(ctx, "chg_NOSUCH"); err == nil {
		// no log yet: allowed to be empty
		t.Log("no log: no error")
	}
	f.query.WithWatch(&memWatchLog{}, "")
	if _, err := f.query.ChangeWatchers(ctx, "chg_01HZZZZZZZZZZZZZZZZZZZZZZZ"); err == nil {
		t.Error("an unknown change gave no error")
	}
}

func TestWatchAttackWatchersOfFilters(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	ended := now.Add(-time.Minute)
	log := &memWatchLog{ws: []Watch{
		{Scope: "acme/api", Writer: "agent:mcp:a", Since: now.Add(-time.Minute), Until: now.Add(time.Minute)},
		{Scope: "ACME/WEB", Writer: "agent:mcp:b", Since: now, Until: now.Add(time.Minute)},
		{Scope: "acme/api", Writer: "agent:mcp:c", Since: now.Add(-5 * time.Minute), Until: now, Ended: ended},
		{Scope: "acme/api", Writer: "agent:mcp:d", Since: now.Add(-9 * time.Minute), Until: now.Add(-5 * time.Minute), Ended: now.Add(-3 * time.Minute)}, // gone
		{Scope: "other/repo", Writer: "agent:mcp:e", Since: now, Until: now.Add(time.Minute)},
		{Scope: "", Writer: "agent:mcp:f", Since: now, Until: now.Add(time.Minute)},
	}}
	got := watchersOf(log, []string{"acme/api", "acme/web"}, now)
	var names []string
	for _, w := range got {
		names = append(names, w.Writer)
	}
	if len(got) != 3 || got[0].Writer != "agent:mcp:b" || got[1].Writer != "agent:mcp:a" || got[2].Writer != "agent:mcp:c" ||
		got[2].State != readmodel.WatchStateReplying {
		t.Errorf("watchers = %v", names)
	}
	if got := watchersOf(log, nil, now); got == nil || len(got) != 0 {
		t.Errorf("no scopes: %#v", got)
	}
	if got := watchersOf(nil, []string{"acme/api"}, now); got == nil || len(got) != 0 {
		t.Errorf("no log: %#v", got)
	}
	// An empty scope in the scopes never matches an empty one in the record.
	if got := watchersOf(log, []string{""}, now); len(got) != 0 {
		t.Errorf("empty scope matched: %v", got)
	}
}

func TestWatchAttackWatcherOfCleansText(t *testing.T) {
	t.Parallel()
	w := WatcherOf(Watch{Scope: "a/b\x1b[2J", Writer: "agent:mcp:\x1b]0;x\x07‮evil", Via: WatchViaRequest}, readmodel.WatchStateWatching)
	for _, s := range []string{w.Repo, w.Writer} {
		for _, r := range s {
			if r < 0x20 || r == 0x7f || r == 0x202e {
				t.Errorf("control character %q in %q", r, s)
			}
		}
	}
}
