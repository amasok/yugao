package app

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// An agent's withdrawing of a line draft it wrote at an earlier head, and the user's putting
// it back (#316, openspec/changes/archive/2026-12-24-withdraw-proposals design.md 2・4 章, ADR 0121). Neither
// sends anything, moves the turn or writes an event.

// WithdrawInput is what is withdrawn: the thread of the draft, the agent's reason, and the
// review request the agent took and works on.
type WithdrawInput struct {
	Thread  string
	Reason  string
	Request string
}

// WithdrawDraft takes back by's own line draft, waiting for the user, on another person's
// pull request (design.md 2 章): every condition is checked and the draft moved to the
// withdrawn ones in one transaction, or nothing changes. The thread, its plan, its talk and
// the turn stay as they are. Of a draft the user accepted, nothing goes: withdrawing it is
// only suggested to the user (suggested; openspec/changes/archive/2026-12-24-withdraw-accepted
// design.md 2 章), as the draft read in the transaction decides.
func (r *Review) WithdrawDraft(ctx context.Context, by actor.Actor, in WithdrawInput) (suggested bool, err error) {
	if err := actor.Check(by, actor.OpWithdrawDraft); err != nil {
		return false, err
	}
	if err := review.ValidateWithdrawReason(in.Reason); err != nil {
		return false, inputErr("reason", err)
	}
	err = r.store.Update(ctx, func(tx Tx) error {
		th, c, err := loadThread(tx, in.Thread)
		if err != nil {
			return err
		}
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return err
		}
		talk, err := threadTalk(tx, th, c)
		if err != nil {
			return err
		}
		if !draftReachable(th, c, cms, talk, by) {
			return inputErr("thread", ErrThreadNotFound)
		}
		if err := checkLocal(tx, c); err != nil {
			return err
		}
		if err := c.CheckOp(actor.OpWithdrawDraft); err != nil {
			return err
		}
		if !th.IsLineDraftThread(c) {
			return inputErr("thread", review.ErrWithdrawNotLine)
		}
		if in.Request == "" {
			return inputErr("request", review.ErrWithdrawNoRequest)
		}
		if !review.ValidID(review.PrefixRequest, in.Request) {
			return inputErr("request", review.ErrNoRequest)
		}
		req, err := requestOf(tx, in.Request)
		if err != nil {
			return err
		}
		w, err := withdrawalOf(tx, th, c, req, by)
		if err != nil {
			return err
		}
		check := review.CheckWithdrawable
		if suggested = w.Suggests(); suggested {
			check = review.CheckSuggestable
		}
		if err := check(w); err != nil {
			if req.CheckLink(by, c.ID) != nil || errors.Is(err, review.ErrWithdrawNotReview) {
				return inputErr("request", err)
			}
			return inputErr("thread", err)
		}
		if suggested {
			if err := tx.PutSuggestion(review.NewSuggestion(w, in.Reason, r.now())); err != nil {
				return err
			}
			return r.touchRequest(tx, by, req.ID, c.ID)
		}
		if err := tx.KeepVersion(review.ReplyVersionOf(*w.Reply)); err != nil {
			return err
		}
		ops, err := tx.OpsOfChange(c.ID)
		if err != nil {
			return err
		}
		// The agent's clock may be behind the user's: withdrawn after an approval, it is
		// never written as before it, or it would not be told.
		at := r.now()
		if approved := reviewApprovedAt(ops); at.Before(approved) {
			at = approved
		}
		if err := tx.PutWithdrawn(review.NewWithdrawn(w, in.Reason, at)); err != nil {
			return err
		}
		if err := tx.DeleteReply(w.Reply.ID); err != nil {
			return err
		}
		return r.touchRequest(tx, by, req.ID, c.ID)
	})
	return suggested && err == nil, err
}

// withdrawalOf reads what review.CheckWithdrawable and CheckSuggestable decide on for the
// draft of thread th of change c (none: Reply nil), withdrawn by by in request req.
func withdrawalOf(tx ReadTx, th review.Thread, c review.Change, req review.Request, by actor.Actor) (review.Withdrawal, error) {
	w := review.Withdrawal{Thread: th, Change: c, Request: req, By: by}
	cur, ok, err := tx.LiveReply(th.ID)
	if err != nil || !ok {
		return w, err
	}
	w.Reply = &cur
	if w.InFlight, err = replyInFlight(tx, cur); err != nil {
		return w, err
	}
	if w.ReplyRequest, err = tx.ReplyRequest(cur.ID); err != nil {
		return w, err
	}
	if w.HasWithdrawn, err = tx.HasWithdrawnRow(cur.ID); err != nil {
		return w, err
	}
	if w.Suggested, w.Kept, err = tx.HasSuggestionRow(cur.ID); err != nil {
		return w, err
	}
	was, _, err := tx.Withdrawn(cur.ID)
	w.Restored = was.Restored()
	return w, err
}

// RestoreDraft puts the draft replyID an agent withdrew back as it was (design.md 4 章): a
// proposal waiting, not taken, and never withdrawn again. The TUI's user only.
func (r *Review) RestoreDraft(ctx context.Context, by actor.Actor, replyID string) (review.GHReply, error) {
	if err := actor.Check(by, actor.OpRestoreDraft); err != nil {
		return review.GHReply{}, err
	}
	if !review.ValidID(review.PrefixReply, replyID) {
		return review.GHReply{}, review.ErrNoWithdrawn
	}
	var out review.GHReply
	err := r.store.Update(ctx, func(tx Tx) error {
		w, ok, err := tx.Withdrawn(replyID)
		if err != nil {
			return err
		}
		if !ok {
			return review.ErrNoWithdrawn
		}
		th, c, err := loadThread(tx, string(w.ThreadID))
		if err != nil {
			return err
		}
		if err := checkLocal(tx, c); err != nil {
			return err
		}
		if err := c.CheckOp(actor.OpRestoreDraft); err != nil {
			return err
		}
		_, has, err := tx.LiveReply(th.ID)
		if err != nil {
			return err
		}
		if err := w.CheckRestorable(th, c, has); err != nil {
			return err
		}
		if err := checkLineDrafts(tx, c); err != nil {
			return err
		}
		if err := tx.PutBackReply(w); err != nil {
			return err
		}
		out = w.Reply()
		return tx.MarkRestored(w.ReplyID, r.now())
	})
	return out, err
}

// seenReply is liveReply for the user's choice on the proposal of version seen of thread th:
// with no draft there, review.ErrDraftWithdrawn when the agent withdrew that very one and it
// was not put back (design.md 6 章), else review.ErrNoReply.
func seenReply(tx ReadTx, th review.Thread, seen int) (review.GHReply, bool, error) {
	cur, busy, err := liveReply(tx, th)
	if !errors.Is(err, review.ErrNoReply) {
		return cur, busy, err
	}
	ws, werr := tx.WithdrawnMarks(th.ChangeID)
	if werr != nil {
		return cur, false, werr
	}
	for _, w := range ws {
		if w.ThreadID == th.ID && w.Version == seen && !w.Restored() && !w.ByUser {
			return cur, false, review.ErrDraftWithdrawn
		}
	}
	return cur, busy, err
}

// hasWithdrawn reports whether thread th has a withdrawn draft not put back: it is kept
// while it has.
func hasWithdrawn(tx ReadTx, th review.Thread) (bool, error) {
	ws, err := tx.WithdrawnMarks(th.ChangeID)
	for _, w := range ws {
		if w.ThreadID == th.ID && !w.Restored() {
			return true, err
		}
	}
	return false, err
}

// withdrawnTold are the ids of the drafts of change c, another person's pull request, an
// agent withdrew since the user last approved sending its review (ops: the change's
// operations) and the user did not put back: what the overview and the screen to send tell
// the number of (design.md 5 章). A push of the author's does not move it. Those the user
// withdrew, as the agent suggested, are not told: the user knows.
func withdrawnTold(tx ReadTx, c review.Change, ops []outbox.Op) ([]string, error) {
	if !c.IsTheirs() {
		return nil, nil
	}
	ws, err := tx.WithdrawnMarks(c.ID)
	if err != nil {
		return nil, err
	}
	approved := reviewApprovedAt(ops)
	var out []string
	for _, w := range ws {
		if w.ToldAfter(approved) && !w.ByUser {
			out = append(out, w.ReplyID)
		}
	}
	return out, nil
}

// reviewApprovedAt is when the user last approved sending a review among ops (zero: never).
func reviewApprovedAt(ops []outbox.Op) time.Time {
	var at time.Time
	for _, o := range ops {
		if o.ApprovalKind == outbox.ApprovalReview && o.ApprovedAt.After(at) {
			at = o.ApprovedAt
		}
	}
	return at
}

// WithdrawnDrafts are the drafts of the change an agent withdrew and the user did not put
// back, the newest first, at most review.MaxWithdrawnListed, with how many there are: the
// TUI's only. No reading of an agent's has their texts or reasons.
func (q *Query) WithdrawnDrafts(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.WithdrawnDrafts, error) {
	if err := actor.Check(viewer, actor.OpRestoreDraft); err != nil {
		return readmodel.WithdrawnDrafts{}, err
	}
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.WithdrawnDrafts{}, err
	}
	var out readmodel.WithdrawnDrafts
	err = q.store.View(ctx, func(tx ReadTx) error {
		ws, total, err := tx.WithdrawnOfChange(id, review.MaxWithdrawnListed)
		out = readmodel.FromWithdrawn(ws, total)
		return err
	})
	return out, err
}

// oldDrafts are the drafts viewer may withdraw in the request req it took of change c, by
// the conditions of WithdrawDraft (design.md 7.3), and those accepted whose withdrawing it
// may suggest: only told, checked again then.
func oldDrafts(tx ReadTx, viewer actor.Actor, c review.Change, req review.Request) ([]readmodel.OldDraft, error) {
	if !viewer.Can(actor.OpWithdrawDraft) || req.Kind != review.RequestReview || c.CheckOp(actor.OpWithdrawDraft) != nil ||
		req.CheckLink(viewer, c.ID) != nil || checkLocal(tx, c) != nil {
		return nil, nil
	}
	rps, err := tx.RepliesOfChange(c.ID)
	if err != nil {
		return nil, err
	}
	var out []readmodel.OldDraft
	for _, r := range rps {
		if r.State != review.ReplyDraft || r.WrittenBy != viewer || !r.OfOldHead(c) {
			continue
		}
		th, err := tx.Thread(r.ThreadID)
		if err != nil {
			return nil, err
		}
		w, err := withdrawalOf(tx, th, c, req, viewer)
		if err != nil {
			return nil, err
		}
		old := readmodel.OldDraftOf(th)
		check := review.CheckWithdrawable
		if old.Accepted = w.Suggests(); old.Accepted {
			check = review.CheckSuggestable
		}
		if check(w) != nil {
			continue
		}
		if out = append(out, old); len(out) == review.MaxLineDrafts {
			break
		}
	}
	return out, nil
}
