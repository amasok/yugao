package app

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The threads' plans (openspec/changes/archive/2026-12-22-review-layout design-thread.md 4 章): how a thread is
// to be fixed, never sent to GitHub. An agent puts or rewrites one with draft_reply's plan
// (DraftReplyFor), on any thread it reaches, a local one too; only the user accepts, edits
// and so accepts, or throws one away, and only as the version read (review.ErrProposalMoved
// when the agent rewrote it since). Accepting records the plan in the conversation
// (accepted, edited), which wakes an agent waiting on list_messages (userSpoke).

// planThread loads the thread ref names for by's plan: an agent reaches only a thread it
// may draft on (draftReachable: a local thread it reaches too; another is not found to
// it). A question only thread takes none, whoever writes. The change's round trip must go on
// (checkLocal).
func planThread(tx ReadTx, by actor.Actor, ref string) (review.Thread, review.Change, error) {
	th, c, err := loadThread(tx, ref)
	if err != nil {
		return th, c, err
	}
	if by != actor.UserTUI {
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return th, c, err
		}
		talk, err := threadTalk(tx, th, c)
		if err != nil {
			return th, c, err
		}
		if !draftReachable(th, c, cms, talk, by) {
			return th, c, inputErr("thread", ErrThreadNotFound)
		}
	}
	if th.Question {
		return th, c, inputErr("thread", review.ErrQuestionThread)
	}
	return th, c, checkLocal(tx, c)
}

// writePlanTx writes plan as by's plan of the thread threadRef names in tx (review.WritePlan):
// a rewrite keeps the text before as a version. With request (taken by by), the plan is tied
// to it; an agent's rewrite with no request answers none.
func (r *Review) writePlanTx(tx Tx, by actor.Actor, threadRef, plan, request string) error {
	th, c, err := planThread(tx, by, threadRef)
	if err != nil {
		return err
	}
	cur, ok, err := tx.Plan(th.ID)
	if err != nil {
		return err
	}
	if th.About != nil {
		return inputErr("plan", review.ErrRewriteOnly)
	}
	var curp *review.ThreadPlan
	if ok {
		curp = &cur
	}
	next, err := nextPlan(tx, th.ID, cur.Version)
	if err != nil {
		return err
	}
	p, kept, err := review.WritePlan(th, curp, by, plan, next, r.now())
	if err != nil {
		return err
	}
	if request != "" {
		if err := r.touchRequest(tx, by, request, c.ID); err != nil {
			return err
		}
		p.RequestID = request
	} else if !by.IsUser() && (!ok || p != cur) {
		p.RequestID = ""
	}
	if kept != nil {
		if err := tx.KeepVersion(*kept); err != nil {
			return err
		}
	}
	switch {
	case !ok:
		return tx.InsertPlan(p)
	case p != cur:
		return tx.UpdatePlan(p)
	}
	return nil
}

// AcceptPlan accepts the plan of the thread threadRef names as it is, only as the user read
// it, of body seen and version seenVersion (the user's a; refused as AcceptSeen, #273):
// accepted now by by, its writer kept, and recorded in the conversation (accepted), with the
// event plan_accepted of that record. lane is the lane of the TUI it is accepted from (""
// none), put on the change when it has none (#263).
func (r *Review) AcceptPlan(ctx context.Context, by actor.Actor, lane review.Lane, threadRef, seen string, seenVersion int) (review.ThreadPlan, error) {
	if err := actor.Check(by, actor.OpAcceptPlan); err != nil {
		return review.ThreadPlan{}, err
	}
	if err := checkUserLane(by, lane); err != nil {
		return review.ThreadPlan{}, err
	}
	return r.decidePlan(ctx, by, threadRef, func(tx Tx, th review.Thread, p *review.ThreadPlan, now time.Time) error {
		if err := p.AcceptPlan(by, seen, seenVersion, now); err != nil {
			return err
		}
		msgID, err := r.keepPlan(tx, *p, th, review.MessageAccepted, now)
		if err != nil {
			return err
		}
		if err := tx.UpdatePlan(*p); err != nil {
			return err
		}
		return planAccepted(tx, by, lane, now, th.ChangeID, msgID)
	})
}

// EditPlan writes body over the plan of the thread threadRef names, of version seen as the
// user read it, and so accepts it (the user's e): the writer becomes by, the version stays,
// and the plan's text before is recorded in the conversation (edited), with the event
// plan_accepted of that record. lane is as AcceptPlan's.
func (r *Review) EditPlan(ctx context.Context, by actor.Actor, lane review.Lane, threadRef string, seen int, body string) (review.ThreadPlan, error) {
	if err := actor.Check(by, actor.OpAcceptPlan); err != nil {
		return review.ThreadPlan{}, err
	}
	if err := checkUserLane(by, lane); err != nil {
		return review.ThreadPlan{}, err
	}
	if err := review.ValidatePlanBody(body); err != nil {
		return review.ThreadPlan{}, inputErr("body", err)
	}
	return r.decidePlan(ctx, by, threadRef, func(tx Tx, th review.Thread, p *review.ThreadPlan, now time.Time) error {
		before := *p
		if err := p.EditPlan(by, seen, body, now); err != nil {
			return err
		}
		msgID, err := r.keepPlan(tx, before, th, review.MessageEdited, now)
		if err != nil {
			return err
		}
		if err := tx.UpdatePlan(*p); err != nil {
			return err
		}
		return planAccepted(tx, by, lane, now, th.ChangeID, msgID)
	})
}

// DiscardPlan throws the plan of the thread threadRef names away, of version seen as the
// user read it (the user's x): its text goes to the conversation (discarded) and to the
// versions kept, and the plan is removed, so that the next one goes on from its version. Only
// a plan waiting: one accepted since the user read it is refused (review.ErrPlanDecided).
func (r *Review) DiscardPlan(ctx context.Context, by actor.Actor, threadRef string, seen int) error {
	return r.discardPlan(ctx, by, threadRef, seen, false)
}

// DiscardAcceptedPlan is DiscardPlan of a plan the user read as accepted and said yes to
// throwing away.
func (r *Review) DiscardAcceptedPlan(ctx context.Context, by actor.Actor, threadRef string, seen int) error {
	return r.discardPlan(ctx, by, threadRef, seen, true)
}

func (r *Review) discardPlan(ctx context.Context, by actor.Actor, threadRef string, seen int, accepted bool) error {
	if err := actor.Check(by, actor.OpDiscardPlan); err != nil {
		return err
	}
	_, err := r.decidePlan(ctx, by, threadRef, func(tx Tx, th review.Thread, p *review.ThreadPlan, now time.Time) error {
		v, err := p.DiscardPlan(seen, accepted)
		if err != nil {
			return err
		}
		if _, err := r.keepPlan(tx, *p, th, review.MessageDiscarded, now); err != nil {
			return err
		}
		if err := tx.KeepVersion(v); err != nil {
			return err
		}
		return tx.DeletePlan(th.ID)
	})
	return err
}

// decidePlan runs the user's decision do on the plan of the thread threadRef names, in one
// transaction (review.ErrNoPlan when it has none).
func (r *Review) decidePlan(ctx context.Context, by actor.Actor, threadRef string, do func(Tx, review.Thread, *review.ThreadPlan, time.Time) error) (review.ThreadPlan, error) {
	var out review.ThreadPlan
	err := r.store.Update(ctx, func(tx Tx) error {
		th, _, err := planThread(tx, by, threadRef)
		if err != nil {
			return err
		}
		p, ok, err := tx.Plan(th.ID)
		if err != nil {
			return err
		}
		if !ok {
			return review.ErrNoPlan
		}
		if err := do(tx, th, &p, r.now()); err != nil {
			return err
		}
		out = p
		return nil
	})
	return out, err
}

// ProposalVersions are the versions kept of the proposals of the thread threadRef names
// (its reply proposal's, then its plan's, each the oldest first), for the user's thread
// screen (design-thread.md 3 章: the versions' texts are the user's only; an agent is told
// their numbers alone). An agent asking is refused as the thread not found.
func (q *Query) ProposalVersions(ctx context.Context, viewer actor.Actor, threadRef string) ([]readmodel.ProposalVersion, error) {
	if !viewer.IsUser() {
		return nil, inputErr("thread", ErrThreadNotFound)
	}
	var out []readmodel.ProposalVersion
	err := q.store.View(ctx, func(tx ReadTx) error {
		th, _, err := loadThread(tx, threadRef)
		if err != nil {
			return err
		}
		for _, k := range []review.ProposalKind{review.ProposalReply, review.ProposalPlan} {
			vs, err := tx.ProposalVersions(th.ID, k)
			if err != nil {
				return err
			}
			for _, v := range vs {
				out = append(out, readmodel.ProposalVersionOf(v))
			}
		}
		return nil
	})
	return out, err
}

// keepPlan records plan p of thread th in the conversation as kind, by its writer and with
// its text and version, tied to the request it answers, and returns the record's id.
func (r *Review) keepPlan(tx Tx, p review.ThreadPlan, th review.Thread, kind review.MessageKind, now time.Time) (string, error) {
	id, err := r.newID(review.PrefixMessage)
	if err != nil {
		return "", err
	}
	// The thread's change, not the row's: a row written over by hand cannot put the record
	// in another change's conversation.
	m, err := review.NewMessage(id, th.ChangeID, p.WrittenBy, kind, p.Body, now)
	if err != nil {
		return "", err
	}
	m.ThreadID, m.RequestID = th.ID, p.RequestID
	if th.Anchor != nil {
		m.Path, m.Line = th.Anchor.Path, th.Anchor.Line
	}
	m.ProposalKind, m.ProposalVersion = review.ProposalPlan, p.Version
	return id, tx.InsertMessage(m)
}
