package app

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What an approval compares that no field of the screen shows: the rows of the store as
// they are in its transaction (openspec/changes/archive/2026-12-25-approval-flow design.md 2.3 (a)). The fields are
// screen_fields_test.go's.

// movedPR is a change that is no longer the one the screen was made of, whatever kind of
// screen it is.
func movedPR(agentTurn, closed error) []movedCase {
	return []movedCase{
		{"the link's signature", movedRows{unsigned: true}, ErrChanged},
		{"the agent's turn", movedRows{change: func(c *review.Change) { c.Turn = review.TurnAgent }}, agentTurn},
		{"a closed change", movedRows{change: func(c *review.Change) { c.State = review.StateClosed }}, closed},
	}
}

// movedThread is thread id of a screen's row, which is no longer the one to be answered.
func movedThread(row, id string, more ...movedCase) []movedCase {
	at := func(name string, move func(th *review.Thread)) movedCase {
		return movedCase{row + ": " + name, movedRows{thread: func(th *review.Thread) {
			if string(th.ID) == id {
				move(th)
			}
		}}, ErrChanged}
	}
	return append([]movedCase{
		at("another change's thread", func(th *review.Thread) { th.ChangeID = "chg_other" }),
		at("not a thread of GitHub", func(th *review.Thread) { th.Origin = review.OriginLocal }),
		at("a thread gone from GitHub", func(th *review.Thread) { th.GH.Gone = true }),
	}, more...)
}

// movedDraft is draft id of a screen's row, which is no longer the one shown.
func movedDraft(row, id string) []movedCase {
	at := func(name string, move func(r *review.GHReply)) movedCase {
		return movedCase{row + ": " + name, movedRows{reply: func(r *review.GHReply) {
			if r.ID == id {
				move(r)
			}
		}}, ErrChanged}
	}
	return []movedCase{
		{row + ": no draft", movedRows{noReply: id}, ErrChanged},
		at("a draft posted", func(r *review.GHReply) { r.State = review.ReplyPosted }),
		at("another thread's draft", func(r *review.GHReply) { r.ThreadID = "th_other" }),
		at("another change's draft", func(r *review.GHReply) { r.ChangeID = "chg_other" }),
		at("the draft written again", func(r *review.GHReply) { r.Body = "another" }),
	}
}

func movedCases(parts ...[]movedCase) []movedCase {
	var out []movedCase
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestScreenMovedPublish(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	pv := f.prepare(t)
	a := tryOn(f, f.publish, f.change, approver(approvePublish))
	a.refuses(t, pv, []movedCase{
		{"the agent's turn", movedRows{change: func(c *review.Change) { c.Turn = review.TurnAgent }}, ErrAgentTurnPublish},
		{"a closed change", movedRows{change: func(c *review.Change) { c.State = review.StateClosed }}, review.ErrChangeClosed},
		{"a published change", movedRows{change: func(c *review.Change) { c.State = review.StatePublished }}, review.ErrChangePublished},
		{"another person's change", movedRows{change: func(c *review.Change) { c.Role = review.RoleTheirs }}, nil},
	})
	// More of what the push runs than a screen shows is never approved, whatever it showed.
	f.git.runs = make([]outbox.PushRun, readmodel.MaxPushRuns+1)
	a.refusesNow(t, pv, ErrTooManyPushRuns)
}

func TestScreenMovedRespond(t *testing.T) {
	t.Parallel()
	f, pv := respondScreen(t)
	a := tryOn(f.pubFix, f.publish, f.change, approver((*Publish).ApproveRespond))
	a.refuses(t, pv, movedCases(movedPR(ErrAgentTurnRespond, review.ErrChangeClosed),
		movedThread("reply", pv.Replies[0].ThreadID),
		movedThread("comment", pv.Replies[1].ThreadID),
		movedThread("resolve", pv.Resolves[0].ThreadID),
		movedDraft("reply", pv.Replies[0].ReplyID),
		movedDraft("comment", pv.Replies[1].ReplyID)))
	f.git.runs = make([]outbox.PushRun, readmodel.MaxPushRuns+1)
	a.refusesNow(t, pv, ErrTooManyPushRuns)
}

func TestScreenMovedMerge(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	pv := f.prepareMerge(t)
	a := tryOn(f.pubFix, f.publish, f.change, approver((*Publish).ApproveMerge))
	a.refuses(t, pv, movedPR(nil, review.ErrChangeClosed))
}

func TestScreenMovedEdit(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), ptr("new body"))
	pv := f.prepareEdit(t)
	a := tryOn(f.pubFix, f.publish, f.change, approver((*Publish).ApproveEdit))
	edit := func(move func(e *review.PREdit)) movedRows { return movedRows{edit: move} }
	a.refuses(t, pv, []movedCase{
		{"the link's signature", movedRows{unsigned: true}, ErrChanged},
		{"a closed change", movedRows{change: func(c *review.Change) { c.State = review.StateClosed }}, nil},
		{"no rewrite", movedRows{noEdit: true}, ErrChanged},
		{"a title made on another", edit(func(e *review.PREdit) { e.SeenTitle = review.TextDigest("other") }), ErrChanged},
		{"a body made on another", edit(func(e *review.PREdit) { e.SeenBody = review.TextDigest("other") }), ErrChanged},
		{"another title", edit(func(e *review.PREdit) { e.Title = ptr("other") }), ErrChanged},
		{"another body", edit(func(e *review.PREdit) { e.Body = ptr("other") }), ErrChanged},
		{"another writer", edit(func(e *review.PREdit) { e.CreatedBy = pubUser }), ErrChanged},
	})
}

func TestScreenMovedReview(t *testing.T) {
	t.Parallel()
	w, pv := reviewScreen(t)
	a := tryOn(w.pubFix, w.publish, w.id, approver((*Publish).ApproveReview))
	line := pv.Lines[0]
	place := func(name string, move func(th *review.Thread)) movedCase {
		return movedCase{"line: " + name, movedRows{thread: func(th *review.Thread) {
			if string(th.ID) == line.ThreadID {
				move(th)
			}
		}}, ErrChanged}
	}
	a.refuses(t, pv, movedCases(movedPR(ErrAgentTurnRespond, review.ErrChangeClosed),
		[]movedCase{
			place("another change's thread", func(th *review.Thread) { th.ChangeID = "chg_other" }),
			place("resolved", func(th *review.Thread) { th.State = review.ThreadResolved }),
			place("a talk", func(th *review.Thread) { th.Question = true }),
			place("another line", func(th *review.Thread) {
				at := *th.Current
				at.Line = pv.Lines[1].Line
				at.StartLine = at.Line
				th.Current = &at
			}),
		},
		movedDraft("line", line.ReplyID),
		movedThread("body", pv.Body.ThreadID),
		movedDraft("body", pv.Body.ReplyID),
		movedThread("reply", pv.Replies[0].ThreadID),
		movedDraft("reply", pv.Replies[0].ReplyID),
		movedThread("resolve", pv.Resolves[0].ThreadID)))
	// The diff the lines are placed in was read of the change's base: another one since, in
	// the approval's transaction, is another diff.
	a.st.late = true
	a.refuses(t, pv, []movedCase{
		{"the base", movedRows{change: func(c *review.Change) { c.BaseOID = w.first }}, ErrChanged},
		{"the head", movedRows{change: func(c *review.Change) { c.HeadOID = w.first }}, ErrChanged},
	})
}

// A review's body answers the conversation, its replies and resolves the threads of lines:
// a thread of the other sort is not what the screen had.
func TestScreenMovedReviewSubject(t *testing.T) {
	t.Parallel()
	w, pv := reviewScreen(t)
	a := tryOn(w.pubFix, w.publish, w.id, approver((*Publish).ApproveReview))
	now := func(row, id string, subject review.GHSubject) movedCase {
		return movedCase{row, movedRows{thread: func(th *review.Thread) {
			if string(th.ID) == id {
				th.GH.Subject = subject
			}
		}}, ErrChanged}
	}
	a.refuses(t, pv, []movedCase{
		now("the body's on a line", pv.Body.ThreadID, review.SubjectLine),
		now("the reply's in the conversation", pv.Replies[0].ThreadID, review.SubjectConversation),
		now("the resolve's in the conversation", pv.Resolves[0].ThreadID, review.SubjectConversation),
	})
}
