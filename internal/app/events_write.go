package app

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// The events written for the tools outside (#197, openspec/changes/archive/2026-12-17-external-tools design.md
// 2.1): each in the transaction of the move it tells. Only kinds and counts, never a text.

// addEvent writes e of change id at now, by writer by's kind (user or agent). A writer of
// neither kind writes none (no move of the table's has one).
func addEvent(tx Tx, by actor.Actor, now time.Time, id review.ChangeID, e review.Event) error {
	k, ok := review.EventByOf(by)
	if !ok {
		return nil
	}
	e.By, e.At, e.ChangeID = k, now, id
	return tx.AddEvent(e)
}

// approvalQueued writes that a confirmation screen of kind a waits on change id.
func approvalQueued(tx Tx, by actor.Actor, now time.Time, id review.ChangeID, a review.EventApproval) error {
	return addEvent(tx, by, now, id, review.Event{Kind: review.EventApprovalQueued, Approval: a})
}

// approvalRejected writes that the user threw away what waited on approval of kind a: by
// the user only (an agent taking its own proposal away writes none).
func approvalRejected(tx Tx, by actor.Actor, now time.Time, id review.ChangeID, a review.EventApproval) error {
	if !by.IsUser() {
		return nil
	}
	return addEvent(tx, by, now, id, review.Event{Kind: review.EventApprovalRejected, Approval: a})
}

// sendEvent writes, in the transaction that recorded operation cur in its new state, what
// that made of its approval (by the user who approved it): approval_sent when its last
// operation is done (all of the approval's are), approval_failed when it failed or was held
// and none other of the approval was already (once a move: sent again and failing again is
// another).
func sendEvent(tx Tx, now time.Time, cur outbox.Op) error {
	if cur.State != outbox.Done && cur.State != outbox.Failed && cur.State != outbox.Held {
		return nil
	}
	id, err := review.ParseChangeID(cur.ChangeID)
	if err != nil {
		return nil // no change's operation: nothing to tell of
	}
	ops, err := tx.OpsOfApproval(cur.ApprovalID)
	if err != nil {
		return err
	}
	e := review.Event{Approval: eventApproval(cur.ApprovalKind), By: review.EventByUser, At: now, ChangeID: id}
	switch cur.State {
	case outbox.Done:
		for _, o := range ops {
			if o.ID != cur.ID && o.State != outbox.Done {
				return nil
			}
		}
		e.Kind, e.Count = review.EventApprovalSent, min(max(len(ops), 1), review.MaxEventCount)
	default:
		for _, o := range ops {
			if o.ID != cur.ID && (o.State == outbox.Failed || o.State == outbox.Held) {
				return nil
			}
		}
		e.Kind, e.Reason = review.EventApprovalFailed, review.EventFailed
		if cur.State == outbox.Held {
			e.Reason = review.EventHeld
		}
	}
	return tx.AddEvent(e)
}

// eventApproval is the event's name of approval kind k ("" is publish_pr, the first
// stage's rows).
func eventApproval(k outbox.ApprovalKind) review.EventApproval {
	if k == "" {
		return review.EventPublishPR
	}
	return review.EventApproval(k)
}

// turnApproval is the approval the user is asked for on change c when the turn comes to
// the user: the review of another person's pull request, the publishing, or the response.
func turnApproval(c review.Change) review.EventApproval {
	switch {
	case c.IsTheirs():
		return review.EventReviewPR
	case c.State == review.StateOpen:
		return review.EventPublishPR
	}
	return review.EventRespondPR
}
