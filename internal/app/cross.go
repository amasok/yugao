package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The cross-repo view (openspec/changes/archive/2026-12-05-cross-repo-view design.md 7 章): the registered
// repositories of a folder, each read from its store opened only to read; the other
// people's open pull requests, read from GitHub; and the sync of the user's own pull
// requests into the stores that are there and of this build's version. It writes the
// registration (the TUI's a and x) and the sync's copies, nothing else.

// RepoForm is how a registered repository sits on disk.
type RepoForm string

const (
	FormNormal  RepoForm = "normal"
	FormBare    RepoForm = "bare"
	FormMissing RepoForm = "missing"
)

// RegisteredRepo is a repository in the host's registration: Key identifies the entry
// uniquely (Path when present, else GitHub), Name is its short display name, GitHub is
// owner/name ("" when none), Path is its folder on disk ("" when missing), Form is
// normal/bare/missing, and Common is the resolved git common directory.
type RegisteredRepo struct {
	Key       string
	Name      string
	GitHub    string
	Path      string
	Form      RepoForm
	Common    string
	Worktrees []string // the entry's places of worktrees (none for the default)
	Duplicate bool
	// NeedsPlace: a bare repository of form 3 (name.git), whose worktrees are looked for
	// only where its entry's worktrees says (openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md
	// 2.1). The bare forms 1 and 2 look right under the repository's folder by default.
	NeedsPlace bool
}

// RepoKey returns the registration key for r (Key if set, else Path, Name, or GitHub).
func (r RegisteredRepo) RepoKey() string {
	switch {
	case r.Key != "":
		return r.Key
	case r.Path != "":
		return r.Path
	case r.Name != "":
		return r.Name
	default:
		return r.GitHub
	}
}

// Unmovable counts entries of folders.toml that could not be moved into repos.toml.
type Unmovable struct {
	Unusable string
	Over     int
	Bad      int
	SamePath int
}

// Count returns how many individual entries could not be moved.
func (u Unmovable) Count() int { return u.Over + u.Bad + u.SamePath }

// Any reports whether anything in folders.toml could not be moved.
func (u Unmovable) Any() bool { return u.Unusable != "" || u.Count() > 0 }

// Registration is the host's registration as read from the host's settings.
type Registration struct {
	Repos []RegisteredRepo
	// Worktrees is where the registered repositories keep their worktrees, relative to
	// each (openspec/changes/cross-planned design.md 1 章): "" when none is set.
	Worktrees string
	// Skipped is how many entries were not used (a name or owner/name of the wrong form,
	// beyond the bounds).
	Skipped int
	// Refused says why the registration may not be used or written (the settings' folder
	// inside the folder, a broken file): a and x are refused. "" when it may.
	Refused string
	// FromFolders reports that Repos came from folders.toml while repos.toml does not exist.
	FromFolders bool
	// Unmovable describes folders.toml entries that cannot be migrated into repos.toml.
	Unmovable Unmovable
}

// HasPlanned reports whether at least one registered repository has a worktrees place:
// one set, or a bare repository of form 1 or 2, whose place is right under its folder by
// default (openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md 3 章).
func (r Registration) HasPlanned() bool {
	if r.Worktrees != "" {
		return true
	}
	for _, repo := range r.Repos {
		if len(repo.Worktrees) > 0 || (repo.Form == FormBare && !repo.NeedsPlace && !repo.Duplicate) {
			return true
		}
	}
	return false
}

// Candidate is a folder right under the folder that may be registered (design.md 4 章).
type Candidate struct {
	Name       string
	GitHub     string // read from its .git/config: "" when it is not a GitHub repository
	Path       string // folder path on disk when scanning a directory
	HasData    bool   // it has a store
	Registered bool
}

// Candidates are the folders right under the folder that may be registered.
type Candidates struct {
	List      []Candidate
	Excluded  int  // folders that may not be (links, another user's, .git a file, …)
	Truncated bool // the folder has more entries than are looked at
}

// Registry is the host's registration and the scan of a folder's repositories (workspace).
type Registry interface {
	Load(ctx context.Context) (Registration, error)
	Scan(ctx context.Context) (Candidates, error)
	Add(ctx context.Context, repos []RegisteredRepo) error
	Remove(ctx context.Context, key string) error
	// Worktrees are the worktrees of the registered repository key in places, its
	// worktrees' places (openspec/changes/cross-planned design.md 2 章,
	// openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 3 章), only read.
	Worktrees(ctx context.Context, key string, places []string) (Worktrees, error)
	// SetWorktrees sets the registration's worktrees' place ("" none), as Add writes.
	SetWorktrees(ctx context.Context, dir string) error
}

// Peeker reads a registered repository's store only to read (store.OpenReadOnly). The
// error is a failure worth trying again (busy, a time out): the repository is then shown
// as last read, when it was.
type Peeker interface {
	Peek(ctx context.Context, name string) (readmodel.CrossRepo, error)
}

// OthersPRs reads the other people's open pull requests of repositories (owner/name)
// from GitHub (ghsync): it only reads. When withOrg is true, it also reads the viewer's
// organization teams.
type OthersPRs interface {
	Read(ctx context.Context, repos []string, withOrg bool) (review.OthersRead, review.GitHubRate, error)
}

// Syncers open the sync of a registered repository's store, only when it may be written
// (design.md 5.4 の 1-3: a plain clone, a store that is there and of this build's
// version, with no views or triggers): the sync runs no git, its links are checked with
// the link key only. close closes the store.
type Syncers interface {
	Open(ctx context.Context, name, github string) (sync *Sync, close func(), err error)
}

// The bounds of the cross-repo view (design.md 5.4, 6.3).
const (
	CrossPeekers       = 4                // stores read at once
	othersGap          = 60 * time.Second // between two readings of the others' pull requests
	othersTimeout      = 20 * time.Second
	crossSyncMax       = 30 // changes synced in one round
	crossSyncAuto      = 4 * time.Minute
	crossSyncForced    = 60 * time.Second
	crossSyncOne       = 30 * time.Second
	crossSyncAll       = 3 * time.Minute
	crossMaxRateReset  = time.Hour
	maxCrossSyncReason = 200
)

// WaitError is a reading or a sync of the cross-repo view refused for now: Why says why,
// RetryAfter when it may be tried again.
type WaitError struct {
	RetryAfter time.Duration
	Why        i18n.Text
}

func (e *WaitError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *WaitError) Localize(l i18n.Lang) string {
	s := max(int((e.RetryAfter+time.Second-1)/time.Second), 1)
	return tRetryIn.N(l, s, e.Why.In(l), s)
}

// ErrCrossSyncRunning is a sync asked for while one runs.
var ErrCrossSyncRunning = i18n.Errorf(tCrossSyncRunning)

// Cross is the cross-repo view's use cases.
type Cross struct {
	reg     Registry
	peeker  Peeker
	others  OthersPRs
	syncers Syncers
	clock   Clock

	mu         sync.Mutex
	last       map[string]readmodel.CrossRepo // each repository's last reading that worked
	peeking    map[string]*peekRun
	othersAt   time.Time   // when the others' pull requests were last read
	othersKey  string      // the GitHub repositories (lower case, sorted) then read
	gate       *GitHubGate // the pause after GitHub's rate limit, shared (cross_gate.go)
	orgRefused bool        // organization teams were refused in this process
	// The round of the others' pull requests (cross_round.go): when each GitHub repository
	// (lower case) was last read, and what its reading gave.
	othersReadAt map[string]time.Time
	othersParts  map[string]othersPart
	tried        map[string]time.Time // repository and change → when its sync was last tried
	notes        map[string]readmodel.CrossSyncNote
	syncing      bool
	planning     bool // a reading of the planned branches runs (planned.go)
	// plannedReads are the repositories whose planned branches are read, a reading given
	// up on included.
	plannedReads PlannedReads
	done         int // the running sync's progress
	total        int
	// hung are the repositories whose sync has not come back (a sandbox can put a FIFO in
	// place of a store, and SQLite then waits in open or read for ever): another is not
	// begun while it is so.
	hung map[string]bool
	// peekMax and syncMax bound the wait for one reading and one change's sync, othersMax
	// one reading of the others' pull requests.
	peekMax, syncMax, othersMax time.Duration
}

// WithWaitsForTests makes c's waits for a reading, a change's sync and the others' pull
// requests n times longer: for the tests that run under -race beside other packages, where
// a store or the fake GitHub answers several times slower (#202). It panics outside the
// tests.
func (c *Cross) WithWaitsForTests(n int) *Cross {
	if !testing.Testing() {
		panic("app: WithWaitsForTests outside the tests")
	}
	d := time.Duration(max(n, 1))
	c.mu.Lock()
	c.peekMax, c.syncMax, c.othersMax = crossPeekWait*d, crossSyncWait*d, othersTimeout*d
	c.mu.Unlock()
	return c
}

// The waits for a port that does not come back (a store a FIFO was put in place of).
const (
	crossPeekWait = 5 * time.Second
	crossSyncWait = crossSyncOne + 5*time.Second
)

// NewCross is the cross-repo view on reg, the stores (peeker, syncers) and GitHub
// (others).
func NewCross(reg Registry, peeker Peeker, others OthersPRs, syncers Syncers, clock Clock) *Cross {
	return &Cross{reg: reg, peeker: peeker, others: others, syncers: syncers, clock: clock, gate: NewGitHubGate(),
		othersReadAt: map[string]time.Time{}, othersParts: map[string]othersPart{},
		last: map[string]readmodel.CrossRepo{}, peeking: map[string]*peekRun{}, tried: map[string]time.Time{},
		notes: map[string]readmodel.CrossSyncNote{}, hung: map[string]bool{}, peekMax: crossPeekWait, syncMax: crossSyncWait,
		othersMax: othersTimeout}
}

// Registration is the registration.
func (c *Cross) Registration(ctx context.Context) (Registration, error) { return c.reg.Load(ctx) }

// Rows reads every registered repository (CrossPeekers at once), in the registration's
// order, with the registration.
func (c *Cross) Rows(ctx context.Context) ([]readmodel.CrossRepo, Registration, error) {
	reg, err := c.reg.Load(ctx)
	if err != nil {
		return nil, reg, err
	}
	out := make([]readmodel.CrossRepo, len(reg.Repos))
	sem := make(chan struct{}, CrossPeekers)
	var wg sync.WaitGroup
	for i, r := range reg.Repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rk := r.RepoKey()
			var row readmodel.CrossRepo
			switch {
			case r.Duplicate:
				row = readmodel.CrossRepo{
					Key:       rk,
					Name:      r.Name,
					Status:    readmodel.CrossUnreadable,
					Reason:    termsafe.TextOf(tDuplicateRepo.In(i18n.Default())),
					ReadAt:    c.clock.Now(),
					Worktrees: -1,
				}
			case r.Form == FormMissing:
				row = readmodel.CrossRepo{
					Key:       rk,
					Name:      r.Name,
					Status:    readmodel.CrossMissing,
					Reason:    termsafe.TextOf(tMissingLocal.In(i18n.Default())),
					ReadAt:    c.clock.Now(),
					Worktrees: -1,
				}
			default:
				row = c.Peek(ctx, rk)
			}
			row.Key = rk
			if r.Name != "" {
				row.Name = r.Name
			} else if row.Name == "" {
				row.Name = rk
			}
			row.GitHub = r.GitHub
			if len(row.Rows) > 0 {
				rows := make([]readmodel.CrossRow, len(row.Rows))
				copy(rows, row.Rows)
				for j := range rows {
					if rows[j].Key == "" {
						rows[j].Key = row.Key
					}
					if rows[j].Repo == "" {
						rows[j].Repo = row.Name
					}
				}
				row.Rows = rows
			}
			out[i] = row
		}()
	}
	wg.Wait()
	return out, reg, nil
}

// Peek reads one registered repository. A reading of it already running is not doubled: it
// is waited for first (startPeek), beside this reading's own peekMax. A reading that fails as busy or out of time, or does not
// come back within peekMax, gives the last one that worked, marked Stale; the reading
// left behind counts as running until it comes back.
func (c *Cross) Peek(ctx context.Context, name string) readmodel.CrossRepo {
	r, err := c.peek(ctx, name)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if prev, ok := c.last[name]; ok {
			prev.Stale = true
			return prev
		}
	}
	return r
}

// errPeekRunning is a reading of a repository while another of it runs.
var errPeekRunning = i18n.Errorf(tReading)

// peekRun is a running reading of a repository: done is closed when it comes back, late
// when it has not within peekMax.
type peekRun struct{ done, late chan struct{} }

// peek reads name, at most peekMax, keeping what worked as the last reading. The error is
// a reading not to be trusted to be current (busy, out of time, still running).
func (c *Cross) peek(ctx context.Context, name string) (readmodel.CrossRepo, error) {
	unread := func(why string) readmodel.CrossRepo {
		return readmodel.CrossRepo{Key: name, Name: name, Status: readmodel.CrossUnreadable, Reason: termsafe.TextOf(why), Worktrees: -1}
	}
	run, err := c.startPeek(ctx, name)
	if err != nil {
		return unread(tReading.In(i18n.Default())), err
	}
	type got struct {
		r   readmodel.CrossRepo
		err error
	}
	ch := make(chan got, 1)
	t := time.AfterFunc(c.peekMax, func() { close(run.late) })
	go func() {
		r, err := c.peeker.Peek(ctx, name)
		t.Stop()
		c.mu.Lock()
		delete(c.peeking, name)
		if err == nil {
			c.last[name] = r
		}
		c.mu.Unlock()
		close(run.done)
		ch <- got{r, err}
	}()
	select {
	case g := <-ch:
		return g.r, g.err
	case <-run.late:
		return unread(tTimedOut.In(i18n.Default())), errPeekRunning
	case <-ctx.Done():
		return unread(tTimedOut.In(i18n.Default())), ctx.Err()
	}
}

// startPeek records a reading of name as running. One already running is waited for first,
// until its peekMax: the view's reading and the sync's (targets) begin together when the
// view opens and on g, and the view would show "reading" in place of the store until the
// store changed (#127). One past its peekMax (a hung store) is not waited for.
func (c *Cross) startPeek(ctx context.Context, name string) (*peekRun, error) {
	for {
		c.mu.Lock()
		cur := c.peeking[name]
		if cur == nil {
			run := &peekRun{done: make(chan struct{}), late: make(chan struct{})}
			c.peeking[name] = run
			c.mu.Unlock()
			return run, nil
		}
		c.mu.Unlock()
		select {
		case <-cur.done:
		case <-cur.late:
			return nil, errPeekRunning
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Candidates are the folders right under the folder that may be registered, those
// registered marked.
func (c *Cross) Candidates(ctx context.Context) (Candidates, error) {
	cs, err := c.reg.Scan(ctx)
	if err != nil {
		return cs, err
	}
	reg, err := c.reg.Load(ctx)
	if err != nil {
		return cs, err
	}
	havePath := map[string]bool{}
	haveName := map[string]bool{}
	for _, r := range reg.Repos {
		if r.Path != "" {
			havePath[r.Path] = true
		} else if r.Name != "" {
			haveName[strings.ToLower(r.Name)] = true
		}
	}
	for i := range cs.List {
		if cs.List[i].Path != "" {
			cs.List[i].Registered = havePath[cs.List[i].Path]
		} else {
			cs.List[i].Registered = haveName[strings.ToLower(cs.List[i].Name)]
		}
	}
	return cs, nil
}

// Register registers repos (the user only).
func (c *Cross) Register(ctx context.Context, by actor.Actor, repos []RegisteredRepo) error {
	if err := actor.Check(by, actor.OpRegisterRepo); err != nil {
		return err
	}
	return c.reg.Add(ctx, repos)
}

// Unregister takes key out of the registration (the user only). Its store is not touched.
func (c *Cross) Unregister(ctx context.Context, by actor.Actor, key string) error {
	if err := actor.Check(by, actor.OpRegisterRepo); err != nil {
		return err
	}
	if err := c.reg.Remove(ctx, key); err != nil {
		return err
	}
	c.mu.Lock()
	delete(c.last, key)
	c.mu.Unlock()
	return nil
}

// wait is why GitHub may not be asked now (nil when it may): the pause after its rate
// limit, or less than a fifth of its points left (until they are reset, at most an hour).
func (c *Cross) wait(now time.Time) *WaitError { return c.gate.wait(now) }

// limited starts (or doubles) the pause after GitHub's rate limit: a minute, doubled on
// each limit in a row, at most 15 minutes, or until GitHub's time when that is later
// (within the same bound). It is shared by the sync and the others' pull requests.
func (c *Cross) limited(now, githubUntil time.Time) *WaitError {
	return c.gate.limited(now, githubUntil)
}

// seedPause starts c with the pause recorded elsewhere (the status's gap file), so that a
// rate limit received now doubles it as limited does.
func (c *Cross) seedPause(until time.Time, backoff time.Duration) { c.gate.seed(until, backoff) }

// pause is the pause after GitHub's rate limit and its length, and GitHub's points as
// last seen: what the status's gap file keeps after a reading.
func (c *Cross) pause() (until time.Time, backoff time.Duration, rate review.GitHubRate) {
	return c.gate.state()
}

// saw keeps GitHub's points as last seen, their reset at most an hour after they were
// seen.
func (c *Cross) saw(r review.GitHubRate) { c.gate.saw(c.clock.Now(), r) }

// GitHubGate is the pause of c's readings of GitHub, to share with the search of an
// owner's repositories (NewRepoSearch).
func (c *Cross) GitHubGate() *GitHubGate { return c.gate }

func (c *Cross) seedOrgRefused(refused bool) {
	c.mu.Lock()
	c.orgRefused = refused
	c.mu.Unlock()
}

func (c *Cross) orgRefusedState() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.orgRefused
}

// Others reads the other people's open pull requests of the registered repositories that
// have a GitHub owner/name (design.md 6 章). It is refused (a *WaitError) less than a
// minute after the last reading, during the pause after GitHub's rate limit, and while
// less than a fifth of GitHub's points are left. What it reads is kept nowhere.
func (c *Cross) Others(ctx context.Context) (readmodel.Others, error) {
	return c.othersRead(ctx, false)
}

// OthersTryOrg is Others that asks for the viewer's organization teams again even when
// an earlier reading in this process was refused (the user's g).
func (c *Cross) OthersTryOrg(ctx context.Context) (readmodel.Others, error) {
	return c.othersRead(ctx, true)
}

func (c *Cross) othersRead(ctx context.Context, tryOrg bool) (readmodel.Others, error) {
	now := c.clock.Now()
	if w := c.wait(now); w != nil {
		return readmodel.Others{}, w
	}
	if w := c.gate.hourLeft(now); w != nil {
		return readmodel.Others{}, w
	}
	reg, err := c.reg.Load(ctx)
	if err != nil {
		return readmodel.Others{}, err
	}
	type ghTarget struct {
		key   string
		name  string
		scope string // the registration's owner/name
	}
	targets := map[string]ghTarget{} // owner/name, lower case → first registration key & name
	var repos []string
	for _, r := range reg.Repos {
		if r.Duplicate {
			continue
		}
		k := strings.ToLower(r.GitHub)
		if r.GitHub == "" || targets[k].key != "" {
			continue
		}
		targets[k] = ghTarget{key: r.RepoKey(), name: r.Name, scope: r.GitHub}
		repos = append(repos, r.GitHub)
	}
	// The minute's gap holds only for the same repositories: one registered since is read
	// at once (#42).
	key := strings.Join(slices.Sorted(maps.Keys(targets)), "\n")
	c.mu.Lock()
	if !c.othersAt.IsZero() && key == c.othersKey && now.Sub(c.othersAt) < othersGap && !now.Before(c.othersAt) {
		w := &WaitError{RetryAfter: othersGap - now.Sub(c.othersAt), Why: tJustRead}
		c.mu.Unlock()
		return readmodel.Others{}, w
	}
	c.othersAt, c.othersKey = now, key
	withOrg := tryOrg || !c.orgRefused
	c.mu.Unlock()

	out := readmodel.Others{PRs: []readmodel.OtherPR{}, ReadAt: now, ReadRepos: map[string]bool{}}
	if len(repos) == 0 {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(ctx, c.othersMax)
	defer cancel()
	round := c.round(repos)
	read, rate, err := c.others.Read(ctx, round, withOrg)
	c.gate.spend(now, read.Spent)
	c.saw(rate)
	var rl *review.RateLimitedError
	if errors.As(err, &rl) {
		return readmodel.Others{}, c.limited(c.clock.Now(), rl.Until)
	}
	if err != nil {
		return readmodel.Others{}, err
	}
	read = c.mergeRound(read, round, repos, now)
	c.mu.Lock()
	// The repositories this reading or one before it read (those of the round and those
	// kept): a repository registered since, or not yet come to its round, is not known
	// (cross-repo-first design.md 2.1: 依頼 ?).
	for _, r := range repos {
		k := strings.ToLower(r)
		if _, ok := c.othersParts[k]; ok {
			out.ReadRepos[k] = true
		}
	}
	if read.OrgRefused {
		c.orgRefused = true
	} else if withOrg {
		c.orgRefused = false
	}
	c.mu.Unlock()
	targetOf := func(repo string) ghTarget { return targets[strings.ToLower(repo)] }
	for _, p := range read.PRs {
		if tg := targetOf(p.Repo); tg.key != "" {
			op := readmodel.OtherPROf(tg.name, p)
			op.Key, op.Scope = tg.key, tg.scope
			out.PRs = append(out.PRs, op)
		}
	}
	for _, r := range repos {
		tg := targetOf(r)
		if why, ok := read.RepoErrs[r]; ok {
			out.Notes = append(out.Notes, readmodel.RepoNote{Key: tg.key, Repo: tg.name, Kind: readmodel.NoteUnreadable, Text: termsafe.TextOf(clipReason(why)), Scope: tg.scope})
		}
		if n := read.RepoMore[r]; n > 0 {
			out.Notes = append(out.Notes, readmodel.RepoNote{Key: tg.key, Repo: tg.name, Kind: readmodel.NoteMore, Text: termsafe.TextOf(tMoreOf.F(i18n.Default(), n)), Scope: tg.scope})
		}
	}
	searchKind := func(scopes bool) string {
		if scopes {
			return readmodel.NoteScopes
		}
		return readmodel.NoteFailed
	}
	if read.DirectErr != "" {
		out.DirectNote = tDirectUnknown.F(i18n.Default(), clipReason(read.DirectErr))
		out.DirectNoteKind = searchKind(read.DirectScopes)
	}
	if read.TeamErr != "" {
		out.TeamNote = tTeamUnknown.F(i18n.Default(), clipReason(read.TeamErr))
		out.TeamNoteKind = searchKind(read.TeamScopes)
	}
	out.DirectMore, out.TeamMore = read.DirectMore, read.TeamMore
	out.Viewer = readmodel.ViewerLogin(read.Viewer)
	out.TeamsKnown = read.TeamsKnown
	for _, p := range read.Mine {
		if tg := targetOf(p.Repo); tg.key != "" {
			mp := readmodel.MinePROf(tg.name, p)
			mp.Key, mp.Scope = tg.key, tg.scope
			out.Mine = append(out.Mine, mp)
		}
	}
	if len(read.MineFork) > 0 {
		out.MineFork = map[string]int{}
		out.MineForkKeys = map[string]int{}
		for r, k := range read.MineFork {
			if k <= 0 {
				continue
			}
			if tg := targetOf(r); tg.key != "" {
				out.MineFork[tg.name] += k
				out.MineForkKeys[tg.key] += k
			}
		}
		if len(out.MineFork) == 0 {
			out.MineFork = nil
			out.MineForkKeys = nil
		}
	}
	out.MinePartial = read.MinePartial
	out.PRsCut, out.MineCut = read.PRsCut, read.MineCut
	out.SearchPartial, out.MinePartialOf = read.SearchPartial, read.MinePartialOf
	if read.MineErr != "" {
		out.MineNote = tMineUnknown.F(i18n.Default(), clipReason(read.MineErr))
	}
	return out, nil
}

// SyncProgress is the running sync's progress (0, 0 when none runs).
func (c *Cross) SyncProgress() (done, total int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.done, c.total
}

// SyncNotes are why the last syncs did not write a repository's changes, the newest of
// each.
func (c *Cross) SyncNotes() []readmodel.CrossSyncNote {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]readmodel.CrossSyncNote, 0, len(c.notes))
	for _, n := range c.notes {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Repo != out[j].Repo {
			return out[i].Repo < out[j].Repo
		}
		if out[i].Key != out[j].Key {
			return out[i].Key < out[j].Key
		}
		return out[i].ChangeID < out[j].ChangeID
	})
	return out
}

// target is a change the sync may read.
type target struct {
	repo   RegisteredRepo
	change string
	last   time.Time // the later of its last sync (any process's) and this view's last try
}

// SyncOwn syncs the user's own open pull requests of the registered repositories
// (design.md 5.4), through each store's sync (Sync.SyncPR, running no git, the change
// checked to be of the registered owner/name): at most 30 changes, one at a time, taking
// the repositories in turn, each change only when its last sync and this view's last try
// of it are 4 minutes old (60 seconds with force, the user's g). Only the user may run
// it. A store's own pause (gh_backoff) skips only that repository; a rate limit GitHub
// answers now pauses this view's syncs and readings of the others' pull requests.
func (c *Cross) SyncOwn(ctx context.Context, by actor.Actor, force bool) (readmodel.CrossSync, error) {
	var out readmodel.CrossSync
	if err := actor.Check(by, actor.OpSync); err != nil {
		return out, err
	}
	if !by.IsUser() {
		return out, actor.ErrUserOnly
	}
	if err := tuiOnly(by); err != nil {
		return out, err
	}
	if w := c.wait(c.clock.Now()); w != nil {
		return out, w
	}
	c.mu.Lock()
	if c.syncing {
		c.mu.Unlock()
		return out, ErrCrossSyncRunning
	}
	c.syncing = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.syncing, c.done, c.total = false, 0, 0
		c.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(ctx, crossSyncAll)
	defer cancel()
	targets, err := c.targets(ctx, force)
	if err != nil {
		return out, err
	}
	c.mu.Lock()
	c.total = len(targets)
	c.mu.Unlock()
	skip := map[string]bool{}
	for i, t := range targets {
		if ctx.Err() != nil {
			break
		}
		c.mu.Lock()
		c.done = i
		c.mu.Unlock()
		rk := t.repo.RepoKey()
		if skip[rk] {
			continue
		}
		if t.repo.GitHub == "" {
			c.note(rk, t.repo.Name, "", tSyncNoGitHub.In(i18n.Default()))
			skip[rk] = true
			continue
		}
		now := c.clock.Now()
		d, ok := c.syncOne(ctx, by, t, force)
		if !ok {
			c.note(rk, t.repo.Name, "", tSyncStillRuns.In(i18n.Default()))
			skip[rk] = true
			continue
		}
		if d.openErr != nil {
			c.note(rk, t.repo.Name, "", tSyncCannot.F(i18n.Default(), clipReason(d.openErr.Error())))
			skip[rk] = true
			continue
		}
		c.clearNote(rk, "")
		c.mu.Lock()
		c.tried[rk+"\x00"+t.change] = now
		c.mu.Unlock()
		out.Tried++
		res, err := d.res, d.err
		if d.timedOut {
			// It may still write when it comes back; the repository is left until then.
			c.note(rk, t.repo.Name, t.change, tSyncTimedOut.In(i18n.Default()))
			skip[rk] = true
			continue
		}
		c.saw(res.GitHubRate)
		var bo *BackoffError
		switch {
		case err == nil:
			out.Synced++
			c.clearNote(rk, t.change)
		case errors.As(err, &bo) && bo.Received:
			c.note(rk, t.repo.Name, t.change, tSyncRateLimited.In(i18n.Default()))
			c.limited(c.clock.Now(), now.Add(bo.RetryAfter))
			out.Notes = c.SyncNotes()
			return out, nil
		case errors.As(err, &bo):
			// The store's own pause, which a sandbox can write: that repository only.
			c.note(rk, t.repo.Name, "", tSyncCannot.F(i18n.Default(), clipReason(bo.Error())))
			skip[rk] = true
		case errors.Is(err, ErrNoLinkKey):
			// No key yet: no change can have a signed link.
			skip[rk] = true
		case errors.Is(err, ErrRepoMismatch):
			c.note(rk, t.repo.Name, t.change, tSyncCannot.F(i18n.Default(), ErrRepoMismatch.Error()))
		case errors.Is(err, review.ErrLinkUnverified):
			c.note(rk, t.repo.Name, t.change, tSyncUnlinked.F(i18n.Default(), termsafe.Visible(t.repo.Name)))
		default:
			c.note(rk, t.repo.Name, t.change, tSyncFailed.F(i18n.Default(), clipReason(err.Error())))
		}
		if w := c.wait(c.clock.Now()); w != nil {
			break
		}
	}
	out.Notes = c.SyncNotes()
	return out, nil
}

// synced is what one change's sync came back with.
type synced struct {
	res      readmodel.SyncResult
	err      error
	openErr  error // the store could not be opened to sync
	timedOut bool  // it did not come back within syncMax (it runs on)
}

// syncOne opens t's store and syncs t's change, waiting at most syncMax: a sync that does
// not come back is left to run, and its repository counts as hung until it does. false
// when the repository's last sync has not come back yet.
func (c *Cross) syncOne(ctx context.Context, by actor.Actor, t target, force bool) (synced, bool) {
	rk := t.repo.RepoKey()
	c.mu.Lock()
	if c.hung[rk] {
		c.mu.Unlock()
		return synced{}, false
	}
	c.hung[rk] = true
	c.mu.Unlock()
	one, cancel := context.WithTimeout(ctx, crossSyncOne)
	ch := make(chan synced, 1)
	go func() {
		defer func() {
			cancel()
			c.mu.Lock()
			delete(c.hung, rk)
			c.mu.Unlock()
		}()
		s, closeStore, err := c.syncers.Open(one, rk, t.repo.GitHub)
		if err != nil {
			ch <- synced{openErr: err}
			return
		}
		res, err := s.SyncPR(one, by, t.change, SyncOptions{Auto: !force, NoPlace: true, ExpectRepo: t.repo.GitHub})
		closeStore()
		ch <- synced{res: res, err: err}
	}()
	w := time.NewTimer(c.syncMax)
	defer w.Stop()
	select {
	case d := <-ch:
		return d, true
	case <-w.C:
		cancel()
		return synced{timedOut: true}, true
	}
}

// targets are the changes to sync this round, in the order to sync them: of each
// registered repository, its published changes whose pull request is open (or not read
// yet) and whose last sync is old enough, the longest untried first; the repositories
// taken in turn, one change each, at most crossSyncMax.
func (c *Cross) targets(ctx context.Context, force bool) ([]target, error) {
	reg, err := c.reg.Load(ctx)
	if err != nil {
		return nil, err
	}
	gap := crossSyncAuto
	if force {
		gap = crossSyncForced
	}
	now := c.clock.Now()
	var per [][]target
	for _, r := range reg.Repos {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if r.Duplicate || r.Form == FormMissing {
			continue
		}
		rk := r.RepoKey()
		repo, err := c.peek(ctx, rk)
		if err != nil || repo.Status != readmodel.CrossOK {
			continue
		}
		var ts []target
		for _, row := range repo.Rows {
			if row.State != "published" || (row.PRState != "" && row.PRState != review.PROpen) {
				continue
			}
			last := row.SyncedAt
			if last.After(now) {
				last = time.Time{} // a time ahead (written from a sandbox) is no earlier sync
			}
			c.mu.Lock()
			if t, ok := c.tried[rk+"\x00"+row.ChangeID]; ok && t.After(last) && !t.After(now) {
				last = t
			}
			c.mu.Unlock()
			if !last.IsZero() && now.Sub(last) < gap {
				continue
			}
			ts = append(ts, target{repo: r, change: row.ChangeID, last: last})
		}
		sort.SliceStable(ts, func(i, j int) bool { return ts[i].last.Before(ts[j].last) })
		if len(ts) > 0 {
			per = append(per, ts)
		}
	}
	var out []target
	for i := 0; len(out) < crossSyncMax; i++ {
		took := false
		for _, ts := range per {
			if i < len(ts) && len(out) < crossSyncMax {
				out = append(out, ts[i])
				took = true
			}
		}
		if !took {
			break
		}
	}
	return out, nil
}

func (c *Cross) note(key, repo, change, text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.notes[key+"\x00"+change] = readmodel.CrossSyncNote{Key: key, Repo: repo, ChangeID: change, Text: termsafe.TextOf(text), At: c.clock.Now()}
}

func (c *Cross) clearNote(key, change string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.notes, key+"\x00"+change)
}

// clipReason makes an error's text safe to show, on one line, at most 200 characters.
func clipReason(s string) string {
	s = strings.Join(strings.Fields(termsafe.String(s)), " ")
	if utf8.RuneCountInString(s) <= maxCrossSyncReason {
		return s
	}
	return string([]rune(s)[:maxCrossSyncReason-1]) + "…"
}

// NewRepoOthers is Others for one repository, github (owner/name), shown as name: the
// repository screen's O (openspec/changes/archive/2026-12-06-review-others design-theirs.md 3.2), with the
// same bounds and the same three ways of being asked. It registers nothing, reads no
// store and syncs nothing.
func NewRepoOthers(name, github string, others OthersPRs, clock Clock) *Cross {
	return NewCross(oneRepo{RegisteredRepo{Name: name, GitHub: github}}, nil, others, nil, clock)
}

// oneRepo is a registration of one repository, kept in memory.
type oneRepo struct{ r RegisteredRepo }

var errOneRepo = i18n.Errorf(tOneRepo)

func (o oneRepo) Load(context.Context) (Registration, error) {
	return Registration{Repos: []RegisteredRepo{o.r}, Refused: errOneRepo.Error()}, nil
}
func (oneRepo) Scan(context.Context) (Candidates, error)    { return Candidates{}, errOneRepo }
func (oneRepo) Add(context.Context, []RegisteredRepo) error { return errOneRepo }
func (oneRepo) Remove(context.Context, string) error        { return errOneRepo }
func (oneRepo) SetWorktrees(context.Context, string) error  { return errOneRepo }
func (oneRepo) Worktrees(context.Context, string, []string) (Worktrees, error) {
	return Worktrees{}, errOneRepo
}
