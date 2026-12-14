package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

type fakeOwnerReader struct {
	mu    sync.Mutex
	asked []string
	got   review.OwnerRepos
	rate  review.GitHubRate
	err   error
}

func (f *fakeOwnerReader) OwnerRepos(_ context.Context, owner string) (review.OwnerRepos, review.GitHubRate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, owner)
	return f.got, f.rate, f.err
}

func (f *fakeOwnerReader) OneRepo(_ context.Context, owner, name string) (review.OwnerRepos, review.GitHubRate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, owner+"/"+name)
	return f.got, f.rate, f.err
}

func (f *fakeOwnerReader) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

func acmeRepos() review.OwnerRepos {
	return review.OwnerRepos{Owner: "acme", Total: 3, Read: 3, Repos: []review.OwnerRepo{
		{GitHub: "acme/api"}, {GitHub: "acme/old", Archived: true}, {GitHub: "acme/web", Fork: true}}}
}

// The same owner (case aside) is not read again within a minute: the reading kept is
// given. Archived repositories are counted, given only when asked for.
func TestRepoSearchKeepsAMinute(t *testing.T) {
	t.Parallel()
	r := &fakeOwnerReader{got: acmeRepos()}
	clock := newClock(t0)
	s := NewRepoSearch(r, clock, nil)
	got, err := s.Search(context.Background(), "acme", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 2 || got.HiddenArchived != 1 || got.Kept || !got.ReadAt.Equal(t0) {
		t.Fatalf("got %+v", got)
	}
	clock.add(59 * time.Second)
	got, err = s.Search(context.Background(), "ACME", true)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Kept || len(got.Repos) != 3 || got.HiddenArchived != 0 || r.count() != 1 {
		t.Fatalf("kept: %+v, asked %d", got, r.count())
	}
	clock.add(time.Second)
	if _, err := s.Search(context.Background(), "acme", false); err != nil {
		t.Fatal(err)
	}
	if r.count() != 2 {
		t.Errorf("asked %d times after a minute", r.count())
	}
	// owner/name is a reading of its own.
	if _, err := s.Search(context.Background(), "acme/api", false); err != nil {
		t.Fatal(err)
	}
	if r.count() != 3 || r.asked[2] != "acme/api" {
		t.Errorf("asked %v", r.asked)
	}
}

func TestRepoSearchRefusesBadQueries(t *testing.T) {
	t.Parallel()
	r := &fakeOwnerReader{got: acmeRepos()}
	s := NewRepoSearch(r, newClock(t0), nil)
	for _, q := range []string{"", " ", "-a", "a/b/c", "a/..", "a/x.git", "a b", "a/\x1b[31m", "dependabot[bot]", "https://github.com/a"} {
		if _, err := s.Search(context.Background(), q, false); err == nil {
			t.Errorf("%q: no error", q)
		}
	}
	if r.count() != 0 {
		t.Errorf("GitHub was asked %v", r.asked)
	}
}

// An owner not found is kept as a reading: not asked again within the minute.
func TestRepoSearchKeepsNotFound(t *testing.T) {
	t.Parallel()
	r := &fakeOwnerReader{err: &review.OwnerReadError{Name: "nobody"}}
	s := NewRepoSearch(r, newClock(t0), nil)
	for range 2 {
		var oe *review.OwnerReadError
		if _, err := s.Search(context.Background(), "nobody", false); !errors.As(err, &oe) {
			t.Fatalf("err %v", err)
		}
	}
	if r.count() != 1 {
		t.Errorf("asked %d times", r.count())
	}
}

// An SSO refusal is not kept: after gh auth refresh, the owner is read at once.
func TestRepoSearchDoesNotKeepSSO(t *testing.T) {
	t.Parallel()
	r := &fakeOwnerReader{err: &review.OwnerReadError{Name: "acme", SSO: true}}
	s := NewRepoSearch(r, newClock(t0), nil)
	if _, err := s.Search(context.Background(), "acme", false); err == nil {
		t.Fatal("no error")
	}
	r.mu.Lock()
	r.err, r.got = nil, acmeRepos()
	r.mu.Unlock()
	if _, err := s.Search(context.Background(), "acme", false); err != nil {
		t.Fatalf("after the SSO was let in: %v", err)
	}
	if r.count() != 2 {
		t.Errorf("asked %d times", r.count())
	}
}

// GitHub's rate limit met by the search pauses the cross-repo view's readings, and the
// other way round.
func TestRepoSearchSharesThePause(t *testing.T) {
	t.Parallel()
	clock := newClock(t0)
	others := &roundOthers{spend: 1}
	c := NewCross(manyRepos(3), nil, others, nil, clock)
	r := &fakeOwnerReader{err: &review.RateLimitedError{Until: t0.Add(5 * time.Minute)}}
	s := NewRepoSearch(r, clock, c.GitHubGate())
	var w *WaitError
	if _, err := s.Search(context.Background(), "acme", false); !errors.As(err, &w) || w.Why != tGitHubPausing {
		t.Fatalf("search: %v", err)
	}
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || w.Why != tGitHubPaused {
		t.Fatalf("others during the search's pause: %v", err)
	}
	if len(others.rounds) != 0 {
		t.Errorf("GitHub was asked during the pause")
	}

	clock.add(10 * time.Minute)
	others.err = &review.RateLimitedError{Until: clock.Now().Add(5 * time.Minute)}
	if _, err := c.Others(context.Background()); !errors.As(err, &w) {
		t.Fatalf("others: %v", err)
	}
	r.err = nil
	n := r.count()
	if _, err := s.Search(context.Background(), "web", false); !errors.As(err, &w) || w.Why != tGitHubPaused {
		t.Fatalf("search during the others' pause: %v", err)
	}
	if r.count() != n {
		t.Errorf("GitHub was asked during the pause")
	}
}

// A reading stopped for few points left pauses GitHub's readings until they are reset
// (at most an hour).
func TestRepoSearchLowPauses(t *testing.T) {
	t.Parallel()
	clock := newClock(t0)
	gate := NewGitHubGate()
	got := acmeRepos()
	got.Low = true
	r := &fakeOwnerReader{got: got, rate: review.GitHubRate{Limit: 5000, Remaining: 50, ResetAt: t0.Add(20 * time.Minute), Known: true}}
	s := NewRepoSearch(r, clock, gate)
	out, err := s.Search(context.Background(), "acme", false)
	if err != nil || !out.Low {
		t.Fatalf("got %+v %v", out, err)
	}
	var w *WaitError
	if _, err := s.Search(context.Background(), "other", false); !errors.As(err, &w) || w.RetryAfter != 20*time.Minute {
		t.Fatalf("after a low reading: %v", err)
	}
	if r.count() != 1 {
		t.Errorf("asked %d times", r.count())
	}
}
