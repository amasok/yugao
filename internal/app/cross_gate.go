package app

import (
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The points the cross-repo view's readings of the others' pull requests may use in an
// hour (openspec/changes/archive/2026-12-14-ghq-anywhere/design.md 7 章).
const (
	othersHourPoints = 1500
	othersHour       = time.Hour
)

var tHourUsedUp = i18n.New("この 1 時間の読みを使い切りました", "this hour's readings are used up")

// GitHubGate is when GitHub may be read by a process's cross-repo view: the pause after
// its rate limit, its points as last seen, and the points the readings of the others' pull
// requests used this hour. The cross-repo view and the search of an owner's repositories
// share one (design-github.md 1 章: a pause for one is a pause for both).
type GitHubGate struct {
	mu      sync.Mutex
	until   time.Time         // GitHub's rate limit is waited out until then
	backoff time.Duration     // the last pause
	rate    review.GitHubRate // GitHub's points as last seen
	// The hour of the others' readings: when it began and the points used in it.
	hourFrom  time.Time
	hourSpent int
}

// NewGitHubGate is a gate with no pause.
func NewGitHubGate() *GitHubGate { return &GitHubGate{} }

// wait is why GitHub may not be asked now (nil when it may): the pause after its rate
// limit, or less than a fifth of its points left (until they are reset, at most an hour).
func (g *GitHubGate) wait(now time.Time) *WaitError {
	g.mu.Lock()
	defer g.mu.Unlock()
	if now.Before(g.until) {
		return &WaitError{RetryAfter: g.until.Sub(now), Why: tGitHubPaused}
	}
	if g.rate.Low(now) {
		return &WaitError{RetryAfter: g.rate.ResetAt.Sub(now), Why: tGitHubLow}
	}
	return nil
}

// limited starts (or doubles) the pause after GitHub's rate limit: a minute, doubled on
// each limit in a row, at most 15 minutes, or until GitHub's time when that is later
// (within the same bound).
func (g *GitHubGate) limited(now, githubUntil time.Time) *WaitError {
	g.mu.Lock()
	defer g.mu.Unlock()
	d := minBackoff
	if g.backoff > 0 && now.Before(g.until.Add(maxBackoff)) {
		d = min(g.backoff*2, maxBackoff)
	}
	until := now.Add(d)
	if githubUntil.After(until) {
		until = min64(githubUntil, now.Add(maxBackoff))
	}
	g.backoff, g.until = d, until
	return &WaitError{RetryAfter: until.Sub(now), Why: tGitHubPausing}
}

// pauseUntil pauses GitHub's readings until t (at most an hour from now), when that is
// later than the pause now: a reading that stopped for few points left.
func (g *GitHubGate) pauseUntil(now, t time.Time) {
	t = min64(t, now.Add(crossMaxRateReset))
	g.mu.Lock()
	defer g.mu.Unlock()
	if t.After(g.until) {
		g.until = t
	}
}

// seed starts g with the pause recorded elsewhere (the status's gap file).
func (g *GitHubGate) seed(until time.Time, backoff time.Duration) {
	g.mu.Lock()
	g.until, g.backoff = until, backoff
	g.mu.Unlock()
}

// state is the pause and its length, and GitHub's points as last seen.
func (g *GitHubGate) state() (until time.Time, backoff time.Duration, rate review.GitHubRate) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.until, g.backoff, g.rate
}

// saw keeps GitHub's points as last seen, their reset at most an hour after now.
func (g *GitHubGate) saw(now time.Time, r review.GitHubRate) {
	if !r.Known {
		return
	}
	r.ResetAt = min64(r.ResetAt, now.Add(crossMaxRateReset))
	g.mu.Lock()
	g.rate = r
	g.mu.Unlock()
}

// hourLeft is why the others' pull requests may not be read now (nil when they may):
// this hour's points used up. The hour begins at the first reading after the last one
// ended.
func (g *GitHubGate) hourLeft(now time.Time) *WaitError {
	g.mu.Lock()
	defer g.mu.Unlock()
	end := g.hourFrom.Add(othersHour)
	if g.hourFrom.IsZero() || !now.Before(end) || now.Before(g.hourFrom) {
		return nil
	}
	if g.hourSpent >= othersHourPoints {
		return &WaitError{RetryAfter: end.Sub(now), Why: tHourUsedUp}
	}
	return nil
}

// spend counts points the others' readings used at now.
func (g *GitHubGate) spend(now time.Time, points int) {
	if points <= 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.hourFrom.IsZero() || !now.Before(g.hourFrom.Add(othersHour)) || now.Before(g.hourFrom) {
		g.hourFrom, g.hourSpent = now, 0
	}
	g.hourSpent = min(g.hourSpent+points, 1<<30)
}
