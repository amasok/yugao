package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The status's reviews (openspec/changes/archive/2026-12-08-status-reviews design.md 2・3 章): the other
// people's open pull requests of the registered repositories (folders.toml's owner/name
// only), read from GitHub only when asked for, at most once a minute for the same scope
// across processes (the gap's file, OthersGate), and kept nowhere.

// StatusReviewsReader reads the other people's open pull requests for a status.
type StatusReviewsReader interface {
	Read(ctx context.Context) (readmodel.Others, error)
}

// ReviewsReaderFunc makes a function a StatusReviewsReader.
type ReviewsReaderFunc func(ctx context.Context) (readmodel.Others, error)

func (f ReviewsReaderFunc) Read(ctx context.Context) (readmodel.Others, error) { return f(ctx) }

// OthersRecord is what the gap's file keeps: each scope's last reading (its key a hash),
// each entry point's last refusal of organization teams, the pause after GitHub's rate
// limit and its length, and GitHub's points.
type OthersRecord struct {
	Reads      map[string]time.Time
	OrgRefused map[string]time.Time
	Until      time.Time
	Backoff    time.Duration
	Rate       review.GitHubRate
}

// OthersGate is the gap's file (approvalkey.OthersGate, outside the repository). Update
// reads the record under the file's lock, gives it to fn and writes it back when fn
// returns true. Any error (no lock, a broken file, a file inside the repository) means
// GitHub is not to be asked.
type OthersGate interface {
	Update(ctx context.Context, fn func(r *OthersRecord) bool) error
}

// ErrNoReviewRepo is a status's reviews with nothing to read: no registered repository
// with an owner/name (design.md 2 章). GitHub is not asked.
var ErrNoReviewRepo = i18n.Errorf(tNoReviewRepo)

// The bounds of the reviews (design.md 3 章, ghq-anywhere design.md 7 章).
const (
	reviewsMaxUntil      = maxBackoff
	reviewsMaxReset      = crossMaxRateReset
	maxStatusReviewRepos = 100
	// reviewsWait bounds the wait for the reading: the gap's lock (3 s) and the reading
	// (othersTimeout).
	reviewsWait    = othersTimeout + 5*time.Second
	orgRefusedHold = 24 * time.Hour
)

// The entry points, part of a scope's key: an agent's get_status does not use the
// dashboard's minute.
const (
	reviewsCLI = "cli"
	reviewsMCP = "mcp"
)

// unavailableError is why the reviews were not read: nothing to read, the gap's file.
type unavailableError struct{ why string }

func (e *unavailableError) Error() string { return e.why }

// WithReviews gives the status the reader of its reviews (StatusAsk.Reviews).
func (s *Status) WithReviews(r StatusReviewsReader) *Status {
	s.reviews = r
	return s
}

// reviewsResult is a reading of the reviews: others when ok, else why not (notRead).
type reviewsResult struct {
	ok      bool
	others  readmodel.Others
	notRead readmodel.StatusReviews
}

// readReviews reads the reviews alongside the stores, at most reviewsWait.
func (s *Status) readReviews(ctx context.Context) <-chan reviewsResult {
	ch := make(chan reviewsResult, 1)
	if s.reviews == nil {
		ch <- reviewsResult{notRead: reviewsNotRead(ErrNoReviewRepo)}
		return ch
	}
	go func() {
		o, err := s.boundedReviews(ctx)
		switch {
		case err == nil:
			ch <- reviewsResult{ok: true, others: o}
		case errors.Is(err, errReviewsTimedOut):
			ch <- reviewsResult{notRead: readmodel.ReviewsNotRead(readmodel.ReviewsFailed, statusTimeout(), 0)}
		default:
			ch <- reviewsResult{notRead: reviewsNotRead(err)}
		}
	}()
	return ch
}

// errReviewsTimedOut is a reading of the reviews not back within reviewsMax or ctx.
var errReviewsTimedOut = errors.New("reviews: timed out")

// ReadReviews reads the reviews as a status's reviews: true does (the same reader, the
// same bounds of time and ctx, the same gap and limits), for list_events's GitHub news
// (hub-feed design.md 2.5). ErrNoReviewRepo when the status has no reader of them; a
// reading not back in time is an error of context.DeadlineExceeded.
func (s *Status) ReadReviews(ctx context.Context) (readmodel.Others, error) {
	if s.reviews == nil {
		return readmodel.Others{}, ErrNoReviewRepo
	}
	o, err := s.boundedReviews(ctx)
	if errors.Is(err, errReviewsTimedOut) {
		return readmodel.Others{}, fmt.Errorf("%w: %w", errReviewsTimedOut, context.DeadlineExceeded)
	}
	return o, err
}

// boundedReviews is s.reviews's reading, given up after reviewsMax or when ctx is done
// (errReviewsTimedOut): a reader that does not stop does not hold the caller.
func (s *Status) boundedReviews(ctx context.Context) (readmodel.Others, error) {
	ctx, cancel := context.WithTimeout(ctx, s.reviewsMax)
	defer cancel()
	type got struct {
		o   readmodel.Others
		err error
	}
	res := make(chan got, 1)
	go func() {
		o, err := s.reviews.Read(ctx)
		res <- got{o, err}
	}()
	select {
	case g := <-res:
		return g.o, g.err
	case <-ctx.Done():
		return readmodel.Others{}, errReviewsTimedOut
	}
}

// reviewsNotRead is the reviews' state for err.
func reviewsNotRead(err error) readmodel.StatusReviews {
	var w *WaitError
	var lim *AgentLimitError
	var un *unavailableError
	switch {
	case errors.As(err, &w):
		return readmodel.ReviewsNotRead(readmodel.ReviewsWait, clipReason(w.Why.In(i18n.Default())), w.RetryAfter)
	case errors.As(err, &lim):
		return readmodel.ReviewsNotRead(readmodel.ReviewsWait, clipReason(lim.Message), lim.RetryAfter)
	case errors.Is(err, ErrNoReviewRepo):
		return readmodel.ReviewsNotRead(readmodel.ReviewsUnavailable, ErrNoReviewRepo.Error(), 0)
	case errors.Is(err, outbox.ErrNoGH):
		return readmodel.ReviewsNotRead(readmodel.ReviewsUnavailable, tReviewsNoTokenGH.In(i18n.Default()), 0)
	case errors.Is(err, outbox.ErrNotLoggedIn):
		return readmodel.ReviewsNotRead(readmodel.ReviewsUnavailable, tReviewsNoToken.In(i18n.Default()), 0)
	case errors.As(err, &un):
		return readmodel.ReviewsNotRead(readmodel.ReviewsUnavailable, clipReason(un.why), 0)
	case errors.Is(err, context.DeadlineExceeded):
		return readmodel.ReviewsNotRead(readmodel.ReviewsFailed, statusTimeout(), 0)
	}
	return readmodel.ReviewsNotRead(readmodel.ReviewsFailed, clipReason(err.Error()), 0)
}

// GatedOthers reads the other people's open pull requests of a status's registered
// repositories for the CLI (`yugao status --reviews`), each scope at most once a minute
// across processes (the gap's file), and not while GitHub's pause or low points last.
type GatedOthers struct {
	repos  StatusRepos
	others OthersPRs
	gate   OthersGate
	clock  Clock
	budget *QueryBudget
}

// QueryBudget is the hourly count of GitHub queries a CLI reading uses (ghq-anywhere
// design.md 7 章: one GraphQL query is one of the agents' readings): a reading needs at
// most Max of them, and the n it needs are checked (Check) and taken (Take) at once,
// before GitHub is asked. Either returns *AgentLimitError when n do not fit.
type QueryBudget struct {
	Max   int
	Check func(n int) error
	Take  func(n int) error
}

// readingQueries is how many GraphQL queries reading repos takes (ghsync.OthersPRs): the
// viewer, the repositories ten to a query and a search per owner.
func readingQueries(repos []RegisteredRepo) int {
	return 1 + (len(repos)+reposPerQuery-1)/reposPerQuery + len(ownersOf(repos))
}

// reposPerQuery is github.MaxRepoBatch: the repositories one query reads.
const reposPerQuery = 10

// ownersOf is the owners of repos (lower case) in the order they first appear.
func ownersOf(repos []RegisteredRepo) []string {
	var out []string
	seen := map[string]bool{}
	for _, x := range repos {
		o, _, _ := strings.Cut(strings.ToLower(x.GitHub), "/")
		if !seen[o] {
			seen[o] = true
			out = append(out, o)
		}
	}
	return out
}

// fitQueries cuts repos, the owner that comes last first (all its repositories), until
// reading them takes at most max queries (one more kept for a search tried again without
// the organization teams). It returns those kept and the owners cut with how many of
// their repositories were.
func fitQueries(repos []RegisteredRepo, max int) ([]RegisteredRepo, []cutOwner) {
	var cut []cutOwner
	for len(repos) > 0 && readingQueries(repos)+1 > max {
		owners := ownersOf(repos)
		last := owners[len(owners)-1]
		var kept []RegisteredRepo
		c := cutOwner{}
		for _, x := range repos {
			o, _, _ := strings.Cut(strings.ToLower(x.GitHub), "/")
			if o == last {
				if c.owner == "" {
					c.owner, _, _ = strings.Cut(x.GitHub, "/")
				}
				c.repos++
				continue
			}
			kept = append(kept, x)
		}
		repos = kept
		cut = append(cut, c)
	}
	slices.Reverse(cut)
	return repos, cut
}

// cutOwner is an owner whose repositories a reading did not read for the query budget.
type cutOwner struct {
	owner string
	repos int
}

// NewGatedOthers reads the repositories of repos that have an owner/name, with others,
// through gate.
func NewGatedOthers(repos StatusRepos, others OthersPRs, gate OthersGate, clock Clock) *GatedOthers {
	return &GatedOthers{repos: repos, others: others, gate: gate, clock: clock}
}

// WithQueryBudget counts the reading's GitHub queries in b: the repositories are cut, the
// owner that comes last first, to fit b.Max, and the queries are checked and taken before
// GitHub is asked.
func (g *GatedOthers) WithQueryBudget(b QueryBudget) *GatedOthers {
	g.budget = &b
	return g
}

// Read reads them: ErrNoReviewRepo when there are none, a *WaitError within the gap.
func (g *GatedOthers) Read(ctx context.Context) (readmodel.Others, error) {
	reg, err := g.repos.Load(ctx)
	if err != nil {
		return readmodel.Others{}, &unavailableError{why: err.Error()}
	}
	if reg.Refused != "" {
		return readmodel.Others{}, &unavailableError{why: reg.Refused}
	}
	o, _, err := gatedRead(ctx, gatedReading{entry: reviewsCLI, repos: reg.Repos, others: g.others, gate: g.gate, clock: g.clock, budget: g.budget})
	return o, err
}

// AgentOthers reads the other people's open pull requests of this repository for an
// agent's get_status (design.md 3.3): only of the owner/name the user registered for it
// (named name), counted as one of the agents' readings of GitHub (agentTake) only when
// GitHub is asked.
func (s *Sync) AgentOthers(ctx context.Context, name string) (readmodel.Others, error) {
	if s.agentOthers == nil || s.agentGate == nil || s.agents == nil || s.registered == nil {
		return readmodel.Others{}, ErrNoReviewRepo
	}
	reg, err := s.registered.RegisteredRepo(ctx)
	if err != nil {
		return readmodel.Others{}, &unavailableError{why: err.Error()}
	}
	if reg == "" {
		return readmodel.Others{}, ErrNoReviewRepo
	}
	o, rate, err := gatedRead(ctx, gatedReading{entry: reviewsMCP, repos: []RegisteredRepo{{Name: name, GitHub: reg}},
		others: s.agentOthers, gate: s.agentGate, clock: s.clock, take: s.agentTake})
	if rate.Known {
		s.mu.Lock()
		s.rate = rate
		s.mu.Unlock()
	}
	return o, err
}

// WithAgentOthers lets an agent's get_status read the other people's open pull requests
// of the registered repository with others, through gate (the MCP server).
func (s *Sync) WithAgentOthers(others OthersPRs, gate OthersGate) *Sync {
	s.agentOthers, s.agentGate = others, gate
	return s
}

// OthersReady is an OthersPRs that can say, without asking GitHub, whether it has a token
// (outbox.ErrNoGH, ErrNotLoggedIn when not): an agent's reading is not counted without one.
type OthersReady interface {
	Ready(ctx context.Context) error
}

// gatedReading is one reading through the gap's file.
type gatedReading struct {
	entry  string
	repos  []RegisteredRepo
	others OthersPRs
	gate   OthersGate
	clock  Clock
	// budget counts the reading's queries (the CLI's), all of them at once under the
	// gap's lock: checked before the token, taken when the reading is recorded.
	budget *QueryBudget
	// take counts the reading (an agent's), after the gap is checked and before it is
	// recorded: a refusal uses no gap.
	take func(now time.Time) error
}

// plannedRepos are the repositories of regs a reading reads: those with an owner/name,
// each once, at most maxStatusReviewRepos, cut to fit budget (when not nil). moreRepos is
// how many were left out, cut the owners cut for budget. ErrNoReviewRepo when there are
// none, an *unavailableError when none fits budget.
func plannedRepos(regs []RegisteredRepo, budget *QueryBudget) (repos []RegisteredRepo, moreRepos int, cut []cutOwner, err error) {
	seen := map[string]bool{}
	for _, x := range regs {
		if x.Duplicate {
			continue
		}
		k := strings.ToLower(x.GitHub)
		if x.GitHub == "" || seen[k] {
			continue
		}
		seen[k] = true
		repos = append(repos, x)
	}
	if len(repos) == 0 {
		return nil, 0, nil, ErrNoReviewRepo
	}
	if len(repos) > maxStatusReviewRepos {
		moreRepos = len(repos) - maxStatusReviewRepos
		repos = repos[:maxStatusReviewRepos]
	}
	if budget != nil {
		repos, cut = fitQueries(repos, budget.Max)
		for _, c := range cut {
			moreRepos += c.repos
		}
		if len(repos) == 0 {
			return nil, 0, nil, &unavailableError{why: tReviewsQueriesOver.F(i18n.Default(), budget.Max)}
		}
	}
	return repos, moreRepos, cut, nil
}

// Queries is how many GitHub queries a reading of the registration as it is now takes
// (readingQueries of the repositories it would read), without asking GitHub.
func (g *GatedOthers) Queries(ctx context.Context) (int, error) {
	reg, err := g.repos.Load(ctx)
	if err != nil {
		return 0, &unavailableError{why: err.Error()}
	}
	if reg.Refused != "" {
		return 0, &unavailableError{why: reg.Refused}
	}
	repos, _, _, err := plannedRepos(reg.Repos, g.budget)
	if err != nil {
		return 0, err
	}
	return readingQueries(repos), nil
}

// gatedRead reads r.repos' owner/names: the gap, GitHub's pause and points are checked
// under the file's lock, and the reading recorded there before GitHub is asked; after,
// GitHub's points and pause are written.
func gatedRead(ctx context.Context, r gatedReading) (readmodel.Others, review.GitHubRate, error) {
	repos, moreRepos, cut, err := plannedRepos(r.repos, r.budget)
	if err != nil {
		return readmodel.Others{}, review.GitHubRate{}, err
	}
	queries := readingQueries(repos)
	seen := map[string]bool{}
	for _, x := range repos {
		seen[strings.ToLower(x.GitHub)] = true
	}
	scope := scopeKey(r.entry, slices.Sorted(func(yield func(string) bool) {
		for k := range seen {
			if !yield(k) {
				return
			}
		}
	}))
	var wait *WaitError
	var until time.Time // the pause as recorded, at most reviewsMaxUntil ahead
	var backoff time.Duration
	var recorded time.Time // the reading's time written
	var skipOrg, hadOrgRefused bool
	// check checks the gap under the file's lock and, when record, counts the reading
	// (r.take) and records it there, under the same lock: two readings at once do not both
	// count when only one of them is let through (issue #83).
	check := func(record bool) error {
		wait = nil
		var takeErr error
		err := r.gate.Update(ctx, func(x *OthersRecord) bool {
			// Now is taken under the lock: one taken before waiting for it would be
			// before the time the holder wrote, and seem a clock set back.
			now := r.clock.Now()
			// A pause or a reset further ahead than they can be (a clock set back, a file
			// written so) is cut, and kept cut: it does not wait hours.
			bounded := boundPause(now, x)
			until, backoff = x.Until, min(max(x.Backoff, 0), maxBackoff)
			t, had := x.OrgRefused[r.entry]
			hadOrgRefused = had
			skipOrg = had && !now.Before(t) && now.Sub(t) < orgRefusedHold
			if wait = gapWait(now, x, scope); wait != nil {
				return bounded
			}
			if r.budget != nil && !record {
				if takeErr = r.budget.Check(queries); takeErr != nil {
					return bounded
				}
			}
			if !record {
				return bounded
			}
			if r.budget != nil {
				if takeErr = r.budget.Take(queries); takeErr != nil {
					return bounded
				}
			}
			if r.take != nil {
				if takeErr = r.take(now); takeErr != nil {
					return bounded
				}
			}
			if x.Reads == nil {
				x.Reads = map[string]time.Time{}
			}
			x.Reads[scope], recorded = now, now
			return true
		})
		if err != nil {
			return &unavailableError{why: tReviewsUnread.F(i18n.Default(), err.Error())}
		}
		if wait != nil {
			return wait
		}
		if takeErr != nil {
			var lim *AgentLimitError
			if !errors.As(takeErr, &lim) {
				// The agents' count's file could not be used: not read, as the gap's.
				takeErr = &unavailableError{why: clipReason(takeErr.Error())}
			}
			return takeErr
		}
		return nil
	}
	if r.take != nil || r.budget != nil {
		// An agent's reading is counted only when GitHub is to be asked: the gap first, then
		// the token (no token: not counted, issue #83), then the count with the gap again.
		if err := check(false); err != nil {
			return readmodel.Others{}, review.GitHubRate{}, err
		}
		if rd, ok := r.others.(OthersReady); ok {
			if err := rd.Ready(ctx); err != nil {
				return readmodel.Others{}, review.GitHubRate{}, err
			}
		}
	}
	if err := check(true); err != nil {
		return readmodel.Others{}, review.GitHubRate{}, err
	}

	c := NewCross(fixedRepos(repos), nil, r.others, nil, r.clock)
	c.seedPause(until, backoff)
	c.seedOrgRefused(skipOrg)
	o, err := c.Others(ctx)
	if err == nil {
		o.MoreRepos = moreRepos
		for _, c := range cut {
			o.Notes = append(o.Notes, readmodel.RepoNote{Repo: c.owner, Scope: c.owner, Kind: readmodel.NoteOwnerCut,
				Text: termsafe.TextOf(tReviewsOwnerCut.N(i18n.Default(), c.repos, c.repos, r.budget.Max))})
		}
	}
	after, afterBackoff, rate := c.pause()
	limited := !after.Equal(until) || afterBackoff != backoff
	refusedNow := !skipOrg && c.orgRefusedState()
	clearRefused := !skipOrg && err == nil && !refusedNow && hadOrgRefused
	// No token: GitHub was not asked, so the reading's time is taken back (the next call
	// says "gh auth login" again, and reads at once after logging in).
	noToken := errors.Is(err, outbox.ErrNotLoggedIn) || errors.Is(err, outbox.ErrNoGH)
	if limited || rate.Known || noToken || refusedNow || clearRefused {
		// The reading was made: a file that cannot be written now only loses the points.
		_ = r.gate.Update(ctx, func(x *OthersRecord) bool {
			if rate.Known {
				x.Rate = rate
			}
			// Another process's longer pause is kept.
			if limited && after.After(x.Until) {
				x.Until, x.Backoff = after, afterBackoff
			}
			if noToken && x.Reads[scope].Equal(recorded) {
				delete(x.Reads, scope)
			}
			if refusedNow {
				if x.OrgRefused == nil {
					x.OrgRefused = map[string]time.Time{}
				}
				x.OrgRefused[r.entry] = r.clock.Now().UTC()
			} else if clearRefused {
				delete(x.OrgRefused, r.entry)
			}
			return true
		})
	}
	return o, rate, err
}

// boundPause cuts rec's pause to reviewsMaxUntil and its points' reset to
// reviewsMaxReset after now, reporting whether it cut one.
func boundPause(now time.Time, rec *OthersRecord) bool {
	cut := false
	if u := now.Add(reviewsMaxUntil); rec.Until.After(u) {
		rec.Until, cut = u, true
	}
	if r := now.Add(reviewsMaxReset); rec.Rate.ResetAt.After(r) {
		rec.Rate.ResetAt, cut = r, true
	}
	return cut
}

// gapWait is why scope may not be read at now (nil when it may): read less than a minute
// ago, GitHub's pause, less than a fifth of its points. A reading ahead of now (a clock
// set back) is not a gap; rec's pause is bounded first (boundPause).
func gapWait(now time.Time, rec *OthersRecord, scope string) *WaitError {
	if t, ok := rec.Reads[scope]; ok && !now.Before(t) && now.Sub(t) < othersGap {
		return &WaitError{RetryAfter: othersGap - now.Sub(t), Why: tJustRead}
	}
	if now.Before(rec.Until) {
		return &WaitError{RetryAfter: rec.Until.Sub(now), Why: tGitHubPaused}
	}
	if rec.Rate.Low(now) {
		return &WaitError{RetryAfter: rec.Rate.ResetAt.Sub(now), Why: tGitHubLow}
	}
	return nil
}

// scopeKey is the hash of a reading's scope: its entry point and owner/names (lower case,
// sorted). The file keeps no name.
func scopeKey(entry string, repos []string) string {
	h := sha256.Sum256([]byte(entry + "\n" + strings.Join(repos, "\n")))
	return hex.EncodeToString(h[:])
}

// fixedRepos is a registration kept in memory, that registers nothing.
type fixedRepos []RegisteredRepo

func (f fixedRepos) Load(context.Context) (Registration, error) {
	return Registration{Repos: f}, nil
}
func (fixedRepos) Scan(context.Context) (Candidates, error)    { return Candidates{}, errOneRepo }
func (fixedRepos) Add(context.Context, []RegisteredRepo) error { return errOneRepo }
func (fixedRepos) Remove(context.Context, string) error        { return errOneRepo }
func (fixedRepos) SetWorktrees(context.Context, string) error  { return errOneRepo }
func (fixedRepos) Worktrees(context.Context, string, []string) (Worktrees, error) {
	return Worktrees{}, errOneRepo
}
