package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The confirmation screen link_pr and its approval (#169, openspec/changes/archive/2026-12-15-link-own-pr
// design.md 4・5 章): an agent's proposal of linking a change to the user's own pull
// request opens only on GitHub read again, and the link is signed only on the pull request
// read again just before it is written, whose fingerprint must be the one the user saw.
// The proposal's row (the store's, which a sandbox can write) only says which pull request
// to read.

// ErrLinkUnregistered is the screen link_pr asked in a repository whose owner/name the user
// has not registered (or not this scope's): the store's repo_meta, which would name the
// repository read with the user's token, can be written from a sandbox (design.md 4.2).
var ErrLinkUnregistered = i18n.Errorf(tLinkUnregistered)

var (
	// ErrLinkNoReader: the browser's link_pr asked of a Publish with no Sync to read
	// GitHub with (design.md 5.4: the screen does not open).
	ErrLinkNoReader = i18n.Errorf(tLinkNoReader)
	// ErrNotLinkedByProposal: Publish.SyncLinked asked of a change that is not published by
	// an approved link proposal (the browser syncs only right after link_pr's approval).
	ErrNotLinkedByProposal = i18n.Errorf(tNotLinkedByProposal)
)

// WithScope is the repository (its registration's owner/name) the cross-repo `yugao web`
// opened this sync for: the browser's link_pr reads only of it (design.md 4.2).
func (s *Sync) WithScope(scope string) *Sync {
	s.scope = scope
	return s
}

// linkTarget is the owner/name the screen link_pr reads of: the scope for the browser when
// there is one, else the registered repository (ErrLinkUnregistered when there is none).
func (s *Sync) linkTarget(ctx context.Context, by actor.Actor) (string, error) {
	if by == actor.UserWeb && s.scope != "" {
		return s.scope, nil
	}
	if s.registered == nil {
		return "", ErrLinkUnregistered
	}
	reg, err := s.registered.RegisteredRepo(ctx)
	if err != nil {
		return "", err
	}
	if reg == "" {
		return "", ErrLinkUnregistered
	}
	return reg, nil
}

// linkOpened is what opening the screen link_pr read: the preview and the reading it was
// made of.
type linkOpened struct {
	pv     readmodel.LinkPreview
	read   review.LinkRead
	target string
}

// PrepareLink opens the confirmation screen link_pr of the change changeRef names
// (design.md 4.2): the store's stage (linkGate), the repository read checked to be the
// registered one (or the browser's scope), then GitHub read again and its stage. Every
// reason it does not open is given (a *LinkBlockedError). Nothing is written.
func (s *Sync) PrepareLink(ctx context.Context, by actor.Actor, changeRef string) (readmodel.LinkPreview, error) {
	if err := s.linkMay(by, actor.OpPrepare); err != nil {
		return readmodel.LinkPreview{}, err
	}
	id, err := s.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.LinkPreview{}, err
	}
	o, err := s.openLink(ctx, by, id)
	return o.pv, err
}

// linkMay is nil when by may do op (open or approve) with a link proposal here.
func (s *Sync) linkMay(by actor.Actor, op actor.Op) error {
	if err := actor.Check(by, op); err != nil {
		return err
	}
	if s.signer == nil {
		return ErrNoSigner
	}
	return nil
}

// linkLocal is link_pr's store stage on change id (linkGate): the change, repo_meta, its
// live proposal and how long GitHub's reads are paused, or why the screen does not open.
func (s *Sync) linkLocal(ctx context.Context, id review.ChangeID) (review.Change, review.RepoMeta, review.LinkProposal, time.Duration, error) {
	var c review.Change
	var m review.RepoMeta
	var p review.LinkProposal
	var hasP bool
	var ops opsState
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
		if p, hasP, err = tx.LinkProposal(id); err != nil {
			return err
		}
		if ops, err = readOps(tx, id); err != nil {
			return err
		}
		paused, err = s.pause(tx, now)
		return err
	}); err != nil {
		return c, m, p, 0, err
	}
	if c.IsTheirs() {
		return c, m, p, 0, review.ErrTheirs
	}
	if err := linkGate(c, ops, linkSeenOf(c, p, hasP, m.Repo())); err != nil {
		return c, m, p, 0, err
	}
	return c, m, p, paused, nil
}

// linkStillOpens checks the browser's screen link_pr pv again by the store's stage only
// (Publish.ApprovalDigests, design.md 5.4: GitHub was read when the screen was made): by
// may approve it, its change's proposal is live and the store's stage passes. pv's
// fingerprint is what the challenge binds; the approval reads GitHub again and compares it.
func (s *Sync) linkStillOpens(ctx context.Context, by actor.Actor, pv readmodel.LinkPreview) error {
	if err := s.linkMay(by, actor.OpApproveLink); err != nil {
		return err
	}
	id, err := review.ParseChangeID(pv.ChangeID)
	if err != nil || !review.ValidFingerprint(pv.Fingerprint) {
		return ErrChanged
	}
	_, _, _, _, err = s.linkLocal(ctx, id)
	return err
}

// syncLinked syncs change id right after link_pr's approval in the browser
// (Publish.SyncLinked): only a published change of its own whose proposal was approved,
// and only of the repository link_pr reads (the scope, else the registered one). A sync's
// error (syncRead's, whether or not GitHub was asked) is a *LinkedSyncError: the link
// stays. Any other error is this check's (the change was not one to sync here).
func (s *Sync) syncLinked(ctx context.Context, by actor.Actor, id review.ChangeID) (readmodel.SyncResult, error) {
	if err := actor.Check(by, actor.OpSync); err != nil {
		return readmodel.SyncResult{}, err
	}
	var c review.Change
	var p review.LinkProposal
	var ok bool
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		p, ok, err = tx.LinkProposal(id)
		return err
	}); err != nil {
		return readmodel.SyncResult{}, err
	}
	if c.IsTheirs() || c.State != review.StatePublished || !ok || !p.Approved() || p.ChangeID != c.ID || p.Number != c.PRNumber {
		return readmodel.SyncResult{}, ErrNotLinkedByProposal
	}
	target, err := s.linkTarget(ctx, by)
	if err != nil {
		return readmodel.SyncResult{}, err
	}
	res, _, err := s.syncRead(ctx, by, id, syncRun{expect: onlyRepo(target)})
	if err != nil {
		return res, &LinkedSyncError{Err: err}
	}
	return res, nil
}

// openLink is PrepareLink on change id (by already checked).
func (s *Sync) openLink(ctx context.Context, by actor.Actor, id review.ChangeID) (linkOpened, error) {
	c, m, p, paused, err := s.linkLocal(ctx, id)
	if err != nil {
		return linkOpened{}, err
	}
	// The repository read: the registered one (or the scope), and the store's the same.
	target, err := s.linkTarget(ctx, by)
	if err != nil {
		return linkOpened{}, err
	}
	if !strings.EqualFold(m.Repo(), target) || !strings.EqualFold(p.Repo, target) {
		return linkOpened{}, linkBlocked([]error{whyLinkRepo})
	}
	if paused > 0 {
		return linkOpened{}, &BackoffError{RetryAfter: paused}
	}
	owner, name, _ := strings.Cut(target, "/")
	read, err := s.readLinkPR(ctx, owner, name, p.Number)
	if err != nil {
		return linkOpened{}, err
	}
	if why := s.linkGitHubGate(ctx, c, p, read, target); len(why) > 0 {
		return linkOpened{}, linkBlocked(why)
	}
	var undone bool
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		undone, err = tx.AutoLinkUndone(read.NodeID)
		return err
	}); err != nil {
		return linkOpened{}, err
	}
	seen := read.Seen(c.ID)
	pv := readmodel.LinkPreview{
		ChangeID: string(c.ID), Repo: termsafe.VisibleText(read.Repo), Number: read.Number, PRNodeID: termsafe.Visible(read.NodeID),
		Title: termsafe.TextOf(review.CutLinkTitle(read.Title)), Head: termsafe.VisibleText(read.HeadBranch),
		Base: termsafe.VisibleText(read.BaseBranch), HeadOID: termsafe.Visible(read.HeadOID), ProposedOID: termsafe.Visible(p.HeadOID),
		Pushed: read.HeadOID != p.HeadOID, Author: termsafe.VisibleText(read.AuthorLogin), Viewer: termsafe.VisibleText(read.ViewerLogin),
		ViewerID: termsafe.Visible(read.ViewerID), ProposedBy: termsafe.VisibleText(string(p.ProposedBy)), ProposedAt: p.ProposedAt.UTC(),
		Fingerprint: review.LinkFingerprint(seen), Undone: undone,
	}
	return linkOpened{pv: pv, read: read, target: target}, nil
}

// readLinkPR reads pull request number of owner/name for link_pr, keeping GitHub's points
// and pausing on its rate limit as the other reads do.
func (s *Sync) readLinkPR(ctx context.Context, owner, name string, number int) (review.LinkRead, error) {
	read, rate, err := s.reader.ReadLinkPR(ctx, owner, name, number)
	if rate.Known {
		s.mu.Lock()
		s.rate = rate
		s.mu.Unlock()
	}
	var rl *review.RateLimitedError
	if errors.As(err, &rl) {
		return read, s.paused(ctx, rl.Until)
	}
	return read, err
}

// linkGitHubGate is GitHub's stage of link_pr (design.md 4.2): every reason the pull request
// read is not the one proposed, or may not be linked to change c.
func (s *Sync) linkGitHubGate(ctx context.Context, c review.Change, p review.LinkProposal, read review.LinkRead, target string) []error {
	var why []error
	if read.State != review.PROpen {
		why = append(why, ErrPRClosed)
	}
	if read.CrossRepository || !strings.EqualFold(read.Repo, target) {
		why = append(why, review.ErrLinkFork)
	}
	if !read.ViewerDidAuthor {
		why = append(why, review.ErrLinkNotYours)
	}
	if read.Number != p.Number || read.NodeID != p.NodeID || read.HeadBranch != p.HeadBranch || read.BaseBranch != p.BaseBranch ||
		read.HeadBranch != c.HeadBranch || read.BaseBranch != c.BaseBranch {
		why = append(why, review.ErrLinkPRChanged)
	}
	if read.Commits > review.MaxPRCommits {
		why = append(why, review.ErrPRTooLarge)
	}
	err := review.ErrBadBranch
	if review.ValidRef(read.HeadBranch) {
		err = s.git.CheckBranch(ctx, read.HeadBranch)
	}
	if errors.Is(err, review.ErrBadBranch) {
		why = append(why, &MineStartError{Reason: MineNoBranch, Number: read.Number, Head: read.HeadBranch})
	} else if err != nil {
		why = append(why, err) // a git that failed does not say the branch is not here
	}
	var others []review.Change
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		others, err = tx.LiveChangesOfPR(read.Number)
		return err
	}); err != nil {
		why = append(why, err)
	}
	for _, o := range others {
		if o.ID != c.ID {
			why = append(why, ErrLinkedElswhere)
			break
		}
	}
	return why
}

// approveLink is the core of link_pr's approval (design.md 5.2): GitHub read again and its
// fingerprint compared with want (ErrChanged when they differ: nothing is written), then,
// in one transaction, the change, the proposal and repo_meta checked against what was read,
// the proposal written approved, the change linked to the pull request read (signed, not
// the proposal's values) and record called. It does not sync.
func (s *Sync) approveLink(ctx context.Context, by actor.Actor, pv readmodel.LinkPreview, want string,
	record func(tx Tx, approvalID string, at time.Time) error) error {
	l, err := s.planLink(ctx, by, pv, want)
	if err != nil {
		return err
	}
	err = s.store.Update(ctx, func(tx Tx) error {
		// Approved alone: not while the screen waits in a group (design-approve.md 4 章).
		if err := inGroup(ctx, tx, s.git, l.id, readmodel.ScreenLink); err != nil {
			return err
		}
		at := s.now()
		if err := l.apply(tx, by, at); err != nil {
			return err
		}
		if record != nil {
			return record(tx, l.approvalID, at)
		}
		return nil
	})
	if err != nil {
		return err
	}
	l.done()
	return nil
}

// linkApproval is link_pr's approval checked against GitHub read again, before its
// transaction: apply is its store part, in approveLink's transaction or a group's
// (approvalCore.queueGroup).
type linkApproval struct {
	s           *Sync
	id          review.ChangeID
	want        string // the fingerprint approved
	target      string // the repository read
	proposedOID string // the proposal's head the screen showed
	seen        review.LinkSeen
	pr          review.OpenPR
	approvalID  string
}

// planLink is the first half of approveLink: GitHub read again and its fingerprint
// compared with want (ErrChanged when they differ), nothing written.
func (s *Sync) planLink(ctx context.Context, by actor.Actor, pv readmodel.LinkPreview, want string) (*linkApproval, error) {
	if err := s.linkMay(by, actor.OpApproveLink); err != nil {
		return nil, err
	}
	id, err := review.ParseChangeID(pv.ChangeID)
	if err != nil || !review.ValidFingerprint(want) {
		return nil, ErrChanged
	}
	o, err := s.openLink(ctx, by, id)
	if err != nil {
		return nil, err
	}
	// The head approved is the one read again (the fingerprint holds its oid; pv's shown
	// oids are compared too), and the proposal's head is the one the screen showed.
	if o.pv.Fingerprint != want || o.pv.HeadOID != pv.HeadOID || o.pv.ProposedOID != pv.ProposedOID {
		return nil, ErrChanged
	}
	read := o.read
	seen := read.Seen(id)
	if review.LinkFingerprint(seen) != want {
		return nil, ErrChanged
	}
	pr := review.OpenPR{NodeID: read.NodeID, Number: read.Number, Title: read.Title, Head: read.HeadBranch, Base: read.BaseBranch,
		AuthorLogin: read.AuthorLogin, ByViewer: read.ViewerDidAuthor}
	approvalID, err := s.newID(outbox.PrefixApproval)
	if err != nil {
		return nil, err
	}
	return &linkApproval{s: s, id: id, want: want, target: o.target, proposedOID: pv.ProposedOID, seen: seen, pr: pr,
		approvalID: approvalID}, nil
}

// apply is the store part of l in tx at at: the change, the proposal and repo_meta checked
// against what was read (ErrChanged), the proposal written approved, and the change linked
// to the pull request read (signed, not the proposal's values).
func (l *linkApproval) apply(tx Tx, by actor.Actor, at time.Time) error {
	s, id, seen := l.s, l.id, l.seen
	c, err := tx.Change(id)
	if err != nil {
		return err
	}
	m, _, err := tx.RepoMeta()
	if err != nil {
		return err
	}
	p, ok, err := tx.LinkProposal(id)
	if err != nil {
		return err
	}
	switch {
	case c.IsTheirs(), !ok, !p.Live(c),
		c.HeadBranch != seen.HeadBranch, c.BaseBranch != seen.BaseBranch,
		!strings.EqualFold(m.Repo(), l.target), !strings.EqualFold(m.Repo(), seen.Repo),
		!strings.EqualFold(p.Repo, seen.Repo), p.Number != seen.Number, p.NodeID != seen.NodeID,
		p.HeadBranch != seen.HeadBranch, p.BaseBranch != seen.BaseBranch,
		// The proposal's head is still the one the screen showed (an agent's proposal
		// put again since, of another oid, is not what was approved).
		p.HeadOID != l.proposedOID:
		return ErrChanged
	}
	// Approved first: the proposal is approved only of an open change, and linking
	// publishes it. Both in this transaction: no approved proposal is left on an open
	// change.
	if err := tx.ApproveLinkProposal(id, l.approvalID, by, at, l.want); err != nil {
		return err
	}
	return s.link(tx, c, m, l.pr)
}

// done forgets the change's last sync after l was written (its next sync reads it).
func (l *linkApproval) done() {
	l.s.mu.Lock()
	delete(l.s.last, l.id)
	l.s.mu.Unlock()
}

// ApproveLink approves the screen link_pr pv in the TUI (design.md 5.3): the link is signed
// when the pull request read again is the one pv shows, then the change is synced at once
// (as L's). A sync's error comes after the link was made.
func (s *Sync) ApproveLink(ctx context.Context, by actor.Actor, pv readmodel.LinkPreview) (readmodel.SyncResult, error) {
	// The browser approves with its passkey's proof only.
	if err := actor.Check(by, actor.OpApproveLinkInTUI); err != nil {
		return readmodel.SyncResult{}, err
	}
	if err := s.approveLink(ctx, by, pv, pv.Fingerprint, nil); err != nil {
		return readmodel.SyncResult{}, err
	}
	id, err := review.ParseChangeID(pv.ChangeID) // checked by approveLink
	if err != nil {
		return readmodel.SyncResult{}, err
	}
	res, err := s.syncPR(ctx, by, id)
	if err != nil {
		return res, &LinkedSyncError{Err: err}
	}
	return res, nil
}

// LinkedSyncError is ApproveLink's sync that failed after the link was made: the link
// stays (an error that is no LinkedSyncError came before anything was written).
type LinkedSyncError struct{ Err error }

func (e *LinkedSyncError) Error() string { return e.Err.Error() }

// Localize writes the sync's error in l.
func (e *LinkedSyncError) Localize(l i18n.Lang) string { return i18n.Message(l, e.Err) }

// Unwrap is the sync's error.
func (e *LinkedSyncError) Unwrap() error { return e.Err }

// DiscardLinkProposal takes away the live link proposal of the change changeRef names (the
// TUI's d on link_pr, ADR 0112 の 2: discarding is the TUI's). The change stays open.
func (s *Sync) DiscardLinkProposal(ctx context.Context, by actor.Actor, changeRef string) error {
	if err := actor.Check(by, actor.OpDiscardLink); err != nil {
		return err
	}
	id, err := s.changeID(ctx, changeRef)
	if err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error { return discardLinkProposalTx(tx, by, s.now(), id) })
}

// discardLinkProposalTx is DiscardLinkProposal's work on change id in tx, by by at now
// (by checked by the caller): also the discard of a group (Groups.Discard).
func discardLinkProposalTx(tx Tx, by actor.Actor, now time.Time, id review.ChangeID) error {
	c, err := tx.Change(id)
	if err != nil {
		return err
	}
	p, ok, err := tx.LinkProposal(id)
	if err != nil {
		return err
	}
	if !ok || !p.Live(c) {
		return review.ErrNoLinkProposal
	}
	if err := tx.DeleteLinkProposal(id); err != nil {
		return err
	}
	return approvalRejected(tx, by, now, id, review.EventLinkPR)
}
