package app

import (
	"context"
	"errors"
	"slices"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The agents' suggestions to withdraw drafts the user accepted (#318, openspec/changes/
// archive/2026-12-24-withdraw-accepted design.md 3〜5 章, ADR 0122): what stands of them, and
// the user's answers. Suggesting is WithdrawDraft's (withdraw.go).

// ErrRetrySuggested is why operations that failed are not sent again: withdrawing a draft
// of theirs is suggested, and the user has not answered.
var ErrRetrySuggested = i18n.Errorf(tRetrySuggested)

// standingSuggestion is the suggestion that stands on draft r of thread th of change c (nil:
// none), by the one rule of review.SuggestionStands. Every reading of a suggestion that is
// shown, counted, answered or compared goes through it.
func standingSuggestion(tx ReadTx, c review.Change, th review.Thread, r review.GHReply) (*review.WithdrawSuggestion, error) {
	if !c.IsTheirs() || !r.WrittenBy.IsAgent() || r.IsProposal() {
		return nil, nil
	}
	s, ok, err := tx.Suggestion(r.ID)
	if err != nil || !ok {
		return nil, err
	}
	gone, err := tx.HasWithdrawnRow(r.ID)
	if err != nil || !review.SuggestionStands(s, r, th, c, gone) {
		return nil, err
	}
	return &s, nil
}

// suggestionOfReply is standingSuggestion of the draft replyID with what it is of (nil: no
// such draft of c, or none stands).
func suggestionOfReply(tx ReadTx, c review.Change, replyID string) (*review.WithdrawSuggestion, review.GHReply, error) {
	r, ok, err := tx.Reply(replyID)
	if err != nil || !ok || r.ChangeID != c.ID {
		return nil, r, err
	}
	th, err := tx.Thread(r.ThreadID)
	if errors.Is(err, review.ErrNotFound) {
		return nil, r, nil // (written from outside)
	}
	if err != nil {
		return nil, r, err
	}
	s, err := standingSuggestion(tx, c, th, r)
	return s, r, err
}

// suggestedDraft is a draft with the suggestion that stands on it.
type suggestedDraft struct {
	review.WithdrawSuggestion
	reply review.GHReply
}

// standingSuggestions are those of change c's drafts, the newest first: read by the drafts
// there are, never by the rows of the suggestions.
func standingSuggestions(tx ReadTx, c review.Change) ([]suggestedDraft, error) {
	if !c.IsTheirs() {
		return nil, nil
	}
	rps, err := tx.RepliesOfChange(c.ID)
	if err != nil {
		return nil, err
	}
	var out []suggestedDraft
	for _, r := range rps {
		if r.State != review.ReplyDraft || !r.WrittenBy.IsAgent() || r.IsProposal() {
			continue
		}
		s, r, err := suggestionOfReply(tx, c, r.ID)
		if err != nil {
			return nil, err
		}
		if s != nil {
			out = append(out, suggestedDraft{WithdrawSuggestion: *s, reply: r})
		}
	}
	slices.SortStableFunc(out, func(a, b suggestedDraft) int { return b.At.Compare(a.At) })
	return out, nil
}

// suggestedToSend is how many of the drafts live (loadDrafts, with their marks) not set aside
// as memos have a suggestion that stands: what the overview and the screen to send tell the
// number of.
func suggestedToSend(live map[review.ThreadID]*review.GHReply, marks map[review.ThreadID]draftMarks) int {
	n := 0
	for id, r := range live {
		if marks[id].suggestion != nil && !r.Memo {
			n++
		}
	}
	return n
}

// TakeSuggestions withdraws the drafts of the change as the agents suggested (design.md 4
// 章): seen are the suggestions as the user's screen showed them, all of them or one. All
// still stand as shown and none is being sent, or nothing changes. The drafts' texts and the
// reasons stay, and RestoreDraft puts one back among the proposals waiting.
func (r *Review) TakeSuggestions(ctx context.Context, by actor.Actor, changeRef string, seen []review.SuggestionSeen) error {
	if err := actor.Check(by, actor.OpDecideWithdraw); err != nil {
		return err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return err
	}
	if len(seen) == 0 {
		return review.ErrSuggestionMoved
	}
	return r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := checkDecide(tx, c); err != nil {
			return err
		}
		now := r.now()
		for _, was := range seen {
			s, reply, err := suggestionOfReply(tx, c, was.ReplyID)
			if err != nil {
				return err
			}
			if s == nil || !s.Same(was) {
				return review.ErrSuggestionMoved
			}
			if busy, err := replyInFlight(tx, reply); err != nil {
				return err
			} else if busy {
				return review.ErrReplySending
			}
			req, err := tx.ReplyRequest(reply.ID)
			if err != nil {
				return err
			}
			if err := tx.KeepVersion(review.ReplyVersionOf(reply)); err != nil {
				return err
			}
			if err := tx.PutWithdrawn(s.Withdrawn(reply, req, now)); err != nil {
				return err
			}
			if err := tx.DeleteReply(reply.ID); err != nil {
				return err
			}
			if err := tx.DecideSuggestion(reply.ID, review.SuggestionTaken, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// KeepSuggested keeps the draft the suggestion seen is of (design.md 4 章): only the answer
// is written, so it is taken while the draft is being sent too, and no agent suggests
// withdrawing that draft again.
func (r *Review) KeepSuggested(ctx context.Context, by actor.Actor, seen review.SuggestionSeen) error {
	if err := actor.Check(by, actor.OpDecideWithdraw); err != nil {
		return err
	}
	return r.store.Update(ctx, func(tx Tx) error {
		reply, ok, err := tx.Reply(seen.ReplyID)
		if err != nil {
			return err
		}
		if !ok {
			return review.ErrSuggestionMoved
		}
		c, err := tx.Change(reply.ChangeID)
		if err != nil {
			return err
		}
		if err := checkDecide(tx, c); err != nil {
			return err
		}
		s, _, err := suggestionOfReply(tx, c, reply.ID)
		if err != nil {
			return err
		}
		if s == nil || !s.Same(seen) {
			return review.ErrSuggestionMoved
		}
		return tx.DecideSuggestion(reply.ID, review.SuggestionKept, r.now())
	})
}

// checkDecide is nil when the user may answer suggestions on change c.
func checkDecide(tx ReadTx, c review.Change) error {
	if err := checkLocal(tx, c); err != nil {
		return err
	}
	return c.CheckOp(actor.OpDecideWithdraw)
}

// WithdrawSuggestions are the suggestions that stand on the change's drafts, the newest
// first: the TUI's only. No reading of an agent's has their reasons.
func (q *Query) WithdrawSuggestions(ctx context.Context, viewer actor.Actor, changeRef string) ([]readmodel.WithdrawSuggestion, error) {
	if err := actor.Check(viewer, actor.OpDecideWithdraw); err != nil {
		return nil, err
	}
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return nil, err
	}
	var out []readmodel.WithdrawSuggestion
	err = q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		ss, err := standingSuggestions(tx, c)
		for _, s := range ss {
			out = append(out, readmodel.FromSuggestion(s.WithdrawSuggestion, s.reply, c))
		}
		return err
	})
	return out, err
}

// checkSuggestionsShown is nil when every suggestion that stands on the drafts of the line
// comments items (kept in, left out and those that cannot go) is one the screen showed as it
// is, else ErrChanged (design.md 5 章): the user approves nothing whose suggestion they did
// not see. One shown that stands no more (kept on another screen) is no matter.
func checkSuggestionsShown(tx ReadTx, c review.Change, items []readmodel.ReviewItem) error {
	for _, it := range items {
		s, _, err := suggestionOfReply(tx, c, it.ReplyID)
		if err != nil {
			return err
		}
		if s != nil && (it.Suggested == nil || !s.Same(it.Suggested.Seen())) {
			return ErrChanged
		}
	}
	return nil
}

// checkRetrySuggested is ErrRetrySuggested when a suggestion stands on a draft that sending
// change c's failed operations again would send: theirs, and those of the operations of the
// same approvals not finished (design.md 5 章; Retry asks for no approval).
func checkRetrySuggested(tx ReadTx, c review.Change, s opsState) error {
	if !c.IsTheirs() {
		return nil
	}
	failed := map[string]bool{}
	for _, o := range s.stuck {
		if o.State == outbox.Failed {
			failed[o.ApprovalID] = true
		}
	}
	for _, o := range s.all {
		if !failed[o.ApprovalID] || o.State.Finished() {
			continue
		}
		for _, id := range o.Drafts() {
			if s, _, err := suggestionOfReply(tx, c, id); err != nil {
				return err
			} else if s != nil {
				return ErrRetrySuggested
			}
		}
	}
	return nil
}
