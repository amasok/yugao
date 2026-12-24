package app

import (
	"context"
	"fmt"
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
	if err := tx.SetPRLink(review.SignedPRLink{ChangeID: c.ID, Number: pr.Number, NodeID: pr.NodeID, URL: c.PRURL, Sig: sig}, s.now()); err != nil {
		return err
	}
	// The change is published now: a proposal of linking it that was not approved is
	// taken away (openspec/changes/archive/2026-12-15-link-own-pr design.md 2 章). An approval writes its
	// proposal approved before it links, and that record stays.
	return tx.DeleteLinkProposal(c.ID)
}

// StartCandidates are the open pull requests N may start from (design.md 2.5): the
// viewer's, from a branch whose name may be used, linked to no change. Whether the branch
// is here is checked when it is started from, not here.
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
	// Any: pr is of the list N read of this very repository, not of a registration's.
	return s.startFromPR(ctx, by, pr, anyRepo())
}

// startFromPR starts a review of pr's head branch (titled as pr) and links it to pr, in
// one transaction, then syncs; expect must allow the repository, both as prepared and
// inside the write transaction.
func (s *Sync) startFromPR(ctx context.Context, by actor.Actor, pr review.OpenPR, expect expectRepo) (review.Change, readmodel.SyncResult, error) {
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
