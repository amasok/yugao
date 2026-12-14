package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on the round of the others' readings, the hour's points, the shared pause and
// the search of an owner's repositories (design.md 7 章, design-github.md 1・2 章).

func readOthersAt(t *testing.T, c *Cross, clock *fakeClock) error {
	t.Helper()
	_, err := c.Others(context.Background())
	clock.add(othersGap)
	return err
}

// 1,499 points are under the hour's bound, 1,500 are at it: the next reading is refused.
func TestAttackHourPointsBoundary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		first, second int
		refused       bool
	}{{1499, 0, false}, {1500, 0, true}, {1501, 0, true}, {1000, 499, false}, {1000, 500, true}, {750, 750, true}, {1, 1498, false}, {1 << 40, 0, true}} {
		t.Run(fmt.Sprint(tc.first, "+", tc.second), func(t *testing.T) {
			t.Parallel()
			others := &roundOthers{spend: tc.first}
			clock := newClock(t0)
			c := NewCross(manyRepos(3), nil, others, nil, clock)
			if err := readOthersAt(t, c, clock); err != nil {
				t.Fatal(err)
			}
			if tc.second > 0 {
				others.mu.Lock()
				others.spend = tc.second
				others.mu.Unlock()
				if err := readOthersAt(t, c, clock); err != nil {
					t.Fatal(err)
				}
			}
			err := readOthersAt(t, c, clock)
			var w *WaitError
			if tc.refused != errors.As(err, &w) || (tc.refused && w.Why != tHourUsedUp) {
				t.Fatalf("err %v", err)
			}
		})
	}
}

// The hour ends exactly an hour after its first reading: a nanosecond before, refused; at it, read.
func TestAttackHourEndsExactly(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: othersHourPoints}
	clock := newClock(t0)
	c := NewCross(manyRepos(2), nil, others, nil, clock)
	if _, err := c.Others(context.Background()); err != nil {
		t.Fatal(err)
	}
	clock.add(othersHour - time.Nanosecond)
	var w *WaitError
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || w.RetryAfter != time.Nanosecond {
		t.Fatalf("a nanosecond early: %v", err)
	}
	clock.add(time.Nanosecond)
	if _, err := c.Others(context.Background()); err != nil {
		t.Fatalf("at the hour: %v", err)
	}
	// The new hour has its own points.
	clock.add(othersGap)
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || w.Why != tHourUsedUp {
		t.Fatalf("the new hour's points: %v", err)
	}
	if len(others.rounds) != 2 {
		t.Errorf("%d readings", len(others.rounds))
	}
}

// A clock that goes back never panics nor makes a wait longer than an hour, with the points
// used up or not.
func TestAttackHourClockBack(t *testing.T) {
	t.Parallel()
	for _, back := range []time.Duration{time.Second, time.Hour, 48 * time.Hour} {
		others := &roundOthers{spend: othersHourPoints}
		clock := newClock(t0)
		c := NewCross(manyRepos(2), nil, others, nil, clock)
		if _, err := c.Others(context.Background()); err != nil {
			t.Fatal(err)
		}
		clock.add(-back)
		_, err := c.Others(context.Background())
		var w *WaitError
		if errors.As(err, &w) && (w.RetryAfter > othersHour || w.RetryAfter < 0) {
			t.Errorf("back %v: retry after %v", back, w.RetryAfter)
		}
		if err != nil && !errors.As(err, &w) {
			t.Errorf("back %v: %v", back, err)
		}
	}
}

// A negative or zero count of points is not counted (and not subtracted).
func TestAttackSpendNeverSubtracts(t *testing.T) {
	t.Parallel()
	g := NewGitHubGate()
	g.spend(t0, 1000)
	g.spend(t0, -5000)
	g.spend(t0, 0)
	g.spend(t0, 499)
	if w := g.hourLeft(t0); w != nil {
		t.Fatalf("1,499 points: %v", w)
	}
	g.spend(t0, 1)
	if w := g.hourLeft(t0); w == nil {
		t.Fatal("1,500 points: not refused")
	}
	g.spend(t0, 1<<62)
	g.spend(t0, 1<<62)
	if w := g.hourLeft(t0); w == nil || w.RetryAfter > othersHour {
		t.Fatalf("after overflowing points: %v", w)
	}
}

// 1,000 registered repositories: ten readings read each once, a hundred at a time.
func TestAttackRoundOf1000(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: 10}
	clock := newClock(t0)
	c := NewCross(manyRepos(1000), nil, others, nil, clock)
	seen := map[string]int{}
	for i := range 10 {
		if err := readOthersAt(t, c, clock); err != nil {
			t.Fatalf("reading %d: %v", i, err)
		}
		last := others.rounds[len(others.rounds)-1]
		if len(last) != othersRound {
			t.Fatalf("reading %d read %d", i, len(last))
		}
		for _, r := range last {
			seen[r]++
		}
	}
	if len(seen) != 1000 {
		t.Fatalf("%d repositories read", len(seen))
	}
	for r, n := range seen {
		if n != 1 {
			t.Fatalf("%s read %d times in ten readings", r, n)
		}
	}
}

// 101 repositories: one more than the round; each is read within two readings.
func TestAttackRoundOf101(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: 1}
	clock := newClock(t0)
	c := NewCross(manyRepos(othersRound+1), nil, others, nil, clock)
	seen := map[string]bool{}
	for range 2 {
		if err := readOthersAt(t, c, clock); err != nil {
			t.Fatal(err)
		}
		for _, r := range others.rounds[len(others.rounds)-1] {
			seen[r] = true
		}
	}
	if len(seen) != othersRound+1 {
		t.Fatalf("%d of %d read", len(seen), othersRound+1)
	}
}

// Repositories registered twice (another case, or flagged duplicate) take one place in a round.
func TestAttackRoundDuplicates(t *testing.T) {
	t.Parallel()
	var reg fixedRepos
	for i := range 130 {
		gh := fmt.Sprintf("acme/r%03d", i)
		reg = append(reg, RegisteredRepo{Name: gh, GitHub: gh, Path: "/a/" + gh})
		reg = append(reg, RegisteredRepo{Name: gh + "-2", GitHub: strings.ToUpper(gh), Path: "/b/" + gh})
		reg = append(reg, RegisteredRepo{Name: gh + "-3", GitHub: gh, Path: "/c/" + gh, Duplicate: true})
	}
	others := &roundOthers{spend: 1}
	clock := newClock(t0)
	c := NewCross(reg, nil, others, nil, clock)
	for range 2 {
		if err := readOthersAt(t, c, clock); err != nil {
			t.Fatal(err)
		}
		last := others.rounds[len(others.rounds)-1]
		uniq := map[string]bool{}
		for _, r := range last {
			uniq[strings.ToLower(r)] = true
		}
		if len(last) != othersRound || len(uniq) != othersRound {
			t.Fatalf("round of %d, %d distinct", len(last), len(uniq))
		}
	}
}

// Repositories registered between readings are read first (never read), and removed ones
// are dropped, with the round never over its bound.
func TestAttackRoundRegistrationChanges(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: 1}
	clock := newClock(t0)
	reg := &switchRepos{repos: manyRepos(250)}
	c := NewCross(reg, nil, others, nil, clock)
	if err := readOthersAt(t, c, clock); err != nil {
		t.Fatal(err)
	}
	more := append(fixedRepos{}, manyRepos(250)...)
	for i := 250; i < 300; i++ {
		gh := fmt.Sprintf("acme/r%03d", i)
		more = append(more, RegisteredRepo{Name: gh, GitHub: gh, Path: "/src/" + gh})
	}
	reg.set(more)
	if err := readOthersAt(t, c, clock); err != nil {
		t.Fatal(err)
	}
	second := strings.Join(others.rounds[1], " ")
	// 200 were never read (r100..r299): the round is of those, none of the first 100 read.
	if len(others.rounds[1]) != othersRound || strings.Contains(second, "acme/r050") || !strings.Contains(second, "acme/r100") {
		t.Fatalf("second round %v", others.rounds[1])
	}
	// Down to 40: all read every time, nothing kept of the removed.
	reg.set(manyRepos(250)[:40])
	got, err := c.Others(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(others.rounds[2]); n != 40 || len(got.PRs) != 40 {
		t.Fatalf("round %d, %d pull requests", n, len(got.PRs))
	}
	c.mu.Lock()
	kept := len(c.othersParts) + len(c.othersReadAt)
	c.mu.Unlock()
	if kept != 80 {
		t.Errorf("%d entries kept for 40 repositories", kept)
	}
}

// A reading that fails does not move its repositories to the back: the next one reads them again.
func TestAttackRoundFailedReadingRepeats(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: 1, err: errors.New("boom")}
	clock := newClock(t0)
	c := NewCross(manyRepos(250), nil, others, nil, clock)
	if err := readOthersAt(t, c, clock); err == nil {
		t.Fatal("no error")
	}
	others.mu.Lock()
	others.err = nil
	others.mu.Unlock()
	if err := readOthersAt(t, c, clock); err != nil {
		t.Fatal(err)
	}
	if strings.Join(others.rounds[0], " ") != strings.Join(others.rounds[1], " ") {
		t.Errorf("the second reading read other repositories than the first")
	}
}

// What an unread repository's last reading gave (its pull requests and its note) is given
// again while it waits for its turn, and the total never goes over the bound.
func TestAttackRoundKeepsAndBoundsKept(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: 1}
	clock := newClock(t0)
	c := NewCross(manyRepos(600), nil, others, nil, clock)
	for i := range 6 {
		got, err := c.Others(context.Background())
		if err != nil {
			t.Fatalf("%d: %v", i, err)
		}
		if want := min((i+1)*othersRound, maxCrossOthers); len(got.PRs) != want {
			t.Errorf("reading %d: %d pull requests, want %d", i, len(got.PRs), want)
		}
		clock.add(othersGap)
	}
}

// The round's reading and the gate are used at the same time without a race.
func TestAttackRoundConcurrent(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: 1}
	clock := newClock(t0)
	c := NewCross(manyRepos(250), nil, others, nil, clock)
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Others(context.Background())
			c.GitHubGate().hourLeft(t0)
			c.GitHubGate().pauseUntil(t0, t0.Add(time.Minute))
		}()
	}
	wg.Wait()
}

// The search is not stopped by the others' hour being used up (that is the others' own bound).
func TestAttackSearchIgnoresOthersHour(t *testing.T) {
	t.Parallel()
	clock := newClock(t0)
	c := NewCross(manyRepos(2), nil, &roundOthers{spend: othersHourPoints}, nil, clock)
	if _, err := c.Others(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := &fakeOwnerReader{got: acmeRepos()}
	s := NewRepoSearch(r, clock, c.GitHubGate())
	if _, err := s.Search(context.Background(), "acme", false); err != nil {
		t.Fatalf("search with the hour used up: %v", err)
	}
}

// A search that stops for few points pauses the others too, for at most an hour whatever
// reset GitHub says; with the points not known, or the reset past, it pauses nothing.
func TestAttackSearchLowPauseBounds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		rate  review.GitHubRate
		pause bool
		max   time.Duration
	}{
		{"far reset", review.GitHubRate{Limit: 5000, Remaining: 1, ResetAt: t0.Add(1000 * time.Hour), Known: true}, true, time.Hour},
		{"unknown", review.GitHubRate{Limit: 5000, Remaining: 1, ResetAt: t0.Add(time.Minute)}, false, 0},
		{"past", review.GitHubRate{Limit: 5000, Remaining: 1, ResetAt: t0.Add(-time.Hour), Known: true}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clock := newClock(t0)
			others := &roundOthers{spend: 1}
			c := NewCross(manyRepos(2), nil, others, nil, clock)
			got := acmeRepos()
			got.Low = true
			s := NewRepoSearch(&fakeOwnerReader{got: got, rate: tc.rate}, clock, c.GitHubGate())
			if _, err := s.Search(context.Background(), "acme", false); err != nil {
				t.Fatal(err)
			}
			_, err := c.Others(context.Background())
			var w *WaitError
			if tc.pause != errors.As(err, &w) {
				t.Fatalf("err %v", err)
			}
			if tc.pause && (w.RetryAfter > tc.max || w.RetryAfter <= 0) {
				t.Errorf("retry after %v", w.RetryAfter)
			}
		})
	}
}

// A rate limit with a time far ahead pauses the shared gate for at most fifteen minutes.
func TestAttackSearchRateLimitBounded(t *testing.T) {
	t.Parallel()
	clock := newClock(t0)
	gate := NewGitHubGate()
	r := &fakeOwnerReader{err: &review.RateLimitedError{Until: t0.Add(1000 * time.Hour)}}
	s := NewRepoSearch(r, clock, gate)
	var w *WaitError
	if _, err := s.Search(context.Background(), "acme", false); !errors.As(err, &w) || w.RetryAfter > maxBackoff {
		t.Fatalf("%v", err)
	}
	// And a limit in the past still pauses (a minute at least).
	g2 := NewGitHubGate()
	w = g2.limited(t0, t0.Add(-time.Hour))
	if w.RetryAfter != minBackoff {
		t.Errorf("a past limit: %v", w.RetryAfter)
	}
}

// Two readings at once of the same owner ask GitHub once: the second is told it is being read.
func TestAttackSearchConcurrentSameOwner(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	started := make(chan struct{})
	var asked atomic.Int32
	r := &blockingReader{release: release, started: started, asked: &asked, got: acmeRepos()}
	s := NewRepoSearch(r, newClock(t0), nil)
	first := make(chan error, 1)
	go func() { _, err := s.Search(context.Background(), "acme", false); first <- err }()
	<-started
	var wg sync.WaitGroup
	var refused atomic.Int32
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Search(context.Background(), "ACME", false); err != nil {
				refused.Add(1)
			}
		}()
	}
	wg.Wait()
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if asked.Load() != 1 || refused.Load() != 20 {
		t.Errorf("asked %d, refused %d", asked.Load(), refused.Load())
	}
	// The mark of reading is gone: the kept reading is given.
	if got, err := s.Search(context.Background(), "acme", false); err != nil || !got.Kept {
		t.Errorf("after: %+v %v", got, err)
	}
}

type blockingReader struct {
	release chan struct{}
	started chan struct{}
	asked   *atomic.Int32
	once    sync.Once
	got     review.OwnerRepos
}

func (b *blockingReader) OwnerRepos(ctx context.Context, owner string) (review.OwnerRepos, review.GitHubRate, error) {
	b.asked.Add(1)
	b.once.Do(func() { close(b.started) })
	select {
	case <-b.release:
	case <-ctx.Done():
		return review.OwnerRepos{}, review.GitHubRate{}, ctx.Err()
	}
	return b.got, review.GitHubRate{}, nil
}

func (b *blockingReader) OneRepo(ctx context.Context, owner, name string) (review.OwnerRepos, review.GitHubRate, error) {
	return b.OwnerRepos(ctx, owner)
}

// Many owners at once (a race check), and the memory kept stays at its bound.
func TestAttackSearchManyOwnersBounded(t *testing.T) {
	t.Parallel()
	r := &fakeOwnerReader{got: acmeRepos()}
	clock := newClock(t0)
	s := NewRepoSearch(r, clock, nil)
	var wg sync.WaitGroup
	for i := range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Search(context.Background(), fmt.Sprintf("owner%d", i), false)
		}()
	}
	wg.Wait()
	s.mu.Lock()
	n, reading := len(s.kept), len(s.reading)
	s.mu.Unlock()
	if n > repoSearchKept || reading != 0 {
		t.Errorf("%d kept, %d reading", n, reading)
	}
}

// A clock that goes back does not keep a reading from the future: it is read again.
func TestAttackSearchClockBack(t *testing.T) {
	t.Parallel()
	r := &fakeOwnerReader{got: acmeRepos()}
	clock := newClock(t0)
	s := NewRepoSearch(r, clock, nil)
	if _, err := s.Search(context.Background(), "acme", false); err != nil {
		t.Fatal(err)
	}
	clock.add(-time.Hour)
	got, err := s.Search(context.Background(), "acme", false)
	if err != nil || got.Kept || r.count() != 2 {
		t.Fatalf("%+v %v asked %d", got, err, r.count())
	}
}

// An error that is not an owner not found is not kept: asked again at once; and the
// mark of reading is released.
func TestAttackSearchOtherErrorsNotKept(t *testing.T) {
	t.Parallel()
	r := &fakeOwnerReader{err: errors.New("network")}
	s := NewRepoSearch(r, newClock(t0), nil)
	for range 3 {
		if _, err := s.Search(context.Background(), "acme", false); err == nil || strings.Contains(err.Error(), "reading") {
			t.Fatalf("err %v", err)
		}
	}
	if r.count() != 3 {
		t.Errorf("asked %d times", r.count())
	}
}

// A cancelled context ends a reading and frees the owner.
func TestAttackSearchCancelledFreesOwner(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	b := &blockingReader{release: make(chan struct{}), started: make(chan struct{}), asked: &asked, got: acmeRepos()}
	s := NewRepoSearch(b, newClock(t0), nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := s.Search(ctx, "acme", false); done <- err }()
	<-b.started
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("hung")
	}
	close(b.release)
	if _, err := s.Search(context.Background(), "acme", false); err != nil {
		t.Fatalf("after the cancel: %v", err)
	}
}

// Queries that are not an owner or owner/name never reach GitHub.
func TestAttackSearchHostileQueries(t *testing.T) {
	t.Parallel()
	r := &fakeOwnerReader{got: acmeRepos()}
	s := NewRepoSearch(r, newClock(t0), nil)
	for _, q := range []string{"ａcme", "acme/ａpi", "acme/\tx", "acme\x00", "ac\nme", "acme/a b", "acme/api.GIT", "acme/.git", "acme/", "/api", "acme//api",
		"acme/api/", strings.Repeat("a", 40), "a/" + strings.Repeat("b", 101), strings.Repeat("a", 141), "acme/ap‮i", "-acme/x", "acme/é", "acme?x", "acme#1", "acme@x"} {
		if _, err := s.Search(context.Background(), q, false); err == nil {
			t.Errorf("%q: no error", q)
		}
	}
	if r.count() != 0 {
		t.Errorf("GitHub was asked %v", r.asked)
	}
	for _, q := range []string{" acme ", "acme/.github", "Acme/Up_per-1.x", strings.Repeat("a", 39)} {
		if _, _, ok := ParseRepoQuery(q); !ok {
			t.Errorf("%q refused", q)
		}
	}
}

// The reader's errors that are the pause of GitHub come through as waits, from the one-repo form too.
func TestAttackSearchOneRepoRateLimited(t *testing.T) {
	t.Parallel()
	clock := newClock(t0)
	r := &fakeOwnerReader{err: &review.RateLimitedError{Until: t0.Add(time.Minute)}}
	s := NewRepoSearch(r, clock, nil)
	var w *WaitError
	if _, err := s.Search(context.Background(), "acme/api", false); !errors.As(err, &w) {
		t.Fatalf("%v", err)
	}
	r.mu.Lock()
	r.err = nil
	r.got = acmeRepos()
	r.mu.Unlock()
	if _, err := s.Search(context.Background(), "acme/api", false); !errors.As(err, &w) || w.Why != tGitHubPaused {
		t.Fatalf("during the pause: %v", err)
	}
	clock.add(2 * time.Minute)
	if _, err := s.Search(context.Background(), "acme/api", false); err != nil {
		t.Fatalf("after the pause: %v", err)
	}
}
