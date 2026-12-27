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
// places idx, approved just now), and writes how both went in results. It gives those GitHub
// is at still: the merges of a stack, to be followed.
func (s *Server) sendAndClean(ctx context.Context, repo Repo, items []sessionItem, idx []int, results []result) (waits []int) {
	l := s.opt.Lang
	merges := slices.ContainsFunc(idx, func(i int) bool { return items[i].kind == readmodel.ScreenMerge })
	if merges {
		// From before the merge is made: the look each minute would take its steps, and how
		// they went would not be said here.
		s.cleanMu.Lock()
		defer s.cleanMu.Unlock()
	}
	res, went := s.send(ctx, repo)
	branches, layers := res.Branches, false
	for _, i := range idx {
		state, msg := went(changesOf(items[i]))
		results[i].SentState = state
		results[i].Message = tApprovedThen.F(l, msg)
		if w, at := stackWords(l, items[i], res); w != "" {
			results[i].Message, results[i].Waiting = w, at
			if at {
				waits = append(waits, i)
			}
			layers = layers || !at
		}
	}
	if !merges {
		return nil
	}
	if layers {
		branches = append(slices.Clone(branches), s.tidyStack(ctx, repo)...)
	}
	lines := s.cleanedUp(ctx, repo, items, branches)
	for _, i := range idx {
		if items[i].kind == readmodel.ScreenMerge && !results[i].Waiting {
			results[i].Cleanup = lines(i)
		}
	}
	return waits
}

// cleanedUp runs repo's cleanup and gives how that of the merge items[i] went, in words,
// with how GitHub's branches did. cleanMu is held.
func (s *Server) cleanedUp(ctx context.Context, repo Repo, items []sessionItem, branches []readmodel.CleanupChange) func(i int) string {
	l := s.opt.Lang
	res, err := s.clean(ctx, repo)
	if err != nil {
		s.logT(tLogCleanup, err)
	}
	res = res.WithBranches(branches)
	return func(i int) string {
		of := changesOf(items[i])
		mine := readmodel.CleanupResult{}
		for _, c := range res.Changes {
			if slices.Contains(of, string(c.ChangeID)) {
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
		return line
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
		if !s.lookAgain() {
			return
		}
	}
}

// lookAgain is one look of cleanAgain's: false once the server stopped.
func (s *Server) lookAgain() bool {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return false
	}
	var open []Repo
	looks := map[Repo]bool{}
	for _, sec := range s.sections {
		// (a merge followed is cleaned up after by who follows it)
		if sec.open() && s.following[sec.repo] == 0 {
			open = append(open, sec.repo)
			looks[sec.repo] = s.looks[sec.repo]
		}
	}
	s.work.Add(1) // under mu: the stop waits for it
	s.mu.Unlock()
	defer s.work.Done()
	for _, repo := range open {
		if !s.cleanMu.TryLock() {
			break // an approval's merge is being sent and cleaned up: the next time
		}
		if looks[repo] || s.mergesLeft(repo) {
			s.tidyStack(s.ctx, repo)
		}
		_, err := s.clean(s.ctx, repo)
		s.cleanMu.Unlock()
		if err != nil && s.ctx.Err() == nil {
			s.logT(tLogCleanup, err)
		}
	}
	return true
}
