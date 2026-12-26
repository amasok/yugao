package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Linking a change to its pull request (L) and starting a review from one (N), design.md
// 2.5. GitHub is only read.

// LinkCandidate is the pull request L would link a change to, as the confirmation shows it.
type LinkCandidate struct {
	ChangeID review.ChangeID
	Repo     string // owner/name
	PR       review.OpenPR
}

var (
	ErrNoOpenPR       = i18n.Errorf(tNoOpenPR)
	ErrLinkedElswhere = i18n.Errorf(tLinkedElsewhere)
	ErrNoSigner       = i18n.Errorf(tNoSigner)
)

// LinkChoices are the open pull requests of a change's head for the user to choose from (B,
// openspec/changes/archive/2026-12-26-send-all design-link.md 5.3), and why none was linked without asking.
type LinkChoices struct {
	ChangeID   review.ChangeID
	Repo       string // owner/name read
	Head, Base string // the change's branches
	LocalOID   string // the commit of the head's branch here ("": none)
	// Published: the change has a pull request whose link does not check out; it is chosen
	// again.
	Published bool
	// Why are the conditions of linking without asking that did not hold.
	Why     []review.AutoLinkMiss
	Choices []LinkChoice
	// Complete: all of them were read.
	Complete bool
}

// LinkChoice is one of them.
type LinkChoice struct {
	Candidate LinkCandidate
	HeadOID   string
	// Blocked is why it cannot be linked at all ("": it can be chosen).
	Blocked review.AutoLinkMiss
	// CommitDiffers: GitHub's head is not the commit here. Ahead and Behind are how many
	// commits each has that the other has not, when Counted (GitHub's commit is here).
	CommitDiffers bool
	Counted       bool
	Ahead, Behind int // Ahead: here and not on GitHub; Behind: on GitHub and not here
	// Proposed: an agent's proposal is of it. Undone: the user took it off before.
	Proposed, Undone bool
}

// FindLink reads the open pull requests of the head of the change changeRef names, into any
// base, for the user to choose the one to link (B): those of the registered repository, or
// of the store's when none is registered (the screen shows which). It writes nothing.
func (s *Sync) FindLink(ctx context.Context, by actor.Actor, changeRef string) (LinkChoices, error) {
	var out LinkChoices
	if err := actor.Check(by, actor.OpLinkPR); err != nil {
		return out, err
	}
	if s.signer == nil {
		return out, ErrNoSigner
	}
	id, err := s.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	var st autoStore
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		st, err = s.readAutoStore(tx, id)
		return err
	}); err != nil {
		return out, err
	}
	c, m := st.c, st.m
	if err := c.CheckLinkable(s.linkOK(c, m)); err != nil {
		return out, err
	}
	if st.unfinished {
		return out, ErrUnfinished
	}
	if m.Repo() == "" {
		return out, ErrNotGitHub
	}
	target, err := s.linkTarget(ctx, by)
	registered := err == nil
	switch {
	case errors.Is(err, ErrLinkUnregistered):
		target = m.Repo()
	case err != nil:
		return out, err
	case !strings.EqualFold(target, m.Repo()):
		return out, ErrRepoMismatch
	}
	if st.paused > 0 {
		return out, &BackoffError{RetryAfter: st.paused}
	}
	owner, name, _ := strings.Cut(target, "/")
	heads, err := s.readHeadPRs(ctx, owner, name, c.HeadBranch)
	if err != nil {
		return out, err
	}
	pick, ok := heads.Pick(c.BaseBranch)
	if !ok {
		return out, i18n.Errorf(tNoOpenPROf, c.HeadBranch, c.BaseBranch, ErrNoOpenPR)
	}
	out = LinkChoices{ChangeID: id, Repo: m.Repo(), Head: c.HeadBranch, Base: c.BaseBranch, LocalOID: s.branchOID(ctx, c.HeadBranch),
		Published: c.State == review.StatePublished, Complete: heads.Complete}
	for _, read := range heads.PRs {
		f := autoFacts{AutoLinkFacts: review.AutoLinkFacts{Target: target, Heads: heads, Read: read, LocalOID: out.LocalOID}}
		f.setStore(st)
		if err := s.store.View(ctx, func(tx ReadTx) error { return f.setElsewhere(tx) }); err != nil {
			return LinkChoices{}, err
		}
		misses := review.AutoLinkMisses(f.AutoLinkFacts)
		if !registered {
			misses = append([]review.AutoLinkMiss{review.MissUnregistered}, misses...)
		}
		ch := LinkChoice{Candidate: LinkCandidate{ChangeID: id, Repo: m.Repo(), PR: openPROf(read)}, HeadOID: read.HeadOID,
			Blocked: linkBlock(misses), CommitDiffers: missed(misses, review.MissCommit), Undone: f.Undone,
			Proposed: st.proposal != nil && st.proposal.Number == read.Number && st.proposal.NodeID == read.NodeID}
		if ch.CommitDiffers {
			ch.Ahead, ch.Behind, ch.Counted = s.countBetween(ctx, out.LocalOID, read.HeadOID)
		}
		if read.Number == pick.Number {
			out.Why = slices.DeleteFunc(slices.Clone(misses), func(m review.AutoLinkMiss) bool { return m == review.MissChange && out.Published })
			out.Choices = append([]LinkChoice{ch}, out.Choices...) // the likely one first
			continue
		}
		out.Choices = append(out.Choices, ch)
	}
	return out, nil
}

// linkBlock is the first of misses that keeps the user too from linking ("": none does):
// what link refuses. The others only keep it from being done without asking.
func linkBlock(misses []review.AutoLinkMiss) review.AutoLinkMiss {
	for _, m := range misses {
		switch m {
		case review.MissRepo, review.MissNotOpen, review.MissFork, review.MissHead, review.MissBase, review.MissLinkedElsewhere:
			return m
		}
	}
	return ""
}

// countBetween is how many commits local has that github has not, and the other way (false:
// GitHub's commit is not here, or they were not counted). For the screen only.
func (s *Sync) countBetween(ctx context.Context, local, github string) (ahead, behind int, ok bool) {
	if !review.ValidOID(local) || !review.ValidOID(github) {
		return 0, 0, false
	}
	if have, err := s.git.HasCommit(ctx, github); err != nil || !have {
		return 0, 0, false
	}
	a, err := s.git.Commits(ctx, github, local)
	if err != nil {
		return 0, 0, false
	}
	b, err := s.git.Commits(ctx, local, github)
	if err != nil {
		return 0, 0, false
	}
	return min(len(a), maxCounted), min(len(b), maxCounted), true
}

func unfinishedOps(tx ReadTx, changeID review.ChangeID) (bool, error) {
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
	s.forgetTries(cand.ChangeID)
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
	if err := tx.SetPRLink(review.SignedPRLink{ChangeID: c.ID, Number: pr.Number, NodeID: pr.NodeID, URL: c.PRURL, Sig: sig}, s.now()); err != nil {
		return err
	}
	// The user chose it: what was linked without asking, or taken off, is over
	// (openspec/changes/archive/2026-12-26-send-all design-link.md 4 章). A link made without asking writes its
	// own record after this.
	if err := tx.ForgetAutoLinks(pr.NodeID); err != nil {
		return err
	}
	// The change is published now: a proposal of linking it that was not approved is
	// taken away (openspec/changes/archive/2026-12-15-link-own-pr design.md 2 章). An approval writes its
	// proposal approved before it links, and that record stays.
	return tx.DeleteLinkProposal(c.ID)
}

// StartCandidates are the open pull requests N may start from (design.md 2.5): the
// viewer's, from a branch whose name may be used and that is here, linked to no change.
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
		err := s.git.CheckBranch(ctx, p.Head)
		if err == nil {
			_, err = s.git.BranchOID(ctx, p.Head)
		}
		var gone *review.NoBranchError
		if errors.Is(err, review.ErrBadBranch) || errors.As(err, &gone) {
			continue
		}
		if err != nil {
			return nil, err // a git that failed does not say the branch is not here
		}
		out = append(out, p)
	}
	return out, ctx.Err()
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
	// Any: pr is of the list N read of this very repository, not of a registration's.
	return s.startFromPR(ctx, by, pr, anyRepo(), nil)
}

// startFromPR starts a review of pr's head branch (titled as pr) and links it to pr, in
// one transaction, then syncs; expect must allow the repository, both as prepared and
// inside the write transaction. auto (nil: the user said yes to pr) is what a start without
// asking judged: it is judged again in the transaction, and the link recorded so.
func (s *Sync) startFromPR(ctx context.Context, by actor.Actor, pr review.OpenPR, expect expectRepo, auto *autoFacts) (review.Change, readmodel.SyncResult, error) {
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
	c, meta, err := s.prepareStart(ctx, by, StartInput{Title: title, Head: pr.Head, Base: pr.Base, githubBase: true})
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
		if auto != nil {
			if err := s.judgeAgain(ctx, tx, c.ID, auto); err != nil {
				return err
			}
		}
		if err := s.link(tx, c, m, pr); err != nil {
			return err
		}
		if auto != nil {
			return tx.PutAutoLink(auto.record(s.now()))
		}
		return nil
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
