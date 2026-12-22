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

// A repository without GitHub's owner/name: its waits are written with its store's own scope,
// and found by its change (#260); not by another such repository's.
func TestWatchWithoutRepository(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _ := localTalk(t)
	f.exec(t, `DELETE FROM repo_meta`)
	var scope string
	if err := f.query.store.View(ctx, func(tx ReadTx) error {
		if m, _, err := tx.RepoMeta(); err != nil || m.Repo() != "" {
			t.Fatalf("the fixture has a repository: %q %v", m.Repo(), err)
		}
		epoch, err := tx.EventEpoch()
		scope = LocalWatchScope(epoch)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	log := &memWatchLog{}
	f.query.WithWatch(log, "")
	if _, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Lane: "prj-a"}, MinWait); err != nil {
		t.Fatal(err)
	}
	ms := log.got()
	if len(ms) != 2 || ms[0].Scope != scope || ms[1].Scope != scope || len(scope) != len(".local/")+12 {
		t.Fatalf("marks = %+v, want a start and an end of %q", ms, scope)
	}
	now := f.clock.Now()
	log.ws = []Watch{{Scope: scope, Writer: "agent:cli", Since: now, Until: now.Add(time.Minute)},
		{Scope: LocalWatchScope("0123456789ab"), Writer: "agent:mcp:other", Since: now, Until: now.Add(time.Minute)}}
	got, err := f.query.ChangeWatchers(ctx, f.change)
	if err != nil || len(got.Watchers) != 1 || got.Watchers[0].Writer != "agent:cli" {
		t.Errorf("watchers = %+v %v", got.Watchers, err)
	}
}

// A wait's end tells whether anything was given to the agent (#260).
func TestWatchEndIdle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	watchScope(t, f)
	log := &memWatchLog{}
	f.query.WithWatch(log, "")
	last := func(name string, idle bool) {
		t.Helper()
		ms := log.got()
		if len(ms) == 0 {
			t.Fatalf("%s: nothing written", name)
		}
		if e := ms[len(ms)-1]; e.Ended.IsZero() || e.Idle != idle {
			t.Errorf("%s: the end is %+v, want idle %v", name, e, idle)
		}
	}
	if _, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Change: f.change}, MinWait); err != nil {
		t.Fatal(err)
	}
	last("requests, out of time", true)
	none, err := f.query.WaitMessages(ctx, pubMCP, f.change, "", MinWait)
	if err != nil {
		t.Fatal(err)
	}
	last("messages, out of time", true)
	gone, cancel := context.WithCancel(ctx)
	log2 := &hookLog{onStart: cancel}
	f.query.WithWatch(log2, "")
	_, _ = f.query.WaitMessages(gone, pubMCP, f.change, "", MinWait)
	if ms := log2.got(); len(ms) != 2 || !ms[1].Idle {
		t.Errorf("stopped: %+v", ms)
	}
	f.query.WithWatch(log, "")
	f.askReply(t)
	if got, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Change: f.change}, MinWait); err != nil || len(got.Requests) == 0 {
		t.Fatalf("no request: %+v %v", got, err)
	}
	last("a request", false)
	if _, err := f.review.Say(ctx, pubUser, SayInput{Change: f.change, Body: "どう直しますか"}); err != nil {
		t.Fatal(err)
	}
	if got, err := f.query.WaitMessages(ctx, pubMCP, f.change, none.Cursor, MinWait); err != nil || got.Status != readmodel.MessagesSaid {
		t.Fatalf("no word: %+v %v", got, err)
	}
	last("a word", false)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	got, err := f.query.Wait(ctx, pubMCP, f.change, MinWait, WaitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	last("the review: "+got.Status, got.Status != readmodel.WaitYourTurn && got.Status != readmodel.WaitRequest)
	if got.Status != readmodel.WaitYourTurn && got.Status != readmodel.WaitRequest {
		t.Errorf("the turn was not given: %+v", got)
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
