package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on #42 (6): the minute's gap between readings of the others' pull requests holds
// only for the same GitHub repositories.

// A repository registered during GitHub's pause is not read at once: the pause holds.
func TestAttackOthersRegisteredDuringPauseWaits(t *testing.T) {
	t.Parallel()
	c, clock, _, others, _ := crossFixture(1)
	others.err = &review.RateLimitedError{}
	var w *WaitError
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || others.calls != 1 {
		t.Fatalf("first = %v, %d calls", err, others.calls)
	}
	folders := c.reg.(*fakeFolders)
	folders.reg.Repos = append(folders.reg.Repos, RegisteredRepo{Name: "api", GitHub: "acme/api"})
	clock.add(5 * time.Second)
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || others.calls != 1 {
		t.Fatalf("registered during the pause = %v, %d calls", err, others.calls)
	}
}

// A repository without a GitHub name, a duplicate under another case, and a changed local
// name of the same repository do not make the set another one.
func TestAttackOthersKeyIgnoresNoise(t *testing.T) {
	t.Parallel()
	c, clock, _, others, _ := crossFixture(1)
	if _, err := c.Others(context.Background()); err != nil || others.calls != 1 {
		t.Fatalf("first = %v, %d calls", err, others.calls)
	}
	folders := c.reg.(*fakeFolders)
	folders.reg.Repos = append(folders.reg.Repos,
		RegisteredRepo{Name: "local"},                   // no GitHub name
		RegisteredRepo{Name: "dup", GitHub: "ACME/R00"}) // the same repository, another case
	folders.reg.Repos[0].Name = "renamed"
	clock.add(5 * time.Second)
	var w *WaitError
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || others.calls != 1 {
		t.Fatalf("noise = %v, %d calls", err, others.calls)
	}
}

// A repository removed is read at once too, and the one left is not read again within the
// minute after that; the reading that answers the removal does not open a hole for the old
// set to be read again at once (add, remove, add).
func TestAttackOthersRemoveAndAddBack(t *testing.T) {
	t.Parallel()
	c, clock, _, others, _ := crossFixture(2)
	if _, err := c.Others(context.Background()); err != nil || others.calls != 1 {
		t.Fatalf("first = %v, %d calls", err, others.calls)
	}
	folders := c.reg.(*fakeFolders)
	both := append([]RegisteredRepo(nil), folders.reg.Repos...)
	folders.reg.Repos = both[:1]
	clock.add(time.Second)
	if _, err := c.Others(context.Background()); err != nil || others.calls != 2 {
		t.Fatalf("removed = %v, %d calls", err, others.calls)
	}
	clock.add(time.Second)
	var w *WaitError
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || others.calls != 2 {
		t.Fatalf("same again = %v, %d calls", err, others.calls)
	}
	folders.reg.Repos = both
	clock.add(time.Second)
	if _, err := c.Others(context.Background()); err != nil || others.calls != 3 {
		t.Fatalf("added back = %v, %d calls", err, others.calls)
	}
}

// All repositories removed: the empty set is read (it says none) at once, with no call to GitHub.
func TestAttackOthersEmptiedAtOnce(t *testing.T) {
	t.Parallel()
	c, clock, _, others, _ := crossFixture(1)
	if _, err := c.Others(context.Background()); err != nil {
		t.Fatal(err)
	}
	folders := c.reg.(*fakeFolders)
	folders.reg.Repos = nil
	clock.add(time.Second)
	got, err := c.Others(context.Background())
	if err != nil || len(got.PRs) != 0 || others.calls != 1 {
		t.Fatalf("emptied = %v, %+v, %d calls", err, got, others.calls)
	}
}

// Many at once of the same set read once.
func TestAttackOthersConcurrentSameSetReadsOnce(t *testing.T) {
	t.Parallel()
	c, _, _, others, _ := crossFixture(2)
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = c.Others(context.Background())
		}()
	}
	wg.Wait()
	if others.calls != 1 {
		t.Errorf("read %d times", others.calls)
	}
}
