package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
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

// The bounds of the search (openspec/changes/archive/2026-12-14-ghq-anywhere/design-github.md 2 章).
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

	// file and check are the CLI's (WithGapFile): the gap and GitHub's pause kept across
	// processes, and the agents' hourly count checked before GitHub is asked.
	file  OthersGate
	check func() error
}

// Gate is the pause s shares (the cross-repo view's, when it was given it).
func (s *RepoSearch) Gate() *GitHubGate { return s.gate }

// WithGapFile makes s keep, in file (repos-read.json, design-github.md 2 章), when each
// owner (lower case) was last read and GitHub's pause, so that the same owner is read at
// most once a minute across processes (the CLI's `yugao repos search`). check (nil: none)
// is asked, under the file's lock, whether one more of the agents' GitHub readings fits
// the hour (an *AgentLimitError when not): a refusal uses no gap.
func (s *RepoSearch) WithGapFile(file OthersGate, check func() error) *RepoSearch {
	s.file, s.check = file, check
	return s
}

// fileCheck checks the gap of key, GitHub's pause and points under the file's lock, and
// records the reading there before GitHub is asked; the recorded pause seeds s's gate.
// It returns the reading's time.
func (s *RepoSearch) fileCheck(ctx context.Context, key string) (time.Time, error) {
	var wait *WaitError
	var checkErr error
	var recorded time.Time
	err := s.file.Update(ctx, func(x *OthersRecord) bool {
		now := s.clock.Now()
		bounded := boundPause(now, x)
		if wait = gapWait(now, x, key); wait != nil {
			return bounded
		}
		if s.check != nil {
			if checkErr = s.check(); checkErr != nil {
				return bounded
			}
		}
		s.gate.seed(x.Until, min(max(x.Backoff, 0), maxBackoff))
		if x.Reads == nil {
			x.Reads = map[string]time.Time{}
		}
		x.Reads[key], recorded = now, now
		return true
	})
	switch {
	case err != nil:
		return time.Time{}, &unavailableError{why: tReviewsUnread.F(i18n.Default(), err.Error())}
	case wait != nil:
		return time.Time{}, wait
	case checkErr != nil:
		var lim *AgentLimitError
		if !errors.As(checkErr, &lim) {
			return time.Time{}, &unavailableError{why: clipReason(checkErr.Error())}
		}
		return time.Time{}, checkErr
	}
	return recorded, nil
}

// fileAfter writes GitHub's points and pause as s's gate has them after the reading of
// key recorded at recorded; with no token (GitHub was not asked), the reading's time is
// taken back.
func (s *RepoSearch) fileAfter(ctx context.Context, key string, recorded time.Time, readErr error) {
	until, backoff, rate := s.gate.state()
	noToken := errors.Is(readErr, outbox.ErrNotLoggedIn) || errors.Is(readErr, outbox.ErrNoGH)
	// The reading was made: a file that cannot be written now only loses the points.
	_ = s.file.Update(ctx, func(x *OthersRecord) bool {
		if rate.Known {
			x.Rate = rate
		}
		if until.After(x.Until) {
			x.Until, x.Backoff = until, backoff
		}
		if noToken && x.Reads[key].Equal(recorded) {
			delete(x.Reads, key)
		}
		return true
	})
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
func (s *RepoSearch) Search(ctx context.Context, query string, withArchived bool) (_ readmodel.OwnerRepos, retErr error) {
	owner, name, ok := ParseRepoQuery(query)
	if !ok {
		return readmodel.OwnerRepos{}, &UsageError{Err: i18n.Errorf(tSearchWhat)}
	}
	// The file's gap is the owner's (design-github.md 2 章: owners' names and times only,
	// no repository written to it); the readings kept in memory are query's.
	ownerKey := strings.ToLower(owner)
	key := ownerKey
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

	var recorded time.Time
	if s.file != nil {
		var err error
		if recorded, err = s.fileCheck(ctx, ownerKey); err != nil {
			return readmodel.OwnerRepos{}, err
		}
		now = recorded
	}
	if w := s.gate.wait(now); w != nil {
		return readmodel.OwnerRepos{}, w
	}
	if s.file != nil {
		fctx := context.WithoutCancel(ctx)
		defer func() { s.fileAfter(fctx, ownerKey, recorded, retErr) }()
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

// The CLI's `yugao repos` (openspec/changes/archive/2026-12-14-ghq-anywhere design-cli.md 1・2 章): what a
// command would change, shown on the user's terminal before they say yes.

// RepoAdd is a repository `yugao repos add` would register.
type RepoAdd struct {
	GitHub string
	// Path is the real path of its folder ("" when it is not on this computer); Shown is
	// Path with the home folder as ~ (for the terminal only).
	Path, Shown string
	// Local is readmodel.LocalOK, LocalBare or LocalMissing.
	Local string
	// Registered: the registration has it so already (nothing is written for it).
	Registered bool
}

// RepoPick is a registered repository named on the command line.
type RepoPick struct {
	// Key is the registration's key (never printed); Shown names it for the terminal.
	Key, Shown string
	GitHub     string
}

// PlacePlan is what `yugao repos set-worktrees --repo` would write
// (openspec/changes/archive/2026-12-15-mcp-repos-bare design-mcp.md 4.2): the places now and after, both
// whole, and what saving them would change besides.
type PlacePlan struct {
	Now, Next []string
	PlaceCheck
}

// RepoGet is what `yugao repos get` would run.
type RepoGet struct {
	GitHub string
	// Dest is where ghq is expected to put it (design-github.md 3 章), Shown with ~.
	Dest, Shown string
	// Command is the command line run, as it is shown.
	Command string
	// SizeKnown says whether DiskKiB (GitHub's diskUsage) was read.
	SizeKnown       bool
	DiskKiB         int64
	Fork, Archived  bool
	Registered      bool // the registration has it already
	BigConfirmation bool // beyond a GiB: asked a second time
}

// RepoLook is where a GitHub repository is on this computer, as the TUI's registration
// screen marks it (openspec/changes/archive/2026-12-14-ghq-anywhere design-tui.md 1.1).
type RepoLook struct {
	GitHub string
	// Local is readmodel.LocalOK, LocalBare, LocalMissing or LocalUnreadable (Reason says
	// why, terminal-safe).
	Local  string
	Reason string
	// Places are the usable folders found under ghq's roots: more than one is picked
	// from by the user before it is registered.
	Places []RepoPlace
	// Registered: an entry of the same github has the same place (or, not on this
	// computer, any entry of it).
	Registered bool
}

// RepoPlace is a folder a repository was found in: Path its real path, Shown it with ~.
type RepoPlace struct {
	Path, Shown string
	Bare        bool
}

// GetFailedError is `ghq get` ending with a failure (Code is its exit code, -1 when it
// had none): Err says it as the CLI does. The registration is left as it was.
type GetFailedError struct {
	Code int
	Err  error
}

func (e *GetFailedError) Error() string { return e.Err.Error() }
func (e *GetFailedError) Unwrap() error { return e.Err }

// Localize writes the error in l.
func (e *GetFailedError) Localize(l i18n.Lang) string { return i18n.Message(l, e.Err) }

// UsageError is a command line `yugao repos` refuses before anything is read or written
// (an argument of the wrong form, a name that is not registered or is ambiguous): the CLI
// ends with exit code 2.
type UsageError struct{ Err error }

func (e *UsageError) Error() string { return e.Err.Error() }
func (e *UsageError) Unwrap() error { return e.Err }

// Localize writes the error in l.
func (e *UsageError) Localize(l i18n.Lang) string { return i18n.Message(l, e.Err) }

// GiBKiB is a GiB in KiB: a repository beyond it is asked about a second time.
const GiBKiB = 1 << 20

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
