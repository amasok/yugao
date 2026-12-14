package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// OwnerReposReader reads an owner's repositories, or one owner/name, from GitHub
// (ghsync): it only reads.
type OwnerReposReader interface {
	OwnerRepos(ctx context.Context, owner string) (review.OwnerRepos, review.GitHubRate, error)
	OneRepo(ctx context.Context, owner, name string) (review.OwnerRepos, review.GitHubRate, error)
}

// The bounds of the search (openspec/changes/ghq-anywhere/design-github.md 2 章).
const (
	repoSearchGap     = 60 * time.Second // between two readings of the same owner
	repoSearchKept    = 64               // readings kept in memory
	repoSearchTimeout = 60 * time.Second // ten pages
	maxSearchQuery    = 140              // owner/name
)

var (
	tSearchWhat    = i18n.New("owner か owner/name を打ってください", "type an owner or an owner/name")
	tSearchRunning = i18n.New("%s を読んでいます", "reading %s")
)

// RepoSearch reads an owner's repositories for the registration (design-github.md 1・2 章):
// the same owner (or owner/name) is not read again within a minute (the last reading,
// kept in memory, is given), and GitHub's pause is shared with the cross-repo view's
// readings (GitHubGate). What it reads is kept nowhere but in memory.
type RepoSearch struct {
	reader OwnerReposReader
	clock  Clock
	gate   *GitHubGate

	mu      sync.Mutex
	kept    map[string]keptSearch // lower-case query → its last reading
	reading map[string]bool
}

type keptSearch struct {
	at  time.Time
	got review.OwnerRepos
	err *review.OwnerReadError // an owner not found is kept as a reading
}

// NewRepoSearch is the search with reader, sharing gate's pause (a gate of its own when
// nil).
func NewRepoSearch(reader OwnerReposReader, clock Clock, gate *GitHubGate) *RepoSearch {
	if gate == nil {
		gate = NewGitHubGate()
	}
	return &RepoSearch{reader: reader, clock: clock, gate: gate, kept: map[string]keptSearch{}, reading: map[string]bool{}}
}

// ParseRepoQuery splits what was typed into an owner and, for owner/name, a name: ok is
// false when it is of neither form (GitHub is then not asked).
func ParseRepoQuery(q string) (owner, name string, ok bool) {
	q = strings.TrimSpace(q)
	if q == "" || len(q) > maxSearchQuery {
		return "", "", false
	}
	owner, name, slash := strings.Cut(q, "/")
	if !validOwnerLogin(owner) {
		return "", "", false
	}
	if slash && !validRepoName(name) {
		return "", "", false
	}
	return owner, name, true
}

func validOwnerLogin(s string) bool {
	if s == "" || len(s) > 39 || s[0] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-') {
			return false
		}
	}
	return true
}

func validRepoName(s string) bool {
	if s == "" || len(s) > 100 || s == "." || s == ".." || strings.HasSuffix(strings.ToLower(s), ".git") {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// Search reads the repositories of query (an owner, or owner/name), with the archived
// ones when withArchived. It is refused (a *WaitError) during GitHub's pause and while
// less than a fifth of its points are left; a reading that stops for few points left
// pauses GitHub's readings until they are reset.
func (s *RepoSearch) Search(ctx context.Context, query string, withArchived bool) (readmodel.OwnerRepos, error) {
	owner, name, ok := ParseRepoQuery(query)
	if !ok {
		return readmodel.OwnerRepos{}, i18n.Errorf(tSearchWhat)
	}
	key := strings.ToLower(owner)
	if name != "" {
		key += "/" + strings.ToLower(name)
	}
	now := s.clock.Now()
	s.mu.Lock()
	if k, ok := s.kept[key]; ok && now.Sub(k.at) < repoSearchGap && !now.Before(k.at) {
		s.mu.Unlock()
		if k.err != nil {
			return readmodel.OwnerRepos{}, k.err
		}
		out := readmodel.OwnerReposOf(k.got, k.at, withArchived)
		out.Kept = true
		return out, nil
	}
	if s.reading[key] {
		s.mu.Unlock()
		return readmodel.OwnerRepos{}, i18n.Errorf(tSearchRunning, key)
	}
	s.reading[key] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.reading, key)
		s.mu.Unlock()
	}()

	if w := s.gate.wait(now); w != nil {
		return readmodel.OwnerRepos{}, w
	}
	ctx, cancel := context.WithTimeout(ctx, repoSearchTimeout)
	defer cancel()
	var (
		got  review.OwnerRepos
		rate review.GitHubRate
		err  error
	)
	if name == "" {
		got, rate, err = s.reader.OwnerRepos(ctx, owner)
	} else {
		got, rate, err = s.reader.OneRepo(ctx, owner, name)
	}
	s.gate.saw(s.clock.Now(), rate)
	var rl *review.RateLimitedError
	if errors.As(err, &rl) {
		return readmodel.OwnerRepos{}, s.gate.limited(s.clock.Now(), rl.Until)
	}
	var oe *review.OwnerReadError
	if errors.As(err, &oe) {
		if !oe.SSO { // an SSO refused may be let in at once (gh auth refresh)
			s.keep(key, keptSearch{at: now, err: oe})
		}
		return readmodel.OwnerRepos{}, oe
	}
	if err != nil {
		return readmodel.OwnerRepos{}, err
	}
	if got.Low && rate.Known {
		s.gate.pauseUntil(s.clock.Now(), rate.ResetAt)
	}
	s.keep(key, keptSearch{at: now, got: got})
	return readmodel.OwnerReposOf(got, now, withArchived), nil
}

// keep keeps k as key's last reading, dropping the oldest beyond repoSearchKept.
func (s *RepoSearch) keep(key string, k keptSearch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kept[key] = k
	for len(s.kept) > repoSearchKept {
		oldest := ""
		for q, v := range s.kept {
			if oldest == "" || v.at.Before(s.kept[oldest].at) {
				oldest = q
			}
		}
		delete(s.kept, oldest)
	}
}
