package webui

import (
	"context"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// The cleanup after a merge approved in the browser (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 2・3.7 章): what the screen chose is signed in the merge's approval, and
// done by the server's process once GitHub said it merged, then again each minute while the
// section is open for what was left (the use case stops trying ten minutes after the
// merge).

// Cleaner does what the merges' approvals say to clean up (*app.Cleanup). It takes nothing
// from the browser.
type Cleaner interface {
	Run(ctx context.Context, by actor.Actor) (readmodel.CleanupResult, error)
}

var _ Cleaner = (*app.Cleanup)(nil)

// CleanupPoll is how often what was left of the cleanups is looked at again.
const CleanupPoll = time.Minute

// sendAndClean sends what is queued in repo, does the cleanup of the merges among items (the
// places idx, approved just now), and writes how both went in results.
func (s *Server) sendAndClean(ctx context.Context, repo Repo, items []sessionItem, idx []int, results []result) {
	l := s.opt.Lang
	merges := slices.ContainsFunc(idx, func(i int) bool { return items[i].kind == readmodel.ScreenMerge })
	if merges {
		// From before the merge is made: the look each minute would take its steps, and how
		// they went would not be said here.
		s.cleanMu.Lock()
		defer s.cleanMu.Unlock()
	}
	state, msg, branches := s.send(ctx, repo)
	for _, i := range idx {
		results[i].SentState = state
		results[i].Message = tApprovedThen.F(l, msg)
	}
	if !merges {
		return
	}
	res, err := s.clean(ctx, repo)
	if err != nil {
		s.logT(tLogCleanup, err)
	}
	res = res.WithBranches(branches)
	for _, i := range idx {
		if items[i].kind != readmodel.ScreenMerge {
			continue
		}
		mine := readmodel.CleanupResult{}
		for _, c := range res.Changes {
			if string(c.ChangeID) == items[i].change {
				mine.Changes = append(mine.Changes, c)
			}
		}
		line, _ := mine.Line(l)
		switch {
		case err != nil:
			line = joinWords(line, tCleanFailed.F(l, errWords(l, err)))
		case res.Left:
			line = joinWords(line, tCleanLeft.In(l))
		}
		results[i].Cleanup = line
	}
}

func joinWords(a, b string) string {
	if a == "" {
		return b
	}
	return a + "  " + b
}

// clean runs repo's cleanup, unless it is being let go.
func (s *Server) clean(ctx context.Context, repo Repo) (readmodel.CleanupResult, error) {
	c := repo.Cleanup()
	if c == nil {
		return readmodel.CleanupResult{}, nil
	}
	release, ok := repo.Use()
	if !ok {
		return readmodel.CleanupResult{}, nil
	}
	defer release()
	return c.Run(ctx, web)
}

// cleanAgain looks again, each minute, at what is left to clean up in the open sections.
func (s *Server) cleanAgain() {
	poll := s.opt.CleanupPoll
	if poll <= 0 {
		poll = CleanupPoll
	}
	t := time.NewTicker(poll)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
		s.mu.Lock()
		if s.stopped {
			s.mu.Unlock()
			return
		}
		var open []Repo
		for _, sec := range s.sections {
			if sec.open() {
				open = append(open, sec.repo)
			}
		}
		s.work.Add(1) // under mu: the stop waits for it
		s.mu.Unlock()
		for _, repo := range open {
			if !s.cleanMu.TryLock() {
				break // an approval's merge is being sent and cleaned up: the next time
			}
			_, err := s.clean(s.ctx, repo)
			s.cleanMu.Unlock()
			if err != nil && s.ctx.Err() == nil {
				s.logT(tLogCleanup, err)
			}
		}
		s.work.Done()
	}
}
