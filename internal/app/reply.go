package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The round trip after the pull request (openspec/changes/archive/2026-12-04-review-response design.md 4 章):
// the replies to GitHub drafted here and the user's choices of what reaches GitHub. None
// of these writes to GitHub: sending is the user's approval, later (stage 3).

// githubThread loads the GitHub thread ref names for by on a change whose round trip may go
// on. An agent may only reach a thread the user handed to it (one with a GitHub comment it
// may read): another is not found to it (design.md 4.3, 4.4).
func githubThread(tx Tx, by actor.Actor, ref string) (review.Thread, review.Change, error) {
	th, c, err := loadThread(tx, ref)
	if err != nil {
		return th, c, err
	}
	if !by.IsUser() {
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return th, c, err
		}
		if !anyVisible(cms, by) {
			return th, c, inputErr("thread", ErrThreadNotFound)
		}
		if th.IsGitHub() && !handed(cms) {
			return th, c, inputErr("thread", ErrThreadNotFound)
		}
	}
	if !th.IsGitHub() {
		return th, c, inputErr("thread", review.ErrNotGitHubThread)
	}
	// Replies to GitHub on another person's pull request come with the third stage.
	if err := c.CheckOp(actor.OpDraftReply); err != nil {
		return th, c, err
	}
	return th, c, checkLocal(tx, c)
}

// handed reports whether a GitHub comment of the thread was handed to the agent.
func handed(cms []review.Comment) bool {
	for _, c := range cms {
		if c.IsGitHub() && c.AgentVisible {
			return true
		}
	}
	return false
}

// DraftReply writes body as the reply draft of the GitHub thread (or the conversation)
// threadRef names (design.md 4.4): made when there is none, its body replaced when there
// is. An agent may not replace the user's draft; when it changes the body, the user's
// choices to send it and to resolve the thread are taken back, and an open thread becomes
// addressed.
func (r *Review) DraftReply(ctx context.Context, by actor.Actor, threadRef, body string) (review.GHReply, error) {
	if err := actor.Check(by, actor.OpDraftReply); err != nil {
		return review.GHReply{}, err
	}
	if err := review.ValidateReplyBody(body); err != nil {
		return review.GHReply{}, inputErr("body", err)
	}
	id, err := r.newID(review.PrefixReply)
	if err != nil {
		return review.GHReply{}, err
	}
	var out review.GHReply
	err = r.store.Update(ctx, func(tx Tx) error {
		th, _, err := githubThread(tx, by, threadRef)
		if err != nil {
			return err
		}
		cur, ok, err := tx.LiveReply(th.ID)
		if err != nil {
			return err
		}
		var curp *review.GHReply
		busy := false
		if ok {
			curp = &cur
			if busy, err = replyInFlight(tx, cur); err != nil {
				return err
			}
		}
		before := th
		if out, err = review.WriteReply(&th, curp, by, body, busy, id, r.now()); err != nil {
			return err
		}
		if ok {
			err = tx.UpdateReply(out)
		} else {
			err = tx.InsertReply(out)
		}
		if err != nil {
			return err
		}
		if th.State != before.State {
			if err := tx.UpdateThread(th); err != nil {
				return err
			}
		}
		if th.ResolveOnSend != before.ResolveOnSend {
			return tx.SetThreadChoices(th)
		}
		return nil
	})
	return out, err
}

// liveReply is the reply draft of the thread (review.ErrNoReply when there is none) and
// whether it is being sent.
func liveReply(tx Tx, th review.Thread) (review.GHReply, bool, error) {
	cur, ok, err := tx.LiveReply(th.ID)
	if err != nil {
		return cur, false, err
	}
	if !ok {
		return cur, false, review.ErrNoReply
	}
	busy, err := replyInFlight(tx, cur)
	return cur, busy, err
}

// DeleteReply removes the reply draft of the thread threadRef names (the user's D).
func (r *Review) DeleteReply(ctx context.Context, by actor.Actor, threadRef string) error {
	if err := actor.Check(by, actor.OpPickReply); err != nil {
		return err
	}
	return r.store.Update(ctx, func(tx Tx) error {
		th, _, err := githubThread(tx, by, threadRef)
		if err != nil {
			return err
		}
		cur, busy, err := liveReply(tx, th)
		if err != nil {
			return err
		}
		if err := cur.CheckDeletable(busy); err != nil {
			return err
		}
		return tx.DeleteReply(cur.ID)
	})
}

// PickReply puts the reply draft of the thread threadRef names in what to send, or takes it
// out (the user's a, design.md 4.5). Nothing is sent until the user approves sending.
func (r *Review) PickReply(ctx context.Context, by actor.Actor, threadRef string, on bool) (review.GHReply, error) {
	if err := actor.Check(by, actor.OpPickReply); err != nil {
		return review.GHReply{}, err
	}
	var out review.GHReply
	err := r.store.Update(ctx, func(tx Tx) error {
		th, _, err := githubThread(tx, by, threadRef)
		if err != nil {
			return err
		}
		cur, busy, err := liveReply(tx, th)
		if err != nil {
			return err
		}
		if err := cur.SetPicked(th, on, busy, r.now()); err != nil {
			return err
		}
		out = cur
		return tx.UpdateReply(cur)
	})
	return out, err
}

// SetResolveOnSend chooses to resolve the GitHub thread threadRef names when the replies are
// sent, or not (the user's x).
func (r *Review) SetResolveOnSend(ctx context.Context, by actor.Actor, threadRef string, on bool) (review.Thread, error) {
	if err := actor.Check(by, actor.OpPickReply); err != nil {
		return review.Thread{}, err
	}
	var out review.Thread
	err := r.store.Update(ctx, func(tx Tx) error {
		th, c, err := githubThread(tx, by, threadRef)
		if err != nil {
			return err
		}
		starter := false
		if on {
			cms, err := tx.Comments(th.ID)
			if err != nil {
				return err
			}
			snap, _, err := tx.PRSnapshot(c.ID)
			if err != nil {
				return err
			}
			starter = review.StartedBy(cms, snap.ViewerLogin)
		}
		if err := th.SetResolveOnSend(on, starter, r.now()); err != nil {
			return err
		}
		out = th
		return tx.SetThreadChoices(th)
	})
	return out, err
}

// SetHold sets the user's choice of handing the GitHub thread threadRef names to the agent
// (the user's n, design.md 4.2).
func (r *Review) SetHold(ctx context.Context, by actor.Actor, threadRef string, hold review.Hold) (review.Thread, error) {
	if err := actor.Check(by, actor.OpPickReply); err != nil {
		return review.Thread{}, err
	}
	var out review.Thread
	err := r.store.Update(ctx, func(tx Tx) error {
		th, _, err := githubThread(tx, by, threadRef)
		if err != nil {
			return err
		}
		if err := th.SetHold(hold, r.now()); err != nil {
			return inputErr("hold", err)
		}
		out = th
		return tx.SetThreadChoices(th)
	})
	return out, err
}
