package app

import (
	"context"
	"errors"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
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
	// The choices of a GitHub thread of another person's pull request (resolving it, handing
	// it) come with the fourth stage.
	if c.IsTheirs() {
		return th, c, review.ErrTheirs
	}
	return th, c, checkLocal(tx, c)
}

// checkLineDrafts is nil when change c may get another line draft (review.MaxLineDrafts
// not sent).
func checkLineDrafts(tx Tx, c review.Change) error {
	rps, err := tx.RepliesOfChange(c.ID)
	if err != nil {
		return err
	}
	ths, err := tx.Threads(c.ID)
	if err != nil {
		return err
	}
	line := map[string]bool{}
	for _, th := range ths {
		line[th.ID] = th.IsLineDraftThread(c)
	}
	n := 0
	for _, r := range rps {
		if r.State == review.ReplyDraft && line[r.ThreadID] {
			n++
		}
	}
	if n >= review.MaxLineDrafts {
		return review.ErrTooManyLineDrafts
	}
	return nil
}

// DraftAtInput is a line draft written where there is no thread yet (design-review.md 1 章):
// on lines of the diff of the head of another person's pull request. Side defaults to
// RIGHT, StartLine to Line. HeadOID, when given, is the head whose diff the lines were read
// on (the TUI's).
type DraftAtInput struct {
	Change    string
	Path      string
	Side      string
	StartLine int
	Line      int
	Body      string
	HeadOID   string
}

// DraftReplyAt makes a local thread with no comment on the lines in (checked to be in the
// diff, ADR 0105) and writes body as its draft to GitHub: a line comment of the review of
// another person's pull request, which only the user sends.
func (r *Review) DraftReplyAt(ctx context.Context, by actor.Actor, in DraftAtInput) (review.Thread, review.GHReply, error) {
	if err := actor.Check(by, actor.OpDraftReply); err != nil {
		return review.Thread{}, review.GHReply{}, err
	}
	if err := review.ValidateReplyBody(in.Body); err != nil {
		return review.Thread{}, review.GHReply{}, inputErr("body", err)
	}
	if in.Path == "" {
		return review.Thread{}, review.GHReply{}, inputErr("path", errNoLine)
	}
	if len(in.Path) > review.MaxPathBytes || !termsafe.Safe(in.Path) || strings.ContainsAny(in.Path, "\n\t") {
		return review.Thread{}, review.GHReply{}, inputErr("path", errUnsafePath)
	}
	if in.Line <= 0 || in.StartLine < 0 {
		return review.Thread{}, review.GHReply{}, inputErr("line", errNoLine)
	}
	side := anchor.Side(in.Side)
	if in.Side == "" {
		side = anchor.Right
	}
	start := in.StartLine
	if start == 0 {
		start = in.Line
	}
	a := anchor.Anchor{Path: in.Path, Side: side, StartLine: start, Line: in.Line}
	id, err := r.changeID(ctx, in.Change)
	if err != nil {
		return review.Thread{}, review.GHReply{}, err
	}
	var c review.Change
	if err := r.store.View(ctx, func(tx Tx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if !c.IsTheirs() {
			return review.ErrNotTheirs
		}
		if err := c.CheckOp(actor.OpDraftReply); err != nil {
			return err
		}
		return checkLocal(tx, c)
	}); err != nil {
		return review.Thread{}, review.GHReply{}, err
	}
	if in.HeadOID != "" && in.HeadOID != c.HeadOID {
		return review.Thread{}, review.GHReply{}, inputErr("line", ErrDiffMoved)
	}
	files, err := r.git.Diff(ctx, c.BaseOID, c.HeadOID)
	if err != nil {
		return review.Thread{}, review.GHReply{}, err
	}
	a.CommitOID = c.HeadOID
	if err := anchor.Validate(a, files); err != nil {
		field := "line"
		if errors.Is(err, anchor.ErrNotInDiff) {
			field = "path"
		} else if errors.Is(err, anchor.ErrBadSide) {
			field = "side"
		}
		return review.Thread{}, review.GHReply{}, inputErr(field, err)
	}
	thID, err := r.newID(review.PrefixThread)
	if err != nil {
		return review.Thread{}, review.GHReply{}, err
	}
	rpID, err := r.newID(review.PrefixReply)
	if err != nil {
		return review.Thread{}, review.GHReply{}, err
	}
	now := r.now()
	th := review.NewLineDraftThread(thID, c, a, by, now)
	var out review.GHReply
	err = r.store.Update(ctx, func(tx Tx) error {
		cur, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := checkLocal(tx, cur); err != nil {
			return err
		}
		if cur.HeadOID != c.HeadOID || cur.BaseOID != c.BaseOID {
			return ErrHeadMoved
		}
		ths, err := tx.Threads(id)
		if err != nil {
			return err
		}
		if len(ths) >= review.MaxThreadsPerChange {
			return review.ErrTooManyThreads
		}
		if err := checkLineDrafts(tx, cur); err != nil {
			return err
		}
		if out, err = review.WriteDraft(&th, cur, nil, by, in.Body, false, rpID, now); err != nil {
			return err
		}
		if err := tx.InsertThread(th); err != nil {
			return err
		}
		return tx.InsertReply(out)
	})
	return th, out, err
}

// draftThread loads the thread ref names for a draft to GitHub by `by` (design.md 4.4,
// openspec/changes/review-others design-review.md 1 章): a GitHub thread as githubThread;
// on another person's pull request also a local line thread (its draft is a line comment of
// the review) and the conversation (the review's body), which an agent reaches whether or
// not they were handed to it. A GitHub review thread of another person's pull request is the
// fourth stage's.
func draftThread(tx Tx, by actor.Actor, ref string) (review.Thread, review.Change, error) {
	th, c, err := loadThread(tx, ref)
	if err != nil {
		return th, c, err
	}
	conv := th.IsGitHub() && th.GH.Subject == review.SubjectConversation
	if !by.IsUser() {
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return th, c, err
		}
		switch {
		case c.IsTheirs() && conv:
		case c.IsTheirs() && !th.IsGitHub() && len(cms) == 0: // a line draft's thread
		case !anyVisible(cms, by), th.IsGitHub() && !handed(cms):
			return th, c, inputErr("thread", ErrThreadNotFound)
		}
	}
	switch {
	case !th.IsGitHub() && !th.IsLineDraftThread(c):
		return th, c, inputErr("thread", review.ErrNotGitHubThread)
	case c.IsTheirs() && th.IsGitHub() && !conv:
		return th, c, inputErr("thread", review.ErrReplyStage4)
	}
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
		th, c, err := draftThread(tx, by, threadRef)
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
		} else if th.IsLineDraftThread(c) {
			if err := checkLineDrafts(tx, c); err != nil {
				return err
			}
		}
		before := th
		if out, err = review.WriteDraft(&th, c, curp, by, body, busy, id, r.now()); err != nil {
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
		th, _, err := draftThread(tx, by, threadRef)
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
		th, c, err := draftThread(tx, by, threadRef)
		if err != nil {
			return err
		}
		cur, busy, err := liveReply(tx, th)
		if err != nil {
			return err
		}
		if err := cur.SetPickedDraft(th, c, on, busy, r.now()); err != nil {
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
