package app

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The rewrites of a pull request's title and body proposed on the threads about them (#253,
// openspec/changes/archive/2026-12-23-body-threads design.md 4 章). An agent puts one (DraftRewrite); only the
// user accepts it, as it is or edited, and only as it was shown and on the very texts it was
// made on. Accepting rewrites the texts, records it and resolves the thread in one
// transaction; after the pull request is opened it only makes the proposal of rewriting it
// (proposeEdit), which nothing sends before the user approves it.

var (
	tRewriteNoPlan  = i18n.New("plan (何をどう直したかの説明) が要ります", "plan (a note of what it changes) is needed")
	errRewriteNote  = i18n.Errorf(tRewriteNoPlan)
	tRewriteNoBase  = i18n.New("base (list_threads の thread で読んだ about.base) が要ります", "base (about.base as read with list_threads' thread) is needed")
	errRewriteBase  = i18n.Errorf(tRewriteNoBase)
	tRewriteStalePR = i18n.New("PR の題か本文が GitHub で変わっていて、今ある書き換えの案が古くなっています。ユーザーが E で直すか捨ててから、やり直してください",
		"the PR's title or body changed on GitHub since the proposal of rewriting it was made; the user edits or discards it with E first")
	// ErrRewriteStalePR is a rewrite put or accepted while the proposal of rewriting the pull
	// request is on an older copy of it.
	ErrRewriteStalePR = i18n.Errorf(tRewriteStalePR)
	tDescribeTalked   = i18n.New("題・本文に未解決のスレッドがあります。draft_reply (yugao thread draft-reply) の new_title・new_body・base で、そのスレッドに書き換え案を置いてください",
		"the title or body has an unresolved thread; put a rewrite on that thread with new_title, new_body and base of draft_reply (yugao thread draft-reply)")
	// ErrDescribeTalked is an agent rewriting the title or body around the talk about them.
	ErrDescribeTalked = i18n.Errorf(tDescribeTalked)
)

// RewriteInput is a rewrite an agent proposes (DraftRewrite). A nil text is left as it is.
type RewriteInput struct {
	Thread string
	// Plan tells what is changed and how.
	Plan              string
	NewTitle, NewBody *string
	// Base is the digest read with the texts it was made on (readmodel.ThreadAbout.Base).
	Base string
	// Request is the request it answers ("" for none), as DraftReplyFor's.
	Request string
}

// DraftRewrite puts in's rewrite as by's plan of the thread about the title or the body in
// names: it waits for the user, and a plan before it is kept as a version.
func (r *Review) DraftRewrite(ctx context.Context, by actor.Actor, in RewriteInput) error {
	if err := actor.Check(by, actor.OpDraftReply); err != nil {
		return err
	}
	if !by.IsAgent() {
		return actor.ErrAgentOnly
	}
	switch {
	case in.Plan == "":
		return inputErr("plan", errRewriteNote)
	case in.NewTitle == nil && in.NewBody == nil:
		return inputErr("new_body", review.ErrNoRewriteText)
	case in.Base == "":
		return inputErr("base", errRewriteBase)
	}
	if err := review.ValidatePlanBody(in.Plan); err != nil {
		return inputErr("plan", err)
	}
	if err := checkRewriteTexts(in.NewTitle, in.NewBody); err != nil {
		return err
	}
	return r.store.Update(ctx, func(tx Tx) error { return r.writeRewriteTx(tx, by, in) })
}

// checkRewriteTexts checks the texts given before anything is read, the size first.
func checkRewriteTexts(title, body *string) error {
	if _, _, err := review.CheckRewrite(title, nil, termsafe.Safe); err != nil {
		return inputErr("new_title", err)
	}
	if body != nil {
		// (of the text as it is written, with LF: design.md 4.2 の 4)
		if err := review.ValidateDescription(review.NormalizeNL(*body)); err != nil {
			return inputErr("new_body", err)
		}
	}
	if _, _, err := review.CheckRewrite(nil, body, termsafe.Safe); err != nil {
		return inputErr("new_body", err)
	}
	return nil
}

// writeRewriteTx is DraftRewrite's work in tx.
func (r *Review) writeRewriteTx(tx Tx, by actor.Actor, in RewriteInput) error {
	th, c, err := planThread(tx, by, in.Thread)
	if err != nil {
		return err
	}
	if th.About == nil {
		return inputErr("new_body", review.ErrRewriteElsewhere)
	}
	now, err := rewritable(tx, c)
	if err != nil {
		return err
	}
	cur, ok, err := tx.Plan(th.ID)
	if err != nil {
		return err
	}
	var curp *review.ThreadPlan
	if ok {
		curp = &cur
	}
	next, err := nextPlan(tx, th.ID, cur.Version)
	if err != nil {
		return err
	}
	rw := review.Rewrite{Title: in.NewTitle, Body: in.NewBody, Base: in.Base}
	p, kept, err := review.WriteRewrite(th, curp, by, in.Plan, rw, now, next, r.now(), termsafe.Safe)
	if err != nil {
		return err
	}
	if in.Request != "" {
		if err := r.touchRequest(tx, by, in.Request, c.ID); err != nil {
			return err
		}
		p.RequestID = in.Request
	}
	if kept != nil {
		if err := tx.KeepVersion(*kept); err != nil {
			return err
		}
	}
	switch {
	case !ok:
		err = tx.InsertPlan(p)
	case p != cur:
		err = tx.UpdatePlan(p)
	}
	if err != nil {
		return err
	}
	return returnTurn(tx, by, c.ID, r.now())
}

// nextPlan is the number of the next version of thread id's plan, whose version now is cur
// (0 for none).
func nextPlan(tx ReadTx, id review.ThreadID, cur int) (int, error) {
	last, err := tx.LastVersion(id, review.ProposalPlan)
	return review.NextVersion(last, cur), err
}

// rewritable are change c's title and body as they are now, when they may be rewritten
// (design.md 4.2 の 3): of an open change; or of a published one whose pull request's were
// read whole, with no approved rewrite being sent and no proposal of rewriting it left on
// an older copy.
func rewritable(tx ReadTx, c review.Change) (review.BodyTexts, error) {
	now, cut, err := bodyText(tx, c)
	if err != nil {
		return now, err
	}
	if c.State != review.StatePublished {
		return now, c.CheckDescribable()
	}
	if err := c.CheckEditable(); err != nil {
		return now, err
	}
	s, err := readOps(tx, c.ID)
	if err != nil {
		return now, err
	}
	if _, _, sending := editOps(s); sending {
		return now, review.ErrEditSending
	}
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil {
		return now, err
	}
	if !ok || !snap.TextRead {
		return now, review.ErrEditNotRead
	}
	if cut {
		return now, review.ErrEditTooLong
	}
	e, ok, err := tx.PREdit(c.ID)
	if err != nil {
		return now, err
	}
	if ok {
		if title, body := e.Stale(snap); title || body {
			return now, ErrRewriteStalePR
		}
	}
	return now, nil
}

// AcceptRewrite accepts the rewrite waiting on the thread threadRef names, exactly as the
// user was shown it (seen; the user's a), and writes its title and body: another version,
// other text, or a title or body changed since refuses it and changes nothing. lane is as
// AcceptPlan's.
func (r *Review) AcceptRewrite(ctx context.Context, by actor.Actor, lane review.Lane, threadRef string, seen review.RewriteSeen) (review.ThreadPlan, error) {
	return r.takeRewrite(ctx, by, lane, threadRef, func(tx Tx, p *review.ThreadPlan, now review.BodyTexts, at time.Time) (review.MessageKind, error) {
		return review.MessageAccepted, p.AcceptRewrite(by, seen, now, at, termsafe.Safe)
	})
}

// EditRewrite is AcceptRewrite with title and body as the user edited them (the user's e):
// they are the next version, by the user, and the agent's is kept as the version before.
func (r *Review) EditRewrite(ctx context.Context, by actor.Actor, lane review.Lane, threadRef string, seen review.RewriteSeen, title, body string) (review.ThreadPlan, error) {
	if err := actor.Check(by, actor.OpAcceptPlan); err != nil {
		return review.ThreadPlan{}, err
	}
	if err := checkRewriteTexts(&title, &body); err != nil {
		return review.ThreadPlan{}, err
	}
	return r.takeRewrite(ctx, by, lane, threadRef, func(tx Tx, p *review.ThreadPlan, now review.BodyTexts, at time.Time) (review.MessageKind, error) {
		next, err := nextPlan(tx, p.ThreadID, p.Version)
		if err != nil {
			return "", err
		}
		kept, err := p.EditRewrite(by, seen, title, body, now, next, at, termsafe.Safe)
		if err != nil {
			return "", err
		}
		return review.MessageEdited, tx.KeepVersion(kept)
	})
}

// takeRewrite runs the user's taking of a rewrite, take, and in the same transaction writes
// what it left in the plan: the texts, the record in the conversation (of the kind take
// returns, with the agent's note), the event plan_accepted of that record, and the thread
// resolved (it stays so when the user resolved it already).
func (r *Review) takeRewrite(ctx context.Context, by actor.Actor, lane review.Lane, threadRef string,
	take func(Tx, *review.ThreadPlan, review.BodyTexts, time.Time) (review.MessageKind, error)) (review.ThreadPlan, error) {
	if err := actor.Check(by, actor.OpAcceptPlan); err != nil {
		return review.ThreadPlan{}, err
	}
	if err := checkUserLane(by, lane); err != nil {
		return review.ThreadPlan{}, err
	}
	return r.decidePlan(ctx, by, threadRef, func(tx Tx, th review.Thread, p *review.ThreadPlan, at time.Time) error {
		if th.About == nil {
			return review.ErrRewriteElsewhere
		}
		// The thread's change, not the row's, as keepPlan.
		c, err := tx.Change(th.ChangeID)
		if err != nil {
			return err
		}
		now, err := rewritable(tx, c)
		if err != nil {
			return err
		}
		before := *p
		kind, err := take(tx, p, now, at)
		if err != nil {
			return err
		}
		if err := tx.UpdatePlan(*p); err != nil {
			return err
		}
		// The rewrite is shown as its difference with the texts now: all of what is sent only
		// when those are GitHub's, with no proposal over them the user may not have read.
		shown := false
		if c.State == review.StatePublished {
			_, proposed, err := tx.PREdit(c.ID)
			if err != nil {
				return err
			}
			shown = !proposed
		}
		if err := r.keepSeenTexts(ctx, tx, by, c, p.Rewrite.Title, p.Rewrite.Body, shown, func() error {
			return writeTexts(tx, c, by, lane, *p.Rewrite, at)
		}); err != nil {
			return err
		}
		msgID, err := r.keepPlan(tx, before, th, kind, at)
		if err != nil {
			return err
		}
		if th.State != review.ThreadResolved {
			if err := th.Resolve(at); err != nil {
				return err
			}
			if err := tx.UpdateThread(th); err != nil {
				return err
			}
		}
		if err := planAccepted(tx, by, lane, at, c.ID, msgID); err != nil {
			return err
		}
		return returnTurn(tx, by, c.ID, at)
	})
}

// writeTexts writes rw's title and body to change c: the change's own before its pull
// request, the proposal of rewriting it after.
func writeTexts(tx Tx, c review.Change, by actor.Actor, lane review.Lane, rw review.Rewrite, at time.Time) error {
	if c.State == review.StatePublished {
		return proposeEdit(tx, c, by, lane, rw.Title, rw.Body, at)
	}
	if err := c.UpdateDescription(rw.Title, rw.Body, at); err != nil {
		return err
	}
	return tx.SetDescription(c.ID, rw.Title, rw.Body, c.UpdatedAt)
}

// checkTalked refuses an agent's rewriting of change id's title and body, or its taking the
// proposal of it away, while a thread about them is not resolved: open, or only marked
// addressed (which an agent does itself). The user's own is never refused.
func checkTalked(tx ReadTx, by actor.Actor, id review.ChangeID) error {
	if by.IsUser() {
		return nil
	}
	ths, err := tx.Threads(id)
	if err != nil {
		return err
	}
	if unresolvedBody(ths) > 0 {
		return ErrDescribeTalked
	}
	return nil
}

// unresolvedBody is how many of ths are about the title or the body and not resolved: open,
// or only marked addressed.
func unresolvedBody(ths []review.Thread) int {
	n := 0
	for _, th := range ths {
		if th.About != nil && th.State != review.ThreadResolved {
			n++
		}
	}
	return n
}

// planRewrite is plan p's rewrite as shown (nil: none), its staleness told against the texts
// f follows to now.
func planRewrite(p review.ThreadPlan, f *bodyFollow) *readmodel.PlanRewrite {
	if p.Rewrite == nil {
		return nil
	}
	out := readmodel.PlanRewriteOf(*p.Rewrite)
	out.Stale = p.Waiting() && (f == nil || p.Rewrite.Base != f.digest())
	return out
}
