package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"

	"github.com/amasok/yugao/internal/readmodel"
)

// The GitHub news of list_events {reviews: true} (#215, openspec/changes/archive/2026-12-18-hub-feed design.md
// 2.3・2.5): what one reading saw is kept in memory only, by scope, under a random name the
// cursor's GitHub part carries; the next reading is compared with it as `events --follow
// --reviews` compares its readings (diffReviews). Nothing is written to a store or a file.

// maxFeedBases is how many lists one scope keeps: the oldest made goes first.
const maxFeedBases = 4

// FeedRead is one reading of the news: the lines (GitHub's news, a gap, a wait or an
// unavailable), the name for the cursor's GitHub part ("" none), and whether there are
// news or a gap (the caller does not wait for the store's events then).
type FeedRead struct {
	Lines  []readmodel.EventLine
	GitHub string
	News   bool
}

// ReviewsFeed keeps the lists of the GitHub news by scope (the MCP server holds one).
type ReviewsFeed struct {
	clock Clock
	newID func() string

	mu     sync.Mutex
	scopes map[string]*feedScope
}

// feedScope is one scope's lists, oldest first, and its turn: one reading at a time.
type feedScope struct {
	turn  chan struct{}
	bases []feedBase
}

type feedBase struct {
	id   string
	seen seenSet
}

// NewReviewsFeed is a feed on clock, naming its lists with newID (nil: 12 hexadecimal
// digits from crypto/rand). A name not of readmodel.ValidFeedID is not given out.
func NewReviewsFeed(clock Clock, newID func() string) *ReviewsFeed {
	if newID == nil {
		newID = randomFeedID
	}
	return &ReviewsFeed{clock: clock, newID: newID, scopes: map[string]*feedScope{}}
}

// randomFeedID is 6 random bytes in hexadecimal.
func randomFeedID() string {
	var b [readmodel.FeedIDLen / 2]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read does not fail (Go 1.24)
	return hex.EncodeToString(b[:])
}

func (f *ReviewsFeed) scope(key string) *feedScope {
	f.mu.Lock()
	defer f.mu.Unlock()
	sc, ok := f.scopes[key]
	if !ok {
		sc = &feedScope{turn: make(chan struct{}, 1)}
		f.scopes[key] = sc
	}
	return sc
}

// Read reads GitHub once with read and compares it with the list of scope named gh (the
// name from the cursor's GitHub part, "" none). With that list: the news, and a new name
// for what is seen now (the list named gh is kept). Without (none, unknown, of another
// scope, or gone): no news but a GitHub gap line, and a new name. Not read: a wait line
// for GitHub's reading limit, else an unavailable line (unavailable or failed, as
// get_status's reviews.state; no error's text), gh given back and no list changed.
// Readings of one scope go one at a time (the second gets the gap's wait).
// scope is kept for as long as the feed lives: the caller passes only a scope it has
// checked (a repository it allows, or ""), so their number stays bounded.
func (f *ReviewsFeed) Read(ctx context.Context, scope, gh string, read func(context.Context) (readmodel.Others, error)) FeedRead {
	sc := f.scope(scope)
	select {
	case sc.turn <- struct{}{}:
	case <-ctx.Done():
		return FeedRead{Lines: []readmodel.EventLine{readmodel.EventUnavailableLine(f.clock.Now(), readmodel.ReviewsFailed)}, GitHub: gh}
	}
	defer func() { <-sc.turn }()

	o, err := read(ctx)
	now := f.clock.Now()
	if err != nil {
		if retry, ok := retryAfter(err); ok {
			return FeedRead{Lines: []readmodel.EventLine{readmodel.EventWaitLine(now, retry)}, GitHub: gh}
		}
		return FeedRead{Lines: []readmodel.EventLine{readmodel.EventUnavailableLine(now, reviewsNotRead(err).State)}, GitHub: gh}
	}
	if i := sc.find(gh); i >= 0 {
		lines, next := diffReviews(sc.bases[i].seen, o)
		id, ok := sc.add(f.newID, next)
		if !ok {
			return FeedRead{Lines: []readmodel.EventLine{readmodel.EventUnavailableLine(now, readmodel.ReviewsFailed)}, GitHub: gh}
		}
		return FeedRead{Lines: lines, GitHub: id, News: len(lines) > 0}
	}
	_, next := diffReviews(newSeenSet(), o)
	id, ok := sc.add(f.newID, next)
	if !ok {
		return FeedRead{Lines: []readmodel.EventLine{readmodel.EventUnavailableLine(now, readmodel.ReviewsFailed)}, GitHub: gh}
	}
	return FeedRead{Lines: []readmodel.EventLine{readmodel.EventGitHubGapLine(now, othersGap)}, GitHub: id, News: true}
}

// find is the index of the list named gh, -1 none.
func (sc *feedScope) find(gh string) int {
	if gh == "" {
		return -1
	}
	for i, b := range sc.bases {
		if b.id == gh {
			return i
		}
	}
	return -1
}

// add keeps seen under a new name (false when newID gave none of the form): a list of
// the same name goes, then the oldest when there are maxFeedBases.
func (sc *feedScope) add(newID func() string, seen seenSet) (string, bool) {
	id := newID()
	if !readmodel.ValidFeedID(id) {
		return "", false
	}
	if i := sc.find(id); i >= 0 {
		sc.bases = append(sc.bases[:i], sc.bases[i+1:]...)
	}
	if len(sc.bases) >= maxFeedBases {
		sc.bases = append(sc.bases[:0], sc.bases[len(sc.bases)-maxFeedBases+1:]...)
	}
	sc.bases = append(sc.bases, feedBase{id: id, seen: seen})
	return id, true
}
