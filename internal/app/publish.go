package app

import (
	"context"
	"errors"
	"slices"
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
// screen's values (Prepare), the user's approval of them (ApproveAll, and ApproveLayers
// of several layers), and sending what was approved (Send), with the user's ways out of a
// held or failed operation (Retry, Discard, and approving again). Nothing reaches GitHub but
// an approved operation (ADR 0100).

// RemoteReader is what the confirmation screens, and the sender's checks, read of GitHub
// and of the remote pushed to (ghsync.Sender). Nothing in it sends (#338).
type RemoteReader interface {
	// Viewer is the token's account. outbox.ErrNoGH, ErrNotLoggedIn, ErrOffline.
	Viewer(ctx context.Context) (outbox.Viewer, error)
	RepositoryID(ctx context.Context, owner, name string) (string, error)
	// RemoteBranch is the commit branch points at on the remote at url (ls-remote).
	RemoteBranch(ctx context.Context, url, branch string) (oid string, found bool, err error)
	// CommitExists is whether GitHub has commit oid in repository owner/name.
	CommitExists(ctx context.Context, owner, name, oid string) (bool, error)
	// HeadPulls are the pull requests, open or merged, of repository owner/name whose head
	// is branch, and where the branch is now (the merge's guard, merge.go).
	HeadPulls(ctx context.Context, owner, name, branch string) (review.HeadPulls, error)
	StackReader
	// ArtifactTarget is the pull request of link and every artifact the viewer made on it,
	// for the screen that puts one (artifact_send.go).
	ArtifactTarget(ctx context.Context, link review.PRLink) (review.ArtifactTarget, error)
	ReviewerRemote
}

// RemoteSender is GitHub and the remote pushed to, as an approved operation is sent, and
// looked for (ghsync.Sender). Only the sender holds it (archtest/remote_test.go, #338). The
// methods that read or write GitHub for an operation take it verified (approvalCore): an
// operation whose signature was not checked, or that was revoked, cannot reach them.
type RemoteSender interface {
	// Push sends v's payload (outbox.Verified.PushPayload).
	Push(ctx context.Context, v outbox.Verified) outbox.Report
	Create(ctx context.Context, v outbox.Verified, tokens []string) outbox.Report
	Find(ctx context.Context, v outbox.Verified, tokens []string, firstSent time.Time) outbox.Lookup
	// Now is GitHub's time now (first_sent_at).
	Now() time.Time
	RespondRemote
	ReviewRemote
	MergeRemote
	StackRemote
	LayerRemote
	EditRemote
	ArtifactRemote
	// RequestPublished asks the reviewers of o, the review request of an approval to
	// publish, to review pull request prID (the change's signed link).
	RequestPublished(ctx context.Context, v outbox.Verified, prID string) outbox.Report
	// LookLinked reads pull request prID for that request, before it is sent (found, its
	// base's name now: #367).
	LookLinked(ctx context.Context, v outbox.Verified, prID string) outbox.Seen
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
	// CheckObjects reads again the objects of head that its merge base with the
	// remote-tracking base does not have, the commits from base down to it, and those of
	// head that each of from does not have, and checks each hashes to its id (ADR 0100):
	// git itself does not, and the sandbox can write .git's objects. An error refuses the
	// screen, the approval and the send alike; past its limits it is an error too.
	CheckObjects(ctx context.Context, base, head string, from ...string) error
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
	// RevokedIDs are every id revoked, read at once (a send looks at every approval done
	// for one not revoked, #231).
	RevokedIDs() (map[string]bool, error)
	// RevokedNearFull is whether the list of the revoked nears the size past which
	// nothing more is written to it (#239).
	RevokedNearFull() bool
}

// ErrRevoked is why an operation of an approval that was discarded or done is held when
// it is found to be sent again.
var ErrRevoked = outbox.ErrRevoked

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
	// ErrEditUnfinished is ErrUnfinished for a rewrite held or failed, in the way of replies.
	ErrEditUnfinished error = &keyedError{ErrUnfinished, i18n.Errorf(tEditStuckResp)}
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
	// ErrBaseNotOnGitHub is an approval's base with commits GitHub has not (githubBase).
	ErrBaseNotOnGitHub = i18n.Errorf(tBaseNotOnGitHub)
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
	return &detailedError{i18n.Errorf(tChangedBy, ErrChanged, what, termsafe.ErrorText(err)), err}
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
	remote RemoteReader
	out    *sender // sends what was approved: only sender() uses it
	signer Signer
	linker LinkSigner   // signs the link to a pull request a create made (nil: none)
	home   string       // the user's home folder, shown as ~
	sync   *Sync        // reads the pull request for the screen to respond (nil: none)
	fix    FixGit       // reads the accepted fix the screen to respond pushes (nil: none)
	merged *MergeProofs // the merges this process made, for the cleanup (nil: not kept)
	tidy   CleanupPlans // what the browser's screen to merge offers to clean up (nil: nothing)
	// pause waits between two looks at a merge GitHub is at (FollowMerges).
	pause func(ctx context.Context, d time.Duration) error
	// webRest is the constant of that name (a test's else).
	webRest time.Duration
	// scope is the repository (owner/name) the cross-repo `yugao web` opened it for
	// (WithScope; "": the store's repo_meta).
	scope string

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
	// approveProposal is the user's setting [review] approve_proposal (WithApproveProposal;
	// nil: off).
	approveProposal func() (on bool, refused string)
	// noArtifacts: no artifact is put (WithoutArtifacts).
	noArtifacts bool
	// seen checks the records of what the user saw (WithSeenVerifier; nil: no ApproveAll).
	seen SeenVerifier
}

// keepMine remembers the threads read started by the viewer, for change id: GitHub's first
// comment of each is the viewer's, and it is the one the store recorded as the thread's
// start (review.StarterRecorded).
func (p *Publish) keepMine(ctx context.Context, id review.ChangeID, read review.PRRead) error {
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
	p.mine[string(id)] = set // by the id as text: the operations' change ids are text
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

// NewPublish makes the publishing use cases: the screens read with remote, and only the
// sender gets out. lock and signer are required.
func NewPublish(store Store, git PublishGit, clock Clock, remote RemoteReader, out RemoteSender, lock SendLock, signer Signer) *Publish {
	mustHave("NewPublish", "the send lock", lock)
	mustHave("NewPublish", "the signer", signer)
	d := newDeps(store, git, clock)
	return &Publish{deps: d, git: git, remote: remote, signer: signer, pause: sleepCtx, webRest: webRest,
		out: &sender{deps: d, git: git, reads: remote, remote: out, lock: lock, signer: signer, handlers: opHandlers}}
}

// unfinished tells a change's operations apart: any being sent or ready to be sent
// (blocking), and the approval of the held or failed ones (to approve again or discard).
//
// The operations that put an artifact (artifact_pr) are kept apart (#387,
// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4 章): they and the other approvals hold
// each other back only while one is being sent or ready to be sent (blocking). One held or
// failed stops no reply, merge or rewrite, and is not thrown away when another approval is
// approved again: it is in none of stuck, latest and all.
type opsState struct {
	blocking bool        // an operation of any kind sending or waiting for GitHub, or pending with nothing it waits for (outbox.NextOf)
	stuck    []outbox.Op // the held and failed operations (none of artifact_pr)
	latest   []outbox.Op // the latest approval's operations (not artifact_pr's)
	all      []outbox.Op // every operation of the change but artifact_pr's
	// artifacts are every operation of artifact_pr, in the order they were approved.
	artifacts []outbox.Op
	// newest is the latest approval's operations whatever its kind (artifact_pr's too): the
	// approval last recorded, as approval show writes it.
	newest []outbox.Op
	// byApprov has every approval, artifact_pr's too.
	byApprov map[string][]outbox.Op
	// counted is set when the store counted an unfinished operation of the change without
	// reading it into all (the list of approvals: approval-list design.md 3 章).
	counted bool
	// linkAwaiting is set when the change has a live proposal of linking it to the user's
	// own pull request (openspec/changes/archive/2026-12-15-link-own-pr design.md 3.3): it is not published
	// until the link is approved.
	linkAwaiting bool
	// left is what forRespond took out: what is left of a stack.
	left []outbox.Op
}

func readOps(tx ReadTx, changeID review.ChangeID) (opsState, error) {
	all, err := tx.OpsOfChange(changeID)
	if err != nil {
		return opsState{}, err
	}
	s := opsStateOf(all)
	if s.linkAwaiting, err = linkAwaiting(tx, changeID); err != nil {
		return opsState{}, err
	}
	return s, nil
}

// linkAwaiting reports whether change id has a live link proposal (review.LinkProposal.Live).
func linkAwaiting(tx ReadTx, id review.ChangeID) (bool, error) {
	p, ok, err := tx.LinkProposal(id)
	if err != nil || !ok || p.Approved() {
		return false, err
	}
	c, err := tx.Change(id)
	if err != nil {
		return false, err
	}
	// Another person's pull request never has one (a row put there is not looked at).
	return !c.IsTheirs() && p.Live(c), nil
}

// opsStateOf is the state of a change's operations all (in the order they were approved).
func opsStateOf(all []outbox.Op) opsState {
	s := opsState{byApprov: map[string][]outbox.Op{}}
	var order []string // the approvals, artifact_pr's too
	latest := ""       // the latest that is not artifact_pr's
	for _, o := range all {
		if _, ok := s.byApprov[o.ApprovalID]; !ok {
			order = append(order, o.ApprovalID)
		}
		s.byApprov[o.ApprovalID] = append(s.byApprov[o.ApprovalID], o)
		if o.State == outbox.Sending || o.State == outbox.Waiting {
			s.blocking = true
		}
		if o.ApprovalKind == outbox.ApprovalArtifact {
			s.artifacts = append(s.artifacts, o)
			continue
		}
		s.all = append(s.all, o)
		latest = o.ApprovalID
		if o.State == outbox.Held || o.State == outbox.Failed {
			s.stuck = append(s.stuck, o)
		}
	}
	if n, _ := outbox.NextOf(all, nil); n != nil {
		s.blocking = true
	}
	if latest != "" {
		s.latest = s.byApprov[latest]
	}
	if len(order) > 0 {
		s.newest = s.byApprov[order[len(order)-1]]
	}
	return s
}

// unfinished reports whether the change has an operation not finished that holds another
// approval back: any but a held or a failed one of artifact_pr.
func (s opsState) unfinished() bool {
	if s.counted {
		return true
	}
	for _, o := range s.all {
		if o.State.Unfinished() {
			return true
		}
	}
	for _, o := range s.artifacts {
		if o.State == outbox.Pending || o.State == outbox.Sending {
			return true
		}
	}
	return false
}

// artifactStuck are the held and failed operations of artifact_pr.
func (s opsState) artifactStuck() []outbox.Op {
	var out []outbox.Op
	for _, o := range s.artifacts {
		if o.State == outbox.Held || o.State == outbox.Failed {
			out = append(out, o)
		}
	}
	return out
}

// mayStillSend reports whether anything approved may still reach GitHub: an operation not
// finished of any kind, a held or failed one of artifact_pr too (it may be sent again).
// What links the change to a pull request asks this; closing it asks unfinished.
func (s opsState) mayStillSend() bool {
	return s.unfinished() || len(s.artifactStuck()) > 0
}

// artifactSetAside reports whether o is an operation of artifact_pr held or failed: it
// holds nothing else of the change back, neither its closing nor its base's aligning
// (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4 章).
func artifactSetAside(o outbox.Op) bool {
	return o.ApprovalKind == outbox.ApprovalArtifact && (o.State == outbox.Held || o.State == outbox.Failed)
}

// artifactOnly is s with only the operations that put the artifact named name: what
// approving that name again throws away (queueAll) are its earlier approvals only, never
// another name's and never another kind's.
func artifactOnly(s opsState, name string) opsState {
	out := opsState{blocking: s.blocking, byApprov: s.byApprov, linkAwaiting: s.linkAwaiting}
	for _, o := range s.artifacts {
		if outbox.ArtifactOf(o) != name {
			continue
		}
		out.all = append(out.all, o)
		if o.State == outbox.Held || o.State == outbox.Failed {
			out.stuck = append(out.stuck, o)
		}
	}
	if n := len(out.all); n > 0 {
		out.latest = s.byApprov[out.all[n-1].ApprovalID]
	}
	return out
}

// keyedError is a refusal in words that name the key to press next (#24); errors.Is still
// finds the error it stands for. msg is an error of pairs (i18n.Errorf), written in the
// language of whoever shows it. A refusal that names what was read (a branch, a login) is one
// too: a server's log has the words of err, which has none of it, in place of msg's (ForLog).
type keyedError struct {
	err error
	msg error
}

func (e *keyedError) Error() string               { return e.msg.Error() }
func (e *keyedError) Unwrap() error               { return e.err }
func (e *keyedError) Localize(l i18n.Lang) string { return i18n.Message(l, e.msg) }

// hasValues reports whether e's words are more than a pair as it is written in the code.
func (e *keyedError) hasValues() bool {
	m, ok := e.msg.(*i18n.Error)
	return !ok || len(m.Args) > 0
}

// stuckWords names the held and failed operations ("保留の merge ", "失敗した送り出しの操作"),
// whether they are all a merge's, and whether one failed (ok false when there are none).
func (s opsState) stuckWords() (what i18n.Text, merge, failed, ok bool) {
	if len(s.stuck) == 0 {
		return i18n.Text{}, false, false, false
	}
	held := false
	merge = true
	edit := true
	for _, o := range s.stuck {
		if o.State == outbox.Failed {
			failed = true
		} else {
			held = true
		}
		if o.ApprovalKind != outbox.ApprovalMerge {
			merge = false
		}
		if o.ApprovalKind != outbox.ApprovalEdit {
			edit = false
		}
	}
	switch {
	case held && failed && edit:
		what = tStuckHeldFailedEdit
	case failed && edit:
		what = tStuckFailedEdit
	case edit:
		what = tStuckHeldEdit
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
		if (o.Kind == outbox.KindCreatePR || o.Kind == outbox.KindPublishStack) && o.Marker != "" {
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
	if s.linkAwaiting {
		return review.ErrLinkAwaiting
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
		return f, nil, &detailedError{i18n.Errorf(tWithDetail, ErrRemoteChanged, termsafe.ErrorText(err)), err}
	}
	f.PushURL = u
	if p.below != nil {
		// Its base is the layer the same approval publishes first, at the head approved of it.
		if c.BaseBranch != p.below.branch {
			return f, nil, ErrChanged
		}
		f.BaseOID = p.below.oid
	} else {
		base, ok, err := p.git.TrackingOID(ctx, m.Remote, c.BaseBranch)
		if err != nil {
			return f, nil, err
		}
		if !ok {
			return f, nil, &keyedError{ErrNoTrackingBase, i18n.Errorf(tWithDetail, ErrNoTrackingBase, m.Remote+"/"+c.BaseBranch)}
		}
		f.BaseOID = base
	}
	if f.HeadOID, err = p.git.BranchOID(ctx, c.HeadBranch); err != nil {
		return f, nil, err
	}
	if p.below != nil {
		on, err := p.git.IsAncestor(ctx, f.BaseOID, f.HeadOID)
		if err != nil {
			return f, nil, err
		}
		if f.HeadOID == f.BaseOID {
			return f, nil, i18n.Errorf(tNothingOnBelow, termsafe.VisibleText(c.HeadBranch), termsafe.VisibleText(c.BaseBranch))
		}
		if !on {
			return f, nil, i18n.Errorf(tNotOnBelow, termsafe.VisibleText(c.HeadBranch), termsafe.VisibleText(c.BaseBranch))
		}
	}
	// The fingerprint binds the ids only: what the screen shows of them, and what the push
	// sends, must be their content (the screen lists the commits from the change's base).
	if err := p.git.CheckObjects(ctx, f.BaseOID, f.HeadOID, c.BaseOID); err != nil {
		return f, nil, err
	}
	runs, err := p.git.PushRuns(ctx, m.Remote)
	if err != nil {
		return f, nil, &pushRunsError{err}
	}
	f.PushRuns = outbox.PushRunsDigest(runs)
	return f, runs, nil
}

// githubBase checks the base an approval to publish binds (the remote-tracking base, or
// the local branch in a bare repository without one) against GitHub's base branch (ADR
// 0100): the screen, the objects checked and the fingerprint cover base..head only, and
// the push sends what base has that GitHub has not too, so the base must be one GitHub has
// already. It is GitHub's base, or one of its ancestors as the repository has them (a
// fetch behind); else GitHub is asked whether it has the base's commit (GitHub's base at a
// commit not fetched). refuse is ErrBaseNotOnGitHub when GitHub has not; err is GitHub or
// git not read.
func githubBase(ctx context.Context, r RemoteReader, g PublishGit, m review.RepoMeta, pushURL, branch, base string) (refuse, err error) {
	gh, found, err := remoteBranch(ctx, r, pushURL, branch)
	if err != nil {
		return nil, err
	}
	if found {
		if gh == base {
			return nil, nil
		}
		has, err := g.HasCommit(ctx, gh)
		if err != nil {
			return nil, err
		}
		if has {
			in, err := g.IsAncestor(ctx, base, gh)
			if err != nil {
				return nil, err
			}
			if in {
				return nil, nil
			}
		}
	}
	// A commit GitHub has, it has with its history: the push sends nothing of base.
	on, err := r.CommitExists(ctx, m.Owner, m.Name, base)
	if err != nil {
		return nil, unreadAPI(err)
	}
	if !on {
		return ErrBaseNotOnGitHub, nil
	}
	return nil, nil
}

// load reads a change, the repository and the change's operations.
func (p approvalLocal) load(ctx context.Context, id review.ChangeID) (review.Change, review.RepoMeta, opsState, error) {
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
	return p.preparePublish(ctx, by, changeRef, again, false)
}

// preparePublish is Prepare. one: the list of what to send or the browser asks, which show
// whether a change published alone goes in a stack too (stackOne).
func (p *Publish) preparePublish(ctx context.Context, by actor.Actor, changeRef string, again, one bool) (readmodel.PublishPreview, error) {
	var out readmodel.PublishPreview
	if err := actor.Check(by, actor.OpPrepare); err != nil {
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
	// Layers under it without a pull request go first, by the same approval (publish_stack.go).
	under, err := p.local().layersUnder(ctx, id, p.now())
	if err != nil {
		return out, err
	}
	if len(under.ids) > 0 || len(under.under) > 0 && (one || keepsStack(s, id)) {
		return p.prepareLayers(ctx, by, id, under, again, one)
	}
	if c, m, s, err = p.local().load(ctx, id); err != nil {
		return out, err
	}
	l, err := p.local().localPublish(ctx, by, c, m, s, again, nil)
	if err != nil {
		return out, err
	}
	viewer, repoID, err := p.publishAs(ctx, m)
	if err != nil {
		return out, err
	}
	out, err = p.completePublish(ctx, l, viewer, repoID, false)
	if err != nil || !one {
		return out, err
	}
	return p.alone(ctx, out, id)
}

// publishAs is who publishes, and the repository's id.
func (p *Publish) publishAs(ctx context.Context, m review.RepoMeta) (viewer outbox.Viewer, repoID string, err error) {
	if viewer, err = p.remote.Viewer(ctx); err != nil {
		return viewer, "", err
	}
	repoID, err = p.remote.RepositoryID(ctx, m.Owner, m.Name)
	return viewer, repoID, err
}

// completePublish is the GitHub stage of the screen to publish (Prepare): the viewer, the
// repository's id, GitHub's head branch, what changed since the approval approved again,
// and the reviewers looked up (kept in memory for the approval). onBelow: its base is a
// layer GitHub gets first by the same approval, and is looked for there when it is sent.
func (p *Publish) completePublish(ctx context.Context, l publishLocal, viewer outbox.Viewer, repoID string, onBelow bool) (readmodel.PublishPreview, error) {
	out, c, m, cur := l.out, l.c, l.m, l.cur
	remoteOID, remoteHas, err := remoteBranch(ctx, p.remote, cur.PushURL, c.HeadBranch)
	if err != nil {
		return readmodel.PublishPreview{}, err
	}
	// The base the approval binds is GitHub's, or one GitHub's has: said here, before the
	// user approves, as the sender refuses it.
	if !onBelow {
		refuse, err := githubBase(ctx, p.remote, p.git, m, cur.PushURL, c.BaseBranch, cur.BaseOID)
		if err == nil {
			err = refuse
		}
		if err != nil {
			return readmodel.PublishPreview{}, err
		}
	}
	out.RepoID, out.Viewer, out.ViewerID = repoID, termsafe.TextOf(viewer.Login), viewer.ID
	out.RemoteHas, out.RemoteOID = remoteHas, remoteOID
	if l.reapprove {
		cur.ViewerID = viewer.ID
		for _, ch := range outbox.Changes(l.earlier, cur) {
			out.Changed = append(out.Changed, termsafe.TextOf(ch))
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

	// Layers are the layers the screen publishes together, from the bottom, the last of
	// Change (nil: Change alone; openspec/changes/archive/2026-12-25-stacked-prs design-github.md 4 章): what
	// each sends is its own, and only Change, Repo, ViewerID, Viewer, RepoID and PushURL
	// above are read besides. Stack, AddTo and With are readmodel.PublishStack's.
	Layers []ApproveInput
	Stack  bool
	AddTo  int
	With   []readmodel.PublishWith
}

// ApproveLayers queues the publishing of several layers together, as their own screen in the
// TUI showed them (spec: 承認は内容に結ぶ): in one transaction, the values shown are compared
// with the changes and git as they are now (ErrChanged when one differs), and what is queued
// goes in with the values' digest. Only the TUI's user approves (ADR 0101; archtest checks
// that only the TUI calls it). A pull request alone, put in a stack or not, is ApproveAll's:
// it is refused here (ErrNotSeen).
func (p *Publish) ApproveLayers(ctx context.Context, by actor.Actor, in ApproveInput) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveInTUI); err != nil {
		return nil, err
	}
	pl, err := p.planPublishing(ctx, in, planIn{now: p.now()})
	if err != nil {
		return nil, err
	}
	return p.core().queue(ctx, by, pl, onOwnScreen(by), nil)
}

// planPublishing is planPublish, or of several layers planLayers.
func (p *Publish) planPublishing(ctx context.Context, in ApproveInput, how planIn) (approvalPlan, error) {
	if len(in.Layers) > 0 {
		return p.planLayers(ctx, in, how.now)
	}
	pl, err := p.planPublish(ctx, in, how.now)
	if err != nil {
		return nil, err // (not a nil *publishPlan in an interface)
	}
	return pl, nil
}

// publishPlan is an approval to publish, checked before its transaction: what build makes
// its operations of (the same for ApproveAll, ApproveVerified and ApprovalDigests).
type publishPlan struct {
	p      *Publish
	in     ApproveInput
	id     review.ChangeID
	picked []readmodel.PublishReviewer
	token  string
	ids    []string
	now    time.Time
}

// planPublish checks in, the values an approval to publish was given, before the
// transaction, and makes the new operations' ids.
func (p *Publish) planPublish(ctx context.Context, in ApproveInput, now time.Time) (*publishPlan, error) {
	id, err := p.changeID(ctx, in.Change)
	if err != nil {
		return nil, err
	}
	if in.ViewerID == "" || in.RepoID == "" {
		return nil, ErrChanged
	}
	picked, err := pickedOf(in.Reviewers)
	if err != nil {
		return nil, err
	}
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

// pickedOf are the rows picked, not more than one approval asks.
func pickedOf(rows []readmodel.PublishReviewer) ([]readmodel.PublishReviewer, error) {
	var picked []readmodel.PublishReviewer
	for _, r := range rows {
		if r.Selected {
			picked = append(picked, r)
		}
	}
	if len(picked) > outbox.MaxRequestReviewers {
		return nil, i18n.Errorf(tTooManyRequests, outbox.MaxRequestReviewers)
	}
	return picked, nil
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
	cur, users, teams, err := p.asShown(ctx, p.local(), c, m, in, pl.picked)
	if err != nil {
		return nil, opsState{}, err
	}
	ops, err := outbox.NewApproval(outbox.Approval{ChangeID: string(id), ApprovalID: pl.ids[0], PushID: pl.ids[1], CreateID: pl.ids[2],
		Token: pl.token, By: by, At: pl.now, Remote: m.Remote, RepoID: in.RepoID,
		Viewer: outbox.Viewer{ID: in.ViewerID, Login: in.Viewer}, Values: cur,
		RequestID: pl.ids[3], Users: users, Teams: teams})
	return ops, s, err
}

// asShown is what change c sends as it is there now, read by loc in the approval's
// transaction, when the screen showed the very same (in; else ErrChanged), and who of picked
// is asked to review, each checked to be one the screen offered.
func (p *Publish) asShown(ctx context.Context, loc approvalLocal, c review.Change, m review.RepoMeta, in ApproveInput,
	picked []readmodel.PublishReviewer) (outbox.Fingerprint, []outbox.Reviewer, []outbox.TeamReviewer, error) {
	none := outbox.Fingerprint{}
	// git is read inside the transaction: nothing else writes the store meanwhile, and
	// these reads are local and quick.
	cur, runs, err := loc.current(ctx, c, m)
	var pre *pushRunsError
	if errors.As(err, &pre) {
		// The screen read them: git's settings or hooks changed since (#43).
		return none, nil, nil, changedBy(pushRunsWhat, pre.err)
	}
	if err != nil {
		return none, nil, nil, err
	}
	if len(runs) > readmodel.MaxPushRuns {
		return none, nil, nil, ErrTooManyPushRuns
	}
	cur.Draft, cur.ViewerID = in.Draft, in.ViewerID
	// The link is the user's choice of what the screen showed: left in, it must be the
	// one the .asana.json gives now (design.md 5 章).
	if in.TaskLink != "" {
		if link, _, _ := loc.taskLink(ctx, c); !outbox.ValidTaskLink(in.TaskLink) || link != in.TaskLink {
			return none, nil, nil, ErrChanged
		}
	}
	cur.TaskLink = in.TaskLink
	shown := cur
	// The repository and the branches are the screen's too: the change's row may be
	// written after the screen opened, and the push goes where the row says.
	owner, name, ok := strings.Cut(in.Repo, "/")
	if !ok || in.Head == "" || in.Base == "" {
		return none, nil, nil, ErrChanged
	}
	shown.Owner, shown.Name, shown.HeadBranch, shown.BaseBranch = owner, name, in.Head, in.Base
	shown.PushURL, shown.BaseOID, shown.HeadOID, shown.Title, shown.Body = in.PushURL, in.BaseOID, in.HeadOID, in.Title, in.Body
	shown.PushRuns = in.PushRuns
	if shown.Digest() != cur.Digest() {
		return none, nil, nil, ErrChanged
	}
	var users []outbox.Reviewer
	var teams []outbox.TeamReviewer
	for _, r := range picked {
		name := string(r.Name)
		if err := p.checkPicked(string(c.ID), m.Owner, r.Team, r.ID, name); err != nil {
			return none, nil, nil, err
		}
		if r.Team {
			teams = append(teams, outbox.TeamReviewer{ID: r.ID, Slug: name})
		} else {
			users = append(users, outbox.Reviewer{ID: r.ID, Login: name})
		}
	}
	return cur, users, teams, nil
}

func (pl *publishPlan) at() time.Time { return pl.now }

func (pl *publishPlan) screen() (review.ChangeID, string) { return pl.id, readmodel.ScreenPublish }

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
	if err := actor.Check(by, actor.OpRetry); err != nil {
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
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := checkRetrySuggested(tx, c, s); err != nil {
			return err
		}
		n := 0
		// Not the artifacts': the overview does not show them one by one, and each is sent
		// again from the artifacts' screen (RetryArtifact).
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
		// Those held behind the ones sent again go after them.
		all, err := tx.OpsOfChange(id)
		if err != nil {
			return err
		}
		for _, o := range outbox.Release(all, now) {
			if err := tx.UpdateOp(o); err != nil {
				return err
			}
		}
		return nil
	})
}

// Discard drops a change's held and failed operations, and those of their approvals still
// waiting behind them (the user's "捨てる").
func (p *Publish) Discard(ctx context.Context, by actor.Actor, changeRef string) error {
	if err := actor.Check(by, actor.OpDiscardApproval); err != nil {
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
		// Not the artifacts': what the overview does not show is not thrown away from it
		// (DiscardArtifact, one name at a time).
		stuck := s.stuck
		if len(stuck) == 0 {
			return ErrNothingToDiscard
		}
		rejected := map[string]bool{}
		for _, st := range stuck {
			for _, o := range s.byApprov[st.ApprovalID] {
				if o.State.Finished() || o.State == outbox.Sending {
					continue
				}
				branchOnly := o.Kind == outbox.KindDeleteBranch && !slices.ContainsFunc(s.byApprov[st.ApprovalID],
					func(x outbox.Op) bool { return x.Kind == outbox.KindMerge && x.State != outbox.Done })
				// Only GitHub's branch is given up, of a merge this process made: what is
				// cleaned up here goes on. The store's word for the merge is not enough.
				keepCleanup := branchOnly && o.Merge != nil && p.merged.has(o.ApprovalID, o.Merge.HeadOID)
				o, err := discardOp(tx, o, keepCleanup, p.signer.Revoke, now)
				if err != nil {
					return err
				}
				if branchOnly {
					// The merge was made: its approval was not thrown away.
					if _, err := putGHBranch(tx, o, review.FailedStep, true, now); err != nil {
						return err
					}
					continue
				}
				// One event an approval thrown away, however many of its operations.
				if !rejected[o.ApprovalID] {
					rejected[o.ApprovalID] = true
					if err := approvalRejected(tx, by, now, id, eventApproval(o.ApprovalKind)); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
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

// latestOps are the operations of a change's latest approval (the overview's progress), the
// approval's fingerprint (approval show's recorded.fingerprint, design.md 5 章), and whether
// it was made in the browser.
func latestOps(s opsState) ([]readmodel.PublishOp, string, bool) {
	if len(s.latest) == 0 {
		return nil, "", false
	}
	return readmodel.FromOps(s.latest), readmodel.ApprovalFingerprint(s.latest), s.latest[0].ApprovedBy == actor.UserWeb
}
