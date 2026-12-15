package app

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// An agent's proposal of the kind and the way of sending the review of another person's
// pull request (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 3.3): nothing
// is asked of GitHub and nothing is sent. The proposal is only the first choice of the
// confirmation screen (approvalLocal.localReview); the user picks and approves.

// ProposeReviewInput is what an agent proposes: the kind (event) and the way of sending
// (send_mode), either may be "" but not both, and why (reason).
type ProposeReviewInput struct{ Event, SendMode, Reason string }

// ProposeReview puts by's proposal on the change, replacing the one it had: only what is
// given is in it. Any turn; refused on a closed change and on one's own pull request.
func (r *Review) ProposeReview(ctx context.Context, by actor.Actor, changeRef string, in ProposeReviewInput) (review.ReviewProposal, error) {
	if err := actor.Check(by, actor.OpProposeReview); err != nil {
		return review.ReviewProposal{}, err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return review.ReviewProposal{}, err
	}
	var p review.ReviewProposal
	err = r.store.Update(ctx, func(tx Tx) error {
		c, err := r.proposableChange(tx, id)
		if err != nil {
			return err
		}
		if p, err = review.NewReviewProposal(c, by, in.Event, in.SendMode, in.Reason, r.now()); err != nil {
			return proposalInputErr(err)
		}
		return tx.PutReviewProposal(p)
	})
	if err != nil {
		return review.ReviewProposal{}, err
	}
	return p, nil
}

// DiscardReviewProposal takes the change's proposal away (nothing when it has none) and
// returns the change's id, so that the entry points need not read the change again after
// the proposal is gone (a failed read would show a done discard as failed).
func (r *Review) DiscardReviewProposal(ctx context.Context, by actor.Actor, changeRef string) (review.ChangeID, error) {
	if err := actor.Check(by, actor.OpProposeReview); err != nil {
		return "", err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return "", err
	}
	err = r.store.Update(ctx, func(tx Tx) error {
		if _, err := r.proposableChange(tx, id); err != nil {
			return err
		}
		return tx.DeleteReviewProposal(id)
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// proposableChange is change id when a review may be proposed on it: not closed, another
// person's pull request.
func (r *Review) proposableChange(tx Tx, id review.ChangeID) (review.Change, error) {
	c, err := tx.Change(id)
	if err != nil {
		return review.Change{}, err
	}
	if c.State == review.StateClosed {
		return review.Change{}, review.ErrChangeClosed
	}
	if err := c.CheckOp(actor.OpProposeReview); err != nil {
		return review.Change{}, err
	}
	return c, nil
}

// proposalInputErr names the field of a proposal's error for the entry points.
func proposalInputErr(err error) error {
	switch {
	case errors.Is(err, review.ErrProposalEvent), errors.Is(err, review.ErrProposalEmpty):
		return inputErr("event", err)
	case errors.Is(err, review.ErrProposalSendMode):
		return inputErr("send_mode", err)
	case errors.Is(err, review.ErrProposalReason):
		return inputErr("reason", err)
	}
	return err
}
