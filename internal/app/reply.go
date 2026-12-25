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
func githubThread(tx ReadTx, by actor.Actor, ref string) (review.Thread, review.Change, error) {
	th, c, err := loadThread(tx, ref)
	if err != nil {
		return th, c, err
	}
	if by != actor.UserTUI { // user:web drafts nothing: it reaches no more than an agent
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return th, c, err
		}
		if ok, err := reaches(tx, th, c, cms, by); err != nil {
			return th, c, err
		} else if !ok {
			return th, c, inputErr("thread", ErrThreadNotFound)
		}
		if th.IsGitHub() && !handed(cms) {
			return th, c, inputErr("thread", ErrThreadNotFound)
		}
	}
	if !th.IsGitHub() {
		return th, c, inputErr("thread", review.ErrNotGitHubThread)
	}
	return th, c, checkLocal(tx, c)
}

// checkLineDrafts is nil when change c may get another line draft (review.MaxLineDrafts
// not sent).
func checkLineDrafts(tx ReadTx, c review.Change) error {
	rps, err := tx.RepliesOfChange(c.ID)
	if err != nil {
		return err
	}
	ths, err := tx.Threads(c.ID)
	if err != nil {
		return err
	}
	line := map[review.ThreadID]bool{}
	for _, th := range ths {
		line[th.ID] = th.IsLineDraftThread(c) || th.IsOwnLineThread(c) // the memos count too (design-store.md 2 章)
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
	// Request is the request (taken by the writer) the draft answers ("" for none).
	Request string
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
	if err := r.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		// On one's own pull request a new line comment is the user's local memo, which this
		// change cannot send (openspec/changes/archive/2026-12-17-tui-redesign design-send.md 1.2, decision 7 A).
		if !c.IsTheirs() && (!by.IsUser() || c.State != review.StatePublished) {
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
	thID, err := r.newThreadID()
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
		write := review.WriteDraft
		if !cur.IsTheirs() {
			write = review.WriteLineMemo
		}
		if out, err = write(&th, cur, nil, by, in.Body, false, rpID, now); err != nil {
			return err
		}
		if err := tx.InsertThread(th); err != nil {
			return err
		}
		if err := tx.InsertReply(out); err != nil {
			return err
		}
		if err := r.keepSeenThread(ctx, tx, by, cur, th); err != nil {
			return err
		}
		if in.Request != "" {
			return r.tieToRequest(tx, by, in.Request, id, out.ID)
		}
		return nil
	})
	return th, out, err
}

// draftThread loads the thread ref names for a draft to GitHub by `by` (design.md 4.4,
// openspec/changes/archive/2026-12-06-review-others design-review.md 1 章): a GitHub thread as githubThread;
// on another person's pull request also a local line thread (its draft is a line comment of
// the review) and the conversation (the review's body), which an agent reaches whether or
// not they were handed to it. A GitHub review thread (of either) an agent reaches only when
// it was handed to it (design-review.md 1 章: as it is).
func draftThread(tx ReadTx, by actor.Actor, ref string) (review.Thread, review.Change, error) {
	th, c, err := loadThread(tx, ref)
	if err != nil {
		return th, c, err
	}
	if by != actor.UserTUI { // user:web drafts nothing: it reaches no more than an agent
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
	switch {
	case th.Question: // made to ask the agent: nothing of it is sent, whoever writes
		return th, c, inputErr("thread", review.ErrQuestionThread)
	case !th.IsGitHub() && th.IsOwnLineThread(c):
		// A local memo of one's own pull request (decision 7 A): only the user's, and only
		// on a thread that has one (the local threads of the rounds before have none).
		if by != actor.UserTUI {
			return th, c, inputErr("thread", ErrThreadNotFound)
		}
		if _, ok, err := tx.LiveReply(th.ID); err != nil {
			return th, c, err
		} else if !ok {
			return th, c, inputErr("thread", review.ErrNotGitHubThread)
		}
	case !th.IsGitHub() && !th.IsLineDraftThread(c):
		return th, c, inputErr("thread", review.ErrNotGitHubThread)
	}
	if err := c.CheckOp(actor.OpDraftReply); err != nil {
		return th, c, err
	}
	return th, c, checkLocal(tx, c)
}

// draftReachable reports whether by, a writer other than user:tui, reaches the drafts of
// thread th of change c (with its comments cms): on another person's pull request the
// conversation and a line draft's thread, else a thread by reaches it (ReachedBy: a comment
// by sees, or a local talk thread, a question only one too, the user said something on; a
// GitHub one only once handed to the agent).
func draftReachable(th review.Thread, c review.Change, cms []review.Comment, talk review.ThreadTalk, by actor.Actor) bool {
	conv := th.IsGitHub() && th.GH.Subject == review.SubjectConversation
	switch {
	case c.IsTheirs() && conv:
	case c.IsTheirs() && !th.IsGitHub() && len(cms) == 0 && !th.Question: // a line draft's thread
	case !th.ReachedBy(review.ViewerOf(by), cms, talk), th.IsGitHub() && !handed(cms):
		return false
	}
	return true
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
	return r.draftReply(ctx, by, threadRef, body, nil, "")
}

// DraftReplyFor is DraftReply with the thread's plan (openspec/changes/archive/2026-12-22-review-layout
// design-thread.md 4.2) and of what answers request (openspec/changes/archive/2026-12-17-tui-redesign
// design-agent.md 3.1). Body and plan are each optional, but one is needed
// (review.ErrNoProposalText); with both, both are written in one transaction or neither.
// With request, the request must be of the thread's change and taken by `by`, and what is
// written is tied to it. The reply draft written is returned (zero with no body).
func (r *Review) DraftReplyFor(ctx context.Context, by actor.Actor, threadRef, body, plan, request string) (review.GHReply, error) {
	if err := actor.Check(by, actor.OpDraftReply); err != nil {
		return review.GHReply{}, err
	}
	if body == "" && plan == "" {
		return review.GHReply{}, inputErr("body", review.ErrNoProposalText)
	}
	if body != "" {
		if err := review.ValidateReplyBody(body); err != nil {
			return review.GHReply{}, inputErr("body", err)
		}
	}
	if plan != "" {
		if err := review.ValidatePlanBody(plan); err != nil {
			return review.GHReply{}, inputErr("plan", err)
		}
	}
	var out review.GHReply
	err := r.store.Update(ctx, func(tx Tx) error {
		if body != "" {
			var err error
			if out, err = r.draftReplyTx(ctx, tx, by, threadRef, body, nil, request); err != nil {
				return err
			}
		}
		if plan != "" {
			if err := r.writePlanTx(tx, by, threadRef, plan, request); err != nil {
				return err
			}
		}
		if !by.IsAgent() {
			return nil
		}
		_, c, err := loadThread(tx, threadRef)
		if err != nil {
			return err
		}
		return returnTurn(tx, by, c.ID, r.now())
	})
	return out, err
}

// draftReply is DraftReply; with seen, the thread's draft must be an agent's proposal
// waiting of that version (EditAccept); with request, the draft is tied to it.
func (r *Review) draftReply(ctx context.Context, by actor.Actor, threadRef, body string, seen *int, request string) (review.GHReply, error) {
	if err := review.ValidateReplyBody(body); err != nil {
		return review.GHReply{}, inputErr("body", err)
	}
	var out review.GHReply
	err := r.store.Update(ctx, func(tx Tx) error {
		var err error
		out, err = r.draftReplyTx(ctx, tx, by, threadRef, body, seen, request)
		return err
	})
	return out, err
}

// draftReplyTx is draftReply's write in tx.
func (r *Review) draftReplyTx(ctx context.Context, tx Tx, by actor.Actor, threadRef, body string, seen *int, request string) (review.GHReply, error) {
	th, c, err := draftThread(tx, by, threadRef)
	if err != nil {
		return review.GHReply{}, err
	}
	if seen != nil {
		cur, busy, err := seenReply(tx, th, *seen)
		if err != nil {
			return review.GHReply{}, err
		}
		if err := cur.CheckEditable(busy); err != nil {
			return review.GHReply{}, err
		}
		if cur.Version != *seen {
			return review.GHReply{}, review.ErrProposalMoved
		}
	}
	out, err := r.writeDraftTx(tx, by, th, c, body)
	if err != nil {
		return review.GHReply{}, err
	}
	if err := r.keepSeenThread(ctx, tx, by, c, th); err != nil {
		return review.GHReply{}, err
	}
	if request != "" {
		return out, r.tieToRequest(tx, by, request, c.ID, out.ID)
	}
	if !by.IsUser() {
		// An agent's rewrite with no request answers none: it is no longer shown as a
		// request's result (the user's edit keeps the tie: edited and accepted).
		return out, tx.SetReplyRequest(out.ID, "")
	}
	return out, nil
}

// writeDraftTx writes body as by's draft of thread th of change c in tx (DraftReply's
// write). The user's edit of an agent's proposal accepts it and keeps the agent's text in
// the conversation (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 2 章 e).
func (r *Review) writeDraftTx(tx Tx, by actor.Actor, th review.Thread, c review.Change, body string) (review.GHReply, error) {
	id, err := r.newID(review.PrefixReply)
	if err != nil {
		return review.GHReply{}, err
	}
	cur, ok, err := tx.LiveReply(th.ID)
	if err != nil {
		return review.GHReply{}, err
	}
	var curp *review.GHReply
	busy := false
	if ok {
		curp = &cur
		if busy, err = replyInFlight(tx, cur); err != nil {
			return review.GHReply{}, err
		}
	} else if th.IsLineDraftThread(c) {
		if err := checkLineDrafts(tx, c); err != nil {
			return review.GHReply{}, err
		}
	}
	before := th
	write := review.WriteDraft
	if !th.IsGitHub() && th.IsOwnLineThread(c) {
		write = review.WriteLineMemo
	}
	now := r.now()
	out, err := write(&th, c, curp, by, body, busy, id, now)
	if err != nil {
		return review.GHReply{}, err
	}
	// The versions (design-thread.md 3 章): a new draft goes on from the versions kept; an
	// agent's rewrite of its proposal keeps the text before and makes the next version.
	switch {
	case !ok:
		last, err := tx.LastVersion(th.ID, review.ProposalReply)
		if err != nil {
			return review.GHReply{}, err
		}
		out.Version = review.NextVersion(last, 0)
	case !by.IsUser() && cur.IsProposal() && cur.Body != body:
		last, err := tx.LastVersion(th.ID, review.ProposalReply)
		if err != nil {
			return review.GHReply{}, err
		}
		if err := tx.KeepVersion(review.ReplyVersionOf(cur)); err != nil {
			return review.GHReply{}, err
		}
		out.Version = review.NextVersion(last, cur.Version)
	}
	if ok && by.IsUser() && cur.IsProposal() {
		if err := r.keepProposal(tx, cur, th, review.MessageEdited, now); err != nil {
			return review.GHReply{}, err
		}
	}
	if ok {
		err = tx.UpdateReply(out)
	} else {
		err = tx.InsertReply(out)
	}
	if err != nil {
		return review.GHReply{}, err
	}
	if th.State != before.State {
		if err := tx.UpdateThread(th); err != nil {
			return review.GHReply{}, err
		}
	}
	if th.ResolveOnSend != before.ResolveOnSend {
		if err := tx.SetThreadChoices(th); err != nil {
			return review.GHReply{}, err
		}
	}
	return out, nil
}

// liveReply is the reply draft of the thread (review.ErrNoReply when there is none) and
// whether it is being sent.
func liveReply(tx ReadTx, th review.Thread) (review.GHReply, bool, error) {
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

// DeleteReply removes the reply draft of the thread threadRef names (the user's D), only as
// the user saw it when asked, of body seen and version seenVersion: another draft in its
// place since is refused (review.ErrProposalMoved, as Discard) and stays. Its text goes to
// the versions kept, so that the next draft goes on from its version: a screen that still
// shows this one never acts on the next (Discard, EditAccept).
func (r *Review) DeleteReply(ctx context.Context, by actor.Actor, threadRef, seen string, seenVersion int) error {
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
		if cur.Version != seenVersion || cur.Body != seen {
			return review.ErrProposalMoved
		}
		if err := tx.KeepVersion(review.ReplyVersionOf(cur)); err != nil {
			return err
		}
		return tx.DeleteReply(cur.ID)
	})
}

// PickSeen puts the reply draft of the thread threadRef names in what to send, or takes it
// out (the user's a, design.md 4.5), only as the user saw it, of body seen and version
// seenVersion: another draft in its place since (an agent's proposal after the user's was
// deleted, say) is refused (review.ErrProposalMoved, as DeleteReply) and stays as it is, so
// that what the user did not read is never put in (#260). Nothing is sent until the user
// approves sending.
func (r *Review) PickSeen(ctx context.Context, by actor.Actor, threadRef, seen string, seenVersion int, on bool) (review.GHReply, error) {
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
		if cur.Version != seenVersion || cur.Body != seen {
			return review.ErrProposalMoved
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
