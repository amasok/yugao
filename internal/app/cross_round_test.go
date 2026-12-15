package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

var t0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// roundOthers answers each repository with one pull request of its name, and records
// the repositories of each reading; each repository costs spend points.
type roundOthers struct {
	mu     sync.Mutex
	rounds [][]string
	spend  int
	err    error
	rate   review.GitHubRate
	// failing are the repositories whose lists fail (a RepoErrs entry, no PRs).
	failing map[string]bool
}

// A repository whose list fails for a time keeps the pull requests of its last reading,
// with the note of why, in a round of all (≤100) and in a round of some.
func TestOthersRoundKeepsPRsOfAFailedList(t *testing.T) {
	t.Parallel()
	for _, n := range []int{5, 150} {
		others := &roundOthers{spend: 1}
		clock := newClock(t0)
		c := NewCross(manyRepos(n), nil, others, nil, clock)
		if _, err := c.Others(context.Background()); err != nil {
			t.Fatal(err)
		}
		clock.add(othersGap)
		if n > othersRound { // read the rest, so that acme/r000 is next
			if _, err := c.Others(context.Background()); err != nil {
				t.Fatal(err)
			}
			clock.add(othersGap)
		}
		others.mu.Lock()
		others.failing = map[string]bool{"acme/r000": true}
		others.mu.Unlock()
		got, err := c.Others(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		found, noted := false, false
		for _, p := range got.PRs {
			found = found || p.Repo == "acme/r000"
		}
		for _, nt := range got.Notes {
			noted = noted || nt.Repo == "acme/r000"
		}
		if !found || !noted {
			t.Errorf("%d repos: the failed repository's PR kept %v, noted %v", n, found, noted)
		}
	}
}

func (o *roundOthers) Read(_ context.Context, repos []string, _ bool) (review.OthersRead, review.GitHubRate, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.rounds = append(o.rounds, append([]string(nil), repos...))
	read := review.OthersRead{RepoErrs: map[string]string{}, RepoMore: map[string]int{}, Spent: o.spend}
	if o.err != nil {
		return read, o.rate, o.err
	}
	for i, r := range repos {
		if o.failing[r] {
			read.RepoErrs[r] = "HTTP 502"
			continue
		}
		read.PRs = append(read.PRs, review.OtherPR{Repo: r, Number: len(o.rounds), Title: "t", Author: "bob",
			Ask: review.AskNone, UpdatedAt: t0.Add(time.Duration(i) * time.Minute)})
	}
	return read, o.rate, nil
}

func manyRepos(n int) fixedRepos {
	var f fixedRepos
	for i := range n {
		gh := fmt.Sprintf("acme/r%03d", i)
		f = append(f, RegisteredRepo{Name: gh, GitHub: gh, Path: "/src/" + gh})
	}
	return f
}

// 250 registered repositories: a reading reads 100 (ten queries of ten), those read
// longest ago first, so three readings read them all; the others keep what their last
// reading gave.
func TestOthersRoundOf250(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: 10}
	clock := newClock(t0)
	c := NewCross(manyRepos(250), nil, others, nil, clock)
	seen := map[string]int{}
	var o []string
	for round := range 3 {
		got, err := c.Others(context.Background())
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		last := others.rounds[len(others.rounds)-1]
		if len(last) != othersRound {
			t.Fatalf("round %d read %d repositories", round, len(last))
		}
		for _, r := range last {
			seen[r]++
		}
		want := min((round+1)*othersRound, 250)
		if len(got.PRs) != want {
			t.Errorf("round %d: %d pull requests, want %d", round, len(got.PRs), want)
		}
		// Those read so far are known; those not yet come to their round are not
		// (cross-repo-first design.md 2.1: 依頼 ?).
		if len(got.ReadRepos) != want || !got.ReadRepos[strings.ToLower(last[0])] {
			t.Errorf("round %d: ReadRepos has %d, want %d", round, len(got.ReadRepos), want)
		}
		if round == 0 && got.ReadRepos["acme/r100"] {
			t.Errorf("round 0: acme/r100 is read before its round")
		}
		o = append(o, last[0])
		clock.add(othersGap)
	}
	if len(seen) != 250 {
		t.Fatalf("read %d of 250 repositories in three rounds", len(seen))
	}
	if o[0] != "acme/r000" || o[1] != "acme/r100" || o[2] != "acme/r000" {
		t.Errorf("rounds began at %v", o)
	}
	// The third round read the 50 never read, then the 50 read longest ago.
	third := strings.Join(others.rounds[2], " ")
	if !strings.HasPrefix(third, "acme/r000 ") || !strings.Contains(third, " acme/r049 acme/r200 ") || !strings.HasSuffix(third, " acme/r249") {
		t.Errorf("third round %v", third)
	}
	// A fourth reading reads the 100 read longest ago (of the second round).
	if _, err := c.Others(context.Background()); err != nil {
		t.Fatal(err)
	}
	fourth := others.rounds[3]
	for _, r := range fourth {
		if seen[r] != 1 {
			t.Fatalf("fourth round read %s again before those read longest ago", r)
		}
	}
}

// Under the round's bound, every repository is read every time, in the order given.
func TestOthersRoundAllUnderBound(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: 1}
	clock := newClock(t0)
	c := NewCross(manyRepos(30), nil, others, nil, clock)
	for range 2 {
		if _, err := c.Others(context.Background()); err != nil {
			t.Fatal(err)
		}
		clock.add(othersGap)
	}
	if len(others.rounds) != 2 || len(others.rounds[1]) != 30 || others.rounds[1][0] != "acme/r000" {
		t.Fatalf("rounds %v", others.rounds)
	}
}

// What is kept of a repository no longer registered is not given.
func TestOthersRoundDropsUnregistered(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: 1}
	clock := newClock(t0)
	reg := &switchRepos{repos: manyRepos(150)}
	c := NewCross(reg, nil, others, nil, clock)
	if _, err := c.Others(context.Background()); err != nil {
		t.Fatal(err)
	}
	clock.add(othersGap)
	reg.set(manyRepos(150)[50:])
	got, err := c.Others(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range got.PRs {
		if p.Repo < "acme/r050" {
			t.Fatalf("an unregistered repository's PR is given: %s", p.Repo)
		}
	}
}

type switchRepos struct {
	fixedRepos
	mu    sync.Mutex
	repos fixedRepos
}

func (s *switchRepos) set(r fixedRepos) {
	s.mu.Lock()
	s.repos = r
	s.mu.Unlock()
}

func (s *switchRepos) Load(context.Context) (Registration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Registration{Repos: s.repos}, nil
}

// The others' readings use at most 1,500 points an hour: past them, they are refused
// until the hour ends.
func TestOthersHourPoints(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: 500}
	clock := newClock(t0)
	c := NewCross(manyRepos(5), nil, others, nil, clock)
	for i := range 3 {
		if _, err := c.Others(context.Background()); err != nil {
			t.Fatalf("reading %d: %v", i, err)
		}
		clock.add(othersGap)
	}
	_, err := c.Others(context.Background())
	var w *WaitError
	if !errors.As(err, &w) || w.Why != tHourUsedUp {
		t.Fatalf("fourth reading: %v", err)
	}
	if w.RetryAfter != othersHour-3*othersGap {
		t.Errorf("retry after %v", w.RetryAfter)
	}
	if len(others.rounds) != 3 {
		t.Errorf("%d readings asked GitHub", len(others.rounds))
	}
	clock.add(w.RetryAfter)
	if _, err := c.Others(context.Background()); err != nil {
		t.Fatalf("the next hour: %v", err)
	}
}

// Points of a reading stopped by GitHub's rate limit are counted.
func TestOthersHourPointsOfStoppedReading(t *testing.T) {
	t.Parallel()
	others := &roundOthers{spend: othersHourPoints, err: &review.RateLimitedError{Until: t0.Add(time.Minute)}}
	clock := newClock(t0)
	c := NewCross(manyRepos(5), nil, others, nil, clock)
	if _, err := c.Others(context.Background()); err == nil {
		t.Fatal("no error")
	}
	clock.add(maxBackoff)
	others.err = nil
	_, err := c.Others(context.Background())
	var w *WaitError
	if !errors.As(err, &w) || w.Why != tHourUsedUp {
		t.Fatalf("after the pause: %v", err)
	}
}
