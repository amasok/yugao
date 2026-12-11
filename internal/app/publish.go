package app

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Making the pull request (design.md 3.7 and 7 章, spec pr-publish): the confirmation
// screen's values (Prepare), the user's approval of them (Approve), and sending what was
// approved (Send), with the user's ways out of a held or failed operation (Retry, Discard,
// and Approve again). Nothing reaches GitHub but an approved operation (ADR 0100).

// Remote is GitHub and the remote pushed to (ghsync.Sender).
type Remote interface {
	// Viewer is the token's account. outbox.ErrNoGH, ErrNotLoggedIn, ErrOffline.
	Viewer(ctx context.Context) (outbox.Viewer, error)
	RepositoryID(ctx context.Context, owner, name string) (string, error)
	// RemoteBranch is the commit branch points at on the remote at url (ls-remote).
	RemoteBranch(ctx context.Context, url, branch string) (oid string, found bool, err error)
	Push(ctx context.Context, p outbox.PushPayload) outbox.Report
	Create(ctx context.Context, o outbox.Op, tokens []string) outbox.Report
	Find(ctx context.Context, o outbox.Op, tokens []string, firstSent time.Time) outbox.Lookup
	// Now is GitHub's time now (first_sent_at).
	Now() time.Time
	RespondRemote
	ReviewRemote
	MergeRemote
	ReviewerRemote
	// RequestPublished asks the reviewers of o, the review request of an approval to
	// publish, to review pull request prID (the change's signed link).
	RequestPublished(ctx context.Context, o outbox.Op, prID string) outbox.Report
}

// PublishGit is what publishing reads of git besides Git (gitrepo.Repo).
type PublishGit interface {
	Git
	PushURL(ctx context.Context, remote, owner, name string) (string, error)
	TrackingOID(ctx context.Context, remote, branch string) (string, bool, error)
	Ahead(ctx context.Context, branch, oid string) (ahead, behind int, ok bool, err error)
	// PushRuns is what runs, or changes where git sends, when pushing to remote (the
	// hooks and the git settings, design.md 7.5).
	PushRuns(ctx context.Context, remote string) ([]outbox.PushRun, error)
	// TaskFile is the .asana.json at the top of the work tree branch is checked out in
	// (openspec/changes/archive/2026-12-05-asana-task-linkdesign.md 2・3 章): outbox.ErrNoTaskFile when there
	// is none to read, an *outbox.TaskFileError when it is there and may not be read.
	TaskFile(ctx context.Context, branch string) (outbox.TaskFile, error)
}

// Signer signs an approval's operations with a key only the host has, and checks them
// before they are sent (ADR 0100 の 7, design.md 7.5).
type Signer interface {
	Sign(msg []byte) (string, error)
	Verify(msg []byte, sig string) (bool, error)
	// Revoke records, where only the host writes, that an approval is not to be sent
	// again (discarded or done): the store's states can be written from a sandbox.
	Revoke(approvalID string) error
	Revoked(approvalID string) (bool, error)
}

// ErrRevoked is why an operation of an approval that was discarded or done is held when
// it is found to be sent again.
var ErrRevoked = i18n.Errorf(tRevoked)

// SendLock keeps sending to one process at a time (the store's send lock). It returns
// ErrSendBusy when another holds it.
type SendLock interface {
	LockSend(ctx context.Context) (unlock func(), err error)
}

var (
	// ErrSendBusy is another process sending the outbox.
	ErrSendBusy = i18n.Errorf(tSendBusy)
	// ErrUnfinished is a change with an operation not finished: no new approval.
	ErrUnfinished = i18n.Errorf(tUnfinished)
	// ErrChanged is an approval of values that are no longer what is there.
	ErrChanged = i18n.Errorf(tChanged)
	// ErrAgentTurnPublish is the confirmation screen refused while it is the agent's turn.
	ErrAgentTurnPublish = i18n.Errorf(tAgentTurnPublish)
	// ErrNotGitHub is a repository whose remote was not GitHub's when the review started.
	ErrNotGitHub = i18n.Errorf(tNotGitHub)
	// ErrRemoteChanged is a push URL that no longer points at the repository recorded.
	ErrRemoteChanged = i18n.Errorf(tRemoteChanged)
	// ErrNoTrackingBase is a base without its remote-tracking ref.
	ErrNoTrackingBase = i18n.Errorf(tNoTrackingBase)
	// ErrNothingToRetry is a change with no failed operation.
	ErrNothingToRetry = i18n.Errorf(tNothingToRetry)
	// ErrNothingToDiscard is a change with no held or failed operation.
	ErrNothingToDiscard = i18n.Errorf(tNothingToDiscard)
	// ErrTooManyPushRuns is more hooks and settings run on push than the confirmation
	// screen shows (readmodel.MaxPushRuns): what is not shown cannot be approved.
	ErrTooManyPushRuns = i18n.Errorf(tTooManyPushRuns, readmodel.MaxPushRuns)
)

// changedBy is ErrChanged with what could not be read again at the approval (what, and
// why: terminal-safe), so that the screen opened again says it (#43).
func changedBy(what i18n.Text, err error) error {
	return i18n.Errorf(tChangedBy, ErrChanged, what, termsafe.String(err.Error()))
}

// pushRunsWhat names the hooks and settings in changedBy.
var pushRunsWhat = tPushRunsWhat

// pushRunsError is git's failure to read what runs on push (approvalLocal.current): the
// approval takes it as a change since the screen (#43), the screen shows it as it is.
type pushRunsError struct{ err error }

func (e *pushRunsError) Error() string               { return e.err.Error() }
func (e *pushRunsError) Localize(l i18n.Lang) string { return i18n.Message(l, e.err) }
func (e *pushRunsError) Unwrap() error               { return e.err }

// Publish is the use cases of making the pull request.
type Publish struct {
	deps
	git    PublishGit
	remote Remote
	lock   SendLock
	signer Signer
	linker LinkSigner // signs the link to a pull request a create made (nil: none)
	home   string     // the user's home folder, shown as ~
	sync   *Sync      // reads the pull request for the screen to respond (nil: none)
	// webCreds are the passkeys registered for approving in the browser (nil: none, and
	// NewWebProof refuses).
	webCreds WebCredentials
	// webProved are the challenges NewWebProof made a proof of (memory only): one
	// passkey's check makes one proof, even with a key whose sign count stays 0.
	webMu     sync.Mutex
	webProved map[string]bool

	// mine is, by change, the review threads (node ids) the viewer started as GitHub said
	// when the screen to respond last opened: only those are resolved (design.md 6.2,
	// 決めたこと 7). It is this process's memory, never the store's.
	mineMu sync.Mutex
	mine   map[string]map[string]bool
	// cands is, by change, the reviewers (reviewerKey) its confirmation screen showed as
	// ones that may be asked (openspec/changes/archive/2026-12-05-request-reviewers design.md 4.4): memory only.
	cands map[string]map[string]bool
	// viewers is, by change, the viewer's login its confirmation screen was opened as.
	viewers map[string]string
	// lastLookup is when a name typed on a screen was last looked up.
	lastLookup time.Time
	// settings are the settings' names offered on the screens ([review] reviewers).
	settings []string
	// sendMode is how the screen to respond sends the replies at first ([review] send).
	sendMode string
}

// keepMine remembers the threads read started by the viewer, for change id: GitHub's first
// comment of each is the viewer's, and it is the one the store recorded as the thread's
// start (review.StarterRecorded).
func (p *Publish) keepMine(ctx context.Context, id string, read review.PRRead) error {
	set := map[string]bool{}
	err := p.store.View(ctx, func(tx ReadTx) error {
		ths, err := tx.Threads(id)
		if err != nil {
			return err
		}
		replies, err := tx.RepliesOfChange(id)
		if err != nil {
			return err
		}
		byNode := map[string]review.Thread{}
		for _, th := range ths {
			if th.IsGitHub() && th.GH.NodeID != "" {
				byNode[th.GH.NodeID] = th
			}
		}
		for _, t := range read.Threads {
			th, ok := byNode[t.NodeID]
			if ok && t.NodeID != "" && t.StartedBy(read.Snapshot.ViewerLogin) &&
				review.StarterRecorded(th, t.FirstCommentID, ths, replies) {
				set[t.NodeID] = true
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	p.mineMu.Lock()
	defer p.mineMu.Unlock()
	if p.mine == nil {
		p.mine = map[string]map[string]bool{}
	}
	p.mine[id] = set
	return nil
}

// isMine reports whether the screen to respond of change id read thread nodeID as the
// viewer's.
func (p *Publish) isMine(id, nodeID string) bool {
	p.mineMu.Lock()
	defer p.mineMu.Unlock()
	return nodeID != "" && p.mine[id][nodeID]
}

// WithHome makes the confirmation screen show paths under home as ~.
func (p *Publish) WithHome(home string) *Publish {
	p.home = home
	return p
}

// NewPublish makes the publishing use cases. lock and signer are required.
func NewPublish(store Store, git PublishGit, clock Clock, remote Remote, lock SendLock, signer Signer) *Publish {
	mustHave("NewPublish", "the send lock", lock)
	mustHave("NewPublish", "the signer", signer)
	return &Publish{deps: newDeps(store, git, clock), git: git, remote: remote, lock: lock, signer: signer}
}

// unfinished tells a change's operations apart: any being sent or ready to be sent
// (blocking), and the approval of the held or failed ones (to approve again or discard).
type opsState struct {
	blocking bool        // an operation sending, or pending and next in its approval
	stuck    []outbox.Op // the held and failed operations
	latest   []outbox.Op // the latest approval's operations
	all      []outbox.Op // every operation of the change
	byApprov map[string][]outbox.Op
}

func readOps(tx ReadTx, changeID string) (opsState, error) {
	all, err := tx.OpsOfChange(changeID)
	if err != nil {
		return opsState{}, err
	}
	s := opsState{all: all, byApprov: map[string][]outbox.Op{}}
	var order []string
	for _, o := range all {
		if _, ok := s.byApprov[o.ApprovalID]; !ok {
			order = append(order, o.ApprovalID)
		}
		s.byApprov[o.ApprovalID] = append(s.byApprov[o.ApprovalID], o)
		if o.State == outbox.Held || o.State == outbox.Failed {
			s.stuck = append(s.stuck, o)
		}
		if o.State == outbox.Sending {
			s.blocking = true
		}
	}
	for _, a := range order {
		if n := outbox.Next(s.byApprov[a]); n != nil && n.State == outbox.Pending {
			s.blocking = true
		}
	}
	if len(order) > 0 {
		s.latest = s.byApprov[order[len(order)-1]]
	}
	return s, nil
}

// unfinished reports whether the change has an operation not finished.
func (s opsState) unfinished() bool {
	for _, o := range s.all {
		if o.State.Unfinished() {
			return true
		}
	}
	return false
}

// keyedError is a refusal in words that name the key to press next (#24); errors.Is still
// finds the error it stands for. msg is an error of pairs (i18n.Errorf), written in the
// language of whoever shows it.
type keyedError struct {
	err error
	msg error
}

func (e *keyedError) Error() string               { return e.msg.Error() }
func (e *keyedError) Unwrap() error               { return e.err }
func (e *keyedError) Localize(l i18n.Lang) string { return i18n.Message(l, e.msg) }

// stuckWords names the held and failed operations ("保留の merge ", "失敗した送り出しの操作"),
// whether they are all a merge's, and whether one failed (ok false when there are none).
func (s opsState) stuckWords() (what i18n.Text, merge, failed, ok bool) {
	if len(s.stuck) == 0 {
		return i18n.Text{}, false, false, false
	}
	held := false
	merge = true
	for _, o := range s.stuck {
		if o.State == outbox.Failed {
			failed = true
		} else {
			held = true
		}
		if o.ApprovalKind != outbox.ApprovalMerge {
			merge = false
		}
	}
	switch {
	case held && failed && merge:
		what = tStuckHeldFailedMerge
	case failed && merge:
		what = tStuckFailedMerge
	case merge:
		what = tStuckHeldMerge
	case held && failed:
		what = tStuckHeldFailedOps
	case failed:
		what = tStuckFailedOps
	default:
		what = tStuckHeldOps
	}
	return what, merge, failed, true
}

// stuckGuide is how to get the held and failed operations out of the way before pulling
// with F (nil when there are none): x discards them (the user's choice only, never on its
// own); a failed one of another approval may also be sent again with r.
func (s opsState) stuckGuide() error {
	what, merge, failed, ok := s.stuckWords()
	switch {
	case !ok:
		return nil
	case failed && !merge:
		return i18n.Errorf(tStuckGuideRetry, what, what)
	}
	return i18n.Errorf(tStuckGuide, what, what)
}

// unfinishedFF is ErrUnfinished in words that say what to press next before pulling with F
// (#24).
func unfinishedFF(s opsState) error {
	if s.blocking {
		return &keyedError{ErrUnfinished, i18n.Errorf(tSendingThenFF)}
	}
	if g := s.stuckGuide(); g != nil {
		return &keyedError{ErrUnfinished, g}
	}
	return ErrUnfinished
}

// tokens are the markers of every create of the change (discarded ones too).
func (s opsState) tokens() []string {
	var out []string
	for _, o := range s.all {
		if o.Kind == outbox.KindCreatePR && o.Marker != "" {
			out = append(out, o.Marker)
		}
	}
	return out
}

// canApprove is nil when the change may get an approval: open, the user's turn, and no
// operation unfinished (or, approving again, none being sent or ready to be sent).
func canApprove(c review.Change, s opsState, again bool) error {
	if err := c.CheckOp(actor.OpApprove); err != nil {
		return err
	}
	switch c.State {
	case review.StatePublished:
		return review.ErrChangePublished
	case review.StateClosed:
		return review.ErrChangeClosed
	}
	if c.Turn != review.TurnUser {
		return ErrAgentTurnPublish
	}
	if s.blocking || (!again && s.unfinished()) {
		return ErrUnfinished
	}
	return nil
}

// current is what is there now of what an approval approves (design.md 7.1), read from
// git and the change: the push URL (it must still point at the repository recorded), the
// remote-tracking base, the head branch. Draft and the viewer are the caller's.
func (p approvalLocal) current(ctx context.Context, c review.Change, m review.RepoMeta) (outbox.Fingerprint, []outbox.PushRun, error) {
	f := outbox.Fingerprint{Owner: m.Owner, Name: m.Name, BaseBranch: c.BaseBranch, HeadBranch: c.HeadBranch,
		Title: c.Title, Body: c.Body, Lang: outbox.BodyLang(i18n.Default())}
	if m.Owner == "" || m.Name == "" || m.Remote == "" {
		return f, nil, ErrNotGitHub
	}
	// Checked when the change starts, and again here: the store may be written after that.
	if c.HeadBranch == c.BaseBranch {
		return f, nil, review.ErrSameBranch
	}
	u, err := p.git.PushURL(ctx, m.Remote, m.Owner, m.Name)
	if err != nil {
		return f, nil, i18n.Errorf(tWithDetail, ErrRemoteChanged, termsafe.String(err.Error()))
	}
	f.PushURL = u
	base, ok, err := p.git.TrackingOID(ctx, m.Remote, c.BaseBranch)
	if err != nil {
		return f, nil, err
	}
	if !ok {
		return f, nil, i18n.Errorf(tWithDetail, ErrNoTrackingBase, m.Remote+"/"+c.BaseBranch)
	}
	f.BaseOID = base
	if f.HeadOID, err = p.git.BranchOID(ctx, c.HeadBranch); err != nil {
		return f, nil, err
	}
	runs, err := p.git.PushRuns(ctx, m.Remote)
	if err != nil {
		return f, nil, &pushRunsError{err}
	}
	f.PushRuns = outbox.PushRunsDigest(runs)
	return f, runs, nil
}

// load reads a change, the repository and the change's operations.
func (p approvalLocal) load(ctx context.Context, id string) (review.Change, review.RepoMeta, opsState, error) {
	var c review.Change
	var m review.RepoMeta
	var s opsState
	err := p.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if m, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		s, err = readOps(tx, id)
		return err
	})
	return c, m, s, err
}

// Prepare is the confirmation screen of a change (design.md 3.7): the head read again, the
// account GitHub says the token is of, and what the approval would send. again: approving
// again after a held or failed operation (the draft is the earlier approval's). It refuses,
// saying why, when the screen may not open (spec: 確認の画面を開かないとき).
func (p *Publish) Prepare(ctx context.Context, by actor.Actor, changeRef string, again bool) (readmodel.PublishPreview, error) {
	var out readmodel.PublishPreview
	if err := actor.Check(by, actor.OpApprove); err != nil {
		return out, err
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	c, m, s, err := p.local().load(ctx, id)
	if err != nil {
		return out, err
	}
	if err := canApprove(c, s, again); err != nil {
		return out, err
	}
	// The trailers' warnings show in the overview; the screen shows the head read here.
	if _, err := p.refresh(ctx, by, id); err != nil {
		return out, err
	}
	if c, m, s, err = p.local().load(ctx, id); err != nil {
		return out, err
	}
	l, err := p.local().localPublish(ctx, by, c, m, s, again, nil)
	if err != nil {
		return out, err
	}
	return p.completePublish(ctx, l)
}

// completePublish is the GitHub stage of the screen to publish (Prepare): the viewer, the
// repository's id, GitHub's head branch, what changed since the approval approved again,
// and the reviewers looked up (kept in memory for the approval).
func (p *Publish) completePublish(ctx context.Context, l publishLocal) (readmodel.PublishPreview, error) {
	out, c, m, cur := l.out, l.c, l.m, l.cur
	viewer, err := p.remote.Viewer(ctx)
	if err != nil {
		return readmodel.PublishPreview{}, err
	}
	repoID, err := p.remote.RepositoryID(ctx, m.Owner, m.Name)
	if err != nil {
		return readmodel.PublishPreview{}, err
	}
	remoteOID, remoteHas, err := p.remote.RemoteBranch(ctx, cur.PushURL, c.HeadBranch)
	if err != nil {
		return readmodel.PublishPreview{}, err
	}
	out.RepoID, out.Viewer, out.ViewerID = repoID, termsafe.String(viewer.Login), viewer.ID
	out.RemoteHas, out.RemoteOID = remoteHas, remoteOID
	if l.reapprove {
		cur.ViewerID = viewer.ID
		for _, ch := range outbox.Changes(l.earlier, cur) {
			out.Changed = append(out.Changed, termsafe.String(ch))
		}
	}
	cands := notViewer(l.cands, viewer.Login)
	var keys []string
	out.Reviewers, keys = publishRows(cands, p.lookup(ctx, m.Owner, cands))
	p.keepCandidates(c.ID, viewer.Login, keys)
	return out, nil
}

// ApproveInput is what the confirmation screen showed, which the user approves.
type ApproveInput struct {
	Change   string
	Repo     string // owner/name
	Head     string // the branch pushed
	Base     string // the branch the pull request goes into
	PushURL  string
	BaseOID  string
	HeadOID  string
	Title    string
	Body     string
	Draft    bool
	ViewerID string
	Viewer   string // login
	RepoID   string
	PushRuns string // the digest of what runs on push the screen showed (PushRunsOf)
	// TaskLink is the Asana task's link the screen showed and the user left in ("" left
	// out, or none).
	TaskLink string
	// Again: approving again after a held or failed operation (its approval's remains are
	// discarded in the same transaction).
	Again bool
	// Reviewers are the screen's rows: those Selected are asked to review once the pull
	// request is made (openspec/changes/archive/2026-12-05-request-reviewers design.md 4.4), each one the
	// screen showed as one that may be asked, with the same id and name.
	Reviewers []readmodel.PublishReviewer
}

// Approve queues the push and the making of the pull request the user approved (spec: 承認は
// 内容に結ぶ): in one transaction, the values shown are compared with the change and git
// as they are now (ErrChanged when one differs), and the two operations go in with the
// values' digest. Only the TUI's user approves (ADR 0101; archtest checks that only the TUI
// calls it).
func (p *Publish) Approve(ctx context.Context, by actor.Actor, in ApproveInput) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApprove); err != nil {
		return nil, err
	}
	if err := refuseWebApprove(by); err != nil {
		return nil, err
	}
	pl, err := p.planPublish(ctx, in)
	if err != nil {
		return nil, err
	}
	return p.queue(ctx, by, pl, nil)
}

// publishPlan is an approval to publish, checked before its transaction: what build makes
// its operations of (the same for Approve, ApproveVerified and ApprovalDigests).
type publishPlan struct {
	p      *Publish
	in     ApproveInput
	id     string
	picked []readmodel.PublishReviewer
	token  string
	ids    []string
	now    time.Time
}

// planPublish checks in, the values an approval to publish was given, before the
// transaction, and makes the new operations' ids.
func (p *Publish) planPublish(ctx context.Context, in ApproveInput) (*publishPlan, error) {
	id, err := p.changeID(ctx, in.Change)
	if err != nil {
		return nil, err
	}
	if in.ViewerID == "" || in.RepoID == "" {
		return nil, ErrChanged
	}
	var picked []readmodel.PublishReviewer
	for _, r := range in.Reviewers {
		if r.Selected {
			picked = append(picked, r)
		}
	}
	if len(picked) > outbox.MaxRequestReviewers {
		return nil, i18n.Errorf(tTooManyRequests, outbox.MaxRequestReviewers)
	}
	now := p.now()
	token, err := p.token()
	if err != nil {
		return nil, err
	}
	prefixes := []string{outbox.PrefixApproval, outbox.PrefixOp, outbox.PrefixOp}
	if len(picked) > 0 { // the review request's (none without reviewers: as before)
		prefixes = append(prefixes, outbox.PrefixOp)
	}
	ids := make([]string, 4)
	for i, prefix := range prefixes {
		if ids[i], err = p.newID(prefix); err != nil {
			return nil, err
		}
	}
	return &publishPlan{p: p, in: in, id: id, picked: picked, token: token, ids: ids, now: now}, nil
}

// build compares the values shown with the change and git as they are now (ErrChanged
// when one differs) and makes the operations, writing nothing.
func (pl *publishPlan) build(ctx context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error) {
	p, in, id := pl.p, pl.in, pl.id
	c, err := tx.Change(id)
	if err != nil {
		return nil, opsState{}, err
	}
	m, _, err := tx.RepoMeta()
	if err != nil {
		return nil, opsState{}, err
	}
	s, err := readOps(tx, id)
	if err != nil {
		return nil, opsState{}, err
	}
	if err := canApprove(c, s, in.Again); err != nil {
		return nil, opsState{}, err
	}
	// git is read inside the transaction: nothing else writes the store meanwhile, and
	// these reads are local and quick.
	cur, runs, err := p.local().current(ctx, c, m)
	var pre *pushRunsError
	if errors.As(err, &pre) {
		// The screen read them: git's settings or hooks changed since (#43).
		return nil, opsState{}, changedBy(pushRunsWhat, pre.err)
	}
	if err != nil {
		return nil, opsState{}, err
	}
	if len(runs) > readmodel.MaxPushRuns {
		return nil, opsState{}, ErrTooManyPushRuns
	}
	cur.Draft, cur.ViewerID = in.Draft, in.ViewerID
	// The link is the user's choice of what the screen showed: left in, it must be the
	// one the .asana.json gives now (design.md 5 章).
	if in.TaskLink != "" {
		if link, _, _ := p.local().taskLink(ctx, c); !outbox.ValidTaskLink(in.TaskLink) || link != in.TaskLink {
			return nil, opsState{}, ErrChanged
		}
	}
	cur.TaskLink = in.TaskLink
	shown := cur
	// The repository and the branches are the screen's too: the change's row may be
	// written after the screen opened, and the push goes where the row says.
	owner, name, ok := strings.Cut(in.Repo, "/")
	if !ok || in.Head == "" || in.Base == "" {
		return nil, opsState{}, ErrChanged
	}
	shown.Owner, shown.Name, shown.HeadBranch, shown.BaseBranch = owner, name, in.Head, in.Base
	shown.PushURL, shown.BaseOID, shown.HeadOID, shown.Title, shown.Body = in.PushURL, in.BaseOID, in.HeadOID, in.Title, in.Body
	shown.PushRuns = in.PushRuns
	if shown.Digest() != cur.Digest() {
		return nil, opsState{}, ErrChanged
	}
	var users []outbox.Reviewer
	var teams []outbox.TeamReviewer
	for _, r := range pl.picked {
		if err := p.checkPicked(id, m.Owner, r.Team, r.ID, r.Name); err != nil {
			return nil, opsState{}, err
		}
		if r.Team {
			teams = append(teams, outbox.TeamReviewer{ID: r.ID, Slug: r.Name})
		} else {
			users = append(users, outbox.Reviewer{ID: r.ID, Login: r.Name})
		}
	}
	ops, err := outbox.NewApproval(outbox.Approval{ChangeID: id, ApprovalID: pl.ids[0], PushID: pl.ids[1], CreateID: pl.ids[2],
		Token: pl.token, By: by, At: pl.now, Remote: m.Remote, RepoID: in.RepoID,
		Viewer: outbox.Viewer{ID: in.ViewerID, Login: in.Viewer}, Values: cur,
		RequestID: pl.ids[3], Users: users, Teams: teams})
	return ops, s, err
}

// approvalPlan is an approval of one confirmation screen, checked before its transaction.
// build checks it against the store and git as they are in tx, and makes its operations
// without writing anything: Approve*, ApproveVerified and ApprovalDigests share it, so the
// fingerprint a screen is bound to is the one its approval queues.
type approvalPlan interface {
	build(ctx context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error)
	at() time.Time
}

func (pl *publishPlan) at() time.Time { return pl.now }

// queue approves pl in one transaction: its operations are built as the store and git are
// now, check (when given) sees them, the change's held, failed and pending operations are
// discarded (their approvals revoked), and the new ones go in signed.
func (p *Publish) queue(ctx context.Context, by actor.Actor, pl approvalPlan, check func(Tx, []outbox.Op) error) ([]outbox.Op, error) {
	now := pl.at()
	var ops []outbox.Op
	err := p.store.Update(ctx, func(tx Tx) error {
		built, s, err := pl.build(ctx, tx, by)
		if err != nil {
			return err
		}
		if check != nil {
			if err := check(tx, built); err != nil {
				return err
			}
		}
		for _, o := range s.all {
			if o.State == outbox.Held || o.State == outbox.Failed || o.State == outbox.Pending {
				// Revoked first: should the transaction fail, the approval is held, not sent.
				if err := p.signer.Revoke(o.ApprovalID); err != nil {
					return err
				}
				if err := o.Discard(now); err != nil {
					return err
				}
				if err := tx.UpdateOp(o); err != nil {
					return err
				}
			}
		}
		ops = built
		for i := range ops {
			if ops[i].Signature, err = p.signer.Sign(outbox.SignedMessage(ops[i])); err != nil {
				return err
			}
		}
		for _, o := range ops {
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	})
	return ops, err
}

// tokenChars are the marker's characters.
const tokenChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// token is a marker's 22 random characters.
func (d *deps) token() (string, error) {
	b := make([]byte, outbox.TokenLen)
	out := make([]byte, outbox.TokenLen)
	for i := 0; i < len(out); {
		if _, err := d.rand.Read(b); err != nil {
			return "", err
		}
		for _, x := range b {
			// 62 × 4 = 248: drop the bytes above it, so that every character is as likely.
			if x < 248 && i < len(out) {
				out[i] = tokenChars[x%62]
				i++
			}
		}
	}
	return string(out), nil
}

// Retry puts a change's failed operations back to pending (the user's "もう一度"). A create
// that failed while not known to be made is looked for first when it is sent.
func (p *Publish) Retry(ctx context.Context, by actor.Actor, changeRef string) error {
	if err := actor.Check(by, actor.OpApprove); err != nil {
		return err
	}
	if err := tuiOnly(by); err != nil {
		return err
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return err
	}
	now := p.now()
	return p.store.Update(ctx, func(tx Tx) error {
		s, err := readOps(tx, id)
		if err != nil {
			return err
		}
		n := 0
		for _, o := range s.stuck {
			if o.State != outbox.Failed {
				continue
			}
			if err := o.Retry(now); err != nil {
				return err
			}
			if err := tx.UpdateOp(o); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			return ErrNothingToRetry
		}
		return nil
	})
}

// Discard drops a change's held and failed operations, and those of their approvals still
// waiting behind them (the user's "捨てる").
func (p *Publish) Discard(ctx context.Context, by actor.Actor, changeRef string) error {
	if err := actor.Check(by, actor.OpApprove); err != nil {
		return err
	}
	if err := tuiOnly(by); err != nil {
		return err
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return err
	}
	now := p.now()
	return p.store.Update(ctx, func(tx Tx) error {
		s, err := readOps(tx, id)
		if err != nil {
			return err
		}
		if len(s.stuck) == 0 {
			return ErrNothingToDiscard
		}
		for _, st := range s.stuck {
			for _, o := range s.byApprov[st.ApprovalID] {
				if o.State.Finished() || o.State == outbox.Sending {
					continue
				}
				if err := p.signer.Revoke(o.ApprovalID); err != nil {
					return err
				}
				if err := o.Discard(now); err != nil {
					return err
				}
				if err := tx.UpdateOp(o); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// maxSendSteps bounds one send (every approval's operations, a few times over).
const maxSendSteps = 64

// Send sends the approved operations (design.md 7.3): holding the send lock, those left
// sending by a process that ended are put back to be looked for first; then each
// approval's operations go in order, each only after the one before is done.
func (p *Publish) Send(ctx context.Context) (readmodel.SendResult, error) {
	var res readmodel.SendResult
	unlock, err := p.lock.LockSend(ctx)
	if errors.Is(err, ErrSendBusy) {
		res.Busy = true
		return res, nil
	}
	if err != nil {
		return res, err
	}
	defer unlock()
	now := p.now()
	if err := p.store.Update(ctx, func(tx Tx) error {
		left, err := tx.OpsInState(outbox.Sending)
		if err != nil {
			return err
		}
		for _, o := range left {
			o.Recover(now)
			if err := tx.UpdateOp(o); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return res, err
	}
	skip := map[string]bool{} // approvals that stopped in this send
	for range maxSendSteps {
		var next *outbox.Op
		if err := p.store.View(ctx, func(tx ReadTx) error {
			pending, err := tx.OpsInState(outbox.Pending)
			if err != nil {
				return err
			}
			for _, o := range pending {
				if skip[o.ApprovalID] {
					continue
				}
				ops, err := tx.OpsOfApproval(o.ApprovalID)
				if err != nil {
					return err
				}
				if n := outbox.Next(ops); n != nil && n.State == outbox.Pending {
					next = n
					return nil
				}
				skip[o.ApprovalID] = true // behind a held or failed one
			}
			return nil
		}); err != nil {
			return res, err
		}
		if next == nil {
			return res, nil
		}
		done, msg, err := p.sendOne(ctx, *next, &res)
		if err != nil {
			return res, err
		}
		if !done {
			skip[next.ApprovalID] = true
			if msg != "" {
				res.Stopped = msg
			}
		}
	}
	return res, nil
}

// sendOne sends operation o (pending, next in its approval) and reports whether it is done
// now, and else why not.
func (p *Publish) sendOne(ctx context.Context, o outbox.Op, res *readmodel.SendResult) (bool, string, error) {
	var c review.Change
	var m review.RepoMeta
	var s opsState
	if err := p.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(o.ChangeID); err != nil {
			return err
		}
		if m, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		s, err = readOps(tx, o.ChangeID)
		return err
	}); err != nil {
		return false, "", err
	}
	approval := s.byApprov[o.ApprovalID]

	// The signature first (design.md 7.5): a row the TUI did not approve on this host (one
	// written to the store from elsewhere, or changed since) is neither sent nor looked
	// for. The other operations of its approval are checked as well, so that a create
	// whose push was written from elsewhere stops too.
	for _, x := range approval {
		ok, err := p.signer.Verify(outbox.SignedMessage(x), x.Signature)
		if err != nil || !ok {
			msg := outbox.ErrBadSignature.Error()
			if err != nil {
				msg = termsafe.String(err.Error())
			}
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
		}
	}
	// From here on o is the row whose signature was checked: o itself was read in another
	// transaction, and may have been written since.
	verified := false
	for _, x := range approval {
		if x.ID == o.ID {
			o, verified = x, true
			break
		}
	}
	if !verified {
		// Moved out of its approval (or away) since it was read: not sent.
		return false, outbox.ErrBadSignature.Error(), nil
	}
	// A signed approval the user discarded (or that was done), brought back by writing its
	// state in the store, is not sent.
	// Both the approval and the operation itself (design.md 5.2 of request-reviewers: the
	// push and the create of an approval with a review request are revoked once the pull
	// request is made, the approval when the request is through).
	for _, rid := range []string{o.ApprovalID, opRevokeID(o)} {
		if revoked, err := p.signer.Revoked(rid); err != nil || revoked {
			msg := ErrRevoked.Error()
			if err != nil {
				msg = termsafe.String(err.Error())
			}
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
		}
	}
	if o.ApprovalKind == outbox.ApprovalRespond {
		return p.sendRespond(ctx, o, approval, s, c, m, res)
	}
	if o.ApprovalKind == outbox.ApprovalMerge {
		return p.sendMerge(ctx, o, c, m, res)
	}
	if o.ApprovalKind == outbox.ApprovalReview {
		return p.sendReview(ctx, o, s, c, m, res)
	}
	if o.ApprovalKind != outbox.ApprovalPublish && o.ApprovalKind != "" {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tUnknownApproval.In(i18n.Default())}, res)
	}
	if o.Kind == outbox.KindRequest {
		return p.sendPublishRequest(ctx, o, approval, c, m, res)
	}

	// A create that may have been made is looked for before anything else: a pull request
	// yugao made is never lost, even when what was approved changed since.
	if o.Kind == outbox.KindCreatePR && o.Verify {
		lk := p.remote.Find(ctx, o, s.tokens(), o.FirstSentAt)
		switch {
		case lk.Found != nil:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Sent, Result: *lk.Found, Found: true}, res)
		case lk.Failed != nil:
			return p.finish(ctx, o, *lk.Failed, res)
		case lk.Moved:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tRepoMoved.In(i18n.Default())}, res)
		case !lk.Complete:
			// Not every pull request of the branch could be read: counted, so that it
			// ends as failed (still to be looked for) and the user can retry or discard it.
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Retryable,
				Message: tLookingIncomplete.In(i18n.Default())}, res)
		case !o.FirstSentAt.IsZero() && p.remote.Now().Sub(o.FirstSentAt) < outbox.ResendAfter:
			return false, tLooking.In(i18n.Default()), nil
		}
		// Every pull request was read and none is the create's: it was not made.
	}

	cur, _, err := p.local().current(ctx, c, m)
	approved := outbox.Approved(approval)
	// The link and body language are the approved ones: .asana.json is not read again (design.md 5 章).
	cur.Draft, cur.ViewerID, cur.TaskLink, cur.Lang = approved.Draft, approved.ViewerID, approved.TaskLink, approved.Lang
	switch {
	case err != nil:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: changedAfterErr(err)}, res)
	case !outbox.ValidBodyLang(approved.Lang):
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrBadLang.Error()}, res)
	case cur.Digest() != o.Digest:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: changedAfter(joined(outbox.Changes(approved, cur)))}, res)
	}
	viewer, err := p.remote.Viewer(ctx)
	switch {
	case err != nil:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.NotSent, Message: termsafe.String(err.Error())}, res)
	case viewer.ID != o.Viewer.ID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: viewerChanged(o.Viewer.Login, viewer.Login)}, res)
	}

	if handled, done, msg, err := p.begin(ctx, &o, o.Kind == outbox.KindCreatePR, res); handled {
		return done, msg, err
	}
	var r outbox.Report
	switch o.Kind {
	case outbox.KindPush:
		r = p.remote.Push(ctx, *o.Push)
	case outbox.KindCreatePR:
		r = p.remote.Create(ctx, o, s.tokens())
	default:
		r = outbox.Report{Outcome: outbox.Refused, Message: tUnknownOp.In(i18n.Default())}
	}
	return p.finish(ctx, o, r, res)
}

// begin records o as being sent, first, so that a process that ends now leaves it to be
// looked for (first: and when it was first sent, GitHub's time). What is sent is o, whose
// signature was checked; the row read again here gives only its state, and must be what
// was checked (it may have been written meanwhile, while git was read and GitHub asked).
// handled: o is not to be sent, and done, msg and err are what sendOne returns.
func (p *Publish) begin(ctx context.Context, o *outbox.Op, first bool, res *readmodel.SendResult) (handled, done bool, msg string, err error) {
	sentAt := p.remote.Now()
	if err := p.store.Update(ctx, func(tx Tx) error {
		cur, err := tx.Op(o.ID)
		if err != nil {
			return err
		}
		if !bytes.Equal(outbox.SignedMessage(cur), outbox.SignedMessage(*o)) || cur.Signature != o.Signature {
			return outbox.ErrBadSignature
		}
		if err := cur.BeginSend(p.now()); err != nil {
			return err
		}
		if first {
			cur.SentFirst(sentAt)
		}
		o.State, o.Verify, o.Attempts, o.FirstSentAt, o.Result, o.UpdatedAt =
			cur.State, cur.Verify, cur.Attempts, cur.FirstSentAt, cur.Result, cur.UpdatedAt
		return tx.UpdateOp(*o)
	}); err != nil {
		switch {
		case errors.Is(err, outbox.ErrNotPending):
			return true, false, "", nil // discarded meanwhile
		case errors.Is(err, outbox.ErrBadSignature):
			done, msg, err := p.finish(ctx, *o, outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrBadSignature.Error()}, res)
			return true, done, msg, err
		}
		return true, false, "", err
	}
	return false, false, "", nil
}

// finish records what came of o, and links the change to the pull request a create made,
// in the same transaction.
func (p *Publish) finish(ctx context.Context, o outbox.Op, r outbox.Report, res *readmodel.SendResult) (bool, string, error) {
	now := p.now()
	through := false    // the whole approval to respond is done
	merged := false     // the merge is done
	hasRequest := false // the create's approval asks reviewers after it
	reviewed := false   // the whole approval to review is done
	reviewStacked := false
	reviewMade := false // the approval to review made or stacked a review (not only replies and resolves)
	err := p.store.Update(ctx, func(tx Tx) error {
		cur, err := tx.Op(o.ID)
		if err != nil {
			return err
		}
		if cur.State != outbox.Sending && cur.State != outbox.Pending {
			return nil // discarded meanwhile (only a pending one can be)
		}
		if err := cur.Apply(r, now); err != nil {
			return err
		}
		if err := tx.UpdateOp(cur); err != nil {
			return err
		}
		if cur.State == outbox.Done && cur.ApprovalKind == outbox.ApprovalRespond {
			// What was sent is o's payload, whose signature was checked.
			o.State, o.Result = cur.State, cur.Result
			if err := p.recordRespond(ctx, tx, o, true, now); err != nil {
				return err
			}
			if through, err = approvalDone(tx, cur.ApprovalID); err != nil {
				return err
			}
		}
		if cur.State == outbox.Done && cur.ApprovalKind == outbox.ApprovalReview {
			// What was sent is o's payload, whose signature was checked.
			o.State, o.Result = cur.State, cur.Result
			if err := p.recordReview(ctx, tx, o, true, now); err != nil {
				return err
			}
			if reviewed, err = approvalDone(tx, cur.ApprovalID); err != nil {
				return err
			}
			if reviewed {
				if err := recordReviewed(tx, o, now); err != nil {
					return err
				}
				// Stacked: the approval had a pending review (only resolves reach at once).
				ops, err := tx.OpsOfApproval(cur.ApprovalID)
				if err != nil {
					return err
				}
				for _, x := range ops {
					reviewStacked = reviewStacked || x.Kind == outbox.KindPendingReview
					reviewMade = reviewMade || x.Kind == outbox.KindPendingReview || x.Kind == outbox.KindSubmitReview
				}
			}
		}
		if cur.State == outbox.Done && cur.ApprovalKind == outbox.ApprovalMerge {
			if err := recordMerged(tx, cur.ChangeID, now); err != nil {
				return err
			}
			merged = true
		}
		if cur.State == outbox.Done && cur.Kind == outbox.KindCreatePR {
			if err := tx.SetPublished(cur.ChangeID, r.Result.Number, r.Result.NodeID, r.Result.URL, now); err != nil {
				return err
			}
			if err := p.signLink(tx, cur.ChangeID); err != nil {
				return err
			}
			if hasRequest, err = approvalHasRequest(tx, cur.ApprovalID); err != nil {
				return err
			}
		}
		o = cur
		return nil
	})
	if err != nil {
		return false, "", err
	}
	if o.State == outbox.Done {
		res.Sent++
		// A reply sent at once that GitHub added to the viewer's pending review: the user is
		// told it was stacked, as when it was sent so.
		res.Stacked = res.Stacked || o.Result.Pending
		if through {
			_ = p.signer.Revoke(o.ApprovalID)
			res.Responded = append(res.Responded, o.ChangeID)
			res.Stacked = res.Stacked || (o.Respond != nil && o.Respond.IsPending())
		}
		if merged {
			_ = p.signer.Revoke(o.ApprovalID)
			res.Merged = append(res.Merged, o.ChangeID)
		}
		switch {
		case reviewed && reviewMade:
			_ = p.signer.Revoke(o.ApprovalID)
			res.Reviewed = append(res.Reviewed, o.ChangeID)
			res.Stacked = res.Stacked || reviewStacked
		case reviewed:
			// Only replies and resolves: told as replies sent, not as a review (#42).
			_ = p.signer.Revoke(o.ApprovalID)
			res.Responded = append(res.Responded, o.ChangeID)
		}
		if o.Kind == outbox.KindCreatePR {
			// The approval is through: none of it is to be sent again. Failing to note it
			// leaves only what the store's states guard. With a review request after it, only
			// the push and the create are (request-reviewers design.md 5.2), the approval
			// when the request is through.
			if hasRequest {
				_ = p.signer.Revoke(revokeID(o.ApprovalID, 1))
				_ = p.signer.Revoke(revokeID(o.ApprovalID, 2))
			} else {
				_ = p.signer.Revoke(o.ApprovalID)
			}
			res.PRNumber, res.PRURL, res.PRFound = o.Result.Number, termsafe.String(o.Result.URL), r.Found
		}
		if o.Kind == outbox.KindRequest && o.ApprovalKind != outbox.ApprovalRespond && o.ApprovalKind != outbox.ApprovalMerge {
			_ = p.signer.Revoke(o.ApprovalID)
		}
		return true, "", nil
	}
	return false, termsafe.String(o.Result.Message), nil
}

// signLink signs the link of the change to the pull request its create just made, in the
// transaction that records the create done (openspec/changes/archive/2026-12-04-review-response design.md
// 2.5: the user approved it). A key that cannot sign leaves the link unsigned: the user
// links it again with L.
func (p *Publish) signLink(tx Tx, changeID string) error {
	if p.linker == nil {
		return nil
	}
	c, err := tx.Change(changeID)
	if err != nil {
		return err
	}
	m, _, err := tx.RepoMeta()
	if err != nil {
		return err
	}
	link := review.LinkOf(c, m)
	if !link.Complete() {
		return nil
	}
	sig, err := p.linker.SignLink(link.Message())
	if err != nil {
		return nil
	}
	return tx.SetPRLinkSig(changeID, sig)
}

// WithLinkSigner makes a pull request made by a create be linked with a signature.
func (p *Publish) WithLinkSigner(l LinkSigner) *Publish {
	p.linker = l
	return p
}

// UnreviewedDiff is the diff of the commits after the head the agent last asked the user
// to review (or the start): what the confirmation screen's d shows. from must be a commit
// of the change (the screen's UnreviewedOf).
func (p *Publish) UnreviewedDiff(ctx context.Context, changeRef, from string) (readmodel.Diff, error) {
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.Diff{}, err
	}
	var c review.Change
	var since string
	if err := p.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		since = c.StartOID
		r, ok, err := tx.LastRequestedRound(id)
		if ok {
			since = r.RequestedOID
		}
		return err
	}); err != nil {
		return readmodel.Diff{}, err
	}
	if from != since {
		return readmodel.Diff{}, ErrChanged
	}
	files, err := p.git.Diff(ctx, since, c.HeadOID)
	if err != nil {
		return readmodel.Diff{}, err
	}
	return readmodel.Diff{BaseOID: since, HeadOID: c.HeadOID, Files: readmodel.FromDiff(files)}, nil
}

// OpsOf are the operations of a change's latest approval (the overview's progress), and
// the approval's fingerprint (approval show's recorded.fingerprint, design.md 5 章).
func (q *Query) opsOf(tx ReadTx, changeID string) ([]readmodel.PublishOp, string, bool, error) {
	s, err := readOps(tx, changeID)
	if err != nil {
		return nil, "", false, err
	}
	if len(s.latest) == 0 {
		return nil, "", false, nil
	}
	return readmodel.FromOps(s.latest), readmodel.ApprovalFingerprint(s.latest), s.latest[0].ApprovedBy == actor.UserWeb, nil
}
