package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Another person's pull request reviewed here (openspec/changes/archive/2026-12-06-review-others
// design-theirs.md): started from its number, fetched into refs/yugao/pr/<n>/ (never
// checked out), and followed by the sync when its author pushes. Nothing is written to
// GitHub in this stage.

// TheirsGit is what reviewing another person's pull request does of git (gitrepo.Repo).
type TheirsGit interface {
	PRFetchRuns(ctx context.Context) ([]outbox.PushRun, error)
	FetchPR(ctx context.Context, req outbox.PRFetchRequest) error
	KeepPRRefs(ctx context.Context, number int, oids []string) error
	DropPRRefs(ctx context.Context, number int) error
	PRRefNumbers(ctx context.Context) ([]int, error)
	// PRRefOIDs are the commits refs/yugao/pr/<number>/head and base point at (an error
	// when either is missing).
	PRRefOIDs(ctx context.Context, number int) (head, base string, err error)
	MergeBaseOf(ctx context.Context, a, b string) (string, error)
	PushURL(ctx context.Context, remote, owner, name string) (string, error)
}

// TheirsReader reads another person's pull request by its number (ghsync.Importer).
type TheirsReader interface {
	ReadTheirs(ctx context.Context, owner, name string, number int) (review.PRRead, review.GitHubRate, error)
}

// TheirsSigner signs the link of another person's pull request (v2 only for the MCP
// server's, approvalkey.LinkVerifier.SignTheirs; the TUI's key signs any).
type TheirsSigner interface {
	SignTheirs(msg []byte) (string, error)
}

// theirsDeps are what Sync needs to review other people's pull requests (nil: it cannot).
type theirsDeps struct {
	git    TheirsGit
	reader TheirsReader
	signer TheirsSigner
	lock   SendLock
}

// WithTheirs lets the sync start and follow other people's pull requests.
func (s *Sync) WithTheirs(git TheirsGit, reader TheirsReader, signer TheirsSigner, lock SendLock) *Sync {
	mustHave("WithTheirs", "the signer", signer)
	mustHave("WithTheirs", "the send lock", lock)
	s.theirs = &theirsDeps{git: git, reader: reader, signer: signer, lock: lock}
	return s
}

// RepoRegistry tells the GitHub owner/name the user registered for this repository in
// the host's settings (the cross-repo view's folders.toml, which a sandbox cannot write):
// "" when it is not registered (or has no owner/name).
type RepoRegistry interface {
	RegisteredRepo(ctx context.Context) (string, error)
}

// WithRegisteredRepo lets agents start other people's pull requests of the repository
// reg names, and of no other (#50): the store's repo_meta and .git/config, which say
// which repository is read, can be written from a sandbox.
func (s *Sync) WithRegisteredRepo(reg RepoRegistry) *Sync {
	s.registered = reg
	return s
}

var (
	// ErrNoTheirs is another person's pull request asked of a process that cannot fetch.
	ErrNoTheirs = i18n.Errorf(tNoTheirs)
	// ErrNoTheirsKey is the MCP server asked to start another person's pull request before
	// the TUI made the key.
	ErrNoTheirsKey = i18n.Errorf(tNoTheirsKey)
	// ErrNeedsConfirm is a fetch that needs a setting of the repository's no one confirmed.
	ErrNeedsConfirm = i18n.Errorf(tNeedsConfirm)
	// ErrNotRegistered is a repository with no GitHub owner/name.
	ErrNotRegistered = i18n.Errorf(tNotRegistered)
	// ErrTheirsUnregistered is an agent's start of another person's pull request in a
	// repository whose owner/name the user has not registered (#50).
	ErrTheirsUnregistered = i18n.Errorf(tTheirsUnregistered)
	// ErrTheirsRepoMismatch is an agent's start in a repository recorded (in the store or
	// .git/config) as another than the one the user registered (#50).
	ErrTheirsRepoMismatch = i18n.Errorf(tTheirsRepoMismatch, ErrRepoMismatch)
)

// FetchStopError is a fetch that stopped: why, in words.
type FetchStopError struct {
	Reason outbox.FFReason
	Detail string
}

func (e *FetchStopError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *FetchStopError) Localize(l i18n.Lang) string {
	switch e.Reason {
	case outbox.FFTooMany:
		return i18n.Message(l, review.ErrPRTooLarge)
	case outbox.FFNeedsConfirm:
		return tNeedsConfirmOf.F(l, i18n.Message(l, ErrNeedsConfirm), e.Detail)
	case outbox.FFSettings:
		return tFetchSettings.F(l, e.Detail)
	case outbox.FFRunsChanged:
		return tFetchRunsChanged.In(l)
	case outbox.FFRemoteMoved:
		return tFetchRemoteMoved.In(l)
	case outbox.FFNotTheRepository:
		return tFetchNotRepo.F(l, e.Detail)
	}
	if e.Detail != "" {
		return tFetchFailedOf.F(l, e.Detail)
	}
	return tFetchFailed.In(l)
}

// TheirsConfirm is what the user confirmed in the TUI before fetching: the settings of
// git's configuration as shown (design-theirs.md 2 の 3). Only the user's confirmation
// counts.
type TheirsConfirm struct {
	Runs []outbox.PushRun
}

// StartTheirsOf is StartTheirs of a pull request the user picked from a list of expect's
// (owner/name, the cross-repo view's registration, which the sandbox cannot write): the
// repository this one is recorded as must be it, or nothing is read nor fetched. "" when
// it was picked in this repository.
func (s *Sync) StartTheirsOf(ctx context.Context, by actor.Actor, lane review.Lane, number int, expect string, confirm *TheirsConfirm) (review.Change, readmodel.SyncResult, error) {
	// Any: the TUI gives "" for a number picked in the repository it has open, which is the
	// one read; there is no registration to compare it with.
	repo := anyRepo()
	if expect != "" {
		repo = onlyRepo(expect)
	}
	return s.startTheirs(ctx, by, lane, number, repo, confirm)
}

// TheirsSettings are the settings of the repository's a fetch would give git with -c
// ("key=value", empty when none): the TUI asks before using them; the others do not fetch
// with them (design-theirs.md 2 の 3).
func (s *Sync) TheirsSettings(ctx context.Context) ([]string, []outbox.PushRun, error) {
	if s.theirs == nil {
		return nil, nil, ErrNoTheirs
	}
	runs, err := s.theirs.git.PRFetchRuns(ctx)
	if err != nil {
		return nil, nil, err
	}
	var shown []string
	for _, p := range outbox.InRepoPins(runs) {
		shown = append(shown, termsafe.Visible(p))
	}
	return shown, runs, nil
}

// StartTheirs starts reviewing another person's pull request number (design-theirs.md 2
// 章): read from GitHub (open, not the viewer's, of the repository), fetched (confirm:
// the user's confirmation of the repository's settings, nil for none), and made a change
// of role theirs with its link signed, then synced. An open change of the pull request is
// returned as it is (its lane not changed). An agent's start is counted with its syncs. A
// lane (#221; "" for none) is put on the change made, or on the change of an agent's
// proposal of linking one's own pull request.
func (s *Sync) StartTheirs(ctx context.Context, by actor.Actor, lane review.Lane, number int, confirm *TheirsConfirm) (review.Change, readmodel.SyncResult, error) {
	// Any: a user names a pull request of the repository they have open; an agent's start is
	// narrowed to the registered repository in startTheirs.
	return s.startTheirs(ctx, by, lane, number, anyRepo(), confirm)
}

func (s *Sync) startTheirs(ctx context.Context, by actor.Actor, lane review.Lane, number int, expect expectRepo, confirm *TheirsConfirm) (review.Change, readmodel.SyncResult, error) {
	var res readmodel.SyncResult
	if err := actor.Check(by, actor.OpStartReview); err != nil {
		return review.Change{}, res, err
	}
	if err := checkLane(lane); err != nil {
		return review.Change{}, res, err
	}
	if err := actor.Check(by, actor.OpSyncPR); err != nil {
		return review.Change{}, res, err
	}
	if by.IsAgent() && s.agents == nil {
		return review.Change{}, res, actor.ErrNoSyncFromCLI
	}
	if s.theirs == nil {
		return review.Change{}, res, ErrNoTheirs
	}
	if confirm != nil && by != actor.UserTUI {
		return review.Change{}, res, actor.ErrUserOnly
	}
	if !review.ValidPRNumber(number) {
		return review.Change{}, res, inputErr("pr", review.ErrBadPRNumber)
	}
	// An agent reads only of the repository the user registered (#50): the store's
	// repo_meta and .git/config, which name the repository read below with the user's
	// token, can be written from a sandbox. The user of the TUI sees what they pick.
	agentStart := by.IsAgent()
	if agentStart {
		reg := ""
		if s.registered != nil {
			var err error
			if reg, err = s.registered.RegisteredRepo(ctx); err != nil {
				return review.Change{}, res, err
			}
		}
		if reg == "" {
			return review.Change{}, res, ErrTheirsUnregistered
		}
		if !expect.allows(reg) {
			return review.Change{}, res, ErrTheirsRepoMismatch
		}
		expect = onlyRepo(reg)
	}
	var m review.RepoMeta
	var hasMeta bool
	var existing review.Change
	var exists bool
	var open int
	var paused time.Duration
	now := s.now()
	err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if existing, exists, err = tx.LiveTheirs(number); err != nil || exists {
			return err
		}
		if m, hasMeta, err = tx.RepoMeta(); err != nil {
			return err
		}
		if open, err = tx.OpenTheirsCount(); err != nil {
			return err
		}
		paused, err = s.pause(tx, now)
		return err
	})
	if err != nil {
		return review.Change{}, res, err
	}
	if exists {
		return existing, res, nil
	}
	// The user's start is never a link proposal (one's own pull request is ErrOwnPR): the
	// limit is checked before GitHub is read. An agent's may be one, which the limit does
	// not bound: it is checked after the reading (openspec/changes/archive/2026-12-15-link-own-pr design.md 3.1).
	if !agentStart && open >= review.MaxOpenTheirs {
		return review.Change{}, res, review.ErrTooManyTheirs
	}
	if !hasMeta {
		remote, err := s.remote(ctx)
		if err != nil {
			return review.Change{}, res, err
		}
		owner, name := s.git.Identity(ctx, remote)
		m = review.RepoMeta{Owner: owner, Name: name, Remote: remote, UpdatedAt: now}
	}
	if m.Owner == "" || m.Name == "" {
		return review.Change{}, res, ErrNotRegistered
	}
	// The pull request the user confirmed is of expect: a repository recorded otherwise
	// (the store's, which the sandbox can write) is not read nor fetched from.
	if !repoOK(m, expect) {
		if agentStart {
			return review.Change{}, res, ErrTheirsRepoMismatch
		}
		return review.Change{}, res, ErrRepoMismatch
	}
	if paused > 0 {
		return review.Change{}, res, &BackoffError{RetryAfter: paused}
	}
	if by.IsAgent() {
		if err := s.agentTake(now); err != nil {
			return review.Change{}, res, err
		}
	}

	var read review.PRRead
	// The send lock the fetch took is held until the change is recorded (#43): a close of
	// an earlier change of the pull request, which removes its refs holding the lock, does
	// not see the refs fetched here without the change.
	var unlock func()
	defer func() {
		if unlock != nil {
			unlock()
		}
	}()
	for attempt := 0; ; attempt++ {
		read, err = s.readTheirs(ctx, m, number)
		if err != nil {
			return review.Change{}, res, err
		}
		t := read.Theirs
		switch {
		case read.Snapshot.State != review.PROpen:
			return review.Change{}, res, ErrPRClosed
		case t.ViewerDidAuthor && agentStart:
			// The user's own pull request: an agent proposes to link a change to it, which
			// the user approves (openspec/changes/archive/2026-12-15-link-own-pr design.md 3.1). Nothing is
			// fetched.
			c, err := s.proposeLink(ctx, by, lane, m, read)
			return c, res, err
		case t.ViewerDidAuthor:
			return review.Change{}, res, review.ErrOwnPR
		case open >= review.MaxOpenTheirs:
			// Another person's pull request only: one's own is no theirs change.
			return review.Change{}, res, review.ErrTooManyTheirs
		}
		unlock, err = s.fetchTheirsHeld(ctx, m, number, read, confirm, "")
		var fs *FetchStopError
		if errors.As(err, &fs) && fs.Reason == outbox.FFRemoteMoved && attempt == 0 {
			continue // pushed while it was read: read once more
		}
		if err != nil {
			return review.Change{}, res, err
		}
		break
	}
	t := read.Theirs
	head := read.Snapshot.HeadOID
	base, err := s.theirs.git.MergeBaseOf(ctx, t.BaseOID, head)
	if err != nil {
		return review.Change{}, res, err
	}
	id, err := s.newChangeID()
	if err != nil {
		return review.Change{}, res, err
	}
	now = s.now()
	title := t.Title
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("PR #%d", number)
	}
	c := review.Change{ID: id, Role: review.RoleTheirs, BaseBranch: read.Snapshot.BaseBranch, HeadBranch: t.HeadRef,
		HeadRepo: review.ForkHead(t.HeadRepo, m.Owner+"/"+m.Name), StartOID: head, BaseOID: base, HeadOID: head, Turn: review.TurnUser, State: review.StateOpen, Title: title, Body: t.Body,
		PRNumber: number, PRNodeID: read.Snapshot.NodeID, PRURL: review.PullURL(m.Owner, m.Name, number),
		CreatedBy: by, CreatedAt: now, UpdatedAt: now}
	link := review.LinkOf(c, m)
	if !link.Complete() {
		return review.Change{}, res, i18n.Errorf(tNoTheirsLink)
	}
	sig, err := s.theirs.signer.SignTheirs(link.Message())
	if errors.Is(err, ErrNoKey) {
		return review.Change{}, res, ErrNoTheirsKey
	}
	if err != nil {
		return review.Change{}, res, err
	}
	c.PRLinkSig = sig
	err = s.store.Update(ctx, func(tx Tx) error {
		if cur, ok, err := tx.LiveTheirs(number); err != nil {
			return err
		} else if ok {
			c = cur
			return errTheirsExists
		}
		if n, err := tx.OpenTheirsCount(); err != nil {
			return err
		} else if n >= review.MaxOpenTheirs {
			return review.ErrTooManyTheirs
		}
		if cur, ok, err := tx.RepoMeta(); err != nil {
			return err
		} else if ok && (!strings.EqualFold(cur.Repo(), m.Repo()) || !repoOK(cur, expect)) {
			return ErrRepoMismatch
		}
		if err := tx.InitRepoMeta(m); err != nil {
			return err
		}
		if err := tx.InsertTheirs(c); err != nil {
			return err
		}
		// Made at the user's turn: its review's confirmation screen waits (design.md 2.1).
		if err := approvalQueued(tx, by, lane, now, c.ID, review.EventReviewPR); err != nil {
			return err
		}
		return laneNow(tx, &c)
	})
	if errors.Is(err, errTheirsExists) {
		return c, res, nil
	}
	if err != nil {
		return review.Change{}, res, err
	}
	unlock()
	unlock = nil
	s.mu.Lock()
	s.last[c.ID] = now
	s.mu.Unlock()
	// Any: the transaction above checked expect, and link, which the write compares, has
	// that repository's owner and name.
	res, err = s.write(ctx, by, c, link, read, syncRun{expect: anyRepo()})
	if err != nil {
		return c, res, err
	}
	s.keepTheirs(ctx, c.ID, &res)
	return c, res, nil
}

var errTheirsExists = errors.New("theirs: already there")

// WithOthers lets the repository's screen read the other people's open pull requests of
// this repository (its O, design-theirs.md 3.2).
func (s *Sync) WithOthers(o OthersPRs) *Sync {
	s.others = o
	return s
}

// Others are the other people's open pull requests of this repository (the O of the
// repository's screen): Cross.Others for this one repository, with its bounds.
func (s *Sync) Others(ctx context.Context) (readmodel.Others, error) {
	if s.others == nil {
		return readmodel.Others{}, ErrNoTheirs
	}
	owner, name, err := s.identity(ctx)
	if err != nil {
		return readmodel.Others{}, err
	}
	repo := owner + "/" + name
	s.mu.Lock()
	if s.repoOthers == nil || !strings.EqualFold(s.othersRepo, repo) {
		s.repoOthers, s.othersRepo = NewRepoOthers(name, repo, s.others, s.clock), repo
	}
	c := s.repoOthers
	s.mu.Unlock()
	return c.Others(ctx)
}

// agentTake counts an agent's reading of GitHub (shared with its syncs).
func (s *Sync) agentTake(now time.Time) error {
	s.mu.Lock()
	low := s.rate.Low(now)
	s.mu.Unlock()
	if low {
		return &AgentLimitError{Message: tLeaveToTUI.In(i18n.Default())}
	}
	return s.agents.Take()
}

// readTheirs reads pull request number of m's repository, recording GitHub's rate.
func (s *Sync) readTheirs(ctx context.Context, m review.RepoMeta, number int) (review.PRRead, error) {
	read, rate, err := s.theirs.reader.ReadTheirs(ctx, m.Owner, m.Name, number)
	if rate.Known {
		s.mu.Lock()
		s.rate = rate
		s.mu.Unlock()
	}
	var rl *review.RateLimitedError
	if errors.As(err, &rl) {
		return read, s.paused(ctx, rl.Until)
	}
	if err != nil {
		return read, err
	}
	if read.Theirs == nil {
		return read, i18n.Errorf(tTheirsUnread)
	}
	return read, nil
}

// fetchTheirs fetches what read gave of pull request number into refs/yugao/pr/<n>/ for
// change owner, holding the lock of the sending (a push or a fast-forward does not run
// meanwhile).
func (s *Sync) fetchTheirs(ctx context.Context, m review.RepoMeta, number int, read review.PRRead, confirm *TheirsConfirm,
	owner review.ChangeID) error {
	unlock, err := s.fetchTheirsHeld(ctx, m, number, read, confirm, owner)
	if err == nil {
		unlock()
	}
	return err
}

// fetchTheirsHeld is fetchTheirs that, when it fetched, returns still holding the send
// lock: the caller lets go of it (a start records its change first, a follow its new
// head, #43).
func (s *Sync) fetchTheirsHeld(ctx context.Context, m review.RepoMeta, number int, read review.PRRead, confirm *TheirsConfirm,
	owner review.ChangeID) (func(), error) {
	unlock, err := s.theirs.lock.LockSend(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.fetchLocked(ctx, m, number, read, confirm, owner); err != nil {
		unlock()
		return nil, err
	}
	return func() { s.releasePR(ctx, number, unlock) }, nil
}

// releasePRTimeout bounds releasePR's look at the store and its removal of the refs, run
// after the caller's ctx may have ended (the order of store.CrossTimeout: a reading of one
// row and a git update-ref).
const releasePRTimeout = 5 * time.Second

// releasePR lets go of the send lock a fetch of pull request number took, removing its
// refs first when it has no open change by then (#43 item 9): a change closed while the
// fetch ran, whose close met the lock held and left the refs, or a start that failed
// after its fetch. The refs never point at a push no change records.
//
// It runs on ctx's values without its cancellation, bounded by releasePRTimeout (#232): a
// start that failed because ctx was cancelled or ran out of time is the case that needs
// the refs removed, and a cancelled ctx would fail the removal too.
func (s *Sync) releasePR(ctx context.Context, number int, unlock func()) {
	defer unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releasePRTimeout)
	defer cancel()
	var live bool
	if s.store.View(ctx, func(tx ReadTx) error {
		var err error
		_, live, err = tx.LiveTheirs(number)
		return err
	}) == nil && !live {
		_ = s.theirs.git.DropPRRefs(ctx, number)
	}
}

// fetchLocked is fetchTheirs with the send lock held. owner is the change the fetch is
// for ("" for a start, which records its change before it lets go of the lock): it must
// still be the open change of the pull request, else nothing is fetched (#43 item 9). A
// change closed meanwhile had its refs removed holding the lock; fetching for it would
// write them again for no change, the ref moved with no record of it.
func (s *Sync) fetchLocked(ctx context.Context, m review.RepoMeta, number int, read review.PRRead, confirm *TheirsConfirm,
	owner review.ChangeID) error {
	if owner != "" {
		var live review.Change
		var ok bool
		if err := s.store.View(ctx, func(tx ReadTx) error {
			var err error
			live, ok, err = tx.LiveTheirs(number)
			return err
		}); err != nil {
			return err
		}
		if !ok || live.ID != owner {
			return review.ErrChangeClosed
		}
	}
	url, allowed := fetchURL(ctx, s.theirs.git, m, PRLink{Owner: m.Owner, Name: m.Name, Number: number})
	req := outbox.PRFetchRequest{Number: number, URL: url, Allowed: allowed, HeadOID: read.Snapshot.HeadOID,
		BaseOID: read.Theirs.BaseOID, BaseRef: read.Snapshot.BaseBranch}
	if confirm != nil {
		req.Confirmed, req.Runs = true, confirm.Runs
	}
	err := s.theirs.git.FetchPR(ctx, req)
	var stop *outbox.FFStop
	if errors.As(err, &stop) {
		return &FetchStopError{Reason: stop.Reason, Detail: termsafe.Visible(stop.Detail)}
	}
	if err == nil {
		// refs/yugao/pr/<n>/head moved: the open change's head (still the DB's until the
		// sync moves it, which may fail) is kept under keep/ at once.
		s.keepLive(ctx, number)
	}
	return err
}

// keepLive keeps the commits of the open change of pull request number, if any (the send
// lock is held).
func (s *Sync) keepLive(ctx context.Context, number int) {
	var c review.Change
	var ths []review.Thread
	var ok bool
	if s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, ok, err = tx.LiveTheirs(number); err != nil || !ok {
			return err
		}
		ths, err = tx.Threads(c.ID)
		return err
	}) != nil || !ok {
		return
	}
	_ = s.theirs.git.KeepPRRefs(ctx, number, keepOIDs(c, ths))
}

// followTheirs fetches the new head of another person's pull request when the author
// pushed (design-theirs.md 2.1), with no setting of the repository's, and moves the
// change's threads to it. It returns the change as it is now; what could not be done is a
// warning, and the sync goes on with the head it had.
func (s *Sync) followTheirs(ctx context.Context, by actor.Actor, c review.Change, m review.RepoMeta, read review.PRRead,
	fetched *fetchedPR, res *readmodel.SyncResult) review.Change {
	if read.Snapshot.State != review.PROpen || read.Theirs == nil || read.Snapshot.HeadOID == c.HeadOID {
		return c
	}
	if review.BaseDiffers(c.BaseBranch, read.Snapshot.BaseBranch) {
		// GitHub has the pull request on another base than the change records (#367): a
		// head followed now would be compared from that base, and stay so were the base
		// put back, the title still saying the recorded one. The push is not followed
		// (nothing is sent meanwhile either), and is once the base is the change's again.
		res.Warnings = append(res.Warnings, tNewPushBaseMoved.In(i18n.Default()))
		return c
	}
	head := read.Snapshot.HeadOID
	if fetched != nil && fetched.head == head && s.stillFetched(ctx, c.PRNumber, read, fetched) {
		// F has just fetched this head with the user's confirmation (#138): nothing is
		// fetched again (an unconfirmed fetch would stop on the setting it confirmed).
	} else {
		// Fetched for this change only while it is still open (#43 item 9), and the refs
		// removed as the lock is let go of when it was closed while the fetch ran. A close
		// after that removes them itself, holding the lock then free.
		unlock, err := s.fetchTheirsHeld(ctx, m, c.PRNumber, read, nil, c.ID)
		if err != nil {
			var fs *FetchStopError
			if errors.As(err, &fs) && fs.Reason == outbox.FFNeedsConfirm {
				res.Warnings = append(res.Warnings, tNewPushFetch.In(i18n.Default()))
			} else {
				res.Warnings = append(res.Warnings, tNewPushFailed.F(i18n.Default(), termsafe.ErrorText(err)))
			}
			// The author pushed again after F's fetch (#128): the change moves to the head F
			// fetched with the user's confirmation, the warning saying there is a newer one.
			if fetched == nil || fetched.head == head || fetched.head == c.HeadOID || !s.stillFetched(ctx, c.PRNumber, read, fetched) {
				return c
			}
			head = fetched.head
		} else {
			unlock()
		}
	}
	base, err := s.theirs.git.MergeBaseOf(ctx, read.Theirs.BaseOID, head)
	if err != nil {
		res.Warnings = append(res.Warnings, tNewPushNoBase.In(i18n.Default()))
		return c
	}
	warnings, err := s.refreshTo(ctx, by, c.ID, &headTo{from: c.HeadOID, head: head, base: base})
	res.Warnings = append(res.Warnings, warnings...)
	if err != nil {
		res.Warnings = append(res.Warnings, tNewHeadFailed.F(i18n.Default(), termsafe.ErrorText(err)))
	}
	_ = s.store.View(ctx, func(tx ReadTx) error {
		cur, err := tx.Change(c.ID)
		if err == nil {
			c = cur
		}
		return err
	})
	return c
}

// FetchTheirs is the TUI's F on another person's pull request: read it again and fetch its
// head with the settings the user confirmed (design-theirs.md 2 の 3), then follow it.
func (s *Sync) FetchTheirs(ctx context.Context, by actor.Actor, changeRef string, confirm *TheirsConfirm) (readmodel.SyncResult, error) {
	var res readmodel.SyncResult
	if err := actor.Check(by, actor.OpSyncPR); err != nil {
		return res, err
	}
	if !by.IsUser() {
		return res, actor.ErrUserOnly
	}
	if s.theirs == nil {
		return res, ErrNoTheirs
	}
	id, err := s.changeID(ctx, changeRef)
	if err != nil {
		return res, err
	}
	var c review.Change
	var m review.RepoMeta
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		m, _, err = tx.RepoMeta()
		return err
	}); err != nil {
		return res, err
	}
	if !c.IsTheirs() {
		return res, i18n.Errorf(tNotTheirs)
	}
	if err := c.CheckSyncable(); err != nil {
		return res, err
	}
	if !s.linkOK(c, m) {
		return res, review.ErrLinkUnverified
	}
	read, err := s.readTheirs(ctx, m, c.PRNumber)
	if err != nil {
		return res, err
	}
	if read.Snapshot.NodeID != c.PRNodeID {
		return res, &review.BranchChangedError{Reason: review.ErrOtherPR}
	}
	if read.Snapshot.State == review.PROpen && read.Snapshot.HeadOID != c.HeadOID &&
		review.BaseDiffers(c.BaseBranch, read.Snapshot.BaseBranch) {
		return res, review.ErrBaseMoved // nothing is fetched to follow on another base (followTheirs)
	}
	// Any: the user's F inside the repository the TUI has open, on a change whose signed
	// link (checked above) has the repository's owner and name.
	run := syncRun{expect: anyRepo()}
	if read.Snapshot.State == review.PROpen && read.Snapshot.HeadOID != c.HeadOID {
		if err := s.fetchTheirs(ctx, m, c.PRNumber, read, confirm, c.ID); err != nil {
			return res, err
		}
		// The follow takes what was fetched now, however soon after another sync.
		run.force, run.fetched = true, &fetchedPR{head: read.Snapshot.HeadOID, base: read.Theirs.BaseOID}
	}
	res, _, err = s.syncRead(ctx, by, id, run)
	return res, err
}

// fetchedPR is the head and base of a pull request a confirmed fetch has just written to
// refs/yugao/pr/<n>/.
type fetchedPR struct{ head, base string }

// stillFetched reports whether the follow may take the head F has just fetched (fetched)
// without fetching it: when GitHub still gives the base fetched with it, and
// refs/yugao/pr/<n>/head and base, read with the send lock held, still point at the two. Any
// other sync (L, the automatic one) has no fetched and fetches with no confirmation.
func (s *Sync) stillFetched(ctx context.Context, number int, read review.PRRead, fetched *fetchedPR) bool {
	if !review.ValidOID(fetched.head) || !review.ValidOID(fetched.base) || read.Theirs.BaseOID != fetched.base {
		return false
	}
	unlock, err := s.theirs.lock.LockSend(ctx)
	if err != nil {
		return false
	}
	defer unlock()
	head, base, err := s.theirs.git.PRRefOIDs(ctx, number)
	return err == nil && head == fetched.head && base == fetched.base
}

// keepTheirs keeps the commits the change's threads and reviews point at in
// refs/yugao/pr/<n>/keep/ (design-theirs.md 2.1: at most review.MaxKeepRefs, the newest),
// and removes the refs of a closed change. It reads the change and writes the refs holding
// the send lock (#43), as a fetch of the pull request and a start record theirs: what it
// reads is not left behind by one of them meanwhile. When another process holds the lock,
// nothing is done: the next sync or start of another person's pull request does it (the
// other may be fetching this very pull request). The refs of pull requests with no open
// change (a close that met the lock held, a start that failed after its fetch) go then too.
func (s *Sync) keepTheirs(ctx context.Context, id review.ChangeID, res *readmodel.SyncResult) {
	if s.theirs == nil {
		return
	}
	unlock, err := s.theirs.lock.LockSend(ctx)
	if errors.Is(err, ErrSendBusy) {
		return
	}
	if err != nil {
		res.Warnings = append(res.Warnings, tRefsTidyFailed.In(i18n.Default()))
		return
	}
	defer unlock()
	s.keepLocked(ctx, id, res)
	s.dropLeftRefs(ctx, res)
}

// maxDropLeft bounds the pull requests whose left refs one sync removes (refs/yugao/pr/
// can be written from a sandbox): the rest go at the next.
const maxDropLeft = 20

// dropLeftRefs removes the refs of the pull requests with no open change here (the send
// lock is held: a start records its change before it lets go of the lock, so no refs are
// seen fetched but not yet recorded).
func (s *Sync) dropLeftRefs(ctx context.Context, res *readmodel.SyncResult) {
	nums, err := s.theirs.git.PRRefNumbers(ctx)
	if err != nil || len(nums) == 0 {
		return
	}
	var left []int
	if s.store.View(ctx, func(tx ReadTx) error {
		for _, n := range nums {
			_, live, err := tx.LiveTheirs(n)
			if err != nil {
				return err
			}
			if !live {
				left = append(left, n)
			}
		}
		return nil
	}) != nil {
		return
	}
	for i, n := range left {
		if i >= maxDropLeft {
			break
		}
		if err := s.theirs.git.DropPRRefs(ctx, n); err != nil {
			res.Warnings = append(res.Warnings, tRefsDropFailed.In(i18n.Default()))
			return
		}
	}
}

// keepLocked is keepTheirs with the send lock held.
func (s *Sync) keepLocked(ctx context.Context, id review.ChangeID, res *readmodel.SyncResult) {
	var c review.Change
	var ths []review.Thread
	var live bool
	err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if !c.IsTheirs() {
			return nil
		}
		if c.State == review.StateClosed {
			_, live, err = tx.LiveTheirs(c.PRNumber)
			return err
		}
		ths, err = tx.Threads(id)
		return err
	})
	if err != nil || !c.IsTheirs() || !review.ValidPRNumber(c.PRNumber) {
		return
	}
	if c.State == review.StateClosed {
		if !live {
			if err := s.theirs.git.DropPRRefs(ctx, c.PRNumber); err != nil {
				res.Warnings = append(res.Warnings, tRefsDropFailed.In(i18n.Default()))
			}
		}
		return
	}
	if err := s.theirs.git.KeepPRRefs(ctx, c.PRNumber, keepOIDs(c, ths)); err != nil {
		res.Warnings = append(res.Warnings, tKeepHeadFailed.In(i18n.Default()))
	}
}

// keepOIDs are the commits to keep of c: the reviewed head, the start, and those of its
// threads (their commits and merge-bases), the newest threads first, at most
// review.MaxKeepRefs.
func keepOIDs(c review.Change, ths []review.Thread) []string {
	sort.SliceStable(ths, func(a, b int) bool { return ths[a].CreatedAt.After(ths[b].CreatedAt) })
	seen := map[string]bool{}
	var out []string
	add := func(o string) {
		if len(out) < review.MaxKeepRefs && review.ValidOID(o) && !seen[o] {
			seen[o] = true
			out = append(out, o)
		}
	}
	// The change's own head and base first: refs/yugao/pr/<n>/head may already be a newer
	// fetch's (the DB's head_oid is what is read).
	add(c.HeadOID)
	add(c.BaseOID)
	add(c.ReviewedOID)
	add(c.StartOID)
	for _, th := range ths {
		if th.Anchor != nil {
			add(th.Anchor.CommitOID)
		}
		add(th.BaseOID)
	}
	return out
}
