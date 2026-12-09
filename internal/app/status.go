package app

import (
	"context"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Status reads the state of the changes and their operations, only to read (`yugao
// status`, MCP get_status; openspec/changes/archive/2026-12-05-status-jsondesign.md 2・3 章): the
// repository it runs in, or the folder's registered repositories. It writes nothing,
// asks GitHub nothing and has no writer: every entry point gets the same. With
// WithReviews it reads the other people's pull requests too (status_reviews.go), and that
// reader writes the gap's file only.
type Status struct {
	mode   string
	repos  StatusRepos
	peeker Peeker
	clock  Clock
	// peekMax bounds the wait for one repository (a store a FIFO was put in place of),
	// allMax the wait for them all.
	peekMax, allMax time.Duration
	// reviews reads the reviews (nil: not asked for, and GitHub is not asked),
	// reviewsMax bounds the wait for them.
	reviews    StatusReviewsReader
	reviewsMax time.Duration
	// planned reads the planned branches (planned.go; nil: none to read).
	planned StatusPlannedReader
}

// StatusAsk is what a status reads besides the stores.
type StatusAsk struct {
	Reviews bool // the other people's pull requests, from GitHub (ReadWithReviews)
	Planned bool // the planned branches (WithPlanned), never from GitHub
}

// StatusRepos are the repositories a status reads: the folder's registration, or the one
// repository it runs in.
type StatusRepos interface {
	Load(ctx context.Context) (Registration, error)
}

// The bounds of a status (design.md 3 章).
const (
	statusPeekWait = crossPeekWait
	statusAllWait  = 30 * time.Second
)

// The words of a status that are not the cross-repo view's (design.md 3 章), in
// i18n.Default().
func statusNoRepos() string { return tStatusNoRepos.In(i18n.Default()) }
func statusOlder() string   { return tStatusOlder.In(i18n.Default()) }
func statusNewer() string   { return tStatusNewer.In(i18n.Default()) }
func statusTimeout() string { return tTimedOut.In(i18n.Default()) }

// NewStatus is the status of mode (readmodel.StatusRepo or StatusFolder) on repos, each
// read by peeker.
func NewStatus(mode string, repos StatusRepos, peeker Peeker, clock Clock) *Status {
	return &Status{mode: mode, repos: repos, peeker: peeker, clock: clock, peekMax: statusPeekWait, allMax: statusAllWait,
		reviewsMax: reviewsWait}
}

// Read reads every repository (CrossPeekers at once), in their order. A repository that
// cannot be read is a status row; the others are still read.
// It never asks GitHub: the reviews are ReadWithReviews's.
func (s *Status) Read(ctx context.Context) (readmodel.Status, error) {
	return s.ReadWith(ctx, StatusAsk{})
}

// ReadWithReviews is Read with the reviews (Status.Reviews), read alongside the stores
// with the reader given by WithReviews: without one, they are unavailable
// (ErrNoReviewRepo) and GitHub is not asked.
func (s *Status) ReadWithReviews(ctx context.Context) (readmodel.Status, error) {
	return s.ReadWith(ctx, StatusAsk{Reviews: true})
}

// ReadWith is Read with what ask asks for besides: the reviews as ReadWithReviews reads
// them, and the planned branches (Status.Planned) read with the reader given by
// WithPlanned (without one, they are unavailable: ErrNoPlannedPlace).
func (s *Status) ReadWith(ctx context.Context, ask StatusAsk) (readmodel.Status, error) {
	reg, err := s.repos.Load(ctx)
	if err != nil {
		return readmodel.Status{}, err
	}
	var reviews <-chan func([]readmodel.CrossRepo) readmodel.StatusReviews
	if ask.Reviews {
		reviews = s.readReviews(ctx)
	}
	var planned <-chan readmodel.StatusPlanned
	if ask.Planned {
		planned = s.readPlanned(ctx)
	}
	note := reg.Refused
	if note == "" && len(reg.Repos) == 0 && s.mode == readmodel.StatusFolder {
		note = statusNoRepos()
	}
	var names []string
	if reg.Refused == "" {
		for _, r := range reg.Repos {
			names = append(names, r.Name)
		}
	}
	repos := s.read(ctx, names)
	out := readmodel.StatusOf(s.mode, repos, s.clock.Now(), note)
	if reviews != nil {
		r := (<-reviews)(repos)
		out.Reviews = &r
	}
	if planned != nil {
		p := <-planned
		out.Planned = &p
	}
	return out, nil
}

// read reads names, at most peekMax each and allMax in all: one not read in time is
// "読めません: 時間切れ". The readings left behind write only to their own channel.
func (s *Status) read(ctx context.Context, names []string) []readmodel.CrossRepo {
	ctx, cancel := context.WithTimeout(ctx, s.allMax)
	defer cancel()
	out := make([]readmodel.CrossRepo, len(names))
	for i, n := range names {
		out[i] = readmodel.CrossRepo{Name: n, Status: readmodel.CrossUnreadable, Reason: statusTimeout(), ReadAt: s.clock.Now()}
	}
	type got struct {
		i int
		r readmodel.CrossRepo
	}
	results := make(chan got, len(names))
	sem := make(chan struct{}, CrossPeekers)
	var wg sync.WaitGroup
	for i, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			if r, ok := s.peek(ctx, n); ok {
				results <- got{i, r}
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	for {
		select {
		case g := <-results:
			out[g.i] = s.words(g.r)
		default:
			return out
		}
	}
}

// peek reads name, at most peekMax (false: not in time).
func (s *Status) peek(ctx context.Context, name string) (readmodel.CrossRepo, bool) {
	ch := make(chan readmodel.CrossRepo, 1)
	go func() {
		// A busy or late store is its status row (the error says only that it may be
		// tried again; a status does not try again).
		r, _ := s.peeker.Peek(ctx, name)
		ch <- r
	}()
	t := time.NewTimer(s.peekMax)
	defer t.Stop()
	select {
	case r := <-ch:
		return r, true
	case <-t.C:
		return readmodel.CrossRepo{}, false
	case <-ctx.Done():
		return readmodel.CrossRepo{}, false
	}
}

// words gives r the status's words where they are not the cross-repo view's: a status has
// no enter.
func (s *Status) words(r readmodel.CrossRepo) readmodel.CrossRepo {
	switch r.Status {
	case readmodel.CrossOlder:
		r.Reason = statusOlder()
	case readmodel.CrossNewer:
		r.Reason = statusNewer()
	case "":
		r.Status, r.Reason = readmodel.CrossUnreadable, statusTimeout()
	}
	if r.ReadAt.IsZero() {
		r.ReadAt = s.clock.Now()
	}
	return r
}
