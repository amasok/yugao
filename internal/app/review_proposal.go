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
// (send_mode), either may be "" but not both, and why (reason). Body is the review's body
// it proposes (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 2 章): written as its draft on
// the conversation (a proposal, as draft_reply writes it); with a body, event and send_mode
// may both be "" (then the kind's proposal is left as it is). Request is the review request
// (taken by the writer) it answers: the body's draft is tied to it.
type ProposeReviewInput struct{ Event, SendMode, Reason, Body, Request string }

// ProposeReview puts by's proposal on the change, replacing the one it had: only what is
// given is in it. Any turn; refused on a closed change and on one's own pull request. With
// only a body, the proposal returned is none: only its ChangeID is set (ProposedBy is "").
// A lane (#221; "" for none) is put on the change.
func (r *Review) ProposeReview(ctx context.Context, by actor.Actor, lane review.Lane, changeRef string, in ProposeReviewInput) (review.ReviewProposal, error) {
	if err := actor.Check(by, actor.OpProposeReview); err != nil {
		return review.ReviewProposal{}, err
	}
	if err := checkLane(lane); err != nil {
		return review.ReviewProposal{}, err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return review.ReviewProposal{}, err
	}
	if in.Body != "" {
		// The body is a draft to GitHub, as draft_reply writes it: the same writers only.
		if err := actor.Check(by, actor.OpDraftReply); err != nil {
			return review.ReviewProposal{}, err
		}
		if err := review.ValidateReplyBody(in.Body); err != nil {
			return review.ReviewProposal{}, inputErr("body", err)
		}
	}
	var p review.ReviewProposal
	err = r.store.Update(ctx, func(tx Tx) error {
		c, err := r.proposableChange(tx, id)
		if err != nil {
			return err
		}
		if err := approvalQueued(tx, by, lane, r.now(), id, review.EventReviewPR); err != nil {
			return err
		}
		if in.Body == "" || in.Event != "" || in.SendMode != "" || in.Reason != "" {
			if p, err = review.NewReviewProposal(c, by, in.Event, in.SendMode, in.Reason, r.now()); err != nil {
				return proposalInputErr(err)
			}
			if err := tx.PutReviewProposal(p); err != nil {
				return err
			}
		}
		if in.Body == "" {
			if in.Request != "" {
				return r.touchRequest(tx, by, in.Request, id)
			}
			return nil
		}
		if p.ProposedBy == "" {
			p.ChangeID = id // none put: only the change it is of
		}
		th, err := conversationThread(tx, id)
		if err != nil {
			return err
		}
		if err := checkLocal(tx, c); err != nil {
			return err
		}
		rp, err := r.writeDraftTx(tx, by, th, c, in.Body)
		if err != nil {
			return err
		}
		if in.Request == "" {
			// A rewrite with no request answers none (as draftReply's).
			return tx.SetReplyRequest(rp.ID, "")
		}
		return r.tieToRequest(tx, by, in.Request, id, rp.ID)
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
	if err := r.store.Update(ctx, func(tx Tx) error { return discardReviewProposalTx(tx, id) }); err != nil {
		return "", err
	}
	return id, nil
}

// discardReviewProposalTx is DiscardReviewProposal's work on change id in tx (the writer
// checked by the caller): also the discard of a group (Groups.Discard).
func discardReviewProposalTx(tx Tx, id review.ChangeID) error {
	if _, err := proposableChange(tx, id); err != nil {
		return err
	}
	return tx.DeleteReviewProposal(id)
}

// proposableChange is change id when a review may be proposed on it: not closed, another
// person's pull request.
func (r *Review) proposableChange(tx Tx, id review.ChangeID) (review.Change, error) {
	return proposableChange(tx, id)
}

// proposableChange is Review.proposableChange.
func proposableChange(tx Tx, id review.ChangeID) (review.Change, error) {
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
