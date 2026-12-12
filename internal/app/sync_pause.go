package app

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// The pause of the sync while GitHub's rate limit is waited out (ADR 0103 の 6).

// BackoffError is a sync refused while GitHub's rate limit is waited out. Received: this
// very call was refused by GitHub (a 429 or a secondary rate limit), not by a pause
// already recorded (in this process or in the store, which a sandbox can write).
type BackoffError struct {
	RetryAfter time.Duration
	Received   bool
}

func (e *BackoffError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *BackoffError) Localize(l i18n.Lang) string {
	m := max(int((e.RetryAfter+time.Minute-1)/time.Minute), 1)
	return tBackoffMinutes.N(l, m, m)
}

// pause is how long syncs are still paused for: the later of this process's pause and the
// store's, the store's capped at maxBackoff from now (a sandbox may write a time far
// ahead).
func (s *Sync) pause(tx ReadTx, now time.Time) (time.Duration, error) {
	s.mu.Lock()
	until := s.until
	s.mu.Unlock()
	if u, _, ok, err := tx.Backoff(); err != nil {
		return 0, err
	} else if ok {
		if u.After(now.Add(maxBackoff)) {
			u = now.Add(maxBackoff)
		}
		if u.After(until) {
			until = u
		}
	}
	if until.After(now) {
		return until.Sub(now), nil
	}
	return 0, nil
}

// paused records GitHub's rate limit: no sync for a minute, doubled on each limit in a
// row, at most 15 minutes (ADR 0103 の 6), or until GitHub's time when that is later
// (within the same bound). The pause is shared through the store and kept in memory.
func (s *Sync) paused(ctx context.Context, githubUntil time.Time) error {
	now := s.now()
	s.mu.Lock()
	d := minBackoff
	if s.backoff > 0 && now.Before(s.until.Add(maxBackoff)) {
		d = min(s.backoff*2, maxBackoff)
	}
	until := now.Add(d)
	if githubUntil.After(until) {
		until = min64(githubUntil, now.Add(maxBackoff))
	}
	s.backoff, s.until = d, until
	s.mu.Unlock()
	_ = s.store.Update(ctx, func(tx Tx) error {
		return tx.SetBackoff(until, int(d/time.Second))
	})
	return &BackoffError{RetryAfter: until.Sub(now), Received: true}
}

// resumed forgets the pause, in this process (the store's row is cleared by the caller, in
// its transaction).
func (s *Sync) resumed() {
	s.mu.Lock()
	s.until, s.backoff = time.Time{}, 0
	s.mu.Unlock()
}

func min64(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
