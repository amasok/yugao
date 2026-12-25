package app

import (
	"context"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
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
	// watch is the record of the agents' waits (WithWatchers; nil: none); watchHere is the
	// owner/name the repository's store sends to, for a repository with no registration
	// (nil: none).
	watch     WatchLog
	watchHere func(context.Context) string
	// autoRequest is the user's setting [agent] auto_request (WithAutoRequest; nil: off).
	autoRequest func() string
}

// StatusAsk is what a status reads besides the stores.
type StatusAsk struct {
	Reviews bool // the other people's pull requests, from GitHub (WithReviews)
	Planned bool // the planned branches (WithPlanned), never from GitHub
	// Watchers: the agents waiting on the repositories read (WithWatchers), from the state
	// folder's file only.
	Watchers bool
	// Repo and Author filter what was read (openspec/changes/archive/2026-12-10-cross-organize/design.md 6
	// 章), as the cross-repo view's r and u do: Repo a registered name (a folder's status
	// only), Author readmodel.AuthorMe or a login. Neither changes what is read.
	Repo   string
	Author string
}

// The errors of a status's filters (design-read.md 6 章): given before anything is read.
var (
	ErrStatusRepoInRepo    = i18n.Errorf(tStatusRepoInRepo)
	ErrStatusRepoUnknown   = i18n.Errorf(tStatusRepoUnknown)
	ErrStatusRepoAmbiguous = i18n.Errorf(tStatusRepoAmbiguous)
	ErrStatusBadAuthor     = i18n.Errorf(tStatusBadAuthor)
)

// maxStatusRepo is the longest --repo name (characters) a registered name may be;
// maxStatusRepoKey bounds a full registration key (path or owner/name).
const (
	maxStatusRepo    = 100
	maxStatusRepoKey = 4096
)

// statusAuthor is author made the filter's value: "" none, readmodel.AuthorMe, or a login
// of GitHub's form (ErrStatusBadAuthor else).
func statusAuthor(author string) (string, error) {
	switch {
	case author == "":
		return "", nil
	case strings.EqualFold(author, readmodel.AuthorMe):
		return readmodel.AuthorMe, nil
	case review.ValidLogin(author):
		return author, nil
	}
	return "", ErrStatusBadAuthor
}

// statusRepo checks the filter's repo against reg: a registration key (path or
// owner/name) or an unambiguous registered name, safe to show as it is. It returns the
// matched entry's RepoKey.
func statusRepo(repo string, reg Registration) (string, error) {
	if repo == "" {
		return "", nil
	}
	if termsafe.Visible(repo) != repo || reg.Refused != "" {
		return "", ErrStatusRepoUnknown
	}
	n := utf8.RuneCountInString(repo)
	for _, r := range reg.Repos {
		hasKey := r.Key != "" || r.Path != "" || r.GitHub != ""
		limit := maxStatusRepo
		if hasKey {
			limit = maxStatusRepoKey
		}
		if n <= limit && r.RepoKey() == repo {
			return r.RepoKey(), nil
		}
	}
	if n > maxStatusRepo {
		return "", ErrStatusRepoUnknown
	}
	var matched RegisteredRepo
	hits := 0
	for _, r := range reg.Repos {
		if r.Name == repo {
			matched = r
			hits++
		}
	}
	switch hits {
	case 0:
		return "", ErrStatusRepoUnknown
	case 1:
		return matched.RepoKey(), nil
	default:
		return "", ErrStatusRepoAmbiguous
	}
}

// reviewsRepoKey is the key the reviews' rows of the registration key repoKey carry: an
// owner/name registered more than once is read once, its rows keyed by the first entry
// with it (Cross.othersRead), so the filter of a later entry is that first one's.
func reviewsRepoKey(repoKey string, reg Registration) string {
	gh := ""
	for _, r := range reg.Repos {
		if r.RepoKey() == repoKey {
			gh = r.GitHub
			break
		}
	}
	if repoKey == "" || gh == "" {
		return repoKey
	}
	for _, r := range reg.Repos {
		if !r.Duplicate && strings.EqualFold(r.GitHub, gh) {
			return r.RepoKey()
		}
	}
	return repoKey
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
// It never asks GitHub: the reviews are read only when asked (ReadWith).
func (s *Status) Read(ctx context.Context) (readmodel.Status, error) {
	return s.ReadWith(ctx, StatusAsk{})
}

// ReadWith is Read with what ask asks for besides: the reviews (Status.Reviews), read
// alongside the stores with the reader given by WithReviews (without one, they are
// unavailable, ErrNoReviewRepo, and GitHub is not asked), and the planned branches
// (Status.Planned) read with the reader given by WithPlanned (without one, they are
// unavailable: ErrNoPlannedPlace).
//
// Its filters (ask.Repo, ask.Author) are checked before anything is read, and applied to
// what was read before it is cut to its bounds: Filter says them.
func (s *Status) ReadWith(ctx context.Context, ask StatusAsk) (readmodel.Status, error) {
	out, err := s.readWith(ctx, ask)
	if err != nil {
		return out, err
	}
	if s.autoRequest != nil && s.autoRequest() == readmodel.AutoRequestReply {
		out.AutoRequest = readmodel.AutoRequestReply
	}
	if !ask.Watchers {
		return out, nil
	}
	// The watchers of the repositories read (design-status.md 10.5): only read, after them.
	var scopes []string
	for _, r := range out.Repos {
		if r.Scope != "" {
			scopes = append(scopes, r.Scope)
		}
	}
	// A repository with no registration has no row scope: its waits were written with the
	// owner/name its store sends to (watchStart), which is read here then.
	if len(scopes) == 0 && s.mode == readmodel.StatusRepo && s.watch != nil && s.watchHere != nil {
		if h := s.watchHere(ctx); h != "" {
			scopes = append(scopes, h)
		}
	}
	out.Watchers = watchersOf(s.watch, scopes, s.clock.Now())
	return out, nil
}

// WithWatchers gives the status the record of the agents' waits, read when asked for
// (StatusAsk.Watchers; without it, none are).
//
// here, for a repository's status, is the owner/name its store sends to, used when the
// repository has no registration (nil: none).
func (s *Status) WithWatchers(log WatchLog, here func(context.Context) string) *Status {
	s.watch = log
	s.watchHere = here
	return s
}

// WithAutoRequest gives the status the user's setting [agent] auto_request, read at each
// status (without it, it is off): the value only.
func (s *Status) WithAutoRequest(mode func() string) *Status {
	s.autoRequest = mode
	return s
}

// readWith is ReadWith without the watchers and the setting.
func (s *Status) readWith(ctx context.Context, ask StatusAsk) (readmodel.Status, error) {
	if ask.Repo != "" && s.mode != readmodel.StatusFolder {
		return readmodel.Status{}, ErrStatusRepoInRepo
	}
	author, err := statusAuthor(ask.Author)
	if err != nil {
		return readmodel.Status{}, err
	}
	reg, err := s.repos.Load(ctx)
	if err != nil {
		return readmodel.Status{}, err
	}
	repoKey, err := statusRepo(ask.Repo, reg)
	if err != nil {
		return readmodel.Status{}, err
	}
	var reviews <-chan reviewsResult
	if ask.Reviews {
		reviews = s.readReviews(ctx)
	}
	var planned <-chan readmodel.StatusPlanned
	if ask.Planned {
		planned = s.readPlanned(ctx)
	}
	note := reg.Refused
	if note == "" && reg.FromFolders && reg.Unmovable.Unusable != "" {
		note = tFoldersUnusableStatus.F(i18n.Default(), reg.Unmovable.Unusable)
	}
	if note == "" && len(reg.Repos) == 0 && s.mode == readmodel.StatusFolder {
		note = statusNoRepos()
	}
	var targetRepos []RegisteredRepo
	if reg.Refused == "" {
		targetRepos = reg.Repos
	}
	repos := s.read(ctx, targetRepos)
	var got reviewsResult
	if reviews != nil {
		got = <-reviews
	}
	var pl *readmodel.StatusPlanned
	if planned != nil {
		p := <-planned
		pl = &p
	}
	var mine []readmodel.MinePR
	var mineNotes []readmodel.RepoNote
	var origPL readmodel.StatusPlanned
	var matchedMine []readmodel.MinePR
	if reviews != nil && got.ok {
		mine, mineNotes = readmodel.UnlinkedMine(got.others, repos)
		if pl != nil {
			origPL = *pl
			var updated readmodel.StatusPlanned
			matchedMine, updated = readmodel.ApplyMinePlanned(mine, origPL)
			mine = matchedMine
			pl = &updated
		}
	}
	// The summaries are of what was read before the reviews and the planned branches are
	// cut to their bounds, as screen 1's (the TUI's mineRows).
	var sumOthers *readmodel.Others
	if reviews != nil && got.ok {
		sumOthers = &got.others
	}
	// The stacks of the changes (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.3), with the pull
	// requests of GitHub's lists when they were read: nothing more is asked of GitHub.
	readmodel.StackRepos(repos, sumOthers)
	sumMine, sumPL := mine, pl
	filter := readmodel.CrossFilter{Repo: repoKey, Author: author}
	if !filter.Active() {
		out := readmodel.StatusOf(s.mode, repos, s.clock.Now(), note)
		summarize(&out, sumOthers, sumMine, sumPL)
		if reviews != nil {
			if got.ok {
				r := readmodel.ReviewsWithMine(got.others, repos, mine, mineNotes)
				out.Reviews = &r
				if pl != nil && len(r.Mine) < len(matchedMine) {
					_, updated := readmodel.ApplyMinePlanned(r.Mine, origPL)
					pl = &updated
				}
			} else {
				out.Reviews = &got.notRead
			}
		}
		if pl != nil {
			out.Planned = pl
		}
		return out, nil
	}
	// The viewer is known only from the reviews read: an author equal to it is "@me".
	m := readmodel.FilterCross(filter, got.others.Viewer)
	out := readmodel.StatusOf(s.mode, readmodel.FilterStatusRepos(repos, m), s.clock.Now(), note)
	out.Filter = &readmodel.StatusFilter{Repo: ask.Repo, Author: author}
	mr := m
	if rk := reviewsRepoKey(repoKey, reg); rk != repoKey {
		mr = readmodel.FilterCross(readmodel.CrossFilter{Repo: rk, Author: author}, got.others.Viewer)
	}
	summarizeFiltered(&out, repos, sumOthers, sumMine, sumPL, m, mr)
	if reviews != nil {
		if got.ok {
			r, before := readmodel.ReviewsFilteredWithMine(got.others, repos, mine, mineNotes, mr)
			out.Reviews, out.Filter.Before = &r, &before
			if pl != nil && len(r.Mine) < len(matchedMine) {
				_, updated := readmodel.ApplyMinePlanned(r.Mine, origPL)
				pl = &updated
			}
		} else {
			out.Reviews = &got.notRead
		}
	}
	if pl != nil {
		p := readmodel.FilterPlanned(*pl, m)
		out.Planned = &p
	}
	return out, nil
}

// summarize gives each of out's repositories its summary: the counts of screen 1 of the
// cross-repo view, made by the same SummarizeRepos (openspec/changes/archive/2026-12-15-cross-repo-first
// design.md 6). others nil: GitHub not read; planned nil: the planned branches not read.
func summarize(out *readmodel.Status, others *readmodel.Others, mine []readmodel.MinePR, planned *readmodel.StatusPlanned) {
	attachSummaries(out, readmodel.SummarizeRepos(out.Repos, others, mine, planned))
}

// summarizeFiltered is summarize of what passed the filters (m; mr for the reviews' rows).
// A count not known of all that was read stays not known: a filter that leaves out the
// unreadable clone of an owner/name does not make its own pull requests known (0).
func summarizeFiltered(out *readmodel.Status, all []readmodel.CrossRepo, others *readmodel.Others, mine []readmodel.MinePR,
	planned *readmodel.StatusPlanned, m, mr readmodel.CrossMatch) {
	type notKnown struct{ asks, mine, planned bool }
	unknown := map[string]notKnown{} // by key: the counts not known of an entry of it
	for _, s := range readmodel.SummarizeRepos(all, others, mine, planned) {
		u := unknown[s.Key]
		u.asks = u.asks || s.Asks == nil || s.AsksYou == nil
		u.mine = u.mine || s.Mine == nil
		u.planned = u.planned || s.Planned == nil
		unknown[s.Key] = u
	}
	var fo *readmodel.Others
	if others != nil {
		o := readmodel.FilterOthers(*others, mr)
		fo = &o
	}
	var fp *readmodel.StatusPlanned
	if planned != nil {
		p := readmodel.FilterPlanned(*planned, m)
		fp = &p
	}
	sums := readmodel.SummarizeRepos(out.Repos, fo, readmodel.FilterMine(mine, mr), fp)
	for i := range sums {
		s, u := &sums[i], unknown[sums[i].Key]
		if u.asks {
			s.Asks, s.AsksYou = nil, nil
		}
		if u.mine {
			s.Mine = nil
		}
		if u.planned {
			s.Planned = nil
		}
		s.Regroup()
	}
	attachSummaries(out, sums)
}

// attachSummaries puts sums on out's repositories by their keys.
func attachSummaries(out *readmodel.Status, sums []readmodel.RepoSummary) {
	// Keyed by registration; two entries of one key keep their order (the sort is stable).
	by := make(map[string][]int, len(sums))
	for i, x := range sums {
		by[x.Key] = append(by[x.Key], i)
	}
	for i := range out.Repos {
		k := out.Repos[i].RepoKey()
		if q := by[k]; len(q) > 0 {
			out.Repos[i].Summary = &sums[q[0]]
			by[k] = q[1:]
		}
	}
}

// read reads repos, at most peekMax each and allMax in all: one not read in time is
// "読めません: 時間切れ". The readings left behind write only to their own channel.
func (s *Status) read(ctx context.Context, targetRepos []RegisteredRepo) []readmodel.CrossRepo {
	ctx, cancel := context.WithTimeout(ctx, s.allMax)
	defer cancel()
	out := make([]readmodel.CrossRepo, len(targetRepos))
	type got struct {
		i int
		r readmodel.CrossRepo
	}
	results := make(chan got, len(targetRepos))
	sem := make(chan struct{}, CrossPeekers)
	var wg sync.WaitGroup
	for i, r := range targetRepos {
		rk := r.RepoKey()
		switch {
		case r.Duplicate:
			out[i] = readmodel.CrossRepo{
				Key:    rk,
				Name:   r.Name,
				GitHub: r.GitHub,
				Status: readmodel.CrossUnreadable,
				Reason: termsafe.TextOf(tDuplicateRepo.In(i18n.Default())),
				ReadAt: s.clock.Now(),
			}
			continue
		case r.Form == FormMissing:
			out[i] = readmodel.CrossRepo{
				Key:    rk,
				Name:   r.Name,
				GitHub: r.GitHub,
				Status: readmodel.CrossMissing,
				Reason: termsafe.TextOf(tMissingLocal.In(i18n.Default())),
				ReadAt: s.clock.Now(),
			}
			continue
		}
		out[i] = readmodel.CrossRepo{
			Key:    rk,
			Name:   r.Name,
			GitHub: r.GitHub,
			Bare:   r.Form == FormBare,
			Status: readmodel.CrossUnreadable,
			Reason: termsafe.TextOf(statusTimeout()),
			ReadAt: s.clock.Now(),
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			if gotRepo, ok := s.peek(ctx, rk); ok {
				results <- got{i, gotRepo}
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
			res := s.words(g.r)
			reg := targetRepos[g.i]
			res.Key = reg.RepoKey()
			if reg.Name != "" {
				res.Name = reg.Name
			} else if res.Name == "" {
				res.Name = res.Key
			}
			res.GitHub = reg.GitHub
			if reg.Form == FormBare {
				res.Bare = true
			}
			out[g.i] = res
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
		r.Reason = termsafe.TextOf(statusOlder())
	case readmodel.CrossNewer:
		r.Reason = termsafe.TextOf(statusNewer())
	case "":
		r.Status, r.Reason = readmodel.CrossUnreadable, termsafe.TextOf(statusTimeout())
	}
	if r.ReadAt.IsZero() {
		r.ReadAt = s.clock.Now()
	}
	return r
}
