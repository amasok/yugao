package app

import (
	"context"
	"errors"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"time"
)

// The conversation with the agent and the proposals (openspec/changes/tui-redesign
// design-agent.md 1・2 章, design.md 6 章・7.3). The writer is always the entry point's:
// user:tui, agent:mcp:<name>, agent:cli; no argument names one. Accepting, editing and
// discarding a proposal are the user's (actor.OpAcceptProposal, actor.OpDiscardProposal).
// An agent reads the conversation without what no user or agent wrote (a configured
// command's answer, agent:ask, may carry text not handed to it), and the drafts of the
// threads handed to it only.

var (
	tNoConversation = i18n.New("この変更には会話のスレッドがありません (ほかの人の PR を取り込んでから)",
		"this change has no conversation thread (sync the other person's pull request first)")
	errNoConversation = i18n.Errorf(tNoConversation)
)

// SayInput is a message: its change, its body and the line of the diff it points at (Path
// and Line, both or neither; the head's side, in the diff only).
type SayInput struct {
	Change string
	Body   string
	Path   string
	Line   int
}

// Say writes by's message in the change's conversation.
func (r *Review) Say(ctx context.Context, by actor.Actor, in SayInput) (review.Message, error) {
	if err := actor.Check(by, actor.OpSay); err != nil {
		return review.Message{}, err
	}
	if err := review.ValidateCommentBody(in.Body); err != nil {
		return review.Message{}, inputErr("body", err)
	}
	if in.Path != "" || in.Line != 0 {
		if in.Path == "" || in.Line <= 0 {
			return review.Message{}, inputErr("line", errNoLine)
		}
		if len(in.Path) > review.MaxPathBytes || !termsafe.Safe(in.Path) || strings.ContainsAny(in.Path, "\n\t") {
			return review.Message{}, inputErr("path", errUnsafePath)
		}
	}
	id, err := r.changeID(ctx, in.Change)
	if err != nil {
		return review.Message{}, err
	}
	var c review.Change
	if err := r.store.View(ctx, func(tx ReadTx) error {
		var err error
		c, err = tx.Change(id)
		return err
	}); err != nil {
		return review.Message{}, err
	}
	if c.State == review.StateClosed {
		return review.Message{}, review.ErrChangeClosed
	}
	if in.Path != "" {
		files, err := r.git.Diff(ctx, c.BaseOID, c.HeadOID)
		if err != nil {
			return review.Message{}, err
		}
		a := anchor.Anchor{Path: in.Path, Side: anchor.Right, StartLine: in.Line, Line: in.Line, CommitOID: c.HeadOID}
		if err := anchor.Validate(a, files); err != nil {
			field := "line"
			if errors.Is(err, anchor.ErrNotInDiff) {
				field = "path"
			}
			return review.Message{}, inputErr(field, err)
		}
	}
	msgID, err := r.newID(review.PrefixMessage)
	if err != nil {
		return review.Message{}, err
	}
	m, err := review.NewMessage(msgID, id, by, review.MessageSay, in.Body, r.now())
	if err != nil {
		return review.Message{}, err
	}
	m.Path, m.Line = in.Path, in.Line
	err = r.store.Update(ctx, func(tx Tx) error {
		cur, err := tx.Change(id)
		if err != nil {
			return err
		}
		if cur.State == review.StateClosed {
			return review.ErrChangeClosed
		}
		if in.Path != "" && cur.HeadOID != c.HeadOID {
			return ErrHeadMoved
		}
		return tx.InsertMessage(m)
	})
	if err != nil {
		return review.Message{}, err
	}
	return m, nil
}

// keepProposal copies the proposal cur of thread th into the conversation as kind, by its
// agent and with its text (a discarded or an edited one).
func (r *Review) keepProposal(tx Tx, cur review.GHReply, th review.Thread, kind review.MessageKind, now time.Time) error {
	id, err := r.newID(review.PrefixMessage)
	if err != nil {
		return err
	}
	m, err := review.NewMessage(id, cur.ChangeID, cur.WrittenBy, kind, cur.Body, now)
	if err != nil {
		return err
	}
	m.ThreadID = th.ID
	if th.Anchor != nil {
		m.Path, m.Line = th.Anchor.Path, th.Anchor.Line
	}
	return tx.InsertMessage(m)
}

// Accept takes the agent's proposal on the thread threadRef names as it is: accepted and
// put in what to send, its writer kept (the user's a).
func (r *Review) Accept(ctx context.Context, by actor.Actor, threadRef string) (review.GHReply, error) {
	if err := actor.Check(by, actor.OpAcceptProposal); err != nil {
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
		if err := cur.Accept(th, c, busy, r.now()); err != nil {
			return err
		}
		out = cur
		return tx.UpdateReply(cur)
	})
	return out, err
}

// EditAccept writes body over the agent's proposal on the thread threadRef names and so
// accepts it (the user's e): the writer becomes the user, and the agent's text stays in the
// conversation (edited).
func (r *Review) EditAccept(ctx context.Context, by actor.Actor, threadRef, body string) (review.GHReply, error) {
	if err := actor.Check(by, actor.OpAcceptProposal); err != nil {
		return review.GHReply{}, err
	}
	return r.draftReply(ctx, by, threadRef, body, true)
}

// Discard throws the agent's proposal on the thread threadRef names away (the user's x):
// its text goes to the conversation (discarded) and the draft is removed, so that the
// thread may have a new one.
func (r *Review) Discard(ctx context.Context, by actor.Actor, threadRef string) error {
	if err := actor.Check(by, actor.OpDiscardProposal); err != nil {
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
		if err := cur.CheckDiscardable(busy); err != nil {
			return err
		}
		if err := r.keepProposal(tx, cur, th, review.MessageDiscarded, r.now()); err != nil {
			return err
		}
		return tx.DeleteReply(cur.ID)
	})
}

// conversationThread is the conversation's thread of change id (the review's body on
// another person's pull request), errNoConversation when it has none.
func conversationThread(tx ReadTx, id review.ChangeID) (review.Thread, error) {
	ths, err := tx.Threads(id)
	if err != nil {
		return review.Thread{}, err
	}
	for _, th := range ths {
		if th.IsGitHub() && th.GH.Subject == review.SubjectConversation {
			return th, nil
		}
	}
	return review.Thread{}, inputErr("body", errNoConversation)
}

// Messages are the change's conversation in the order said (after: those after the message
// of that id). An agent (any viewer but the user) is shown only what a user or an agent
// wrote: not a configured command's answer (agent:ask), which may carry text not handed to
// it, nor a writer of no known kind.
func (q *Query) Messages(ctx context.Context, viewer actor.Actor, changeRef, after string) (readmodel.Messages, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.Messages{}, err
	}
	var ms []review.Message
	err = q.store.View(ctx, func(tx ReadTx) error {
		var err error
		ms, err = tx.Messages(id, after)
		return err
	})
	if errors.Is(err, review.ErrNoMessage) {
		return readmodel.Messages{}, inputErr("after", err)
	}
	if err != nil {
		return readmodel.Messages{}, err
	}
	out := readmodel.Messages{SchemaVersion: 1, ChangeID: string(id), Messages: []readmodel.Message{}}
	for _, m := range ms {
		if !viewer.IsUser() && !m.Author.IsUser() && !m.Author.IsAgent() {
			continue
		}
		out.Messages = append(out.Messages, readmodel.MessageOf(m))
	}
	return out, nil
}

// Drafts are the change's drafts to GitHub not sent, with their states as proposals. An
// agent (any viewer but user:tui) is shown those of the threads it reaches (draftReachable:
// the threads handed to it, the conversation and the line drafts' threads); the others are
// only counted.
func (q *Query) Drafts(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Drafts, error) {
	v, err := q.view(ctx, changeRef)
	if err != nil {
		return readmodel.Drafts{}, err
	}
	out := readmodel.Drafts{SchemaVersion: 1, ChangeID: string(v.change.ID), Drafts: []readmodel.DraftItem{}}
	for _, th := range v.threads {
		rp := v.replies[th.ID]
		if rp == nil {
			continue
		}
		if viewer != actor.UserTUI && !draftReachable(th, v.change, v.comments[th.ID], viewer) {
			out.Hidden++
			continue
		}
		it := readmodel.DraftItem{Thread: string(th.ID), ReplyID: rp.ID, Body: termsafe.TextOf(rp.Body),
			WrittenBy: termsafe.TextOf(string(rp.WrittenBy)), AuthorKind: string(rp.WrittenBy.Kind()),
			Proposal: string(rp.ProposalState()), Picked: rp.Picked, Memo: rp.Memo}
		switch {
		case th.IsGitHub() && th.GH.Subject == review.SubjectConversation:
			it.Kind = "review_body"
		case th.IsGitHub():
			it.Kind = "thread_reply"
			it.Path = termsafe.PathText(th.GH.Path)
		case th.IsOwnLineThread(v.change):
			it.Kind = "memo"
		default:
			it.Kind = "line"
		}
		if th.Anchor != nil {
			it.Path, it.Line = termsafe.PathText(th.Anchor.Path), th.Anchor.Line
		}
		out.Drafts = append(out.Drafts, it)
	}
	return out, nil
}
