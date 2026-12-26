package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// An agent's proposal of linking a change to the user's own pull request (#169,
// openspec/changes/archive/2026-12-15-link-own-pr design.md 3 章): start_review {pr} on a pull request the
// viewer wrote puts a proposal on an open change of its head (made when there is none).
// Nothing is linked, fetched nor written to GitHub: the user approves the link on the
// confirmation screen link_pr.

// proposePlan is what proposing a link does to the store, as decided on what it holds.
type proposePlan int

const (
	linkDone   proposePlan = iota // the change is there as it must be: nothing to write
	linkAttach                    // put the proposal on an open change of the head
	linkCreate                    // make a change of the head, with the proposal on it
)

// linkDecision is a plan and the change it is of (none for linkCreate).
type linkDecision struct {
	plan   proposePlan
	change review.Change
}

// errLinkNeedStart is a plan to make a change when none was prepared (the store changed
// since it was first read).
var errLinkNeedStart = errors.New("link proposal: a change is to be made")

// maxLinkAttempts bounds the writes tried again when the store changes in between.
const maxLinkAttempts = 3

// proposeLink puts by's proposal of linking the change of read's head to its pull request
// (design.md 3.2), m the registered repository read. The reading's values are checked
// for their form before any is given to git; the store is decided on again in the write
// transaction.
func (s *Sync) proposeLink(ctx context.Context, by actor.Actor, lane review.Lane, m review.RepoMeta, read review.PRRead) (review.Change, error) {
	t, snap := read.Theirs, read.Snapshot
	number, head, base := snap.Number, t.HeadRef, snap.BaseBranch
	author := t.Author.Login
	if author == "" {
		author = snap.ViewerLogin
	}
	in := review.LinkProposalIn{Repo: m.Owner + "/" + m.Name, Number: number, NodeID: snap.NodeID,
		HeadBranch: head, BaseBranch: base, HeadOID: snap.HeadOID, Author: author, Title: t.Title, By: by, At: s.now()}
	id, err := s.newChangeID()
	if err != nil {
		return review.Change{}, err
	}
	if _, err := review.NewLinkProposal(id, in); err != nil {
		return review.Change{}, err
	}
	switch {
	case t.HeadRepo == "" || !strings.EqualFold(t.HeadRepo, m.Owner+"/"+m.Name):
		return review.Change{}, review.ErrLinkFork
	case t.Commits > review.MaxPRCommits:
		return review.Change{}, review.ErrPRTooLarge
	case head == base:
		return review.Change{}, review.ErrLinkSameBranch
	}
	err = s.git.CheckBranch(ctx, head)
	if err == nil {
		_, err = s.git.BranchOID(ctx, head)
	}
	var gone *review.NoBranchError
	if errors.Is(err, review.ErrBadBranch) || errors.As(err, &gone) {
		return review.Change{}, &MineStartError{Reason: MineNoBranch, Number: number, Head: head}
	}
	if err != nil {
		return review.Change{}, err // a git that failed does not say the branch is not here
	}

	var prepared *review.Change
	for attempt := 0; ; attempt++ {
		var out review.Change
		err := s.store.Update(ctx, func(tx Tx) error {
			if cur, ok, err := tx.RepoMeta(); err != nil {
				return err
			} else if ok && !strings.EqualFold(cur.Repo(), m.Repo()) {
				return ErrRepoMismatch
			}
			d, err := s.decideLink(tx, m, number, head, base)
			if err != nil {
				return err
			}
			switch d.plan {
			case linkDone:
				out = d.change
				return nil
			case linkAttach:
				out = d.change
			default:
				if prepared == nil {
					return errLinkNeedStart
				}
				// The repository row is the registered one read (m), not what git says now.
				if err := insertStart(tx, *prepared, m); err != nil {
					return err
				}
				out = *prepared
			}
			put := in
			put.At = s.now()
			// The same pull request proposed again on the change: it keeps when it was
			// proposed; the head's oid and the title are the new reading's.
			if cur, ok, err := tx.LinkProposal(out.ID); err != nil {
				return err
			} else if ok && cur.Live(out) && cur.Number == number && !cur.ProposedAt.IsZero() && !cur.ProposedAt.After(put.At) {
				put.At = cur.ProposedAt
			}
			p, err := review.NewLinkProposal(out.ID, put)
			if err != nil {
				return err
			}
			if err := tx.PutLinkProposal(p); err != nil {
				return err
			}
			// Also when the change was prepared here (prepareLinkStart): the proposal is
			// put only in this transaction.
			// At now, not when the proposal was first put (put.At keeps it).
			if err := approvalQueued(tx, by, lane, s.now(), out.ID, review.EventLinkPR); err != nil {
				return err
			}
			return laneNow(tx, &out)
		})
		var ee *ExistsError
		switch {
		case errors.Is(err, errLinkNeedStart) && attempt < maxLinkAttempts:
			c, err := s.prepareLinkStart(ctx, by, number, head, base, t.Title)
			if err != nil {
				return review.Change{}, err
			}
			prepared = &c
			continue
		case errors.As(err, &ee) && attempt < maxLinkAttempts:
			// Started at the same time: the head's change is there now, decided on again.
			continue
		case errors.Is(err, errLinkNeedStart):
			return review.Change{}, ErrChanged
		case err != nil:
			return review.Change{}, err
		}
		return out, nil
	}
}

// prepareLinkStart prepares the change of pull request number's head on base, titled as
// the pull request (else "PR #<number>"); git's refusals of the branches are the
// pull request's (ErrLinkCannotStart).
func (s *Sync) prepareLinkStart(ctx context.Context, by actor.Actor, number int, head, base, title string) (review.Change, error) {
	title = strings.TrimSpace(title)
	if review.ValidateTitle(title) != nil {
		title = fmt.Sprintf("PR #%d", number)
	}
	c, _, err := s.prepareStart(ctx, by, StartInput{Head: head, Base: base, Title: title, githubBase: true})
	var ie *InputError
	if errors.As(err, &ie) || errors.Is(err, review.ErrNoCommits) {
		return c, review.LinkCannotStart(number, head, err)
	}
	return c, err
}

// decideLink decides what proposing to link pull request number (head into base) does to
// the store as tx holds it (design.md 3.2, from the row "閉じていない変更がこの PR に結ばれ
// ている" down).
func (s *Sync) decideLink(tx ReadTx, m review.RepoMeta, number int, head, base string) (linkDecision, error) {
	linked, err := tx.LiveChangesOfPR(number)
	if err != nil {
		return linkDecision{}, err
	}
	if len(linked) > 0 {
		if c := linked[0]; len(linked) == 1 && c.HeadBranch == head && s.linkOK(c, m) {
			return linkDecision{plan: linkDone, change: c}, nil
		}
		return linkDecision{}, ErrLinkedElswhere
	}
	cur, hasHead, err := tx.LiveChangeByHead(head)
	if err != nil {
		return linkDecision{}, err
	}
	proposed, err := tx.LiveLinkProposalsOfPR(number)
	if err != nil {
		return linkDecision{}, err
	}
	for _, p := range proposed {
		if !hasHead || p.ChangeID != cur.ID {
			return linkDecision{}, review.ErrLinkProposedElsewhere
		}
	}
	if !hasHead {
		return linkDecision{plan: linkCreate}, nil
	}
	if cur.State != review.StateOpen || cur.PRNumber != 0 {
		return linkDecision{}, review.ErrLinkHeadLinked
	}
	if cur.BaseBranch != base {
		return linkDecision{}, review.LinkBaseDiffers(cur.BaseBranch, base)
	}
	// The head's change may have a live proposal of another pull request.
	if p, ok, err := tx.LinkProposal(cur.ID); err != nil {
		return linkDecision{}, err
	} else if ok && p.Live(cur) && p.Number != number {
		return linkDecision{}, review.ErrLinkProposedElsewhere
	} else if ok && p.Approved() {
		// An approved proposal is the record of a link (the approval links the change in
		// the same transaction): on an open change it was not written by yugao's approval.
		// It is never replaced (the store refuses), and said in words, not the store's.
		return linkDecision{}, review.ErrLinkHeadLinked
	}
	return linkDecision{plan: linkAttach, change: cur}, nil
}
