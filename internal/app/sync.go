package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The sync (openspec/changes/archive/2026-12-04-review-response design.md 2 章): reading a change's pull
// request on GitHub and copying it to the store. It only reads GitHub. The TUI and the MCP
// server's sync_reviews run it; the CLI may not (actor.OpSync). Whoever runs it, the link
// to the pull request is checked first, and what GitHub gives is checked by the reader
// (ghsync.Importer) before it is written.

// PRReader reads pull requests on GitHub (ghsync.Importer). It has no function that
// writes to GitHub.
type PRReader interface {
	ReadPR(ctx context.Context, link review.PRLink) (review.PRRead, review.GitHubRate, error)
	FindOpenPRs(ctx context.Context, owner, name, head, base string) ([]review.OpenPR, error)
	OpenPRs(ctx context.Context, owner, name string) ([]review.OpenPR, error)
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

// BackoffError is a sync refused while GitHub's rate limit is waited out. Received: this
// very call was refused by GitHub (a 429 or a secondary rate limit), not by a pause
// already recorded (in this process or in the store, which a sandbox can write).
type BackoffError struct {
	RetryAfter time.Duration
	Received   bool
}

// ErrRepoMismatch is a change whose repository (the store's repo_meta) is not the one it
// was expected to be (the cross-repo view's registered owner/name): nothing is read or
// written for it (openspec/changes/archive/2026-12-05-cross-repo-view design.md 5.4 の 5).
var ErrRepoMismatch = i18n.Errorf(tRepoMismatch)

func (e *BackoffError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *BackoffError) Localize(l i18n.Lang) string {
	m := max(int((e.RetryAfter+time.Minute-1)/time.Minute), 1)
	return tBackoffMinutes.N(l, m, m)
}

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
	others     OthersPRs // nil: no list of the others' pull requests (O)
	// repoOthers reads others for this repository (othersRepo), with Cross's bounds.
	repoOthers *Cross
	othersRepo string
	// agentOthers and agentGate read the others' pull requests for an agent's get_status
	// (nil: they are not read).
	agentOthers OthersPRs
	agentGate   OthersGate
	// beforeApply runs after GitHub was read and before the write transaction (nil: nothing;
	// only a test sets it, WithBeforeApplyForTests).
	beforeApply func()

	mu      sync.Mutex
	until   time.Time            // the pause this process knows of (kept when the store's row is removed)
	backoff time.Duration        // the last pause
	last    map[string]time.Time // when each change was last synced by this process
	rate    review.GitHubRate    // GitHub's points as last seen
}

// NewSync makes the sync on store, git and the reader of GitHub, checking links with
// verify (required: NoLinkKey when there is no key).
func NewSync(store Store, git Git, clock Clock, reader PRReader, verify LinkVerifier) *Sync {
	mustHave("NewSync", "the link verifier", verify)
	return &Sync{deps: newDeps(store, git, clock), reader: reader, verify: verify, last: map[string]time.Time{}}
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

// pause is how long syncs are still paused for: the later of this process's pause and the
// store's, the store's capped at maxBackoff from now (a sandbox may write a time far
// ahead).
func (s *Sync) pause(tx ReadTx, now time.Time) (time.Duration, error) {
	s.mu.Lock()
	until := s.until
	s.mu.Unlock()
	if u, _, ok, err := tx.Backoff(); err != nil {
		return 0, err
	} else if ok {
		if u.After(now.Add(maxBackoff)) {
			u = now.Add(maxBackoff)
		}
		if u.After(until) {
			until = u
		}
	}
	if until.After(now) {
		return until.Sub(now), nil
	}
	return 0, nil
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
	// case, before GitHub is read and again in the write transaction.
	ExpectRepo string
}

// syncRun is what a sync's options change in syncRead.
type syncRun struct {
	force   bool
	noPlace bool
	expect  string
	// fetched is the head and base the TUI's F has just fetched with the user's
	// confirmation (#138): the follow does not fetch them again.
	fetched *fetchedPR
}

// repoOK reports whether m is the repository expect names ("" expects none).
func repoOK(m review.RepoMeta, expect string) bool {
	return expect == "" || strings.EqualFold(m.Owner+"/"+m.Name, expect)
}

// SyncPR reads the pull request of the change changeRef names and copies it (design.md
// 2.4). by is the TUI or an agent of the MCP server.
func (s *Sync) SyncPR(ctx context.Context, by actor.Actor, changeRef string, opt SyncOptions) (readmodel.SyncResult, error) {
	if err := actor.Check(by, actor.OpSync); err != nil {
		return readmodel.SyncResult{}, err
	}
	if by.IsAgent() && s.agents == nil {
		return readmodel.SyncResult{}, actor.ErrNoSyncFromCLI
	}
	// user:web syncs only before sending (ReadForSend, design.md 2 章 of web-approval).
	if err := tuiOnly(by); err != nil {
		return readmodel.SyncResult{}, err
	}
	id, err := s.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.SyncResult{}, err
	}
	res, _, err := s.syncRead(ctx, by, id, syncRun{force: opt.Force && by == actor.UserTUI, noPlace: opt.NoPlace, expect: opt.ExpectRepo})
	return res, err
}

// LinkedPR is the pull request change changeID is linked to, when the link's signature
// checks out (design.md 2.5): the fast-forward reads GitHub only through it. A change with
// no link, or whose link does not check out, is ErrNoPRLink; no key yet is ErrNoLinkKey.
func (s *Sync) LinkedPR(ctx context.Context, changeID string) (PRLink, error) {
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

func (s *Sync) syncPR(ctx context.Context, by actor.Actor, id string) (readmodel.SyncResult, error) {
	res, _, err := s.syncRead(ctx, by, id, syncRun{})
	return res, err
}

// ReadForSend syncs change id for the confirmation screen to respond (design.md 5.4: it
// always reads, however soon after another sync) and gives what was read, which the screen
// keeps in memory: GitHub's values are taken from it, not from the store's copy (6.2).
func (s *Sync) ReadForSend(ctx context.Context, by actor.Actor, id string) (readmodel.SyncResult, review.PRRead, error) {
	if err := actor.Check(by, actor.OpApproveRespond); err != nil {
		return readmodel.SyncResult{}, review.PRRead{}, err
	}
	res, read, err := s.syncRead(ctx, by, id, syncRun{force: true})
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
func (s *Sync) syncRead(ctx context.Context, by actor.Actor, id string, run syncRun) (readmodel.SyncResult, *review.PRRead, error) {
	force := run.force
	var c review.Change
	var m review.RepoMeta
	var snap review.PRSnapshot
	var hasSnap bool
	var paused time.Duration
	now := s.now()
	err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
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
	}
	res, err := s.write(ctx, by, c, link, read, run)
	res.Warnings = append(pre.Warnings, res.Warnings...)
	if rate.Known {
		res.GitHubRate = rate
	}
	if err == nil && c.IsTheirs() && !run.noPlace {
		s.keepTheirs(ctx, c.ID, &res)
	}
	return res, &read, err
}

// paused records GitHub's rate limit: no sync for a minute, doubled on each limit in a
// row, at most 15 minutes (ADR 0103 の 6), or until GitHub's time when that is later
// (within the same bound). The pause is shared through the store and kept in memory.
func (s *Sync) paused(ctx context.Context, githubUntil time.Time) error {
	now := s.now()
	s.mu.Lock()
	d := minBackoff
	if s.backoff > 0 && now.Before(s.until.Add(maxBackoff)) {
		d = min(s.backoff*2, maxBackoff)
	}
	until := now.Add(d)
	if githubUntil.After(until) {
		until = min64(githubUntil, now.Add(maxBackoff))
	}
	s.backoff, s.until = d, until
	s.mu.Unlock()
	_ = s.store.Update(ctx, func(tx Tx) error {
		return tx.SetBackoff(until, int(d/time.Second))
	})
	return &BackoffError{RetryAfter: until.Sub(now), Received: true}
}

func min64(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// current is the result of no sync: the pull request as last read.
func (s *Sync) current(ctx context.Context, id string) (readmodel.SyncResult, error) {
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
		if s.beforeApply != nil {
			s.beforeApply()
		}
		var res readmodel.SyncResult
		err = s.store.Update(ctx, func(tx Tx) error {
			var err error
			res, err = s.apply(tx, c, link, read, pos, run.expect)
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
// (openspec/changes/test-env design-tests.md 5 章). It panics outside the tests.
func (s *Sync) WithBeforeApplyForTests(f func()) *Sync {
	if !testing.Testing() {
		panic("app: WithBeforeApplyForTests outside the tests")
	}
	s.beforeApply = f
	return s
}

// apply is the transaction of a sync (design.md 2.4 の 3-12). expect is the repository
// the change must be of ("" for any).
func (s *Sync) apply(tx Tx, c0 review.Change, link review.PRLink, read review.PRRead, pos map[string]placed, expect string) (readmodel.SyncResult, error) {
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
	// The change must still be published (another person's: open), with the same link
	// (signature, number, node id, role).
	if !c.Synced() || c.PRLinkSig != c0.PRLinkSig || review.LinkOf(c, m) != link {
		return res, review.ErrLinkUnverified
	}
	if !repoOK(m, expect) {
		return res, ErrRepoMismatch
	}
	if c.HeadOID != c0.HeadOID {
		return res, errStaleHead
	}
	if old, ok, err := tx.PRSnapshot(c.ID); err != nil {
		return res, err
	} else if ok && old.ReadAt.After(read.ReadAt) && !old.ReadAt.After(read.ReadAt.Add(maxReadAtAhead)) {
		// A newer reading was written meanwhile: an older one does not put it back. A
		// read_at far ahead of this reading (written from a sandbox) is not a reading's.
		res.Fresh = false
		return res, nil
	}
	ths, err := tx.Threads(c.ID)
	if err != nil {
		return res, err
	}
	cms, err := tx.CommentsOfChange(c.ID)
	if err != nil {
		return res, err
	}
	byThread := map[string][]review.Comment{}
	for _, cm := range cms {
		byThread[cm.ThreadID] = append(byThread[cm.ThreadID], cm)
	}
	byNode := map[string]*review.Thread{}
	var conv *review.Thread
	for i := range ths {
		th := &ths[i]
		switch {
		case !th.IsGitHub():
		case th.GH.Subject == review.SubjectConversation:
			conv = th
		case th.GH.NodeID != "":
			byNode[th.GH.NodeID] = th
		}
	}
	viewer := read.Snapshot.ViewerLogin
	total := len(ths)
	seenNodes := map[string]bool{}
	readComments := map[string]map[string]bool{} // thread id → the node ids read
	for _, t := range read.Threads {
		seenNodes[t.NodeID] = true
		th, exists := byNode[t.NodeID]
		if !exists {
			if total >= review.MaxThreadsPerChange {
				res.Complete = false
				continue
			}
			total++
			id, err := s.newID(review.PrefixThread)
			if err != nil {
				return res, err
			}
			th = &review.Thread{ID: id, ChangeID: c.ID, State: review.ThreadOpen, Origin: review.OriginGitHub,
				CreatedBy: t.Comments[0].Author, CreatedAt: now, UpdatedAt: now}
			res.NewThreads++
		}
		th.Anchor, th.Outdated = t.Anchor, t.Outdated
		th.GH.NodeID, th.GH.Subject, th.GH.Path = t.NodeID, t.Subject, t.Path
		th.GH.CanReply, th.GH.CanResolve, th.GH.Gone = t.CanReply, t.CanResolve, false
		if th.GH.FirstComment == "" && (!exists || (t.Starter != "" && t.Starter == th.CreatedBy)) {
			// The first comment as first read, kept afterwards (review.StarterRecorded). A
			// thread made before it was recorded gets it only when its writer is the one
			// who started the thread as first copied: else its first comment may be
			// another now (deleted), and none is recorded, so it is not resolved.
			th.GH.FirstComment = t.FirstCommentID
		}
		p := pos[t.NodeID]
		if !p.keep || !exists {
			th.Current, th.GH.OutdatedLocal = p.cur, p.changed
		}
		if t.Anchor != nil && t.HeadLine == 0 {
			th.Current = nil
		}
		if !exists {
			if t.Resolved {
				th.State = review.ThreadResolved
			}
			if err := tx.InsertGHThread(*th); err != nil {
				return res, err
			}
		}
		newOthers, err := s.syncComments(tx, th.ID, byThread[th.ID], t.Comments, viewer, now, &res)
		if err != nil {
			return res, err
		}
		readComments[th.ID] = nodeSet(t.Comments)
		if exists {
			th.SyncState(t.Resolved, newOthers, read.ReadAt, now)
			th.UpdatedAt = now
			if err := tx.UpdateGHThread(*th); err != nil {
				return res, err
			}
			if err := unhold(tx, th, newOthers); err != nil {
				return res, err
			}
		}
		byNode[t.NodeID] = th
	}
	// The conversation: one thread per change, made when there is something in it, and on
	// another person's pull request always: its draft is the review's body (#41), which the
	// first review may have with nothing yet in the conversation.
	if (len(read.Conversation) > 0 || c.IsTheirs()) && conv == nil && total < review.MaxThreadsPerChange {
		id, err := s.newID(review.PrefixThread)
		if err != nil {
			return res, err
		}
		by := review.GitHubActor("")
		switch {
		case len(read.Conversation) > 0:
			by = read.Conversation[0].Author
		case read.Theirs != nil:
			by = review.GitHubActor(read.Theirs.Author.Login) // the pull request's, whose conversation it is
		}
		conv = &review.Thread{ID: id, ChangeID: c.ID, State: review.ThreadOpen, Origin: review.OriginGitHub,
			CreatedBy: by, CreatedAt: now, UpdatedAt: now,
			GH: review.GHThread{Subject: review.SubjectConversation, CanReply: true}}
		if err := tx.InsertGHThread(*conv); err != nil {
			return res, err
		}
		total++
	}
	if len(read.Conversation) > 0 && conv == nil {
		res.Complete = false // no room for the conversation's thread
	}
	if conv != nil {
		newOthers, err := s.syncComments(tx, conv.ID, byThread[conv.ID], read.Conversation, viewer, now, &res)
		if err != nil {
			return res, err
		}
		readComments[conv.ID] = nodeSet(read.Conversation)
		// The conversation cannot be resolved; a new comment opens it again.
		if conv.State == review.ThreadResolved || (conv.State == review.ThreadAddressed && newOthers) {
			conv.State = review.ThreadOpen
		}
		conv.UpdatedAt = now
		if err := tx.UpdateGHThread(*conv); err != nil {
			return res, err
		}
		if err := unhold(tx, conv, newOthers); err != nil {
			return res, err
		}
	}
	if err := syncPending(tx, c.ID, read, now); err != nil {
		return res, err
	}
	if res.Complete {
		if err := s.removeGone(tx, ths, seenNodes, readComments, read.ReadAt, now); err != nil {
			return res, err
		}
	} else {
		res.Warnings = append(res.Warnings, tPartlySynced.In(i18n.Default()))
	}
	if read.Dropped > 0 {
		res.Warnings = append(res.Warnings, tDroppedValues.N(i18n.Default(), read.Dropped, read.Dropped))
	}
	if err := s.writeAwaiting(tx, c, viewer, now); err != nil {
		return res, err
	}
	snap := read.Snapshot
	snap.ChangeID, snap.ReadAt, snap.SyncedAt, snap.Complete = c.ID, read.ReadAt, now, res.Complete
	if err := tx.PutPRSnapshot(snap); err != nil {
		return res, err
	}
	if err := tx.ClearBackoff(); err != nil {
		return res, err
	}
	s.mu.Lock()
	s.until, s.backoff = time.Time{}, 0
	s.mu.Unlock()
	if c.IsTheirs() {
		// Another person's pull request: its title and body are GitHub's
		// (design-theirs.md 1.1), and it is done with once merged or closed (2.2).
		// Compared as the store gives them back (through termsafe), not to write them on
		// every sync.
		if t := read.Theirs; t != nil && (termsafe.String(t.Title) != c.Title || termsafe.String(t.Body) != c.Body) &&
			strings.TrimSpace(t.Title) != "" {
			title, body := t.Title, t.Body
			if err := tx.SetDescription(c.ID, &title, &body, now); err != nil {
				return res, err
			}
		}
		// The head's repository of a fork (#42 の 5), kept also for a change taken in
		// before it was. A fork that is gone (no headRepository) or a name not of
		// GitHub's form leaves what was kept; the repository's own head clears it.
		if t := read.Theirs; t != nil && review.ValidRepoName(t.HeadRepo) {
			if fork := review.ForkHead(t.HeadRepo, m.Owner+"/"+m.Name); fork != c.HeadRepo {
				if err := tx.SetHeadRepo(c.ID, fork); err != nil {
					return res, err
				}
			}
		}
		if snap.State != review.PROpen && c.CloseTheirs(now) {
			if err := tx.UpdateChange(c); err != nil {
				return res, err
			}
			res.Closed = true
		}
	}
	// The pull request merged on GitHub closes the change, unless something is still to
	// be sent (design.md 2.4 の 10). It copies GitHub's state, whoever synced.
	if snap.State == review.PRMerged && !c.IsTheirs() {
		unfinished, err := unfinishedOps(tx, c.ID)
		if err != nil {
			return res, err
		}
		if unfinished {
			res.Warnings = append(res.Warnings, tMergedUnfinished.In(i18n.Default()))
		} else if c.CloseMerged(now) {
			if err := tx.UpdateChange(c); err != nil {
				return res, err
			}
			res.Closed = true
		}
	}
	v, err := loadView(tx, c)
	if err != nil {
		return res, err
	}
	res.NotHanded = v.notHanded()
	res.PR = readmodel.FromSnapshot(snap, review.PullURL(m.Owner, m.Name, c.PRNumber), res.NotHanded)
	return res, nil
}

// unhold puts a held thread back to auto when someone other than the viewer wrote in it
// since (design.md 4.2: a new comment is not missed).
func unhold(tx Tx, th *review.Thread, newOthers bool) error {
	if !newOthers || th.Hold != review.HoldHold {
		return nil
	}
	th.Hold = review.HoldAuto
	return tx.SetThreadChoices(*th)
}

func nodeSet(cs []review.GHCommentRead) map[string]bool {
	out := make(map[string]bool, len(cs))
	for _, c := range cs {
		out[c.NodeID] = true
	}
	return out
}

// syncComments copies the comments read of one thread (design.md 2.4 の 5): a new one
// comes in unseen and hidden from the agent; an edited one (its version changed) gets the
// new body, unseen and hidden again. A new comment of the viewer's own (what yugao sent as
// the viewer, or the viewer wrote on GitHub) comes in seen (#88): the user wrote it, so it
// is no news; it is hidden from the agent all the same until a hand-off. An edit of it
// makes it unseen like any other, as the editor may be someone else. res.NewComments
// counts only the new ones of others (#90). It reports whether a new comment of someone
// other than the viewer came in.
func (s *Sync) syncComments(tx Tx, threadID string, have []review.Comment, read []review.GHCommentRead, viewer string,
	now time.Time, res *readmodel.SyncResult) (bool, error) {
	byNode := map[string]review.Comment{}
	for _, c := range have {
		if c.IsGitHub() && c.GH.NodeID != "" {
			byNode[c.GH.NodeID] = c
		}
	}
	count := len(have)
	newOthers := false
	for _, r := range read {
		cur, exists := byNode[r.NodeID]
		mine := viewerWrote(r, viewer)
		next := review.Comment{ThreadID: threadID, Author: r.Author, State: review.SentLocal, Body: r.Body,
			CreatedAt: r.CreatedAt, UpdatedAt: r.Version(), Origin: review.OriginGitHub,
			GH: review.GHComment{NodeID: r.NodeID, URL: r.URL, Kind: r.Kind, ReviewState: r.ReviewState, AuthorType: r.AuthorType,
				Insider: r.Insider, HiddenHTML: r.HiddenHTML, Truncated: r.Truncated}}
		if !exists {
			if count >= review.MaxCommentsPerThread {
				res.Complete = false
				continue
			}
			count++
			id, err := s.newID(review.PrefixComment)
			if err != nil {
				return false, err
			}
			next.ID, next.Seen, next.AgentVisible = id, mine, false
			if err := tx.InsertGHComment(next); err != nil {
				return false, err
			}
			if !mine {
				res.NewComments++
				newOthers = true
			}
			continue
		}
		next.ID, next.GH.LocalAt = cur.ID, cur.GH.LocalAt
		next.Seen, next.AgentVisible, next.GH.Edited = cur.Seen, cur.AgentVisible, cur.GH.Edited
		if !r.Version().Equal(cur.UpdatedAt) {
			// Edited on GitHub: what the user has not read is not shown to the agent
			// until it is handed off again.
			// The viewer's own one too: someone with write access may have edited it.
			next.GH.Edited, next.Seen, next.AgentVisible = true, false, false
		} else if sameGH(cur, next) {
			continue
		}
		if err := tx.UpdateGHComment(next); err != nil {
			return false, err
		}
	}
	return newOthers, nil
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

// syncPending tells where the replies stacked on the viewer's pending review are
// (openspec/changes/archive/2026-12-06-review-others design-pending.md 5 章): submitted (0) when what they made
// was read as a submitted comment (a reply) or review (a review body, by its review's node
// id); gone (2) when a complete reading found no pending review of the viewer's and not
// them either. Nothing is sent again.
func syncPending(tx Tx, changeID string, read review.PRRead, now time.Time) error {
	rps, err := tx.RepliesOfChange(changeID)
	if err != nil {
		return err
	}
	submitted := map[string]bool{}
	for _, t := range read.Threads {
		for _, cm := range t.Comments {
			submitted[cm.NodeID] = true
		}
	}
	for _, cm := range read.Conversation {
		submitted[cm.NodeID] = true
	}
	for _, r := range rps {
		if r.State != review.ReplyPosted || r.OnPending == review.NotPending || r.PostedNodeID == "" {
			continue
		}
		switch {
		case submitted[r.PostedNodeID]:
			err = tx.SetReplyPending(r.ID, review.NotPending, now)
		case r.OnPending == review.StackedPending && read.Complete && (read.Pending == nil || stackedBefore(r, read) && !read.Pending.Holds(r.PostedNodeID)):
			// None, or one made again (deleted in the browser and begun anew, #43): what was
			// stacked is not on it. A reply stacked after the reading began is not on what was
			// read: it is left to the next sync.
			if err = tx.SetReplyPending(r.ID, review.GonePending, now); err == nil {
				err = reopenGoneLine(tx, r, now)
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// stackedBefore reports whether reply r was stacked (recorded posted, by this computer's
// clock) before the reading read began; false when that is not known.
func stackedBefore(r review.GHReply, read review.PRRead) bool {
	return !read.LocalStart.IsZero() && r.UpdatedAt.Before(read.LocalStart)
}

// reopenGoneLine opens again the local line thread of another person's pull request whose
// comment r, stacked on the pending review, never reached (#43): sending it resolved the
// thread, and a resolved one takes no new draft, so the comment could not be written again.
func reopenGoneLine(tx Tx, r review.GHReply, now time.Time) error {
	th, err := tx.Thread(r.ThreadID)
	if err != nil {
		return ignoreNotFound(err)
	}
	if th.IsGitHub() || th.Anchor == nil || th.ChangeID != r.ChangeID || th.State != review.ThreadResolved {
		return nil
	}
	th.State, th.UpdatedAt = review.ThreadOpen, now
	return tx.UpdateThread(th)
}

// removeGone handles what is no longer on GitHub, after a complete reading (design.md 2.4
// の 7): a GitHub thread not read is marked gone (it and its comments stay); a GitHub
// comment not read is removed from the threads not gone and the conversation, unless the
// outbox added it after the reading began; a GitHub comment in a local thread is removed.
func (s *Sync) removeGone(tx Tx, ths []review.Thread, seen map[string]bool, readComments map[string]map[string]bool, readAt, now time.Time) error {
	if len(ths) == 0 {
		return nil
	}
	// The replies sent from here stay (design.md 2.4 の 7).
	posted, err := tx.PostedReplyNodes(ths[0].ChangeID)
	if err != nil {
		return err
	}
	for _, th := range ths {
		if !th.IsGitHub() || th.GH.Subject == review.SubjectConversation || th.GH.NodeID == "" || seen[th.GH.NodeID] {
			continue
		}
		if !th.GH.Gone {
			th.GH.Gone, th.UpdatedAt = true, now
			if err := tx.UpdateGHThread(th); err != nil {
				return err
			}
		}
	}
	for _, th := range ths {
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return err
		}
		var keep map[string]bool
		switch {
		case !th.IsGitHub():
			keep = map[string]bool{} // none: a GitHub comment in a local thread is not GitHub's
		case th.GH.Subject == review.SubjectConversation:
			keep = readComments[th.ID]
		case th.GH.NodeID != "" && seen[th.GH.NodeID]:
			keep = readComments[th.ID]
		default:
			continue // gone: what was copied stays
		}
		for _, cm := range cms {
			if !cm.IsGitHub() || keep[cm.GH.NodeID] {
				continue
			}
			if th.IsGitHub() && !cm.GH.LocalAt.IsZero() && cm.GH.LocalAt.After(readAt) {
				continue // the outbox added it after the reading began
			}
			if th.IsGitHub() && posted[cm.GH.NodeID] {
				continue
			}
			if err := tx.DeleteComment(cm.ID); err != nil {
				return err
			}
		}
	}
	return nil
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

// LinkCandidate is the pull request L would link a change to, as the confirmation shows it.
type LinkCandidate struct {
	ChangeID string
	Repo     string // owner/name
	PR       review.OpenPR
}

var (
	ErrNoOpenPR       = i18n.Errorf(tNoOpenPR)
	ErrLinkedElswhere = i18n.Errorf(tLinkedElsewhere)
	ErrNoSigner       = i18n.Errorf(tNoSigner)
)

// FindLink looks for the pull request the change changeRef names would be linked to (L,
// design.md 2.5): the one open pull request from its head into its base, of the
// repository's own branch, linked to no other open or published change. It reads GitHub;
// it writes nothing.
func (s *Sync) FindLink(ctx context.Context, by actor.Actor, changeRef string) (LinkCandidate, error) {
	if err := actor.Check(by, actor.OpLinkPR); err != nil {
		return LinkCandidate{}, err
	}
	if s.signer == nil {
		return LinkCandidate{}, ErrNoSigner
	}
	id, err := s.changeID(ctx, changeRef)
	if err != nil {
		return LinkCandidate{}, err
	}
	var c review.Change
	var m review.RepoMeta
	var busy bool
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if m, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		busy, err = unfinishedOps(tx, id)
		return err
	}); err != nil {
		return LinkCandidate{}, err
	}
	if err := c.CheckLinkable(s.linkOK(c, m)); err != nil {
		return LinkCandidate{}, err
	}
	if busy {
		return LinkCandidate{}, ErrUnfinished
	}
	if m.Repo() == "" {
		return LinkCandidate{}, ErrNotGitHub
	}
	prs, err := s.reader.FindOpenPRs(ctx, m.Owner, m.Name, c.HeadBranch, c.BaseBranch)
	if err != nil {
		return LinkCandidate{}, err
	}
	switch len(prs) {
	case 0:
		return LinkCandidate{}, i18n.Errorf(tNoOpenPROf, c.HeadBranch, c.BaseBranch, ErrNoOpenPR)
	case 1:
	default:
		nums := make([]string, len(prs))
		for i, p := range prs {
			nums[i] = fmt.Sprintf("#%d", p.Number)
		}
		return LinkCandidate{}, i18n.Errorf(tManyOpenPRs, c.HeadBranch,
			c.BaseBranch, len(prs), strings.Join(nums, tNumsJoin.In(i18n.Default())))
	}
	return LinkCandidate{ChangeID: id, Repo: m.Repo(), PR: prs[0]}, nil
}

func unfinishedOps(tx ReadTx, changeID string) (bool, error) {
	ops, err := tx.OpsOfChange(changeID)
	if err != nil {
		return false, err
	}
	for _, o := range ops {
		if !o.State.Finished() {
			return true, nil
		}
	}
	return false, nil
}

// LinkPR links the change of cand to its pull request (the user said yes to it), signs the
// link and syncs at once. GitHub is only read.
func (s *Sync) LinkPR(ctx context.Context, by actor.Actor, cand LinkCandidate) (readmodel.SyncResult, error) {
	if err := actor.Check(by, actor.OpLinkPR); err != nil {
		return readmodel.SyncResult{}, err
	}
	if s.signer == nil {
		return readmodel.SyncResult{}, ErrNoSigner
	}
	err := s.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(cand.ChangeID)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		if m.Repo() == "" || !strings.EqualFold(m.Repo(), cand.Repo) {
			return ErrChanged
		}
		return s.link(tx, c, m, cand.PR)
	})
	if err != nil {
		return readmodel.SyncResult{}, err
	}
	s.mu.Lock()
	delete(s.last, cand.ChangeID)
	s.mu.Unlock()
	return s.syncPR(ctx, by, cand.ChangeID)
}

// link writes the link of c to pr with its signature, in tx.
func (s *Sync) link(tx Tx, c review.Change, m review.RepoMeta, pr review.OpenPR) error {
	if err := c.CheckLinkable(s.linkOK(c, m)); err != nil {
		return err
	}
	if pr.Head != c.HeadBranch || pr.Base != c.BaseBranch {
		return ErrChanged
	}
	if busy, err := unfinishedOps(tx, c.ID); err != nil {
		return err
	} else if busy {
		return ErrUnfinished
	}
	others, err := tx.LiveChangesOfPR(pr.Number)
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.ID != c.ID {
			return ErrLinkedElswhere
		}
	}
	c.PRNumber, c.PRNodeID, c.PRURL = pr.Number, pr.NodeID, review.PullURL(m.Owner, m.Name, pr.Number)
	link := review.LinkOf(c, m)
	if !link.Complete() {
		return ErrChanged
	}
	sig, err := s.signer.SignLink(link.Message())
	if err != nil {
		return err
	}
	return tx.SetPRLink(c.ID, pr.Number, pr.NodeID, c.PRURL, sig, s.now())
}

// StartCandidates are the open pull requests N may start from (design.md 2.5): the
// viewer's, from a branch of the repository that is here, linked to no change.
func (s *Sync) StartCandidates(ctx context.Context, by actor.Actor) ([]review.OpenPR, error) {
	if err := actor.Check(by, actor.OpLinkPR); err != nil {
		return nil, err
	}
	if s.signer == nil {
		return nil, ErrNoSigner
	}
	owner, name, err := s.identity(ctx)
	if err != nil {
		return nil, err
	}
	prs, err := s.reader.OpenPRs(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	var linked map[int]bool
	if err := s.store.View(ctx, func(tx ReadTx) error {
		cs, err := tx.Changes()
		if err != nil {
			return err
		}
		linked = map[int]bool{}
		for _, c := range cs {
			if c.State != review.StateClosed && c.PRNumber > 0 {
				linked[c.PRNumber] = true
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var out []review.OpenPR
	for _, p := range prs {
		if !p.ByViewer || linked[p.Number] || p.Head == p.Base {
			continue
		}
		if err := s.git.CheckBranch(ctx, p.Head); err != nil {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// identity is the repository's owner and name: the store's, or (before the first review)
// what git says of the remote.
func (s *Sync) identity(ctx context.Context) (string, string, error) {
	var m review.RepoMeta
	var ok bool
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		m, ok, err = tx.RepoMeta()
		return err
	}); err != nil {
		return "", "", err
	}
	if ok {
		if m.Repo() == "" {
			return "", "", ErrNotGitHub
		}
		return m.Owner, m.Name, nil
	}
	remote, err := s.git.DefaultRemote(ctx)
	if err != nil {
		return "", "", err
	}
	owner, name := s.git.Identity(ctx, remote)
	if owner == "" || name == "" {
		return "", "", ErrNotGitHub
	}
	return owner, name, nil
}

// StartFromPR starts a review of pr's head branch (titled as pr) and links it to pr, in one
// transaction, then syncs (N, design.md 2.5).
func (s *Sync) StartFromPR(ctx context.Context, by actor.Actor, pr review.OpenPR) (review.Change, readmodel.SyncResult, error) {
	return s.startFromPR(ctx, by, pr, "")
}

// startFromPR starts a review of pr's head branch (titled as pr) and links it to pr, in
// one transaction, then syncs; when expect is not "", the repository (both as prepared
// and inside the write transaction) must match it (case-insensitively).
func (s *Sync) startFromPR(ctx context.Context, by actor.Actor, pr review.OpenPR, expect string) (review.Change, readmodel.SyncResult, error) {
	if err := actor.Check(by, actor.OpLinkPR); err != nil {
		return review.Change{}, readmodel.SyncResult{}, err
	}
	if s.signer == nil {
		return review.Change{}, readmodel.SyncResult{}, ErrNoSigner
	}
	title := strings.TrimSpace(pr.Title)
	if review.ValidateTitle(title) != nil {
		title = fmt.Sprintf("PR #%d", pr.Number)
	}
	c, meta, err := s.prepareStart(ctx, by, StartInput{Title: title, Head: pr.Head, Base: pr.Base})
	if err != nil {
		return review.Change{}, readmodel.SyncResult{}, err
	}
	if !repoOK(meta, expect) {
		return review.Change{}, readmodel.SyncResult{}, ErrRepoMismatch
	}
	err = s.store.Update(ctx, func(tx Tx) error {
		if cur, ok, err := tx.RepoMeta(); err != nil {
			return err
		} else if ok && (!strings.EqualFold(cur.Repo(), meta.Repo()) || !repoOK(cur, expect)) {
			return ErrRepoMismatch
		}
		if err := insertStart(tx, c, meta); err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		if m.Repo() == "" {
			return ErrNotGitHub
		}
		if !repoOK(m, expect) {
			return ErrRepoMismatch
		}
		return s.link(tx, c, m, pr)
	})
	if err != nil {
		return review.Change{}, readmodel.SyncResult{}, err
	}
	// The change as linked (published, with its pull request).
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		c, err = tx.Change(c.ID)
		return err
	}); err != nil {
		return review.Change{}, readmodel.SyncResult{}, err
	}
	res, _, err := s.syncRead(ctx, by, c.ID, syncRun{expect: expect})
	return c, res, err
}
