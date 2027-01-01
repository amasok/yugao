package app

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Taking the base GitHub changed a pull request to as the change's (#367,
// openspec/changes/archive/2026-12-25-stacked-prs design-base.md 4 章): the confirmation screen align_base and its
// approval. Nothing is sent to GitHub, but the link to the pull request is signed again
// (its signature holds the base), so it is the user's approval: the screen opens only on
// GitHub read again, the link signed before must check out with the earlier base, and the
// link is signed again only when GitHub read again just before it is written still has the
// base and the head the user saw (the fingerprint). The new base is GitHub's only: nobody
// picks it.

var (
	// ErrAlignSame: GitHub's base is the one the change records (nothing to align).
	ErrAlignSame = i18n.Errorf(tAlignSame)
	// ErrAlignUnverified: the link signed with the earlier base does not check out, so no
	// new one is signed: the way on is to close the change and start again.
	ErrAlignUnverified = i18n.Errorf(tAlignUnverified)
	// ErrAlignUnregistered: the repository is not the one the user registered (or none is).
	ErrAlignUnregistered = i18n.Errorf(tAlignUnregistered)
	// ErrAlignOtherPR: the pull request GitHub gives is not the one linked.
	ErrAlignOtherPR = i18n.Errorf(tAlignOtherPR)
	// ErrAlignBadBase: GitHub's new base has a name not used as a branch's here.
	ErrAlignBadBase = i18n.Errorf(tAlignBadBase)
	// ErrAlignNoBase: the new base is not in the repository here (to be fetched).
	ErrAlignNoBase = errors.New("align: the new base is not here")
	// ErrAlignUnfinished: an operation of the change is being sent, held or failed, or may
	// have reached GitHub: it is finished or discarded first. An artifact's held or failed
	// is not one.
	ErrAlignUnfinished error = &keyedError{ErrUnfinished, i18n.Errorf(tAlignUnfinished)}
)

// alignRemoteRE is the form of a remote's name a command is made of (gitrepo's).
var alignRemoteRE = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_./-]*$`)

// alignOpened is what opening the screen align_base read.
type alignOpened struct {
	pv     readmodel.AlignBasePreview
	seen   review.AlignSeen
	c      review.Change // the change as read
	target string        // the repository read
	// plan is what aligning writes of the head, the merge-base and the threads' places
	// (nil: not computed, the new base's commit is not here yet).
	plan *headPlan
	// unlock lets go of the send lock a fetch of another person's pull request took (nil:
	// nothing fetched).
	unlock func()
}

// alignLocal is align_base's store stage on change id: the change, repo_meta and how long
// GitHub's reads are paused, or why the screen does not open. The link signed before is
// checked here, and the repository to be the registered one (or the browser's scope).
func (s *Sync) alignLocal(ctx context.Context, by actor.Actor, id review.ChangeID) (review.Change, review.RepoMeta, string, []outbox.Op, time.Duration, error) {
	var c review.Change
	var m review.RepoMeta
	var drop []outbox.Op
	var paused time.Duration
	now := s.now()
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if m, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		if drop, err = alignDrops(tx, id); err != nil {
			return err
		}
		paused, err = s.pause(tx, now)
		return err
	}); err != nil {
		return c, m, "", nil, 0, err
	}
	if err := c.CheckSyncable(); err != nil {
		return c, m, "", nil, 0, err
	}
	if err := s.alignSigner(c); err != nil {
		return c, m, "", nil, 0, err
	}
	// The link signed with the earlier base: a link that does not check out is not signed
	// again (a store written from a sandbox would get the user's signature on its values).
	if !s.linkOK(c, m) {
		return c, m, "", nil, 0, ErrAlignUnverified
	}
	target, err := s.linkTarget(ctx, by)
	if errors.Is(err, ErrLinkUnregistered) {
		return c, m, "", nil, 0, ErrAlignUnregistered
	}
	if err != nil {
		return c, m, "", nil, 0, err
	}
	if m.Repo() == "" || !strings.EqualFold(m.Repo(), target) {
		return c, m, "", nil, 0, &keyedError{ErrAlignUnregistered, i18n.Errorf(tAlignOtherRepo)}
	}
	return c, m, target, drop, paused, nil
}

// alignSigner is nil when the link of c can be signed again here.
func (s *Sync) alignSigner(c review.Change) error {
	switch {
	case c.IsTheirs() && s.theirs == nil:
		return ErrNoTheirs
	case !c.IsTheirs() && s.signer == nil:
		return ErrNoSigner
	}
	return nil
}

// alignDrops are the operations of change id aligning throws away: those waiting that
// were never tried. Any other not finished (being sent, held, failed, or one that may have
// reached GitHub) is ErrAlignUnfinished: what may be on GitHub is looked for, not thrown
// away (design-base.md 3 章). One of artifact_pr held or failed neither stops it nor is
// thrown away: it holds no base (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4 章).
func alignDrops(tx ReadTx, id review.ChangeID) ([]outbox.Op, error) {
	ops, err := tx.OpsOfChange(id)
	if err != nil {
		return nil, err
	}
	var drop []outbox.Op
	for _, o := range ops {
		switch {
		case o.State.Finished(), artifactSetAside(o):
		case o.State == outbox.Pending && !o.Tried():
			drop = append(drop, o)
		default:
			return nil, whyStackLeft(ops, ErrAlignUnfinished)
		}
	}
	return drop, nil
}

// alignRead is the pull request of c as GitHub has it now, as far as align_base looks.
type alignRead struct {
	base, headOID      string
	baseOID            string // the base branch's head ("" when GitHub gave none)
	viewerID, viewer   string
	theirs             *review.PRRead // another person's: the reading the fetch takes
	theirsBase, forked string
	defaultBranch      string // the repository's ("" for another person's, or none given)
}

// readAlign reads c's pull request of target again, and checks it is the one linked, open.
func (s *Sync) readAlign(ctx context.Context, c review.Change, m review.RepoMeta, target string) (alignRead, error) {
	if c.IsTheirs() {
		read, err := s.readTheirs(ctx, m, c.PRNumber)
		if err != nil {
			return alignRead{}, err
		}
		sn := read.Snapshot
		if sn.NodeID != c.PRNodeID || sn.Number != 0 && sn.Number != c.PRNumber {
			return alignRead{}, ErrAlignOtherPR
		}
		if sn.State != review.PROpen {
			return alignRead{}, ErrPRClosed
		}
		return alignRead{base: sn.BaseBranch, headOID: sn.HeadOID, viewerID: sn.ViewerID, viewer: sn.ViewerLogin,
			theirs: &read, theirsBase: read.Theirs.BaseOID}, nil
	}
	owner, name, _ := strings.Cut(target, "/")
	read, err := s.readLinkPR(ctx, owner, name, c.PRNumber)
	if err != nil {
		return alignRead{}, err
	}
	if read.Number != c.PRNumber || read.NodeID != c.PRNodeID || read.HeadBranch != c.HeadBranch || read.CrossRepository ||
		!strings.EqualFold(read.Repo, target) {
		return alignRead{}, ErrAlignOtherPR
	}
	if read.State != review.PROpen {
		return alignRead{}, ErrPRClosed
	}
	return alignRead{base: read.BaseBranch, headOID: read.HeadOID, baseOID: read.BaseOID, viewerID: read.ViewerID, viewer: read.ViewerLogin,
		defaultBranch: read.DefaultBranch}, nil
}

// alignHow is what openAlign is for.
type alignHow int

const (
	// alignLook: the screen alone, which fetches nothing.
	alignLook alignHow = iota
	// alignApprove: the approval of it: the new base of another person's pull request is
	// fetched when it is not here.
	alignApprove
	// alignAuto: with no one asked (auto_follow.go): that, and the new base of one's own is
	// brought up to GitHub's too; once anything was fetched it is errAlignFetched.
	alignAuto
)

// openAlign opens the screen align_base of change id (by already checked): the store's
// stage, GitHub read again, and what aligning would write. The send lock a fetch took
// (alignApprove) is the caller's to let go of (unlock).
func (s *Sync) openAlign(ctx context.Context, by actor.Actor, id review.ChangeID, how alignHow) (alignOpened, error) {
	c, m, target, drop, paused, err := s.alignLocal(ctx, by, id)
	if err != nil {
		return alignOpened{}, err
	}
	if paused > 0 {
		return alignOpened{}, &BackoffError{RetryAfter: paused}
	}
	read, err := s.readAlign(ctx, c, m, target)
	if err != nil {
		return alignOpened{}, err
	}
	if !review.BaseDiffers(c.BaseBranch, read.base) {
		return alignOpened{}, ErrAlignSame
	}
	// The new base is GitHub's only, and a branch's name before it is given to git.
	if !review.ValidRef(read.base) || s.git.CheckBranch(ctx, read.base) != nil || !review.ValidOID(read.headOID) {
		return alignOpened{}, ErrAlignBadBase
	}
	o := alignOpened{c: c, target: target}
	local := c.HeadOID
	if c.IsTheirs() {
		if o.plan, o.unlock, err = s.alignTheirsPlan(ctx, c, m, read, how != alignLook); err != nil {
			return alignOpened{}, err
		}
		if how == alignAuto && o.unlock != nil {
			o.release()
			return alignOpened{}, errAlignFetched
		}
	} else {
		remote, err := s.remote(ctx)
		if err != nil {
			return alignOpened{}, err
		}
		if how == alignAuto {
			if err := s.bringBase(ctx, m, remote, read); err != nil {
				return alignOpened{}, err
			}
		}
		if local, err = s.git.BranchOID(ctx, c.HeadBranch); err != nil {
			return alignOpened{}, err
		}
		if _, err := s.git.MergeBase(ctx, remote, read.base, local); err != nil {
			var none *review.NoMergeBaseError
			if !errors.As(err, &none) {
				return alignOpened{}, err
			}
			return alignOpened{}, &keyedError{ErrAlignNoBase, i18n.Errorf(tAlignNoBase, termsafe.Visible(read.base))}
		}
		if o.plan, err = refreshPlanOn(ctx, s.store, s.git, remote, id, nil, read.base); err != nil {
			return alignOpened{}, err
		}
		if o.plan.head != local {
			o.release()
			return alignOpened{}, ErrChanged // committed to while it was read
		}
	}
	o.seen = review.AlignSeen{Repo: target, ChangeID: c.ID, Number: c.PRNumber, NodeID: c.PRNodeID, HeadBranch: c.HeadBranch,
		LocalOID: local, GitHubOID: read.headOID, From: c.BaseBranch, To: read.base, ViewerID: read.viewerID}
	o.pv = readmodel.AlignBasePreview{
		ChangeID: string(c.ID), Repo: termsafe.VisibleText(target), Number: c.PRNumber, PRNodeID: termsafe.Visible(c.PRNodeID),
		Theirs: c.IsTheirs(), Head: termsafe.VisibleText(c.HeadLabel()), From: termsafe.VisibleText(c.BaseBranch),
		To: termsafe.VisibleText(read.base), LocalOID: termsafe.Visible(local), GitHubOID: termsafe.Visible(read.headOID),
		HeadMoved: local != read.headOID, Viewer: termsafe.VisibleText(read.viewer), ViewerID: termsafe.Visible(read.viewerID),
		Dropped: droppedKinds(drop), Fingerprint: review.AlignFingerprint(o.seen),
	}
	_, o.pv.DroppedIDs = droppedApprovals(drop)
	if o.plan != nil {
		o.pv.BaseOID = termsafe.Visible(o.plan.base)
	}
	if err := s.alignEffects(ctx, &o, read); err != nil {
		o.release()
		return alignOpened{}, err
	}
	return o, nil
}

// release lets go of the send lock o's fetch took, if any.
func (o *alignOpened) release() {
	if o.unlock != nil {
		o.unlock()
		o.unlock = nil
	}
}

// alignTheirsPlan is what aligning another person's pull request c writes: its merge-base
// read again from GitHub's base as the sync's follow reads it (theirs.go), the head staying
// the one reviewed. The base's commit is fetched when fetch (holding the send lock, to be
// let go of by unlock); without, a commit not here yet leaves the plan nil.
func (s *Sync) alignTheirsPlan(ctx context.Context, c review.Change, m review.RepoMeta, read alignRead, fetch bool) (*headPlan, func(), error) {
	if !review.ValidOID(read.theirsBase) {
		return nil, nil, ErrAlignBadBase
	}
	var unlock func()
	base, err := s.theirs.git.MergeBaseOf(ctx, read.theirsBase, c.HeadOID)
	if err != nil && fetch { // (whatever err is: git fails on a commit not here yet)
		// As a follow fetches (no setting of the repository's is used without the user's
		// confirmation: a fetch that needs one stops, and says so).
		if unlock, err = s.fetchTheirsHeld(ctx, m, c.PRNumber, *read.theirs, nil, c.ID); err != nil {
			return nil, nil, err
		}
		if base, err = s.theirs.git.MergeBaseOf(ctx, read.theirsBase, c.HeadOID); err != nil {
			unlock()
			var none *review.NoMergeBaseError
			if !errors.As(err, &none) {
				return nil, nil, err
			}
			return nil, nil, &keyedError{ErrAlignNoBase, i18n.Errorf(tAlignNoBaseTheirs, termsafe.ErrorText(err))}
		}
	}
	if err != nil {
		return nil, nil, nil // the screen says the size is not known yet
	}
	p, err := refreshPlanOn(ctx, s.store, s.git, "", c.ID, &headTo{from: c.HeadOID, head: c.HeadOID, base: base}, "")
	if err != nil {
		if unlock != nil {
			unlock()
		}
		return nil, nil, err
	}
	// A plan that moves nothing still names the merge-base (the same as before).
	p.head, p.base = c.HeadOID, base
	return p, unlock, nil
}

// droppedKinds are the kinds of the approvals of drop, one an approval, in their order.
func droppedKinds(drop []outbox.Op) []string {
	kinds, _ := droppedApprovals(drop)
	return kinds
}

// droppedApprovals are the approvals of drop, one an approval, in their order: their
// kinds (the screen's) and their ids (what the approval compares, Issue #400).
func droppedApprovals(drop []outbox.Op) (kinds, ids []string) {
	seen := map[string]bool{}
	for _, o := range drop {
		if !seen[o.ApprovalID] {
			seen[o.ApprovalID] = true
			kinds, ids = append(kinds, string(o.ApprovalKind)), append(ids, termsafe.Visible(o.ApprovalID))
		}
	}
	return kinds, ids
}

// sameAlignEffects reports whether what aligning does now (the diff's first commit base,
// "" when not known, and the approvals thrown away, ids) is what the screen pv said it
// does (Issue #400). A screen that did not know the diff's first commit yet (another
// person's pull request whose new base was not here: the sizes were not shown either)
// said nothing of it, and it is not compared.
func sameAlignEffects(pv readmodel.AlignBasePreview, base string, ids []string) bool {
	unknown := pv.BaseOID == "" && pv.Theirs && !pv.Sized()
	return (unknown || pv.BaseOID == base) && slices.Equal(pv.DroppedIDs, ids)
}

// alignEffects writes in o's screen what aligning changes here: the diff's size before and
// after, whether commits under the earlier base get in it, the threads read again and
// those that go out of date, and the commands that put the local branch on GitHub's head.
func (s *Sync) alignEffects(ctx context.Context, o *alignOpened, read alignRead) error {
	c, p, pv := o.c, o.plan, &o.pv
	if pv.HeadMoved {
		pv.HeadRel = s.alignHeadRel(ctx, o.seen.LocalOID, read.headOID)
	}
	if p == nil {
		pv.Additions, pv.Deletions, pv.WasAdditions, pv.WasDeletions = -1, -1, -1, -1
		return nil
	}
	size := func(base, head string) (int, int) {
		files, err := s.git.Diff(ctx, base, head)
		if err != nil {
			return -1, -1
		}
		return diffSize(files)
	}
	pv.WasAdditions, pv.WasDeletions = size(c.BaseOID, c.HeadOID)
	pv.Additions, pv.Deletions = size(p.base, p.head)
	if p.base != c.BaseOID {
		// The merge-base went back under the earlier one, which the head still stands on:
		// the commits between them are in the diff now (design-base.md 5 章).
		under, err1 := s.git.IsAncestor(ctx, p.base, c.BaseOID)
		on, err2 := s.git.IsAncestor(ctx, c.BaseOID, p.head)
		pv.Mixed = err1 == nil && err2 == nil && under && on
	}
	if p.write {
		var ths []review.Thread
		if err := s.store.View(ctx, func(tx ReadTx) error {
			var err error
			ths, err = tx.Threads(c.ID)
			return err
		}); err != nil {
			return err
		}
		for _, th := range ths {
			pl, ok := p.moved[th.ID]
			if th.Anchor == nil || th.Outdated || th.IsGitHub() || !ok {
				continue
			}
			pv.Threads++
			switch {
			case !pl.outdated:
			case len(pv.Outdated) == readmodel.MaxAlignThreads:
				pv.MoreOutdated++
			default:
				pv.Outdated = append(pv.Outdated, readmodel.AlignThread{ID: string(th.ID), Path: termsafe.VisibleText(th.Anchor.Path),
					Line: th.Anchor.Line, By: termsafe.VisibleText(string(th.CreatedBy))})
			}
		}
	}
	if !c.IsTheirs() && pv.HeadMoved {
		pv.Commands = s.alignCommands(ctx, c, o.seen.LocalOID, read.headOID, read.base)
	}
	return nil
}

// alignHeadRel is how the head here (local) stands to GitHub's (gh), which differ: "" when
// GitHub's commit is not here, or git cannot tell.
func (s *Sync) alignHeadRel(ctx context.Context, local, gh string) string {
	if has, err := s.git.HasCommit(ctx, gh); err != nil || !has {
		return ""
	}
	ahead, err1 := s.git.IsAncestor(ctx, gh, local)
	behind, err2 := s.git.IsAncestor(ctx, local, gh)
	switch {
	case err1 != nil || err2 != nil:
		return ""
	case ahead:
		return readmodel.AlignAhead
	case behind:
		return readmodel.AlignBehind
	}
	return readmodel.AlignApart
}

// localBaseGit is a git that tells whether a remote's branches are read from the local
// ones (a bare repository with no remote-tracking refs: TrackingOID's comment).
type localBaseGit interface {
	LocalBase(ctx context.Context, remote string) (bool, error)
}

// diffSize is the lines files add and take away.
func diffSize(files []anchor.File) (add, del int) {
	for _, f := range files {
		add += f.Additions
		del += f.Deletions
	}
	return add, del
}

// alignCommands are what puts the local branch of c on GitHub's head gh when the two went
// apart (GitHub restacked the pull request's branch): the commits made here since the last
// push stay on top. None when the branch is only ahead or behind (a push or a fast-forward
// does), or when what was last pushed cannot be told (nothing is guessed: a wrong oid would
// drop commits). Made of names and oids that passed their checks only, each quoted.
//
// The commits are put on GitHub's oid itself, fetched by the branch's name: not on
// <remote>/<branch>, which a fetch does not move in every clone (one that fetches only some
// branches). The new base goes with it: the diff is read from <remote>/<base>, and one left
// behind the merge GitHub restacked for would leave the merged layers' changes in it. None in a repository whose remote's branches are read from the local ones (a
// bare one with no remote-tracking refs): what was last pushed is not recorded there, and
// the local branch read in its place would drop every commit not pushed. Nor when git fails
// to say whether it is one.
func (s *Sync) alignCommands(ctx context.Context, c review.Change, local, gh, base string) []string {
	remote, err := s.remote(ctx)
	if err != nil || !alignRemoteRE.MatchString(remote) || !review.ValidRef(c.HeadBranch) || s.git.CheckBranch(ctx, c.HeadBranch) != nil ||
		!review.ValidRef(base) || s.git.CheckBranch(ctx, base) != nil || !review.ValidOID(gh) {
		return nil
	}
	lb, ok := s.git.(localBaseGit)
	if !ok {
		return nil
	}
	if localOnly, err := lb.LocalBase(ctx, remote); err != nil || localOnly {
		return nil
	}
	if has, err := s.git.HasCommit(ctx, gh); err == nil && has {
		ahead, err1 := s.git.IsAncestor(ctx, gh, local)
		behind, err2 := s.git.IsAncestor(ctx, local, gh)
		if err1 != nil || err2 != nil || ahead || behind {
			return nil
		}
	}
	// What was last pushed: the remote-tracking ref before the fetch below moves it.
	pushed, ok, err := s.git.TrackingOID(ctx, remote, c.HeadBranch)
	if err != nil || !ok || !review.ValidOID(pushed) || pushed == gh {
		return nil
	}
	if in, err := s.git.IsAncestor(ctx, pushed, local); err != nil || !in {
		return nil
	}
	return []string{
		"git fetch " + shQuote(remote) + " " + shQuote(c.HeadBranch) + " " + shQuote(base),
		"git rebase --onto " + shQuote(gh) + " " + shQuote(pushed) + " " + shQuote(c.HeadBranch),
	}
}

// shQuote is s as one word of a POSIX shell's command line.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// prepareAlign opens the confirmation screen align_base of the change changeRef names.
// Nothing is written, nor fetched.
func (s *Sync) prepareAlign(ctx context.Context, by actor.Actor, changeRef string) (readmodel.AlignBasePreview, error) {
	if err := actor.Check(by, actor.OpPrepare); err != nil {
		return readmodel.AlignBasePreview{}, err
	}
	id, err := s.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.AlignBasePreview{}, err
	}
	o, err := s.openAlign(ctx, by, id, alignLook)
	return o.pv, err
}

// alignStillOpens checks the browser's screen align_base pv again by the store's stage only
// (Publish.ApprovalDigests: GitHub was read when the screen was made). pv's fingerprint is
// what the challenge binds; the approval reads GitHub again and compares it.
func (s *Sync) alignStillOpens(ctx context.Context, by actor.Actor, pv readmodel.AlignBasePreview) error {
	if err := actor.Check(by, actor.OpApproveAlignBase); err != nil {
		return err
	}
	id, err := review.ParseChangeID(pv.ChangeID)
	if err != nil || !review.ValidFingerprint(pv.Fingerprint) {
		return ErrChanged
	}
	c, _, _, drop, _, err := s.alignLocal(ctx, by, id)
	if err != nil {
		return err
	}
	if c.BaseBranch != pv.From.String() {
		return ErrChanged
	}
	// The approvals the screen said are thrown away are the store's now (the diff's first
	// commit is git's, compared by the approval).
	if _, ids := droppedApprovals(drop); !slices.Equal(pv.DroppedIDs, ids) {
		return ErrChanged
	}
	return nil
}

// approveAlign is the core of align_base's approval (design-base.md 4 章の 4): GitHub read
// again and its fingerprint compared with want (ErrChanged when they differ: nothing is
// written), then, in one transaction, the change and repo_meta checked against what was
// read and the link signed before checked again, the head, merge-base and the threads'
// places written for the new base, the approvals not sent thrown away (revoke: the
// approval key's), the base written, the link signed again, and record called. It does not
// sync.
func (s *Sync) approveAlign(ctx context.Context, by actor.Actor, pv readmodel.AlignBasePreview, want string,
	revoke func(approvalID string) error, record func(tx Tx, approvalID string, at time.Time) error) error {
	if err := actor.Check(by, actor.OpApproveAlignBase); err != nil {
		return err
	}
	id, err := review.ParseChangeID(pv.ChangeID)
	if err != nil || !review.ValidFingerprint(want) {
		return ErrChanged
	}
	o, err := s.openAlign(ctx, by, id, alignApprove)
	if err != nil {
		return err
	}
	defer o.release()
	// The base and the head approved are those read again (the fingerprint holds them; the
	// screen's shown values are compared too).
	if o.pv.Fingerprint != want || review.AlignFingerprint(o.seen) != want || o.pv.To != pv.To || o.pv.From != pv.From ||
		o.pv.LocalOID != pv.LocalOID || o.pv.GitHubOID != pv.GitHubOID {
		return ErrChanged
	}
	if o.plan == nil {
		return &keyedError{ErrAlignNoBase, i18n.Errorf(tAlignNoBaseTheirs, termsafe.Visible(o.seen.To))}
	}
	// What the screen said aligning does is what it does now: the diff's first commit and
	// the approvals thrown away, as read again (and again in the transaction, below).
	if !sameAlignEffects(pv, o.pv.BaseOID, o.pv.DroppedIDs) {
		return ErrChanged
	}
	// The approvals thrown away are those the screen named, and the diff starts where it
	// said: an approval made since is not thrown away unseen.
	return s.writeAlign(ctx, by, &o, func(base string, ids []string) error {
		if !sameAlignEffects(pv, base, ids) {
			return ErrChanged
		}
		return nil
	}, revoke, record)
}

// writeAlign is the transaction of aligning what o read (its plan not nil), of the user's
// approval and of auto_follow.go: the change and repo_meta checked against what was read
// and the link signed before checked again, effects asked whether what is written (the
// diff's first commit, the approvals thrown away) may be, then all of it written. It lets
// go of o's send lock once written.
func (s *Sync) writeAlign(ctx context.Context, by actor.Actor, o *alignOpened, effects func(base string, dropped []string) error,
	revoke func(approvalID string) error, record func(tx Tx, approvalID string, at time.Time) error) error {
	approvalID, err := s.newID(outbox.PrefixApproval)
	if err != nil {
		return err
	}
	seen, plan, id := o.seen, o.plan, o.c.ID
	err = s.store.Update(ctx, func(tx Tx) error {
		at := s.now()
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		switch {
		case c.CheckSyncable() != nil, c.Role != o.c.Role,
			c.BaseBranch != seen.From, c.HeadBranch != seen.HeadBranch, c.PRNumber != seen.Number, c.PRNodeID != seen.NodeID,
			c.HeadOID != o.c.HeadOID, c.BaseOID != o.c.BaseOID,
			!strings.EqualFold(m.Repo(), o.target), !strings.EqualFold(m.Repo(), seen.Repo):
			return ErrChanged
		// The link signed before, on the values the store has now: it has not been
		// changed since the screen opened, and what is signed again is the user's link.
		case !s.linkOK(c, m):
			return ErrAlignUnverified
		}
		drop, err := alignDrops(tx, id)
		if err != nil {
			return err
		}
		_, ids := droppedApprovals(drop)
		if err := effects(termsafe.Visible(plan.base), ids); err != nil {
			return err
		}
		if plan.write {
			if err := plan.apply(tx, by, at); errors.Is(err, errRetry) {
				return ErrChanged
			} else if err != nil {
				return err
			}
		}
		told := map[string]bool{}
		for _, x := range drop {
			x.Note(tAlignDropped.In(i18n.Default()))
			if _, err := discardOp(tx, x, false, revoke, at); err != nil {
				return err
			}
			if !told[x.ApprovalID] {
				told[x.ApprovalID] = true
				if err := tx.AddEvent(review.Event{Kind: review.EventApprovalFailed, Reason: review.EventFailed,
					Approval: eventApproval(x.ApprovalKind), By: review.EventByUser, At: at, ChangeID: id}); err != nil {
					return err
				}
			}
		}
		if c, err = tx.Change(id); err != nil { // with the head written above
			return err
		}
		c.BaseBranch, c.UpdatedAt = seen.To, at
		if err := tx.UpdateChange(c); err != nil {
			return err
		}
		link := review.LinkOf(c, m)
		if !link.Complete() {
			return ErrChanged
		}
		sig, err := s.signAlign(c, link)
		if err != nil {
			return err
		}
		if err := tx.SetPRLinkSig(id, sig); err != nil {
			return err
		}
		if record != nil {
			return record(tx, approvalID, at)
		}
		return nil
	})
	if err != nil {
		return err
	}
	o.release()
	s.mu.Lock()
	delete(s.last, id)
	s.mu.Unlock()
	if o.c.IsTheirs() {
		// The new merge-base is kept with the change's commits.
		var res readmodel.SyncResult
		s.keepTheirs(ctx, id, &res)
	}
	return nil
}

// signAlign signs link, the link of c with the new base: with the key of its role (v2 for
// another person's).
func (s *Sync) signAlign(c review.Change, link review.PRLink) (string, error) {
	if c.IsTheirs() {
		sig, err := s.theirs.signer.SignTheirs(link.Message())
		if errors.Is(err, ErrNoKey) {
			return "", ErrNoTheirsKey
		}
		return sig, err
	}
	return s.signer.SignLink(link.Message())
}

// PrepareAlignBase opens the confirmation screen align_base of the change changeRef names
// (design-tui.md 8 章): GitHub read again, of the registered repository (or the browser's
// scope) only. Every reason it does not open is an error; nothing is written.
func (p *Publish) PrepareAlignBase(ctx context.Context, by actor.Actor, changeRef string) (readmodel.AlignBasePreview, error) {
	if err := actor.Check(by, actor.OpPrepare); err != nil {
		return readmodel.AlignBasePreview{}, err
	}
	if p.sync == nil {
		return readmodel.AlignBasePreview{}, ErrLinkNoReader
	}
	return p.sync.prepareAlign(ctx, by, changeRef)
}

// ApproveAlignBase approves the screen align_base pv in the TUI: the base is taken and the
// link signed again when the pull request read again is as pv shows, then the change is
// synced at once. A sync's error (a *LinkedSyncError) comes after the base was aligned.
func (p *Publish) ApproveAlignBase(ctx context.Context, by actor.Actor, pv readmodel.AlignBasePreview) (readmodel.SyncResult, error) {
	// The browser approves with its passkey's proof only.
	if err := actor.Check(by, actor.OpApproveInTUI); err != nil {
		return readmodel.SyncResult{}, err
	}
	if p.sync == nil {
		return readmodel.SyncResult{}, ErrLinkNoReader
	}
	if err := p.sync.approveAlign(ctx, by, pv, pv.Fingerprint, p.signer.Revoke, nil); err != nil {
		return readmodel.SyncResult{}, err
	}
	id, err := review.ParseChangeID(pv.ChangeID) // checked by approveAlign
	if err != nil {
		return readmodel.SyncResult{}, err
	}
	res, err := p.sync.syncPR(ctx, by, id)
	if err != nil {
		return res, &LinkedSyncError{Err: err}
	}
	return res, nil
}

// approveAlignVerified is ApproveVerified of the screen align_base pv, its proof's whole T
// and the scope already checked: the item of pv's change and align_base in the scope's part
// is taken, and the core compares GitHub read again with that item's fingerprint (not
// pv's). The passkey's result goes in web_approvals (kind align_base) in the transaction.
func (p *Publish) approveAlignVerified(ctx context.Context, by actor.Actor, pv readmodel.AlignBasePreview, proof *WebProof,
	whole []byte, scope string) error {
	if p.sync == nil {
		return ErrLinkNoReader
	}
	if _, err := review.ParseChangeID(pv.ChangeID); err != nil {
		return ErrNotInChallenge
	}
	item, rec, err := webTake(proof, whole, scope, pv.ChangeID, readmodel.ScreenAlignBase)
	if err != nil {
		return err
	}
	err = p.sync.approveAlign(ctx, by, pv, item.Fingerprint, p.signer.Revoke,
		webKindRecord(outbox.WebKindAlignBase, proof, scope, item, rec))
	return sinceProof(err)
}
