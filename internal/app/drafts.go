package app

import (
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The drafts an approval of the screen to send leaves behind (openspec/changes/archive/2026-12-17-tui-redesign
// design-send.md 2.1): what the user kept in is in what to send (an agent's proposal so
// taken), what the user took out becomes a local memo, an agent's proposal left out stays a
// proposal. The screen's choices are its memory only (the TUI's and the browser's, ADR
// 0116) until the approval: they reach the store here, in the approval's transaction, the
// same for the TUI's ApproveRespond・ApproveReview and the browser's ApproveVerified
// (approvalCore.queue calls settle).

// drafter is an approval plan that settles the drafts its screen showed.
type drafter interface {
	settle(tx Tx) error
}

// settleDrafts writes what approving does to change's drafts (review.GHReply.Settle): picked
// has the drafts the screen showed and could put in, true for those it kept in. A draft not
// in picked (not shown, shown and not sendable, or put out by the way of sending) is left
// as it is.
func settleDrafts(tx Tx, change review.ChangeID, picked map[string]bool, now time.Time) error {
	if len(picked) == 0 {
		return nil
	}
	rps, err := tx.RepliesOfChange(change)
	if err != nil {
		return err
	}
	for _, r := range rps {
		in, shown := picked[r.ID]
		if !shown || r.State != review.ReplyDraft || r.ChangeID != change {
			continue
		}
		if r.Settle(in, now) {
			if err := tx.UpdateReply(r); err != nil {
				return err
			}
		}
	}
	return nil
}

// respondPicks are the drafts of screen pv the user could put in or out, and whether each
// is in. together (ApproveAll) also leaves out those the list set aside, not the user.
func respondPicks(pv readmodel.RespondPreview, together bool) map[string]bool {
	out := map[string]bool{}
	for _, r := range pv.Replies {
		if r.ReplyID == "" || !r.CanSend || pv.BlockedBody(r) || together && setAside(r.SendItem) {
			continue
		}
		out[r.ReplyID] = r.Selected
	}
	return out
}

// setAside reports whether it is out because the list of what to send left it out.
func setAside(it readmodel.SendItem) bool { return it.Aside && !it.Selected }

// reviewPicks are respondPicks for the screen to send a review.
func reviewPicks(pv readmodel.ReviewPreview, together bool) map[string]bool {
	out := map[string]bool{}
	add := func(it readmodel.ReviewItem, blocked bool) {
		if it.ReplyID == "" || !it.CanSend || blocked || (it.Capped && !it.Selected) || together && setAside(it.SendItem) {
			return // a line over the review's limit, not left out by the user, stays as it is
		}
		out[it.ReplyID] = it.Selected
	}
	if pv.Body != nil {
		add(*pv.Body, pv.BodyBlocked())
	}
	for _, it := range pv.Lines {
		add(it, pv.LinesBlocked())
	}
	for _, r := range pv.Replies {
		if r.ReplyID != "" && r.CanSend && !(together && setAside(r.SendItem)) {
			out[r.ReplyID] = r.Selected
		}
	}
	return out
}

func (pl *respondPlan) settle(tx Tx) error {
	return settleDrafts(tx, pl.id, respondPicks(pl.pv, pl.together), pl.now)
}

func (pl *reviewPlan) settle(tx Tx) error {
	return settleDrafts(tx, pl.id, reviewPicks(pl.pv, pl.together), pl.now)
}
