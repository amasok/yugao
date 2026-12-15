package tui

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
)

// Additional attacks on TUI CrossModel org-refusal state on errors and concurrent
// auto/manual/registration-driven reads (-race).

type tuiFlakyOthers struct {
	mu         sync.Mutex
	withOrg    []bool
	orgRefused bool
	teamsKnown bool
	err        error
}

func (o *tuiFlakyOthers) Read(_ context.Context, _ []string, withOrg bool) (review.OthersRead, review.GitHubRate, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.withOrg = append(o.withOrg, withOrg)
	if o.err != nil {
		return review.OthersRead{}, review.GitHubRate{}, o.err
	}
	return review.OthersRead{
		OrgRefused: withOrg && o.orgRefused,
		TeamsKnown: o.teamsKnown,
		PRs: []review.OtherPR{{
			Repo:       "acme/api",
			Number:     1,
			Title:      "PR",
			Author:     "alice",
			Ask:        review.AskDirect,
			TeamsKnown: o.teamsKnown,
		}},
	}, review.GitHubRate{}, nil
}

func TestAttackCrossTUIFailedGTryOrgDoesNotClearRefusal(t *testing.T) {
	t.Parallel()
	clock := &tuiMoveClock{now: time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)}
	others := &tuiFlakyOthers{orgRefused: true}
	cross := app.NewCross(tuiFixedFolders{repos: []app.RegisteredRepo{{Name: "api", GitHub: "acme/api"}}},
		tuiEmptyPeeker{}, others, nil, clock)

	m := newCrossAll(context.Background(), CrossOptions{Cross: cross, Folder: t.TempDir(), Auto: -1, Poll: -1, PlannedPoll: -1})
	t.Cleanup(m.Close)

	// 1. Initial read gets orgRefused=true.
	pump(m, m.readOthers(false), 2*time.Second)

	// 2. User presses g, but GitHub fails with a transient error: must NOT clear orgRefused.
	clock.now = clock.now.Add(5 * time.Minute)
	others.mu.Lock()
	others.err = errors.New("500 internal error")
	others.mu.Unlock()
	_, cmd := m.Update(keyMsg("g"))
	pump(m, cmd, 2*time.Second)

	// 3. Next automatic tick must still skip org (withOrg=false).
	clock.now = clock.now.Add(5 * time.Minute)
	others.mu.Lock()
	others.err = nil
	others.orgRefused = false
	others.mu.Unlock()
	_, cmd = m.Update(crossAutoMsg{})
	pump(m, cmd, 2*time.Second)

	others.mu.Lock()
	got := append([]bool(nil), others.withOrg...)
	others.mu.Unlock()
	want := []bool{true, true, false}
	if len(got) != len(want) {
		t.Fatalf("withOrg = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("withOrg[%d] = %v, want %v (all: %v)", i, got[i], want[i], got)
		}
	}
}

func TestAttackCrossTUIOrgReadsConcurrentRace(t *testing.T) {
	t.Parallel()
	clock := &tuiMoveClock{now: time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)}
	others := &tuiFlakyOthers{orgRefused: true}
	cross := app.NewCross(tuiFixedFolders{repos: []app.RegisteredRepo{{Name: "api", GitHub: "acme/api"}}},
		tuiEmptyPeeker{}, others, nil, clock)

	m := newCrossAll(context.Background(), CrossOptions{Cross: cross, Folder: t.TempDir(), Auto: -1, Poll: -1, PlannedPoll: -1})
	t.Cleanup(m.Close)

	// Trigger auto read, overlapping manual g, and registration-triggered readOthersAgain.
	for i := range 5 {
		cmd1 := m.readOthers(false)
		cmd2 := m.readOthers(true)
		cmd3 := m.readOthersAgain()
		pump(m, cmd1, 2*time.Second)
		pump(m, cmd2, 2*time.Second)
		pump(m, cmd3, 2*time.Second)
		clock.now = clock.now.Add(2 * time.Minute)
		_ = i
	}
}
