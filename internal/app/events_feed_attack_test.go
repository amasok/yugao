package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the GitHub news kept in memory (#215, hub-feed design.md 2.3・2.5). Run with
// -race.

func feedBases(f *ReviewsFeed, scope string) []string {
	f.mu.Lock()
	sc := f.scopes[scope]
	f.mu.Unlock()
	if sc == nil {
		return nil
	}
	var ids []string
	for _, b := range sc.bases {
		ids = append(ids, b.id)
	}
	return ids
}

// Lists go by when they were made, not by when they were used: reading from the oldest
// does not keep it; the new ones push it out in order.
func TestAttackFeedEvictsInOrderOfMaking(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	ctx := context.Background()
	o := othersOf(nil, nil, "acme/web")
	var ids []string
	for range 4 {
		ids = append(ids, f.Read(ctx, "s", "", readOthers(o)).GitHub)
	}
	// Using ids[0] makes the fifth; ids[0] goes (made first), ids[1..3] stay.
	r := f.Read(ctx, "s", ids[0], readOthers(o))
	if len(r.Lines) != 0 {
		t.Fatalf("with four: %+v", r.Lines)
	}
	if got := feedBases(f, "s"); len(got) != 4 || got[0] != ids[1] || got[3] != r.GitHub {
		t.Fatalf("bases = %v, ids %v, new %s", got, ids, r.GitHub)
	}
	if r := f.Read(ctx, "s", ids[0], readOthers(o)); len(r.Lines) != 1 || r.Lines[0].Kind != readmodel.EventKindGap {
		t.Fatalf("the oldest still compares: %+v", r.Lines)
	}
	// Never more than four, however many readings.
	for range 50 {
		f.Read(ctx, "s", "", readOthers(o))
	}
	if n := len(feedBases(f, "s")); n != 4 {
		t.Fatalf("%d lists kept", n)
	}
}

// Each scope has its own four: another scope's readings do not push a list out.
func TestAttackFeedScopesDoNotPushEachOther(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	ctx := context.Background()
	o := othersOf(nil, nil, "acme/web")
	mine := f.Read(ctx, "a", "", readOthers(o)).GitHub
	for i := range 20 {
		f.Read(ctx, fmt.Sprintf("other-%d", i%3), "", readOthers(o))
	}
	if r := f.Read(ctx, "a", mine, readOthers(o)); len(r.Lines) != 0 {
		t.Fatalf("pushed out by another scope: %+v", r.Lines)
	}
}

// A list the same name as one given out again (a random function that repeats) does not
// make the table grow or keep two lists of one name.
func TestAttackFeedRepeatedNameKeepsOne(t *testing.T) {
	t.Parallel()
	f := NewReviewsFeed(fixedClock{reviewsAt}, func() string { return "aaaaaaaaaaaa" })
	ctx := context.Background()
	o := othersOf(nil, nil, "acme/web")
	for range 10 {
		f.Read(ctx, "", "", readOthers(o))
	}
	if got := feedBases(f, ""); len(got) != 1 {
		t.Fatalf("bases = %v", got)
	}
}

// A name that is not of the form is never given out, not even on a compare.
func TestAttackFeedBadNamesNeverGivenOut(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", "xyz", "../etc/passwd", "AAAAAAAAAAAA", "aaaaaaaaaaaa\n", "aaaaaaaaaaa", "aaaaaaaaaaaaa"} {
		n := 0
		f := NewReviewsFeed(fixedClock{reviewsAt}, func() string {
			n++
			if n == 1 {
				return "bbbbbbbbbbbb"
			}
			return bad
		})
		ctx := context.Background()
		o := othersOf(nil, nil, "acme/web")
		known := f.Read(ctx, "", "", readOthers(o)).GitHub
		r := f.Read(ctx, "", known, readOthers(o))
		if r.GitHub != known || r.News || len(r.Lines) != 1 || r.Lines[0].Kind != readmodel.EventKindUnavailable {
			t.Errorf("bad %q on a compare: %+v", bad, r)
		}
		if got := feedBases(f, ""); len(got) != 1 || got[0] != "bbbbbbbbbbbb" {
			t.Errorf("bad %q changed the lists: %v", bad, got)
		}
	}
}

// Every error: no text of it in any field of the result (as JSON), the list unchanged,
// the cursor's name as given, and wrapped errors sort as the plain ones do.
func TestAttackFeedErrorsLeakNothingAndChangeNothing(t *testing.T) {
	t.Parallel()
	const secret = "SECRET-ghp_abc /home/user/.config"
	why := outbox.ErrNoGH
	cases := map[string]struct {
		err    error
		kind   string
		reason string
	}{
		"wait":              {&WaitError{RetryAfter: 45 * time.Second}, readmodel.EventKindWait, ""},
		"wait wrapped":      {fmt.Errorf("%s: %w", secret, &WaitError{RetryAfter: 45 * time.Second}), readmodel.EventKindWait, ""},
		"limit":             {&AgentLimitError{Message: secret, RetryAfter: time.Hour}, readmodel.EventKindWait, ""},
		"limit wrapped":     {fmt.Errorf("%s: %w", secret, &AgentLimitError{Message: secret, RetryAfter: time.Minute}), readmodel.EventKindWait, ""},
		"no repo":           {ErrNoReviewRepo, readmodel.EventKindUnavailable, readmodel.ReviewsUnavailable},
		"no repo wrapped":   {fmt.Errorf("%s: %w", secret, ErrNoReviewRepo), readmodel.EventKindUnavailable, readmodel.ReviewsUnavailable},
		"no gh":             {fmt.Errorf("%s: %w", secret, why), readmodel.EventKindUnavailable, readmodel.ReviewsUnavailable},
		"not logged in":     {fmt.Errorf("%s: %w", secret, outbox.ErrNotLoggedIn), readmodel.EventKindUnavailable, readmodel.ReviewsUnavailable},
		"unavailable":       {&unavailableError{why: secret}, readmodel.EventKindUnavailable, readmodel.ReviewsUnavailable},
		"unavailable wrap":  {fmt.Errorf("x: %w", &unavailableError{why: secret}), readmodel.EventKindUnavailable, readmodel.ReviewsUnavailable},
		"other":             {errors.New(secret), readmodel.EventKindUnavailable, readmodel.ReviewsFailed},
		"deadline":          {fmt.Errorf("%s: %w", secret, context.DeadlineExceeded), readmodel.EventKindUnavailable, readmodel.ReviewsFailed},
		"canceled":          {fmt.Errorf("%s: %w", secret, context.Canceled), readmodel.EventKindUnavailable, readmodel.ReviewsFailed},
		"joined":            {errors.Join(errors.New(secret), errors.New("b")), readmodel.EventKindUnavailable, readmodel.ReviewsFailed},
		"wait zero retry":   {&WaitError{}, readmodel.EventKindWait, ""},
		"limit zero retry":  {&AgentLimitError{Message: secret}, readmodel.EventKindWait, ""},
		"negative retry":    {&WaitError{RetryAfter: -time.Hour}, readmodel.EventKindWait, ""},
		"enormous retry":    {&WaitError{RetryAfter: 1<<62 - 1}, readmodel.EventKindWait, ""},
		"time out sentinel": {errReviewsTimedOut, readmodel.EventKindUnavailable, readmodel.ReviewsFailed},
	}
	for name, c := range cases {
		f := newTestFeed()
		ctx := context.Background()
		o := othersOf([]readmodel.OtherPR{otherPR("acme/web", 1, "direct")}, nil, "acme/web")
		known := f.Read(ctx, "", "", readOthers(o)).GitHub
		before := feedBases(f, "")
		for _, gh := range []string{known, "", "ffffffffffff"} {
			r := f.Read(ctx, "", gh, readErr(c.err))
			if len(r.Lines) != 1 || r.Lines[0].Kind != c.kind || r.Lines[0].Reason != c.reason {
				t.Errorf("%s (gh %q): %+v", name, gh, r)
				continue
			}
			if r.News || r.GitHub != gh {
				t.Errorf("%s (gh %q): news %v, gh %q", name, gh, r.News, r.GitHub)
			}
			if c.kind == readmodel.EventKindWait && r.Lines[0].RetryAfterSec < 1 {
				t.Errorf("%s: retry %d", name, r.Lines[0].RetryAfterSec)
			}
			l := r.Lines[0]
			if l.Cursor != "" || l.Repo != "" || l.Title != "" || l.Author != "" {
				t.Errorf("%s: fields on the line: %+v", name, l)
			}
			b, _ := json.Marshal(r)
			if strings.Contains(string(b), "SECRET") || strings.Contains(string(b), "/home") {
				t.Errorf("%s: the error's text is out: %s", name, b)
			}
			if strings.Contains(string(l.Summary), "ghp_") {
				t.Errorf("%s: summary: %q", name, l.Summary)
			}
		}
		if after := feedBases(f, ""); strings.Join(after, ",") != strings.Join(before, ",") {
			t.Errorf("%s: lists changed: %v -> %v", name, before, after)
		}
		// The list still compares, and still has the PR it had (nothing new, nothing gap).
		if r := f.Read(ctx, "", known, readOthers(o)); len(r.Lines) != 0 {
			t.Errorf("%s: after: %+v", name, r.Lines)
		}
	}
}

// An error does not make a table entry for an unseen scope's lists (no list is made) and
// a cancelled reader does not either.
func TestAttackFeedNotReadMakesNoList(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	for _, err := range []error{&WaitError{RetryAfter: time.Second}, ErrNoReviewRepo, errors.New("x")} {
		f.Read(context.Background(), "s", "", readErr(err))
	}
	if got := feedBases(f, "s"); len(got) != 0 {
		t.Fatalf("bases = %v", got)
	}
}

// Two readings of one scope never read at once, a second scope reads meanwhile, and a
// waiter whose ctx is cancelled comes back without holding the first up.
func TestAttackFeedTurnCancel(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	in, release := make(chan struct{}), make(chan struct{})
	firstDone := make(chan FeedRead, 1)
	go func() {
		firstDone <- f.Read(context.Background(), "s", "", func(context.Context) (readmodel.Others, error) {
			close(in)
			<-release
			return othersOf(nil, nil, "acme/web"), nil
		})
	}()
	<-in
	// Another scope is not held.
	other := make(chan FeedRead, 1)
	go func() { other <- f.Read(context.Background(), "t", "", readOthers(othersOf(nil, nil, "acme/web"))) }()
	select {
	case r := <-other:
		if r.GitHub == "" {
			t.Errorf("other scope = %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("another scope waited")
	}
	// Waiters with a cancelled ctx come back at once, never reading.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			read := false
			r := f.Read(ctx, "s", "aaaaaaaaaaaa", func(context.Context) (readmodel.Others, error) {
				read = true
				return readmodel.Others{}, nil
			})
			if read {
				// The turn is held: a select with both ready cannot pick it.
				t.Errorf("read while the turn was held")
			}
			if len(r.Lines) != 1 || r.Lines[0].Kind != readmodel.EventKindUnavailable || r.GitHub != "aaaaaaaaaaaa" || r.News {
				t.Errorf("cancelled waiter = %+v", r)
			}
		})
	}
	wg.Wait()
	close(release)
	if r := <-firstDone; r.GitHub == "" {
		t.Fatalf("first = %+v", r)
	}
	// The turn is free again.
	if r := f.Read(context.Background(), "s", "", readOthers(othersOf(nil, nil, "acme/web"))); r.GitHub == "" {
		t.Fatalf("after = %+v", r)
	}
}

// A reader that panics is not this feed's to catch, but a reader that returns an error
// after the ctx is cancelled gives the turn back.
func TestAttackFeedTurnGivenBackAfterError(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	for range 3 {
		ctx, cancel := context.WithCancel(context.Background())
		r := f.Read(ctx, "s", "", func(ctx context.Context) (readmodel.Others, error) {
			cancel()
			<-ctx.Done()
			return readmodel.Others{}, ctx.Err()
		})
		if len(r.Lines) != 1 || r.Lines[0].Reason != readmodel.ReviewsFailed {
			t.Fatalf("= %+v", r)
		}
	}
	done := make(chan struct{})
	go func() {
		f.Read(context.Background(), "s", "", readOthers(othersOf(nil, nil, "acme/web")))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn was not given back")
	}
}

// Many readers of one scope, from known names and unknown ones, with a decreasing set of
// PRs: tables hold at most four, every name given out is of the form and distinct, and
// -race stays quiet.
func TestAttackFeedConcurrentSameScopeNames(t *testing.T) {
	t.Parallel()
	f := NewReviewsFeed(fixedClock{reviewsAt}, nil)
	ctx := context.Background()
	seed := f.Read(ctx, "s", "", readOthers(othersOf(nil, nil, "acme/web"))).GitHub
	var mu sync.Mutex
	seen := map[string]bool{}
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Go(func() {
			gh := seed
			if i%3 == 0 {
				gh = ""
			}
			prs := []readmodel.OtherPR{otherPR("acme/web", i, "direct")}
			r := f.Read(ctx, "s", gh, readOthers(othersOf(prs, nil, "acme/web")))
			if !readmodel.ValidFeedID(r.GitHub) {
				t.Errorf("name %q", r.GitHub)
			}
			mu.Lock()
			if seen[r.GitHub] {
				t.Errorf("name %q given twice", r.GitHub)
			}
			seen[r.GitHub] = true
			mu.Unlock()
		})
	}
	wg.Wait()
	if n := len(feedBases(f, "s")); n != 4 {
		t.Fatalf("%d lists", n)
	}
}

// A list seen by one reading is compared whole: a PR that was in it and is still there is
// not new; a PR gone and back (a read that was whole) is new again.
func TestAttackFeedGoneAndBack(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	ctx := context.Background()
	with := othersOf([]readmodel.OtherPR{otherPR("acme/web", 5, "direct")}, nil, "acme/web")
	without := othersOf(nil, nil, "acme/web")
	id := f.Read(ctx, "", "", readOthers(without)).GitHub
	r := f.Read(ctx, "", id, readOthers(with))
	if len(r.Lines) != 1 || r.Lines[0].Number != 5 {
		t.Fatalf("new: %+v", r.Lines)
	}
	r2 := f.Read(ctx, "", r.GitHub, readOthers(with))
	if len(r2.Lines) != 0 || r2.News {
		t.Fatalf("still there: %+v", r2.Lines)
	}
	r3 := f.Read(ctx, "", r2.GitHub, readOthers(without))
	r4 := f.Read(ctx, "", r3.GitHub, readOthers(with))
	if len(r4.Lines) != 1 || r4.Lines[0].Kind != readmodel.EventKindReviewRequested {
		t.Fatalf("back: %+v", r3.Lines)
	}
}

// The gap's retry is the seconds to the next reading, as the design says (60), and the
// line is stamped with the clock.
func TestAttackFeedGapLineFields(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	r := f.Read(context.Background(), "", "", readOthers(othersOf(nil, nil, "acme/web")))
	l := r.Lines[0]
	if l.V != readmodel.EventLineVersion || l.Kind != readmodel.EventKindGap || !l.GitHub || l.RetryAfterSec != 60 ||
		l.At == "" || l.Repo != "" || l.Cursor != "" || l.Summary == "" {
		t.Fatalf("gap = %+v", l)
	}
}
