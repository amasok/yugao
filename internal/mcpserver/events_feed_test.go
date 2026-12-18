package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// list_events {reviews: true} (#215, openspec/changes/archive/2026-12-18-hub-feed design.md 2 章): GitHub's
// news read once by the status's reader, compared with the list the cursor names, before
// the store's lines.

// feedFix is a server of its own repository whose status reads GitHub through others.
type feedFix struct {
	*fixture
	mu     sync.Mutex
	others readmodel.Others
	err    error
	reads  atomic.Int32
}

func (f *feedFix) set(o readmodel.Others, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.others, f.err = o, err
}

func feedIDs() func() string {
	var n atomic.Int32
	return func() string { return fmt.Sprintf("%012x", n.Add(1)) }
}

func newFeedFix(t *testing.T) *feedFix {
	t.Helper()
	f := &feedFix{fixture: newFixture(t, "hub", "1\n2\nthree\n4\n5\n")}
	ctx := context.Background()
	fo, err := workspace.New(xdg.ConfigDir(f.env), filepath.Dir(f.repo.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := fo.Add([]workspace.Repo{{Name: filepath.Base(f.repo.Dir), GitHub: "acme/web"}}); err != nil {
		t.Fatal(err)
	}
	ev, err := wire.OpenEvents(ctx, f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	st, err := wire.OpenStatus(ctx, f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	st.WithReviews(app.ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) {
		f.reads.Add(1)
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.others, f.err
	}))
	f.srv.Events = ev
	f.srv.Status = st
	f.srv.Feed = app.NewReviewsFeed(nowClock(time.Now), feedIDs())
	f.cs = connect(t, f.srv, "hub")
	return f
}

func feedOthers(prs ...readmodel.OtherPR) readmodel.Others {
	return readmodel.Others{PRs: prs, ReadAt: time.Now(), ReadRepos: map[string]bool{"acme/web": true}}
}

func askedPR(n int, title string) readmodel.OtherPR {
	return readmodel.OtherPR{Scope: "acme/web", Repo: "acme/web", Number: n, Title: termsafe.TextOf(title), Author: "bob", Ask: "direct"}
}

func ghOf(t *testing.T, cursor string) string {
	t.Helper()
	_, gh, err := readmodel.ParseFeedCursor(cursor)
	if err != nil {
		t.Fatalf("cursor %q: %v", cursor, err)
	}
	return gh
}

func kindsOf(l readmodel.EventList) string {
	var k []string
	for _, e := range l.Events {
		k = append(k, e.Kind)
	}
	return strings.Join(k, ",")
}

// The first call is a GitHub gap; after a request the next is review_requested, the same
// cursor again gives it again, and a server made again does not know the cursor.
func TestListEventsReviewsGapNewsAgainRestart(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	f.set(feedOthers(), nil)
	var first readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true}, &first)
	if kindsOf(first) != "gap" || !first.Events[0].GitHub || first.Events[0].RetryAfterSec != 60 || first.Events[0].Cursor != "" {
		t.Fatalf("first = %+v", first.Events)
	}
	gh1 := ghOf(t, first.Cursor)
	if gh1 == "" {
		t.Fatalf("first cursor %q has no GitHub part", first.Cursor)
	}
	f.set(feedOthers(askedPR(318, "Fix login")), nil)
	var second readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true, "since": first.Cursor}, &second)
	if kindsOf(second) != "review_requested" || second.Events[0].Number != 318 || second.Events[0].To != "me" || second.Events[0].Repo != "acme/web" {
		t.Fatalf("second = %+v", second.Events)
	}
	if gh2 := ghOf(t, second.Cursor); gh2 == "" || gh2 == gh1 {
		t.Errorf("second's GitHub part %q (first %q)", gh2, gh1)
	}
	var again readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true, "since": first.Cursor}, &again)
	if kindsOf(again) != "review_requested" || again.Events[0].Number != 318 {
		t.Errorf("again = %+v", again.Events)
	}
	// A new server (a new feed) does not know the cursor: a gap.
	srv2 := &Server{Agent: f.srv.Agent, Version: "test", Events: f.srv.Events, Status: f.srv.Status}
	cs2 := connect(t, srv2, "hub")
	var after readmodel.EventList
	mustCall(t, cs2, "list_events", map[string]any{"reviews": true, "since": second.Cursor}, &after)
	if kindsOf(after) != "gap" || !after.Events[0].GitHub {
		t.Errorf("after a restart = %+v", after.Events)
	}
}

// A wait: the cursor's GitHub part is the one given, the store's lines come, and their
// cursors carry the part too.
func TestListEventsReviewsWaitKeepsCursor(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	f.set(feedOthers(), nil)
	var first readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true}, &first)
	gh1 := ghOf(t, first.Cursor)
	id := f.start(t)
	evmPut(t, f.repo.Dir, evmQueued(id, evmT))
	f.set(readmodel.Others{}, &app.WaitError{RetryAfter: 42 * time.Second})
	var l readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true, "since": first.Cursor}, &l)
	if !strings.HasPrefix(kindsOf(l), "wait,") || l.Events[0].RetryAfterSec != 42 {
		t.Fatalf("events = %+v", l.Events)
	}
	if ghOf(t, l.Cursor) != gh1 {
		t.Errorf("cursor %q: want the GitHub part %q", l.Cursor, gh1)
	}
	for _, e := range l.Events[1:] {
		if ghOf(t, e.Cursor) != gh1 {
			t.Errorf("store line cursor %q", e.Cursor)
		}
	}
}

// limit 1: every GitHub line, one store line, more.
func TestListEventsReviewsLimitCutsStoreOnly(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	f.set(feedOthers(), nil)
	var first readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true}, &first)
	id := f.start(t)
	evmPut(t, f.repo.Dir, evmQueued(id, evmT), evmHanded(id, evmT))
	f.set(feedOthers(askedPR(1, "a"), askedPR(2, "b"), askedPR(3, "c")), nil)
	var l readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true, "since": first.Cursor, "limit": 1}, &l)
	k := kindsOf(l)
	if strings.Count(k, "review_requested") != 3 || len(l.Events) != 4 || !l.More {
		t.Fatalf("events = %s, more %v", k, l.More)
	}
	if l.Cursor != l.Events[3].Cursor || ghOf(t, l.Cursor) == "" {
		t.Errorf("cursor %q, last %q", l.Cursor, l.Events[3].Cursor)
	}
}

// Without reviews, the GitHub part of since is carried, and GitHub is not read.
func TestListEventsCarriesGitHubPart(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	f.set(feedOthers(), nil)
	var first readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true}, &first)
	n := f.reads.Load()
	var l readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"since": first.Cursor}, &l)
	if ghOf(t, l.Cursor) != ghOf(t, first.Cursor) || len(l.Events) != 0 {
		t.Errorf("cursor %q events %+v (since %q)", l.Cursor, l.Events, first.Cursor)
	}
	if f.reads.Load() != n {
		t.Errorf("GitHub read without reviews")
	}
}

// News do not wait for the store; a wait line alone does, and GitHub is read once.
func TestListEventsReviewsNewsDoNotWait(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	f.set(feedOthers(), nil)
	start := time.Now()
	var first readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true, "wait_sec": 30}, &first)
	if kindsOf(first) != "gap" || time.Since(start) > 10*time.Second {
		t.Fatalf("a gap waited: %s %v", kindsOf(first), time.Since(start))
	}
	f.set(readmodel.Others{}, &app.WaitError{RetryAfter: time.Minute})
	reads := f.reads.Load()
	start = time.Now()
	var l readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true, "since": first.Cursor, "wait_sec": 2}, &l)
	if kindsOf(l) != "wait" || time.Since(start) < 2*time.Second {
		t.Errorf("a wait did not wait: %s %v", kindsOf(l), time.Since(start))
	}
	if f.reads.Load() != reads+1 {
		t.Errorf("GitHub read %d times in one call", f.reads.Load()-reads)
	}
}

// No status (no reader of the reviews): unavailable, without an error's words.
func TestListEventsReviewsUnavailable(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	f.srv.Status = nil
	cs := connect(t, f.srv, "hub")
	res := call(t, cs, "list_events", map[string]any{"reviews": true}, nil)
	if res.IsError {
		t.Fatal(text(res))
	}
	var l readmodel.EventList
	if err := json.Unmarshal([]byte(text(res)), &l); err != nil {
		t.Fatal(err)
	}
	if kindsOf(l) != "unavailable" || l.Events[0].Reason != readmodel.ReviewsUnavailable || l.Cursor == "" {
		t.Errorf("events = %+v cursor %q", l.Events, l.Cursor)
	}
	if ghOf(t, l.Cursor) != "" {
		t.Errorf("cursor %q has a GitHub part", l.Cursor)
	}
}

// --tool-prefix changes get_status in the gap's summary.
func TestListEventsReviewsGapPrefixed(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	f.set(feedOthers(), nil)
	f.srv.ToolPrefix = mustPrefix(t, "yg_")
	cs := connect(t, f.srv, "hub")
	res := call(t, cs, "yg_list_events", map[string]any{"reviews": true}, nil)
	if res.IsError || !strings.Contains(text(res), "yg_get_status") {
		t.Errorf("result = %s", text(res))
	}
}

// A page that ends where it began (wait_sec ran out before the first reading) may give
// back a cursor with a GitHub part: the result has one GitHub part, the feed's, and
// parses.
func TestFitEventsOneGitHubPart(t *testing.T) {
	t.Parallel()
	store := "e1_0123abcd.0123456789ab.7"
	for _, c := range []struct{ in, gh, want string }{
		{store + "_gh.aaaaaaaaaaaa", "bbbbbbbbbbbb", store + "_gh.bbbbbbbbbbbb"},
		{store + "_gh.aaaaaaaaaaaa", "", store},
		{"e1_gh.aaaaaaaaaaaa", "bbbbbbbbbbbb", "e1_gh.bbbbbbbbbbbb"},
		{"e1_gh.aaaaaaaaaaaa", "", "e1_"},
		{store, "bbbbbbbbbbbb", store + "_gh.bbbbbbbbbbbb"},
	} {
		got := fitEvents(app.EventPage{Cursor: c.in, Start: c.in}, app.FeedRead{GitHub: c.gh})
		if got.Cursor != c.want {
			t.Errorf("%q with %q = %q, want %q", c.in, c.gh, got.Cursor, c.want)
		}
		if _, _, err := readmodel.ParseFeedCursor(got.Cursor); err != nil {
			t.Errorf("%q: %v", got.Cursor, err)
		}
	}
}
