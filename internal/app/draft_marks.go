package app

import (
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// draftMarks are the marks on a thread's draft to GitHub that are in rows of their own (what
// its own row tells, a proposal, a memo, picked, is the draft's). They are the user's: what
// copies them chooses what an agent is told (mark), that suggestion is there and no more.
type draftMarks struct {
	suggestion *review.WithdrawSuggestion // the agent's that stands (standingSuggestion; nil: none)
	restored   bool                       // an agent withdrew it and the user put it back, of the version then
	withdrawn  bool                       // the thread has another an agent withdrew, not put back (there may be no draft now)
}

// loadDrafts are the drafts not sent among rps, the replies of change c, by thread, and the
// marks of its threads ths: the one place the marks are read. A question only thread has no
// draft (one there was written by an older yugao, see loadView).
func loadDrafts(tx ReadTx, c review.Change, ths []review.Thread, rps []review.GHReply) (map[review.ThreadID]*review.GHReply, map[review.ThreadID]draftMarks, error) {
	live := map[review.ThreadID]*review.GHReply{}
	for i := range rps {
		if rps[i].State == review.ReplyDraft {
			live[rps[i].ThreadID] = &rps[i]
		}
	}
	for _, th := range ths {
		if th.Question {
			delete(live, th.ID)
		}
	}
	if !c.IsTheirs() {
		return live, nil, nil
	}
	marks := map[review.ThreadID]draftMarks{}
	for _, th := range ths {
		if r := live[th.ID]; r != nil {
			s, err := standingSuggestion(tx, c, th, *r)
			if err != nil {
				return nil, nil, err
			}
			marks[th.ID] = draftMarks{suggestion: s}
		}
	}
	ws, err := tx.WithdrawnMarks(c.ID)
	if err != nil {
		return nil, nil, err
	}
	for _, w := range ws {
		m := marks[w.ThreadID]
		if !w.Restored() {
			m.withdrawn = true
		} else if r := live[w.ThreadID]; r != nil && r.ID == w.ReplyID && max(r.Version, 1) == w.Version {
			m.restored = true
		}
		marks[w.ThreadID] = m
	}
	return live, marks, nil
}

// mark puts m on thread out as viewer is shown it: an agent is told only that withdrawing
// its draft is suggested and not answered, never why, nor what was withdrawn or put back.
func (m draftMarks) mark(out *readmodel.Thread, viewer actor.Actor) {
	d := out.ReplyDraft
	if d != nil {
		d.WithdrawSuggested = m.suggestion != nil
	}
	if !viewer.IsUser() {
		return
	}
	out.Withdrawn = m.withdrawn
	if d != nil {
		d.Restored = m.restored
	}
}
