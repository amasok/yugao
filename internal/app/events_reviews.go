package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// GitHub's news for `yugao events --follow --reviews` (#197,
// openspec/changes/archive/2026-12-17-external-tools design-reviews.md): the reading of `status --reviews`
// (GatedOthers) every interval, each compared with the pull requests seen before. The
// first reading is the base and prints nothing. What was seen is kept in memory only.

// The interval of the readings (design-reviews.md, 決めること 5).
const (
	ReviewsIntervalDefault = 5 * time.Minute
	ReviewsIntervalMin     = 2 * time.Minute
	ReviewsIntervalMax     = 60 * time.Minute
	// reviewsWatchPerHour is the GitHub queries the watch may take in an hour: half of the
	// agents' readings (approvalkey.AgentSyncsPerHour), the rest left to the agents.
	reviewsWatchPerHour = 15
	// maxReviewLines bounds the lines of one reading; those beyond are counted in a "more".
	maxReviewLines = 100
)

// reviewsInterval is requested made long enough that readings of queries GitHub queries
// each take at most reviewsWatchPerHour of them an hour (whole minutes).
func reviewsInterval(requested time.Duration, queries int) time.Duration {
	need := time.Duration(max(queries, 0)) * time.Hour / reviewsWatchPerHour
	if r := need % time.Minute; r != 0 {
		need += time.Minute - r
	}
	return max(requested, need)
}

// prKey is a pull request: its repository's owner/name (lower case) and number.
type prKey struct {
	repo   string
	number int
}

// mineCounts are the reviews and comments of one of the viewer's own pull requests.
type mineCounts struct{ reviews, comments int }

// seenSet is what the readings so far saw: the other people's open pull requests, those
// asked of the viewer or a team of theirs, the viewer's own with their counts, the
// repositories read once (whose pull requests are known) and the greatest number seen of
// each.
type seenSet struct {
	opened map[prKey]bool
	asked  map[prKey]bool
	mine   map[prKey]mineCounts
	repos  map[string]bool
	maxNum map[string]int
	// searched are the owners whose searches of the requests were once read whole: until
	// then their requests are only taken in (the base).
	searched map[string]bool
}

func newSeenSet() seenSet {
	return seenSet{opened: map[prKey]bool{}, asked: map[prKey]bool{}, mine: map[prKey]mineCounts{},
		repos: map[string]bool{}, maxNum: map[string]int{}, searched: map[string]bool{}}
}

func (s seenSet) clone() seenSet {
	out := newSeenSet()
	for k, v := range s.opened {
		out.opened[k] = v
	}
	for k, v := range s.asked {
		out.asked[k] = v
	}
	for k, v := range s.mine {
		out.mine[k] = v
	}
	for k, v := range s.repos {
		out.repos[k] = v
	}
	for k, v := range s.maxNum {
		out.maxNum[k] = v
	}
	for k, v := range s.searched {
		out.searched[k] = v
	}
	return out
}

// dropGone forgets the repositories cur says are no longer registered: when every
// repository registered was asked (none beyond the bound, no owner cut), those not in
// cur.ReadRepos are gone. What is seen does not grow with the repositories once read.
func (s seenSet) dropGone(cur readmodel.Others, rg readRanges) {
	if cur.ReadRepos == nil || cur.MoreRepos > 0 || len(rg.cut) > 0 {
		return
	}
	gone := func(repo string) bool { return !cur.ReadRepos[repo] }
	for k := range s.opened {
		if gone(k.repo) {
			delete(s.opened, k)
		}
	}
	for k := range s.asked {
		if gone(k.repo) {
			delete(s.asked, k)
		}
	}
	for k := range s.mine {
		if gone(k.repo) {
			delete(s.mine, k)
		}
	}
	for r := range s.repos {
		if gone(r) {
			delete(s.repos, r)
		}
	}
	for r := range s.maxNum {
		if gone(r) {
			delete(s.maxNum, r)
		}
	}
	owners := map[string]bool{}
	for r := range cur.ReadRepos {
		owners[ownerOfScope(r)] = true
	}
	for o := range s.searched {
		if !owners[o] {
			delete(s.searched, o)
		}
	}
}

// readRanges is what a reading read in full, by repository (lower case owner/name): its
// list of open pull requests, the searches of the requests, the search of the viewer's own.
type readRanges struct {
	cur  readmodel.Others
	cut  map[string]bool // owners cut for the queries' budget (lower case)
	bad  map[string]bool // repositories whose list could not be read
	more map[string]bool // repositories with more open pull requests than were read
}

func rangesOf(cur readmodel.Others) readRanges {
	r := readRanges{cur: cur, cut: map[string]bool{}, bad: map[string]bool{}, more: map[string]bool{}}
	for _, n := range cur.Notes {
		k := strings.ToLower(n.Scope)
		switch n.Kind {
		case readmodel.NoteOwnerCut:
			r.cut[k] = true
		case readmodel.NoteUnreadable:
			r.bad[k] = true
		case readmodel.NoteMore:
			r.more[k] = true
		}
	}
	return r
}

// ownerOfScope is the owner of an owner/name (lower case as given).
func ownerOfScope(repo string) string {
	owner, _, _ := strings.Cut(repo, "/")
	return owner
}

// asked is whether the reading asked GitHub of repo at all.
func (r readRanges) asked(repo string) bool {
	if repo == "" || r.cut[ownerOfScope(repo)] {
		return false
	}
	if r.cur.ReadRepos == nil {
		return r.cur.MoreRepos == 0
	}
	return r.cur.ReadRepos[repo]
}

// listed is whether repo's list was read (perhaps only its newest).
func (r readRanges) listed(repo string) bool { return r.asked(repo) && !r.bad[repo] }

// openedFull is whether every open pull request of repo was read: none cut at the
// reading's bound either.
func (r readRanges) openedFull(repo string) bool {
	return r.listed(repo) && !r.more[repo] && !r.cur.PRsCut
}

// askedFull is whether every request of repo was read: its owner's searches whole, and
// none of the requests cut at the reading's bound (they come first: a pull request asked
// of no one kept means all the requests were).
func (r readRanges) askedFull(repo string) bool {
	c := r.cur
	if !r.asked(repo) {
		return false
	}
	if c.PRsCut {
		none := false
		for _, p := range c.PRs {
			none = none || p.Ask == "none"
		}
		if !none {
			return false
		}
	}
	if c.SearchPartial != nil {
		return !c.SearchPartial[ownerOfScope(repo)]
	}
	return c.DirectNote == "" && c.TeamNote == "" && c.DirectMore == 0 && c.TeamMore == 0
}

// mineFull is whether every open pull request of the viewer's in repo was read.
func (r readRanges) mineFull(repo string) bool {
	c := r.cur
	if !r.asked(repo) || c.MineCut {
		return false
	}
	if c.MinePartialOf != nil {
		return !c.MinePartialOf[ownerOfScope(repo)]
	}
	return c.MineNote == "" && !c.MinePartial
}

// diffReviews compares cur with what was seen (design-reviews.md): the lines of the
// requests, the other people's pull requests and the viewer's own pull requests' reviews
// and comments that are new, at most maxReviewLines and a "more", and what is seen now.
// What is seen now is seen and what cur read, a pull request taken out only when the
// range it is of (its repository's list, the searches) was read in full without it: one
// that comes back from a range not read (an owner cut, a search failed, more than were
// read) is not printed again. A repository not read before is only taken in.
func diffReviews(seen seenSet, cur readmodel.Others) ([]readmodel.EventLine, seenSet) {
	at := cur.ReadAt
	rg := rangesOf(cur)
	next := seen.clone()
	var lines []readmodel.EventLine
	nowOpened, nowAsked, nowMine := map[prKey]bool{}, map[prKey]bool{}, map[prKey]bool{}
	for _, p := range cur.PRs {
		k := prKey{repo: strings.ToLower(p.Scope), number: p.Number}
		if k.repo == "" || p.Number <= 0 {
			continue
		}
		known := seen.repos[k.repo]
		// Beyond what was read, only a number greater than any seen is new: an older one
		// may have come back into what is read.
		newer := p.Number > seen.maxNum[k.repo]
		ask := p.Ask == "direct" || p.Ask == "team"
		nowOpened[k] = true
		next.opened[k] = true
		if ask {
			nowAsked[k] = true
			next.asked[k] = true
		}
		switch {
		case !known:
		case ask && !seen.asked[k] && seen.searched[ownerOfScope(k.repo)] && (rg.askedFull(k.repo) || newer):
			team := ""
			if p.Ask == "team" && len(p.ViewerTeams) > 0 {
				team = string(p.ViewerTeams[0]) // the viewer's team asked; left out when not known
			}
			lines = append(lines, readmodel.EventReviewRequestedLine(at, p.Scope, p.Number, string(p.Title), string(p.Author), p.Ask == "team", team))
		case !seen.opened[k] && (rg.openedFull(k.repo) || newer):
			lines = append(lines, readmodel.EventPROpenedLine(at, p.Scope, p.Number, string(p.Title), string(p.Author)))
		}
	}
	for _, m := range cur.Mine {
		k := prKey{repo: strings.ToLower(m.Scope), number: m.Number}
		if k.repo == "" || m.Number <= 0 {
			continue
		}
		nowMine[k] = true
		c := mineCounts{reviews: max(m.Reviews, 0), comments: max(m.Comments, 0)}
		if old, ok := seen.mine[k]; ok {
			dr, dc := max(c.reviews-old.reviews, 0), max(c.comments-old.comments, 0)
			if dr > 0 || dc > 0 {
				lines = append(lines, readmodel.EventMyPRActivityLine(at, m.Scope, m.Number, string(m.Title), dr, dc))
			}
		}
		next.mine[k] = c
	}
	for k := range seen.opened {
		if !nowOpened[k] && rg.openedFull(k.repo) {
			delete(next.opened, k)
		}
	}
	for k := range seen.asked {
		if !nowAsked[k] && rg.askedFull(k.repo) {
			delete(next.asked, k)
		}
	}
	for k := range seen.mine {
		if !nowMine[k] && rg.mineFull(k.repo) {
			delete(next.mine, k)
		}
	}
	// The repositories read: their pull requests are known from now on.
	for _, p := range cur.PRs {
		if k := strings.ToLower(p.Scope); k != "" {
			next.maxNum[k] = max(next.maxNum[k], p.Number)
		}
	}
	for _, m := range cur.Mine {
		if k := strings.ToLower(m.Scope); k != "" {
			next.maxNum[k] = max(next.maxNum[k], m.Number)
		}
	}
	for repo := range cur.ReadRepos {
		if rg.listed(repo) {
			next.repos[repo] = true
		}
		// The owner's requests are known once its searches were read whole.
		if rg.askedFull(repo) {
			next.searched[ownerOfScope(repo)] = true
		}
	}
	next.dropGone(cur, rg)
	if len(lines) > maxReviewLines {
		more := len(lines) - maxReviewLines
		lines = append(lines[:maxReviewLines:maxReviewLines], readmodel.EventMoreLine(at, more))
	}
	return lines, next
}

// ReviewsSource is the reading the watch makes (GatedOthers): Read reads GitHub, Queries
// says how many queries a reading of the registration as it is now takes.
type ReviewsSource interface {
	Read(ctx context.Context) (readmodel.Others, error)
	Queries(ctx context.Context) (int, error)
}

var _ ReviewsSource = (*GatedOthers)(nil)

// ReviewsWatch reads GitHub's news every interval (design-reviews.md).
type ReviewsWatch struct {
	src       ReviewsSource
	requested time.Duration
	clock     Clock
	sleep     func(ctx context.Context, d time.Duration) error
}

// NewReviewsWatch watches src every requested (ReviewsIntervalMin to ReviewsIntervalMax),
// made longer for the queries a reading takes.
func NewReviewsWatch(src ReviewsSource, requested time.Duration, clock Clock) *ReviewsWatch {
	requested = min(max(requested, ReviewsIntervalMin), ReviewsIntervalMax)
	return &ReviewsWatch{src: src, requested: requested, clock: clock, sleep: sleepCtx}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// retryAfter is how long err says to wait for GitHub's reading limit (0 when it is not one).
func retryAfter(err error) (time.Duration, bool) {
	var w *WaitError
	var lim *AgentLimitError
	switch {
	case errors.As(err, &w):
		return w.RetryAfter, true
	case errors.As(err, &lim):
		return lim.RetryAfter, true
	}
	return 0, false
}

// Run reads until ctx is done (nil then): the lines to emit (an error from it ends the
// watch with it), the other errors of a reading to warn (each once while it lasts).
func (w *ReviewsWatch) Run(ctx context.Context, emit func(readmodel.EventLine) error, warn func(termsafe.Text)) error {
	seen := newSeenSet()
	var announced time.Duration
	waiting := false
	var warned termsafe.Text
	for {
		// A registration that cannot be read now keeps the interval it had.
		interval := max(announced, w.requested)
		if q, err := w.src.Queries(ctx); err == nil {
			interval = reviewsInterval(w.requested, q)
		}
		if (announced == 0 && interval != w.requested) || (announced != 0 && interval != announced) {
			if err := emit(readmodel.EventIntervalLine(w.clock.Now(), interval, w.requested)); err != nil {
				return err
			}
		}
		announced = interval
		pause := interval
		o, err := w.src.Read(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if retry, ok := retryAfter(err); ok {
			// GitHub is read again after the wait, or the interval when it is longer: the
			// line says when.
			pause = max(pause, retry)
			if !waiting {
				if err := emit(readmodel.EventWaitLine(w.clock.Now(), pause)); err != nil {
					return err
				}
				waiting = true
			}
		} else if err != nil {
			waiting = false
			if t := termsafe.ErrorText(err).Clip(300); t != warned {
				warn(t)
				warned = t
			}
		} else {
			waiting, warned = false, ""
			var lines []readmodel.EventLine
			lines, seen = diffReviews(seen, o)
			for _, l := range lines {
				if err := emit(l); err != nil {
					return err
				}
			}
		}
		if w.sleep(ctx, pause) != nil {
			return nil
		}
	}
}
