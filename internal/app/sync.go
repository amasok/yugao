package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The sync (openspec/changes/archive/2026-12-04-review-response design.md 2 章): reading a change's pull
// request on GitHub and copying it to the store. It only reads GitHub. The TUI and the MCP
// server's sync_reviews run it; the CLI may not (actor.OpSyncPR). Whoever runs it, the link
// to the pull request is checked first, and what GitHub gives is checked by the reader
// (ghsync.Importer) before it is written.

// PRReader reads pull requests on GitHub (ghsync.Importer). It has no function that
// writes to GitHub.
type PRReader interface {
	ReadPR(ctx context.Context, link review.PRLink) (review.PRRead, review.GitHubRate, error)
	FindOpenPRs(ctx context.Context, owner, name, head, base string) ([]review.OpenPR, error)
	OpenPRs(ctx context.Context, owner, name string) ([]review.OpenPR, error)
	// ReadLinkPR reads a pull request for the confirmation screen of linking a change to the
	// user's own pull request (#169, openspec/changes/archive/2026-12-15-link-own-pr design.md 4.1): one query,
	// every value checked for its form; whether it may be linked is the caller's to check.
	ReadLinkPR(ctx context.Context, owner, name string, number int) (review.LinkRead, review.GitHubRate, error)
	// OpenPRsOfHead reads the open pull requests, into any base, of the repository's own
	// branch head, and whether all of them were read (#419).
	OpenPRsOfHead(ctx context.Context, owner, name, head string) (review.HeadPRs, review.GitHubRate, error)
	// Now is GitHub's time now.
	Now() time.Time
}

// LinkVerifier checks the signature of a change's link to its pull request
// (approvalkey.LinkVerifier: the MCP server has only this).
type LinkVerifier interface {
	VerifyLink(msg []byte, sig string) (bool, error)
}

// LinkSigner signs links too (the approvals' key: the TUI only).
type LinkSigner interface {
	LinkVerifier
	SignLink(msg []byte) (string, error)
}

// AgentSyncCounter counts the agents' syncs outside the repository (design.md 2.1). Take
// returns an *AgentLimitError when the hour's syncs are used up.
type AgentSyncCounter interface {
	Take() error
}

// AgentLimitError is why an agent's sync is refused by a bound: Message says which.
type AgentLimitError struct {
	Message    string
	RetryAfter time.Duration
}

func (e *AgentLimitError) Error() string { return e.Message }

// ErrRepoMismatch is a change whose repository (the store's repo_meta) is not the one it
// was expected to be (the cross-repo view's registered owner/name): nothing is read or
// written for it (openspec/changes/archive/2026-12-05-cross-repo-view design.md 5.4 の 5).
var ErrRepoMismatch = i18n.Errorf(tRepoMismatch)

// The bounds of the sync (design.md 2.1, 8 章).
const (
	syncGap      = 10 * time.Second // the same change is not synced again sooner
	agentSyncGap = 60 * time.Second // nor by an agent, after anyone's sync
	minBackoff   = 60 * time.Second
	maxBackoff   = 15 * time.Minute
	syncRetries  = 3
)

// Sync is the use cases of the pull request's side: the sync, linking a pull request, and
// starting from one.
type Sync struct {
	deps
	reader PRReader
	verify LinkVerifier
	signer LinkSigner       // nil: no linking (the MCP server)
	agents AgentSyncCounter // nil: agents may not sync
	theirs *theirsDeps      // nil: other people's pull requests are not started nor fetched
	// registered is the repository's owner/name the user registered (nil: none, and an
	// agent starts no other person's pull request).
	registered RepoRegistry
	// scope is the repository (owner/name) the cross-repo `yugao web` opened this sync for
	// (WithScope; "": none, and link_pr reads the registered one).
	scope  string
	others OthersPRs // nil: no list of the others' pull requests (O)
	// repoOthers reads others for this repository (othersRepo), with Cross's bounds.
	repoOthers *Cross
	othersRepo string
	// agentOthers and agentGate read the others' pull requests for an agent's get_status
	// (nil: they are not read).
	agentOthers OthersPRs
	agentGate   OthersGate
	// auto is the user's setting [agent] auto_request (WithAutoRequest; nil: off).
	auto AutoRequests
	// artifacts reads the pull request's artifacts after a sync (WithArtifacts; nil: none).
	artifacts ArtifactReader
	// beforeApply runs after GitHub was read and before the write transaction (nil: nothing;
	// only a test sets it, WithBeforeApplyForTests).
	beforeApply func()

	mu      sync.Mutex
	until   time.Time                     // the pause this process knows of (kept when the store's row is removed)
	backoff time.Duration                 // the last pause
	last    map[review.ChangeID]time.Time // when each change was last synced by this process
	rate    review.GitHubRate             // GitHub's points as last seen
	// autoTries are this process's last looks for the pull requests of the changes with none
	// (auto_link.go).
	autoTries map[review.ChangeID]autoTry
	// followSaid is why each change was last not aligned by itself, as told (auto_follow.go).
	followSaid map[review.ChangeID]string
	// followStops are the new bases that could not be fetched, not to be asked for again as
	// they are (auto_follow.go).
	followStops map[review.ChangeID]followStop
	// ff moves a branch to GitHub's head with no one asked (WithHeadFollow; nil: none is),
	// when followHead, the user's setting, says so; headStops are the heads found not to be
	// followed as they are (follow_head.go).
	ff         *FastForward
	followHead bool
	headStops  map[review.ChangeID]headStop
}

// NewSync makes the sync on store, git and the reader of GitHub, checking links with
// verify (required: NoLinkKey when there is no key).
func NewSync(store Store, git Git, clock Clock, reader PRReader, verify LinkVerifier) *Sync {
	mustHave("NewSync", "the link verifier", verify)
	return &Sync{deps: newDeps(store, git, clock), reader: reader, verify: verify, last: map[review.ChangeID]time.Time{}}
}

// WithSigner lets the sync link pull requests (the TUI).
func (s *Sync) WithSigner(signer LinkSigner) *Sync {
	mustHave("WithSigner", "the link signer", signer)
	s.signer, s.verify = signer, signer
	return s
}

// WithAgentCounter lets agents sync, counting them with c (the MCP server).
func (s *Sync) WithAgentCounter(c AgentSyncCounter) *Sync {
	s.agents = c
	return s
}

// linkOK reports whether c's link to its pull request has a valid signature. No key yet
// is no valid signature.
func (s *Sync) linkOK(c review.Change, m review.RepoMeta) bool { return linkVerified(s.verify, c, m) }

// linkVerified reports whether c's link to its pull request in m is whole and its
// signature checks out with v.
func linkVerified(v LinkVerifier, c review.Change, m review.RepoMeta) bool {
	link := review.LinkOf(c, m)
	if !link.Complete() || c.PRLinkSig == "" || v == nil { // v nil: Publish without a link signer
		return false
	}
	ok, err := v.VerifyLink(link.Message(), c.PRLinkSig)
	return err == nil && ok
}

// ErrNoLinkKey is a sync refused because there is no key to check links with yet: the
// MCP server never makes one (design.md 2.1).
var ErrNoLinkKey = i18n.Errorf(tNoLinkKey)

// ErrNoKey is what a LinkVerifier returns when there is no key yet.
var ErrNoKey = errors.New("no key")

// NoLinkKey is the LinkVerifier when there is no key: no link checks out (ErrNoKey).
type NoLinkKey struct{}

// VerifyLink says ErrNoKey for any message.
func (NoLinkKey) VerifyLink([]byte, string) (bool, error) { return false, ErrNoKey }

// noKey reports whether the verifier has no key (it says ErrNoKey for any message).
func (s *Sync) noKey() bool {
	_, err := s.verify.VerifyLink([]byte{}, "")
	return errors.Is(err, ErrNoKey)
}

// SyncOptions change a sync.
type SyncOptions struct {
	// Auto: a sync the TUI runs on its own (at start, every 5 minutes, …), not the user's
	// g. It says nothing when it is skipped.
	Auto bool
	// Force: read even soon after another sync (the TUI's, after its replies were sent:
	// design.md 6.4). An agent's sync is not forced.
	Force bool
	// NoPlace: run no git (the cross-repo view, openspec/changes/archive/2026-12-05-cross-repo-view design.md
	// 5.4). The threads whose position on the change's head needs git keep the position
	// and mark stored (a new one gets none, marked as changed locally).
	NoPlace bool
	// ExpectRepo: the repository (owner/name) the change must be of, compared, ignoring
	// case, before GitHub is read and again in the write transaction. "": not compared
	// (SyncPR says who leaves it so).
	ExpectRepo string
	// NoArtifacts: do not read the pull request's artifacts (openspec/changes/archive/2026-12-25-pr-artifacts
	// design.md 2 章): the TUI's syncs of a change that is not the one open (the list's own
	// syncs and its g, which sync every published change at once). The sync of the change
	// open and an agent's sync_reviews read them.
	NoArtifacts bool
}

// syncRun is what a sync's options change in syncRead.
type syncRun struct {
	force   bool
	noPlace bool
	// expect is the repository the change must be of: always given (the zero value is
	// refused, ErrRepoMismatch).
	expect expectRepo
	// fetched is the head and base the TUI's F has just fetched with the user's
	// confirmation (#138): the follow does not fetch them again.
	fetched *fetchedPR
	// keepHold is autoOn.keepHold of this sync.
	keepHold bool
}

// SyncPR reads the pull request of the change changeRef names and copies it (design.md
// 2.4). by is the TUI or an agent of the MCP server.
func (s *Sync) SyncPR(ctx context.Context, by actor.Actor, changeRef string, opt SyncOptions) (readmodel.SyncResult, error) {
	// user:web syncs only before sending (ReadForSend, design.md 2 章 of web-approval).
	if err := actor.Check(by, actor.OpSyncPR); err != nil {
		return readmodel.SyncResult{}, err
	}
	if by.IsAgent() && s.agents == nil {
		return readmodel.SyncResult{}, actor.ErrNoSyncFromCLI
	}
	id, err := s.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.SyncResult{}, err
	}
	if by == actor.UserTUI && !opt.Auto {
		s.retryFollow(id)
	}
	// Any: "" is a caller that has opened the repository and gives no name to compare: the
	// TUI's own screens, and the MCP server (also for a repository it opened by its `repo`
	// argument). The change's signed link is checked all the same. The cross-repo view names
	// its registration.
	expect := anyRepo()
	if opt.ExpectRepo != "" {
		expect = onlyRepo(opt.ExpectRepo)
	}
	res, read, err := s.syncRead(ctx, by, id, syncRun{force: opt.Force && by == actor.UserTUI, noPlace: opt.NoPlace, expect: expect})
	// The artifacts last, apart from the rest (openspec/changes/archive/2026-12-25-pr-artifacts design.md 2 章):
	// only after a sync that read GitHub, and never from the cross-repo view or the list,
	// which sync many changes at once.
	if err == nil && read != nil && !opt.NoPlace && !opt.NoArtifacts {
		err = s.syncArtifacts(ctx, id, *read, opt.Auto)
	}
	return res, err
}

// LinkedPR is the pull request change changeID is linked to, when the link's signature
// checks out (design.md 2.5): the fast-forward reads GitHub only through it. A change with
// no link, or whose link does not check out, is ErrNoPRLink; no key yet is ErrNoLinkKey.
func (s *Sync) LinkedPR(ctx context.Context, changeID review.ChangeID) (PRLink, error) {
	var c review.Change
	var m review.RepoMeta
	err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(changeID); err != nil {
			return err
		}
		m, _, err = tx.RepoMeta()
		return err
	})
	if err != nil {
		return PRLink{}, err
	}
	if !s.linkOK(c, m) {
		if c.PRLinkSig != "" && s.noKey() {
			return PRLink{}, ErrNoLinkKey
		}
		return PRLink{}, ErrNoPRLink
	}
	return PRLink{Owner: m.Owner, Name: m.Name, Number: c.PRNumber}, nil
}

// syncPR syncs change id right after the user's approval linked it (LinkPR, ApproveLink).
func (s *Sync) syncPR(ctx context.Context, by actor.Actor, id review.ChangeID) (readmodel.SyncResult, error) {
	// Any: the link was signed just before, in a transaction that compared the repository
	// with the one the user was shown.
	res, _, err := s.syncRead(ctx, by, id, syncRun{expect: anyRepo()})
	return res, err
}

// ReadForSend syncs change id for the confirmation screen to respond (design.md 5.4: it
// always reads, however soon after another sync) and gives what was read, which the screen
// keeps in memory: GitHub's values are taken from it, not from the store's copy (6.2).
func (s *Sync) ReadForSend(ctx context.Context, by actor.Actor, id review.ChangeID) (readmodel.SyncResult, review.PRRead, error) {
	if err := actor.Check(by, actor.OpPrepare); err != nil {
		return readmodel.SyncResult{}, review.PRRead{}, err
	}
	// Any: the screen is of the repository already open (the cross-repo `yugao web` compares
	// it with the registration when it opens the section), and shows its owner and name,
	// which the approval signs.
	res, read, err := s.syncRead(ctx, by, id, syncRun{force: true, expect: anyRepo()})
	if err != nil {
		return res, review.PRRead{}, err
	}
	if read == nil {
		return res, review.PRRead{}, errors.New("sync: nothing was read")
	}
	return res, *read, nil
}

// syncRead is a sync, and what it read (nil when it read nothing). run.force: read even
// when the change was synced less than syncGap ago (the user's own syncs only).
func (s *Sync) syncRead(ctx context.Context, by actor.Actor, id review.ChangeID, run syncRun) (readmodel.SyncResult, *review.PRRead, error) {
	force := run.force
	var c review.Change
	var m review.RepoMeta
	var snap review.PRSnapshot
	var hasSnap bool
	var paused time.Duration
	var awaiting bool
	now := s.now()
	err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if awaiting, err = linkAwaiting(tx, id); err != nil || awaiting {
			return err
		}
		if m, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		if snap, hasSnap, err = tx.PRSnapshot(id); err != nil {
			return err
		}
		paused, err = s.pause(tx, now)
		return err
	})
	if err != nil {
		return readmodel.SyncResult{}, nil, err
	}
	// A link proposal waiting for the user's approval: GitHub is not asked, nor is the
	// agent's reading counted (openspec/changes/archive/2026-12-15-link-own-pr design.md 3.3).
	if awaiting {
		return readmodel.SyncResult{}, nil, review.ErrLinkAwaiting
	}
	if err := c.CheckSyncable(); err != nil {
		return readmodel.SyncResult{}, nil, err
	}
	// The link first: nothing is asked of GitHub for a link that is not the user's.
	if !s.linkOK(c, m) {
		if s.signer == nil && s.noKey() {
			return readmodel.SyncResult{}, nil, ErrNoLinkKey
		}
		return readmodel.SyncResult{}, nil, review.ErrLinkUnverified
	}
	// The link's signature binds no repository: a change copied in from another
	// repository's store is not read for this one (the cross-repo view).
	if !repoOK(m, run.expect) {
		return readmodel.SyncResult{}, nil, ErrRepoMismatch
	}
	if paused > 0 {
		return readmodel.SyncResult{}, nil, &BackoffError{RetryAfter: paused}
	}
	// A time ahead of now (written from a sandbox) is no earlier sync.
	if hasSnap && snap.SyncedAt.After(now) {
		hasSnap = false
	}
	s.mu.Lock()
	last, seen := s.last[id]
	s.mu.Unlock()
	if !force && !by.IsAgent() && seen && now.Sub(last) < syncGap && now.Sub(last) >= 0 {
		res, err := s.current(ctx, id)
		res.Skipped = true
		return res, nil, err
	}
	if by.IsAgent() {
		// The later of the store's last sync and this process's (the store's row may be
		// removed from a sandbox).
		latest := time.Time{}
		if hasSnap {
			latest = snap.SyncedAt
		}
		if seen && last.After(latest) && !last.After(now) {
			latest = last
		}
		if !latest.IsZero() && now.Sub(latest) < agentSyncGap {
			res, err := s.current(ctx, id)
			res.RetryAfterSec = int((agentSyncGap - now.Sub(latest) + time.Second - 1) / time.Second)
			return res, nil, err
		}
		s.mu.Lock()
		low := s.rate.Low(now)
		s.mu.Unlock()
		if low {
			return readmodel.SyncResult{}, nil, &AgentLimitError{Message: tLeaveToTUI.In(i18n.Default())}
		}
		if err := s.agents.Take(); err != nil {
			return readmodel.SyncResult{}, nil, err
		}
	}
	s.mu.Lock()
	s.last[id] = now
	s.mu.Unlock()

	link := review.LinkOf(c, m)
	// Since when yugao asks an agent by itself is read before GitHub is: the comments this
	// very sync brings are after it, also when the setting is seen for the first time.
	auto := s.autoSince(c)
	run.keepHold = auto.keepHold()
	began := s.now()
	read, rate, err := s.reader.ReadPR(ctx, link)
	read.LocalStart = began
	if rate.Known {
		s.mu.Lock()
		s.rate = rate
		s.mu.Unlock()
	}
	var rl *review.RateLimitedError
	if errors.As(err, &rl) {
		return readmodel.SyncResult{}, nil, s.paused(ctx, rl.Until)
	}
	if err != nil {
		return readmodel.SyncResult{}, nil, err
	}
	var pre readmodel.SyncResult
	if c.IsTheirs() && s.theirs != nil && !run.noPlace {
		// The author pushed: the new head is fetched and the threads moved to it first
		// (openspec/changes/archive/2026-12-06-review-others design-theirs.md 2.1).
		c = s.followTheirs(ctx, by, c, m, read, run.fetched, &pre)
		// The lower layer's head is recorded though the head did not move (stacked-prs
		// design.md 3.1): a pull request taken in is not refreshed until its author pushes.
		s.recordUnder(ctx, c.ID)
	}
	res, err := s.write(ctx, by, c, link, read, run)
	res.Warnings = append(pre.Warnings, res.Warnings...)
	if rate.Known {
		res.GitHubRate = rate
	}
	if err == nil && c.IsTheirs() && !run.noPlace {
		s.keepTheirs(ctx, c.ID, &res)
	}
	if err == nil {
		s.autoRequest(ctx, c.ID, auto, &res)
	}
	return res, &read, err
}

// current is the result of no sync: the pull request as last read.
func (s *Sync) current(ctx context.Context, id review.ChangeID) (readmodel.SyncResult, error) {
	var res readmodel.SyncResult
	err := s.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		snap, ok, err := tx.PRSnapshot(id)
		if err != nil || !ok {
			return err
		}
		v, err := loadView(tx, c)
		if err != nil {
			return err
		}
		res.NotHanded = v.notHanded()
		res.PR = readmodel.FromSnapshot(snap, review.PullURL(m.Owner, m.Name, c.PRNumber), res.NotHanded)
		res.Complete = snap.Complete
		return nil
	})
	return res, err
}

// placed is where a GitHub thread points on the change's head (design.md 2.4 の 4).
type placed struct {
	cur     *review.Position
	changed bool // gh_outdated_local
	// keep: the position needs git, which was not run (SyncOptions.NoPlace): a thread
	// already there keeps its stored position and mark.
	keep bool
}

// place moves the GitHub threads' lines on GitHub's head to the change's head (head): the
// same lines when the heads are the same; through the diff between them when GitHub's
// head is here; else none, marked as changed locally. It runs git, outside any
// transaction. With noPlace it runs no git: the positions that need it are left to keep.
func (s *Sync) place(ctx context.Context, read review.PRRead, head string, noPlace bool) (map[string]placed, error) {
	out := map[string]placed{}
	ghHead := read.Snapshot.HeadOID
	var files []anchor.File
	var have, diffed bool
	for _, t := range read.Threads {
		if t.Anchor == nil || t.HeadLine == 0 {
			continue
		}
		pos := review.Position{Path: t.Anchor.Path, StartLine: t.HeadStart, Line: t.HeadLine}
		if t.Anchor.Side == anchor.Left || ghHead == head {
			out[t.NodeID] = placed{cur: &pos}
			continue
		}
		if noPlace {
			out[t.NodeID] = placed{changed: true, keep: true}
			continue
		}
		if !diffed {
			diffed = true
			// A diff git cannot give (too large, say) leaves the positions out, marked as
			// changed locally (2.4 の 4): only a cancel stops the sync.
			ok, err := s.git.HasCommit(ctx, ghHead)
			if err == nil && ok {
				files, err = s.git.Diff(ctx, ghHead, head)
				have = err == nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		if !have {
			out[t.NodeID] = placed{changed: true}
			continue
		}
		a := anchor.Anchor{Path: pos.Path, Side: anchor.Right, StartLine: pos.StartLine, Line: pos.Line, CommitOID: ghHead}
		m, outdated := anchor.Follow(a, files)
		if outdated {
			out[t.NodeID] = placed{changed: true}
			continue
		}
		// Carried over: the mark is only for a position that could not be (2.4 の 4).
		mp := review.Position{Path: m.Path, StartLine: m.StartLine, Line: m.Line}
		out[t.NodeID] = placed{cur: &mp}
	}
	return out, nil
}

// touched checks the commits of GitHub's line threads that are not resolved against the
// change's head (scanTouched), by node id: from the head each was checked up to, read from
// the store. With noPlace it runs no git.
func (s *Sync) touched(ctx context.Context, c review.Change, read review.PRRead, noPlace bool) (map[string]touchResult, error) {
	if noPlace {
		return nil, nil
	}
	checked := map[string]string{} // node id → checked_oid
	if err := s.store.View(ctx, func(tx ReadTx) error {
		ths, err := tx.Threads(c.ID)
		if err != nil {
			return err
		}
		marks, err := tx.ThreadMarks(c.ID)
		if err != nil {
			return err
		}
		for _, th := range ths {
			if th.IsGitHub() && th.GH.NodeID != "" {
				checked[th.GH.NodeID] = marks[th.ID].CheckedOID
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	targets := map[string]touchTarget{}
	for _, t := range read.Threads {
		if t.Resolved || !touchable(t.Anchor) {
			continue
		}
		targets[t.NodeID] = touchTarget{anchor: *t.Anchor, checked: checked[t.NodeID]}
	}
	return scanTouched(ctx, s.git, targets, c.HeadOID)
}

// maxReadAtAhead is how far a stored reading's read_at may be ahead of a new reading's
// and still count as newer: more than any reading takes.
const maxReadAtAhead = 10 * time.Minute

// errStaleHead is the change's head moving while the positions were worked out.
var errStaleHead = errors.New("sync: the head moved")

// write writes what was read in one transaction, working the positions out first.
func (s *Sync) write(ctx context.Context, by actor.Actor, c review.Change, link review.PRLink, read review.PRRead, run syncRun) (readmodel.SyncResult, error) {
	for range syncRetries {
		pos, err := s.place(ctx, read, c.HeadOID, run.noPlace)
		if err != nil {
			return readmodel.SyncResult{}, err
		}
		touch, err := s.touched(ctx, c, read, run.noPlace)
		if err != nil {
			return readmodel.SyncResult{}, err
		}
		if s.beforeApply != nil {
			s.beforeApply()
		}
		var res readmodel.SyncResult
		err = s.store.Update(ctx, func(tx Tx) error {
			var err error
			res, err = s.apply(tx, c, link, read, pos, touch, run)
			return err
		})
		if errors.Is(err, errStaleHead) {
			if err := s.store.View(ctx, func(tx ReadTx) error {
				var err error
				c, err = tx.Change(c.ID)
				return err
			}); err != nil {
				return readmodel.SyncResult{}, err
			}
			continue
		}
		return res, err
	}
	return readmodel.SyncResult{}, ErrHeadMoved
}

// WithBeforeApplyForTests makes s run f after GitHub was read and before each write
// transaction: for a test to change the store from a sandbox meanwhile. It is s's own (not
// the process's), so tests with syncs of their own run in parallel
// (openspec/changes/archive/2026-12-14-test-env design-tests.md 5 章). It panics outside the tests.
func (s *Sync) WithBeforeApplyForTests(f func()) *Sync {
	if !testing.Testing() {
		panic("app: WithBeforeApplyForTests outside the tests")
	}
	s.beforeApply = f
	return s
}

// apply is the transaction of a sync (design.md 2.4 の 3-12), of the run run: the repository
// the change must be of (expect), and whether held threads stay so (keepHold).
func (s *Sync) apply(tx Tx, c0 review.Change, link review.PRLink, read review.PRRead, pos map[string]placed,
	touch map[string]touchResult, run syncRun) (readmodel.SyncResult, error) {
	res := readmodel.SyncResult{Fresh: true, Complete: read.Complete, Dropped: read.Dropped}
	now := s.now()
	c, err := tx.Change(c0.ID)
	if err != nil {
		return res, err
	}
	m, _, err := tx.RepoMeta()
	if err != nil {
		return res, err
	}
	if err := syncGuard(c0, c, m, link, run.expect); err != nil {
		return res, err
	}
	old, ok, err := tx.PRSnapshot(c.ID)
	if err != nil {
		return res, err
	}
	if ok && newerReading(old, read) {
		res.Fresh = false
		return res, nil
	}
	st, err := readSyncState(tx, c, m, read)
	if err != nil {
		return res, err
	}
	st.old, st.touch, st.keepHold = old, touch, run.keepHold
	plan, err := planSync(st, read, pos, now, s.newID)
	if err != nil {
		return plan.res, err
	}
	res = plan.res
	if err := s.writeOps(tx, plan.before); err != nil {
		return res, err
	}
	if err := s.writeAwaiting(tx, c, read.Snapshot.ViewerLogin, now); err != nil {
		return res, err
	}
	if err := s.writeOps(tx, plan.after); err != nil {
		return res, err
	}
	// GitHub's stack as this reading gave it (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.1).
	if read.Stack != c.Stack {
		if err := tx.SetChangeStack(c.ID, read.Stack); err != nil {
			return res, err
		}
		plan.change.Stack = read.Stack
	}
	v, err := loadView(tx, plan.change)
	if err != nil {
		return res, err
	}
	res.NotHanded = v.notHanded()
	// The sync goes on over a base GitHub changed, and says so (#367, design-base.md 3 章).
	res.BaseMoved = v.baseMoved()
	res.PR = readmodel.FromSnapshot(plan.snap, review.PullURL(m.Owner, m.Name, plan.change.PRNumber), res.NotHanded)
	return res, nil
}

// readSyncState reads the rows planSync works on, in the sync's transaction: the change c
// of repository m, read on GitHub as read.
func readSyncState(tx ReadTx, c review.Change, m review.RepoMeta, read review.PRRead) (syncState, error) {
	st := syncState{change: c, meta: m}
	var err error
	if st.threads, err = tx.Threads(c.ID); err != nil {
		return st, err
	}
	if st.comments, err = tx.CommentsOfChange(c.ID); err != nil {
		return st, err
	}
	if st.replies, err = tx.RepliesOfChange(c.ID); err != nil {
		return st, err
	}
	if len(st.threads) > 0 {
		// The replies sent from here stay (design.md 2.4 の 7).
		if st.posted, err = tx.PostedReplyNodes(c.ID); err != nil {
			return st, err
		}
	}
	if read.Snapshot.State == review.PRMerged && !c.IsTheirs() {
		ops, err := tx.OpsOfChange(c.ID)
		if err != nil {
			return st, err
		}
		for _, o := range ops {
			st.unfinished = st.unfinished || !o.State.Finished() && !artifactSetAside(o)
			st.mergeOp = st.mergeOp || mayHaveMerged(o)
		}
	}
	return st, nil
}

// writeOps writes ops in tx, in their order.
func (s *Sync) writeOps(tx Tx, ops []syncOp) error {
	for _, op := range ops {
		var err error
		switch op.kind {
		case syncInsertThread:
			err = tx.InsertGHThread(op.thread)
		case syncUpdateGHThread:
			err = tx.UpdateGHThread(op.thread)
		case syncSetThreadChoices:
			err = tx.SetThreadChoices(op.thread)
		case syncUpdateThread:
			err = tx.UpdateThread(op.thread)
		case syncInsertComment:
			err = tx.InsertGHComment(op.comment)
		case syncUpdateComment:
			err = tx.UpdateGHComment(op.comment)
		case syncDeleteComment:
			err = tx.DeleteComment(op.cmID)
		case syncSetReplyPending:
			err = tx.SetReplyPending(op.id, op.pending, op.at)
		case syncPutSnapshot:
			err = tx.PutPRSnapshot(op.snap)
		case syncClearBackoff:
			if err = tx.ClearBackoff(); err == nil {
				s.resumed()
			}
		case syncSetDescription:
			title, body := op.title, op.body
			err = tx.SetDescription(op.changeID, &title, &body, op.at)
		case syncSetHeadRepo:
			err = tx.SetHeadRepo(op.changeID, op.headRepo)
		case syncUpdateChange:
			err = tx.UpdateChange(op.change)
		case syncPutTouched:
			err = tx.PutTouched(op.thread.ID, op.touched, op.checked)
		case syncMerged:
			err = mergedEvent(tx, op.changeID, op.byYugao, op.at)
		default:
			err = i18n.Errorf(tSyncUnknownWrite, op.kind)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func nodeSet(cs []review.GHCommentRead) map[string]bool {
	out := make(map[string]bool, len(cs))
	for _, c := range cs {
		out[c.NodeID] = true
	}
	return out
}

// viewerWrote reports whether a comment read is the viewer's own (#88, #90): its writer is
// a User whose login is the viewer's, case aside (GitHub logins are). Only a User: the
// viewer is always one, and a Bot's or a Mannequin's login is not of the same namespace
// (an app's bot is read without its "[bot]"), so one of those of the viewer's name is
// someone else's and must not come in seen. A ghost (github:ghost) is never the viewer.
func viewerWrote(r review.GHCommentRead, viewer string) bool {
	if viewer == "" || r.AuthorType != "User" {
		return false
	}
	login := review.LoginOf(r.Author)
	return login != "" && login != "ghost" && strings.EqualFold(login, viewer)
}

// sameGH reports whether what the sync writes of a GitHub comment is unchanged (its body
// is told by its version).
func sameGH(a, b review.Comment) bool {
	return a.Author == b.Author && a.CreatedAt.Equal(b.CreatedAt) && a.GH.URL == b.GH.URL && a.GH.Kind == b.GH.Kind &&
		a.GH.ReviewState == b.GH.ReviewState && a.GH.AuthorType == b.GH.AuthorType && a.GH.Insider == b.GH.Insider &&
		a.GH.HiddenHTML == b.GH.HiddenHTML && a.GH.Truncated == b.GH.Truncated
}

// stackedBefore reports whether reply r was stacked (recorded posted, by this computer's
// clock) before the reading read began; false when that is not known.
func stackedBefore(r review.GHReply, read review.PRRead) bool {
	return !read.LocalStart.IsZero() && r.UpdatedAt.Before(read.LocalStart)
}

// writeAwaiting works out which GitHub threads wait for an answer (design.md 2.4 の 9; on
// another person's pull request, the threads the viewer started that someone answered,
// openspec/changes/archive/2026-12-06-review-others design-review.md 4.1).
func (s *Sync) writeAwaiting(tx Tx, c review.Change, viewer string, now time.Time) error {
	ths, err := tx.Threads(c.ID)
	if err != nil {
		return err
	}
	for _, th := range ths {
		if !th.IsGitHub() {
			continue
		}
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return err
		}
		aw := review.AwaitingOf(c, th, cms, viewer)
		if aw == th.GH.Awaiting {
			continue
		}
		th.GH.Awaiting = aw
		if err := tx.UpdateGHThread(th); err != nil {
			return err
		}
	}
	return nil
}

// notHanded is how many GitHub threads (not resolved, not gone) have a comment the agent
// may not read yet: those the user has not handed off (design.md 4.3).
func (v *changeView) notHanded() int {
	n := 0
	for _, th := range v.threads {
		if !th.IsGitHub() || th.State == review.ThreadResolved || th.GH.Gone {
			continue
		}
		for _, c := range v.comments[th.ID] {
			if c.IsGitHub() && !c.AgentVisible {
				n++
				break
			}
		}
	}
	return n
}
