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

// checkLane refuses a lane not of its form as the argument "lane" ("" is no lane), before
// anything is read or written.
func checkLane(lane review.Lane) error {
	if lane != "" && !review.ValidLane(string(lane)) {
		return inputErr("lane", review.ErrBadLane)
	}
	return nil
}

// laneNow sets c's lane to what the store has now, after approvalQueued in tx.
func laneNow(tx Tx, c *review.Change) error {
	cur, err := tx.Change(c.ID)
	if err != nil {
		return err
	}
	c.Lane = cur.Lane
	return nil
}

// checkUserLane is checkLane of a lane only the user's screen may give (the TUI's): another
// writer's is refused.
func checkUserLane(by actor.Actor, lane review.Lane) error {
	if lane != "" && !by.IsUser() {
		return actor.ErrUserOnly
	}
	return checkLane(lane)
}

// fillLane puts lane on change id when the change has none: the lane of the TUI the user
// acted from never changes one an agent put (#242, #263). "" changes nothing.
func fillLane(tx Tx, id review.ChangeID, lane review.Lane) error {
	if lane == "" {
		return nil
	}
	c, err := tx.Change(id)
	if err != nil {
		return err
	}
	if c.Lane != "" {
		return nil
	}
	return tx.SetChangeLane(id, lane)
}

// userSaid writes that the user said m, and puts lane on m's change when it has none (#263):
// only for a word of the user's own (say). An agent's word, a request's and a proposal's
// record write none.
func userSaid(tx Tx, by actor.Actor, lane review.Lane, now time.Time, m review.Message) error {
	if !by.IsUser() || m.Kind != review.MessageSay {
		return nil
	}
	if err := fillLane(tx, m.ChangeID, lane); err != nil {
		return err
	}
	return addEvent(tx, by, now, m.ChangeID, review.Event{Kind: review.EventUserMessage, Message: m.ID})
}

// planAccepted writes that the user by accepted a plan of change id, msgID the record of it
// in the conversation (whose author is the plan's writer, not by), and puts lane on the
// change when it has none (#263).
func planAccepted(tx Tx, by actor.Actor, lane review.Lane, now time.Time, id review.ChangeID, msgID string) error {
	if err := fillLane(tx, id, lane); err != nil {
		return err
	}
	return addEvent(tx, by, now, id, review.Event{Kind: review.EventPlanAccepted, Message: msgID})
}

// approvalQueued writes that a confirmation screen of kind a waits on change id, and the
// call's lane on the change (#221, openspec/changes/archive/2026-12-19-approval-lane design.md 4.2): an agent's
// lane replaces the change's; the user's is put only when the change has none (an agent's
// lane is not changed by the user's screen). An empty lane changes nothing. The lane is
// not kept in the event's row: a line reads the change's lane as it is now (#250,
// store's EventChanges).
func approvalQueued(tx Tx, by actor.Actor, lane review.Lane, now time.Time, id review.ChangeID, a review.EventApproval) error {
	if lane != "" {
		if !review.ValidLane(string(lane)) {
			return review.ErrBadLane
		}
		put := fillLane
		if by.IsAgent() {
			put = Tx.SetChangeLane
		}
		if err := put(tx, id, lane); err != nil {
			return err
		}
	}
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
		if err := layersFailed(tx, cur, e); err != nil {
			return err
		}
	}
	return tx.AddEvent(e)
}

// layersFailed writes e, that cur failed, for the layers of a publish_stack under its own
// change that have no pull request yet: each is waited for by itself.
func layersFailed(tx Tx, cur outbox.Op, e review.Event) error {
	if cur.PublishStack == nil || !outbox.LayersMatch(cur) {
		return nil
	}
	for i, l := range cur.PublishStack.Layers {
		if i < cur.Result.Made || l.ChangeID == cur.ChangeID {
			continue
		}
		id, err := storedChange(l.ChangeID)
		if err != nil {
			return err
		}
		e.ChangeID = id
		if err := tx.AddEvent(e); err != nil {
			return err
		}
	}
	return nil
}

// eventApproval is the event's name of approval kind k.
func eventApproval(k outbox.ApprovalKind) review.EventApproval {
	if k == outbox.ApprovalPublishStack {
		return review.EventPublishPR // several at once: the same approval to who waits for it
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
