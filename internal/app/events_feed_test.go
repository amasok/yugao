package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// seqIDs names lists 000000000001, 000000000002, ...
func seqIDs() func() string {
	var mu sync.Mutex
	n := 0
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		n++
		return fmt.Sprintf("%012x", n)
	}
}

func readOthers(o readmodel.Others) func(context.Context) (readmodel.Others, error) {
	return func(context.Context) (readmodel.Others, error) { return o, nil }
}

func readErr(err error) func(context.Context) (readmodel.Others, error) {
	return func(context.Context) (readmodel.Others, error) { return readmodel.Others{}, err }
}

func newTestFeed() *ReviewsFeed { return NewReviewsFeed(fixedClock{reviewsAt}, seqIDs()) }

func TestReviewsFeedGapThenNews(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	ctx := context.Background()
	base := othersOf([]readmodel.OtherPR{otherPR("acme/web", 1, "none")}, nil, "acme/web")
	r := f.Read(ctx, "", "", readOthers(base))
	if got := lineKinds(r.Lines); len(got) != 1 || got[0] != readmodel.EventKindGap || !r.Lines[0].GitHub ||
		r.Lines[0].RetryAfterSec != 60 || r.Lines[0].Repo != "" || r.Lines[0].Cursor != "" {
		t.Fatalf("first = %+v", r.Lines)
	}
	if !r.News || r.GitHub != "000000000001" {
		t.Fatalf("first: news %v id %q", r.News, r.GitHub)
	}
	cur := othersOf([]readmodel.OtherPR{otherPR("acme/web", 1, "none"), otherPR("acme/web", 318, "direct")}, nil, "acme/web")
	r2 := f.Read(ctx, "", r.GitHub, readOthers(cur))
	if got := strings.Join(lineKinds(r2.Lines), ","); got != "review_requested" || r2.Lines[0].Number != 318 || r2.Lines[0].To != "me" {
		t.Fatalf("second = %+v", r2.Lines)
	}
	if !r2.News || r2.GitHub != "000000000002" {
		t.Fatalf("second: news %v id %q", r2.News, r2.GitHub)
	}
	// The same cursor again (the answer was lost): the same line, the first list kept.
	r3 := f.Read(ctx, "", r.GitHub, readOthers(cur))
	if got := strings.Join(lineKinds(r3.Lines), ","); got != "review_requested" || r3.Lines[0].Number != 318 {
		t.Fatalf("again = %+v", r3.Lines)
	}
	// From the new one: nothing new, not news.
	r4 := f.Read(ctx, "", r2.GitHub, readOthers(cur))
	if len(r4.Lines) != 0 || r4.News || r4.GitHub == "" || r4.GitHub == r2.GitHub {
		t.Fatalf("after = %+v", r4)
	}
}

func TestReviewsFeedUnknownOrOtherScopeIsGap(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	ctx := context.Background()
	o := othersOf(nil, nil, "acme/web")
	r := f.Read(ctx, "acme/web", "", readOthers(o))
	for name, c := range map[string]struct{ scope, gh string }{
		"another scope": {"acme/api", r.GitHub},
		"unknown":       {"acme/web", "abcdefabcdef"},
	} {
		got := f.Read(ctx, c.scope, c.gh, readOthers(o))
		if len(got.Lines) != 1 || got.Lines[0].Kind != readmodel.EventKindGap || !got.Lines[0].GitHub || !got.News {
			t.Errorf("%s = %+v", name, got)
		}
	}
}

func TestReviewsFeedKeepsFourByScope(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	ctx := context.Background()
	o := othersOf(nil, nil, "acme/web")
	first := f.Read(ctx, "", "", readOthers(o)).GitHub
	for range 3 {
		f.Read(ctx, "", "", readOthers(o))
	}
	// Four kept: the first still compares.
	if r := f.Read(ctx, "", first, readOthers(o)); len(r.Lines) != 0 {
		t.Fatalf("with four = %+v", r.Lines)
	}
	// That made the fifth: the oldest (the first) went.
	if r := f.Read(ctx, "", first, readOthers(o)); len(r.Lines) != 1 || r.Lines[0].Kind != readmodel.EventKindGap {
		t.Fatalf("after five = %+v", r.Lines)
	}
	// Another scope keeps its own.
	if r := f.Read(ctx, "x", "", readOthers(o)); r.Lines[0].Kind != readmodel.EventKindGap {
		t.Fatalf("other scope = %+v", r.Lines)
	}
}

func TestReviewsFeedNotRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		err    error
		kind   string
		reason string
	}{
		"gap":       {&WaitError{RetryAfter: 30 * time.Second}, readmodel.EventKindWait, ""},
		"limit":     {&AgentLimitError{Message: "secret limit", RetryAfter: 90 * time.Second}, readmodel.EventKindWait, ""},
		"no repo":   {ErrNoReviewRepo, readmodel.EventKindUnavailable, readmodel.ReviewsUnavailable},
		"no gh":     {outbox.ErrNoGH, readmodel.EventKindUnavailable, readmodel.ReviewsUnavailable},
		"no token":  {outbox.ErrNotLoggedIn, readmodel.EventKindUnavailable, readmodel.ReviewsUnavailable},
		"gap file":  {&unavailableError{why: "secret file /home/x"}, readmodel.EventKindUnavailable, readmodel.ReviewsUnavailable},
		"failed":    {errors.New("secret token ghp_x at /home/x"), readmodel.EventKindUnavailable, readmodel.ReviewsFailed},
		"timed out": {context.DeadlineExceeded, readmodel.EventKindUnavailable, readmodel.ReviewsFailed},
	} {
		f := newTestFeed()
		o := othersOf(nil, nil, "acme/web")
		known := f.Read(ctx, "", "", readOthers(o)).GitHub
		r := f.Read(ctx, "", known, readErr(c.err))
		if len(r.Lines) != 1 || r.Lines[0].Kind != c.kind || r.Lines[0].Reason != c.reason || r.News || r.GitHub != known {
			t.Errorf("%s = %+v", name, r)
			continue
		}
		if c.kind == readmodel.EventKindWait && r.Lines[0].RetryAfterSec < 30 {
			t.Errorf("%s: retry %d", name, r.Lines[0].RetryAfterSec)
		}
		b, _ := json.Marshal(r.Lines)
		if strings.Contains(string(b), "secret") {
			t.Errorf("%s: the error's text is out: %s", name, b)
		}
		// The list was not changed: it still compares, with nothing new.
		if again := f.Read(ctx, "", known, readOthers(o)); len(again.Lines) != 0 {
			t.Errorf("%s: list changed: %+v", name, again.Lines)
		}
		// Not read without a cursor's part: none given back.
		if r := f.Read(ctx, "", "", readErr(c.err)); r.GitHub != "" {
			t.Errorf("%s: no part = %q", name, r.GitHub)
		}
	}
}

func TestReviewsFeedGoesThroughDiffReviews(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	ctx := context.Background()
	base := othersOf([]readmodel.OtherPR{otherPR("acme/api", 7, "direct")}, nil, "acme/api")
	id := f.Read(ctx, "", "", readOthers(base)).GitHub
	partial := othersOf(nil, nil)
	partial.Notes = []readmodel.RepoNote{{Kind: readmodel.NoteOwnerCut, Scope: "acme"}}
	id = f.Read(ctx, "", id, readOthers(partial)).GitHub
	if r := f.Read(ctx, "", id, readOthers(base)); len(r.Lines) != 0 {
		t.Fatalf("came back as %v", lineKinds(r.Lines))
	}
}

func TestReviewsFeedConcurrentReads(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := NewReviewsFeed(fixedClock{reviewsAt}, nil)
		ctx := context.Background()
		o := othersOf([]readmodel.OtherPR{otherPR("acme/web", 1, "direct")}, nil, "acme/web")
		id := f.Read(ctx, "", "", readOthers(o)).GitHub
		if !readmodel.ValidFeedID(id) {
			t.Fatalf("random id = %q", id)
		}
		var inside atomic.Int32
		next := make(chan struct{})
		read := func(context.Context) (readmodel.Others, error) {
			inside.Add(1)
			defer inside.Add(-1)
			<-next
			return o, nil
		}
		var wg sync.WaitGroup
		const each = 8 // readings of each of the two scopes
		for i := range 2 * each {
			wg.Go(func() {
				scope := ""
				if i%2 == 1 {
					scope = "acme/web"
				}
				f.Read(ctx, scope, id, read)
			})
		}
		// One reading of each scope at a time, the others waiting for their turn.
		for i := range each {
			synctest.Wait()
			if n := inside.Load(); n != 2 {
				t.Errorf("turn %d: %d readings at once for two scopes", i, n)
				break
			}
			next <- struct{}{}
			next <- struct{}{}
		}
		close(next)
		wg.Wait()
	})
}

func TestReviewsFeedWaitingTurnEndsWithContext(t *testing.T) {
	t.Parallel()
	f := newTestFeed()
	hold, release := make(chan struct{}), make(chan struct{})
	go f.Read(context.Background(), "", "", func(context.Context) (readmodel.Others, error) {
		close(hold)
		<-release
		return readmodel.Others{}, nil
	})
	<-hold
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	r := f.Read(ctx, "", "aaaaaaaaaaaa", readOthers(readmodel.Others{}))
	if len(r.Lines) != 1 || r.Lines[0].Kind != readmodel.EventKindUnavailable || r.Lines[0].Reason != readmodel.ReviewsFailed || r.GitHub != "aaaaaaaaaaaa" {
		t.Fatalf("= %+v", r)
	}
}

func TestReviewsFeedBadIDNotGiven(t *testing.T) {
	t.Parallel()
	f := NewReviewsFeed(fixedClock{reviewsAt}, func() string { return "../etc" })
	r := f.Read(context.Background(), "", "", readOthers(othersOf(nil, nil, "acme/web")))
	if r.GitHub != "" || len(r.Lines) != 1 || r.Lines[0].Kind != readmodel.EventKindUnavailable {
		t.Fatalf("= %+v", r)
	}
}

func TestStatusReadReviews(t *testing.T) {
	t.Parallel()
	s := &Status{reviewsMax: 20 * time.Millisecond}
	if _, err := s.ReadReviews(context.Background()); !errors.Is(err, ErrNoReviewRepo) {
		t.Fatalf("no reader: %v", err)
	}
	want := othersOf([]readmodel.OtherPR{otherPR("acme/web", 2, "none")}, nil, "acme/web")
	s.WithReviews(ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) { return want, nil }))
	if o, err := s.ReadReviews(context.Background()); err != nil || len(o.PRs) != 1 {
		t.Fatalf("read: %v %v", o, err)
	}
	// A reader that does not stop: back at reviewsMax, as a time out.
	stuck := make(chan struct{})
	defer close(stuck)
	s.WithReviews(ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) { <-stuck; return want, nil }))
	start := time.Now()
	_, err := s.ReadReviews(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Fatalf("stuck: %v after %v", err, time.Since(start))
	}
	if got := reviewsNotRead(err).State; got != readmodel.ReviewsFailed {
		t.Fatalf("state = %s", got)
	}
	// A cancelled caller is not held either.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s2 := &Status{reviewsMax: time.Hour}
	s2.WithReviews(ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) { <-stuck; return want, nil }))
	if _, err := s2.ReadReviews(ctx); err == nil {
		t.Fatal("cancelled: no error")
	}
}
