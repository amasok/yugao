package app

import (
	"context"
	"encoding/json"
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

// The conversation with the agent and the proposals (openspec/changes/archive/2026-12-17-tui-redesign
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
	tNoReadTime       = i18n.New("どこまで読んだかの時刻が要ります", "the time read up to is needed")
	errNoReadTime     = i18n.Errorf(tNoReadTime)
)

// SayInput is a message: its change, its body and the line of the diff it points at (Path
// and Line, both or neither; the head's side, in the diff only), or the thread it is said
// on (Thread; not with Path and Line, which yugao takes from the thread's place now).
type SayInput struct {
	Change string
	Body   string
	Path   string
	Line   int
	// Thread is the thread the message is said on ("": the change's conversation,
	// openspec/changes/archive/2026-12-22-review-layout design-thread.md 2.1).
	Thread string
	// Show is the user's yes to what saying on Thread needs first (the user's only): on a
	// thread no agent reaches, its GitHub comments are shown to the agent and its mark of
	// not handing it taken off (ErrThreadNotShown without it); on a local thread with drafts
	// of the user's, they are handed to the agent (ErrThreadHasDrafts without it). Neither
	// moves the turn nor the round.
	Show bool
	// Lane is the lane of the TUI the user says it from (the user's only): put on the change
	// when it has none (#263, as RequestInput.Lane).
	Lane review.Lane
	// Mark is the mark of the sending (the user's only): the same message sent again with it
	// is one message (send_mark.go). "" sends without one.
	Mark string
}

var (
	tThreadWithLine = i18n.New("スレッドを指すときは、パスと行は付けません (スレッドの今の位置から入ります)",
		"a thread takes no path and line (they come from the thread's place now)")
	errThreadWithLine = i18n.Errorf(tThreadWithLine)
	tThreadNotShown   = i18n.New("このスレッドは agent に渡していません (見せてから書きます)",
		"this thread is not handed to the agent (show it first)")
	// ErrThreadNotShown is why the user's message on a thread no agent reaches is not
	// written without SayInput.Show (design-thread.md 2.3): the TUI asks first.
	ErrThreadNotShown = i18n.Errorf(tThreadNotShown)
	tThreadHasDrafts  = i18n.New("このスレッドには agent に渡していない下書きがあります (渡してから書きます)",
		"this thread has drafts not handed to the agent (hand them first)")
	// ErrThreadHasDrafts is why the user's message on a local thread with drafts of the
	// user's not handed off is not written without SayInput.Show (design-local.md 5 章).
	ErrThreadHasDrafts  = i18n.Errorf(tThreadHasDrafts)
	tThreadNotReachable = i18n.New("このスレッドは agent に見せられるコメントがないので、ここでは書けません",
		"this thread has no comment the agent may be shown, so nothing is said on it")
	// ErrThreadNotReachable is why the user's message is not written on a thread the agent
	// does not reach even once shown (only outsiders' comments, a memo of another person's
	// pull request): nothing is written.
	ErrThreadNotReachable = i18n.Errorf(tThreadNotReachable)
)

// Say writes by's message in the change's conversation, or on a thread (in.Thread).
func (r *Review) Say(ctx context.Context, by actor.Actor, in SayInput) (review.Message, error) {
	if err := actor.Check(by, actor.OpSay); err != nil {
		return review.Message{}, err
	}
	if err := review.ValidateCommentBody(in.Body); err != nil {
		return review.Message{}, inputErr("body", err)
	}
	if in.Show && !by.IsUser() {
		return review.Message{}, actor.ErrUserOnly
	}
	if in.Show && by.IsChrome() {
		// What a page of GitHub's asks for shows no comment and hands no draft to the agent
		// (openspec/changes/archive/2026-12-24-chrome-ask design.md 3.4): the TUI does.
		return review.Message{}, actor.ErrNotFromChrome
	}
	if err := checkUserLane(by, in.Lane); err != nil {
		return review.Message{}, err
	}
	msgID, err := r.messageID(by, in.Mark)
	if err != nil {
		return review.Message{}, err
	}
	if in.Thread != "" {
		if in.Path != "" || in.Line != 0 {
			return review.Message{}, inputErr("thread", errThreadWithLine)
		}
		return r.sayOnThread(ctx, by, in, msgID)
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
	// before is the same message sent before with in.Mark.
	before := func(tx ReadTx) (review.Message, bool, error) {
		if in.Mark == "" {
			return review.Message{}, false, nil
		}
		m, ok, err := saidBefore(tx, msgID, by, id, in.Body)
		if ok && (m.ThreadID != "" || m.Path != in.Path || m.Line != in.Line) {
			return review.Message{}, false, inputErr("mark", ErrSendMarkUsed)
		}
		return m, ok, err
	}
	var c review.Change
	var m review.Message
	sent := false
	if err := r.store.View(ctx, func(tx ReadTx) error {
		var err error
		if m, sent, err = before(tx); err != nil || sent {
			return err
		}
		c, err = tx.Change(id)
		return err
	}); err != nil || sent {
		return m, err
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
	if m, err = review.NewMessage(msgID, id, by, review.MessageSay, in.Body, r.now()); err != nil {
		return review.Message{}, err
	}
	m.Path, m.Line = in.Path, in.Line
	err = r.store.Update(ctx, func(tx Tx) error {
		if was, ok, err := before(tx); err != nil || ok {
			m = was
			return err
		}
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
		if err := tx.InsertMessage(m); err != nil {
			return err
		}
		return userSaid(tx, by, in.Lane, m.CreatedAt, m)
	})
	if err != nil {
		return review.Message{}, err
	}
	return m, nil
}

// anyAgent stands for every agent when the user asks whether a thread reaches the agents:
// an agent of no comment's own reads what every agent reads (a comment sent, a GitHub
// comment handed). A draft comment of agent:cli's own would count as read too; an agent's
// comment is sent as it is written, so there is none.
const anyAgent = actor.AgentCLI

// sayOnThread writes by's message on thread in.Thread (design-thread.md 2.1, design-local.md
// 3・5 章), in one transaction with what it needs: the message's path and line are the
// thread's place now (none when outdated or on the whole change). An agent says only on a
// thread it reaches (draftReachable; another is not found to it). On a local thread of one's
// own change, and a question only one of another person's, the user's word reaches the agent
// at once: drafts of the user's on it are handed with it (in.Show, else ErrThreadHasDrafts),
// and a resolved or addressed thread is opened again; it is refused on a change whose round
// trip is over (checkLocal). On another thread the user writes only once the agent reaches it: with in.Show its GitHub comments
// are shown to the agent and its mark of not handing it is taken off, as a request does
// (else ErrThreadNotShown). The user's word moves neither the turn nor the round; an agent's
// gives the turn back when it was the last answer awaited (returnTurn).
//
// msgID is the message's id: of in.Mark when there is one, and the message sent with it
// before is the answer then, whatever became of the thread since.
func (r *Review) sayOnThread(ctx context.Context, by actor.Actor, in SayInput, msgID string) (review.Message, error) {
	var want review.ChangeID
	if in.Change != "" {
		var err error
		if want, err = r.changeID(ctx, in.Change); err != nil {
			return review.Message{}, err
		}
	}
	var m review.Message
	err := r.store.Update(ctx, func(tx Tx) error {
		th, c, err := loadThread(tx, in.Thread)
		if err != nil {
			return err
		}
		if want != "" && th.ChangeID != want {
			return inputErr("thread", ErrThreadNotFound)
		}
		if in.Mark != "" {
			was, ok, err := saidBefore(tx, msgID, by, th.ChangeID, in.Body)
			if err == nil && ok && was.ThreadID != th.ID {
				err = inputErr("mark", ErrSendMarkUsed)
			}
			if err != nil {
				return err
			}
			if ok {
				m = was
				m.OnSideOf(th)
				return nil
			}
		}
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return err
		}
		side, err := sideOf(tx, c, th)
		if err != nil {
			return err
		}
		if !by.IsUser() && !draftReachable(th, c, cms, side.Talk, by) {
			return inputErr("thread", ErrThreadNotFound)
		}
		if c.State == review.StateClosed {
			return review.ErrChangeClosed
		}
		now := r.now()
		if th.IsTalkThread(c) {
			if err := checkLocal(tx, c); err != nil {
				return err
			}
			if by.IsUser() {
				if err := r.handDrafts(tx, &th, c, cms, in.Show, now); err != nil {
					return err
				}
			}
		} else if by.IsUser() && !draftReachable(th, c, cms, side.Talk, anyAgent) {
			if !in.Show {
				return ErrThreadNotShown
			}
			if err := showThread(tx, th, cms, side.Viewer); err != nil {
				return err
			}
			// Shown, it must reach the agents now: a thread with nothing to show (only
			// outsiders' comments, a memo of another person's pull request) takes no word
			// the agent could not read nor answer.
			if cms, err = tx.Comments(th.ID); err != nil {
				return err
			}
			if !draftReachable(th, c, cms, side.Talk, anyAgent) {
				return ErrThreadNotReachable
			}
		}
		if m, err = review.NewMessage(msgID, th.ChangeID, by, review.MessageSay, in.Body, now); err != nil {
			return inputErr("body", err)
		}
		m.ThreadID = th.ID
		if p := th.Current; p != nil && !th.Outdated {
			m.Path, m.Line = p.Path, p.Line
		}
		m.OnSideOf(th)
		if err := tx.InsertMessage(m); err != nil {
			return err
		}
		if by.IsAgent() {
			return returnTurn(tx, by, c.ID, now)
		}
		return userSaid(tx, by, in.Lane, now, m)
	})
	if err != nil {
		return review.Message{}, err
	}
	return m, nil
}

// handDrafts makes ready local thread th (of change c, with its comments cms) for a word of
// the user's: its drafts of the user's are handed to the agent in the change's round now when
// show says so (ErrThreadHasDrafts when there are some and it does not), and it is opened
// again when it was resolved or addressed (the user did not take it as settled).
func (r *Review) handDrafts(tx Tx, th *review.Thread, c review.Change, cms []review.Comment, show bool, now time.Time) error {
	var drafts []review.Comment
	for _, cm := range cms {
		if cm.State == review.Draft && cm.Author.IsUser() {
			drafts = append(drafts, cm)
		}
	}
	if len(drafts) > 0 && !show {
		return ErrThreadHasDrafts
	}
	for _, cm := range drafts {
		cm.Send(c.Round, now)
		if err := tx.UpdateComment(cm); err != nil {
			return err
		}
	}
	if th.ReopenForUserReply(now) {
		return tx.UpdateThread(*th)
	}
	return nil
}

// showThread shows GitHub thread th's comments (cms) to the agent, as a request does
// (review.HandedComments, of viewer: the pull request's viewer), and takes its mark of not
// handing it off (design-thread.md 2.3). Another thread has nothing to show.
func showThread(tx Tx, th review.Thread, cms []review.Comment, viewer string) error {
	if !th.IsGitHub() {
		return nil
	}
	if th.Hold == review.HoldHold {
		th.Hold = review.HoldAuto
		if err := tx.SetThreadChoices(th); err != nil {
			return err
		}
	}
	return tx.ShowGitHubComments(th.ID, review.HandedComments(th, cms, viewer))
}

// ReadConversation moves where the user has read the change's conversation to upTo (the
// time of the last of the agents' words read; openspec/changes/archive/2026-12-22-agent-watch design-status.md
// 11.2): the user's only, the TUI's. It is only moved forward, and written only then: false
// when it was upTo or later already. A zero upTo is refused.
func (r *Review) ReadConversation(ctx context.Context, by actor.Actor, changeRef string, upTo time.Time) (bool, error) {
	if err := actor.Check(by, actor.OpReadConversation); err != nil {
		return false, err
	}
	if upTo.IsZero() {
		return false, inputErr("up_to", errNoReadTime)
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return false, err
	}
	var moved bool
	err = r.store.Update(ctx, func(tx Tx) error {
		if _, err := tx.Change(id); err != nil {
			return err
		}
		moved, err = tx.ReadConversation(id, upTo)
		return err
	})
	return moved, err
}

// keepProposal copies the proposal cur of thread th into the conversation as kind, by its
// agent and with its text (a discarded or an edited one), tied to the request cur was
// tied to (the dashboard's section 4 shows it under that request, design-agent.md 2・4 章).
func (r *Review) keepProposal(tx Tx, cur review.GHReply, th review.Thread, kind review.MessageKind, now time.Time) error {
	id, err := r.newID(review.PrefixMessage)
	if err != nil {
		return err
	}
	m, err := review.NewMessage(id, cur.ChangeID, cur.WrittenBy, kind, cur.Body, now)
	if err != nil {
		return err
	}
	if m.RequestID, err = tx.ReplyRequest(cur.ID); err != nil {
		return err
	}
	m.ThreadID = th.ID
	if th.Anchor != nil {
		m.Path, m.Line = th.Anchor.Path, th.Anchor.Line
	}
	m.ProposalKind, m.ProposalVersion = review.ProposalReply, max(cur.Version, 1)
	return tx.InsertMessage(m)
}

// AcceptSeen takes the agent's proposal on the thread threadRef names as it is (accepted and
// put in what to send, its writer kept), only as the user saw it, of body seen and version
// seenVersion: when the agent rewrote it since, it is refused (review.ErrProposalChanged
// for another body, review.ErrProposalMoved for another version) and nothing is accepted,
// so that what the user did not read is never taken (the TUI's a).
func (r *Review) AcceptSeen(ctx context.Context, by actor.Actor, threadRef, seen string, seenVersion int) (review.GHReply, error) {
	if err := actor.Check(by, actor.OpAcceptProposal); err != nil {
		return review.GHReply{}, err
	}
	var out review.GHReply
	err := r.store.Update(ctx, func(tx Tx) error {
		th, c, err := draftThread(tx, by, threadRef)
		if err != nil {
			return err
		}
		cur, busy, err := seenReply(tx, th, seenVersion)
		if err != nil {
			return err
		}
		if cur.Version != seenVersion {
			return review.ErrProposalMoved
		}
		if cur.Body != seen {
			return review.ErrProposalChanged
		}
		if err := cur.Accept(th, c, busy, r.now()); err != nil {
			return err
		}
		out = cur
		return tx.UpdateReply(cur)
	})
	return out, err
}

// EditAccept writes body over the agent's proposal on the thread threadRef names, of
// version seenVersion as the user read it (else review.ErrProposalMoved), and so accepts it
// (the user's e): the writer becomes the user, and the agent's text stays in the
// conversation (edited).
func (r *Review) EditAccept(ctx context.Context, by actor.Actor, threadRef, body string, seenVersion int) (review.GHReply, error) {
	if err := actor.Check(by, actor.OpAcceptProposal); err != nil {
		return review.GHReply{}, err
	}
	return r.draftReply(ctx, by, threadRef, body, &seenVersion, "")
}

// Discard throws the agent's proposal on the thread threadRef names away, of version
// seenVersion as the user read it (else review.ErrProposalMoved, and nothing changes; the
// user's x): its text goes to the conversation (discarded) and to the versions kept, and
// the draft is removed, so that the thread may have a new one, of the next version.
func (r *Review) Discard(ctx context.Context, by actor.Actor, threadRef string, seenVersion int) error {
	if err := actor.Check(by, actor.OpDiscardProposal); err != nil {
		return err
	}
	return r.store.Update(ctx, func(tx Tx) error {
		th, _, err := draftThread(tx, by, threadRef)
		if err != nil {
			return err
		}
		cur, busy, err := seenReply(tx, th, seenVersion)
		if err != nil {
			return err
		}
		if err := cur.CheckDiscardable(busy); err != nil {
			return err
		}
		if cur.Version != seenVersion {
			return review.ErrProposalMoved
		}
		if err := r.keepProposal(tx, cur, th, review.MessageDiscarded, r.now()); err != nil {
			return err
		}
		if err := tx.KeepVersion(review.ReplyVersionOf(cur)); err != nil {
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
// it, nor a writer of no known kind; and nothing said on a thread it does not reach
// (draftReachable), only counted (Hidden; openspec/changes/archive/2026-12-22-review-layout design-thread.md
// 2.1).
func (q *Query) Messages(ctx context.Context, viewer actor.Actor, changeRef, after string) (readmodel.Messages, error) {
	return q.ThreadMessages(ctx, viewer, changeRef, "", after)
}

// ThreadMessages are Messages, of thread threadRef only when it is not "" (those said on
// it; design-thread.md 5 章). A thread not of the change, or one an agent does not reach,
// is not found.
func (q *Query) ThreadMessages(ctx context.Context, viewer actor.Actor, changeRef, threadRef, after string) (readmodel.Messages, error) {
	id, err := q.messagesChange(ctx, changeRef, threadRef)
	if err != nil {
		return readmodel.Messages{}, err
	}
	if after == readmodel.MessagesFromStart {
		after = ""
	}
	var ms []review.Message
	var sc messageScope
	err = q.store.View(ctx, func(tx ReadTx) error {
		var err error
		if sc, err = scopeOf(tx, viewer, id, threadRef); err != nil {
			return err
		}
		ms, err = tx.Messages(id, after)
		return err
	})
	if errors.Is(err, review.ErrNoMessage) {
		return readmodel.Messages{}, inputErr("after", err)
	}
	if err != nil {
		return readmodel.Messages{}, err
	}
	out := readmodel.Messages{SchemaVersion: 1, ChangeID: string(id)}
	out.Messages, out.More, out.Hidden = sc.shownMessages(ms)
	return out, nil
}

// messagesChange is the change whose messages are read: changeRef's, or (changeRef "" and
// a thread named) the thread's, so that the thread alone names it.
func (q *Query) messagesChange(ctx context.Context, changeRef, threadRef string) (review.ChangeID, error) {
	if changeRef != "" || threadRef == "" {
		return q.changeID(ctx, changeRef)
	}
	var id review.ChangeID
	err := q.store.View(ctx, func(tx ReadTx) error {
		th, err := loadThreadOnly(tx, threadRef)
		id = th.ChangeID
		return err
	})
	return id, err
}

// messageScope is which messages of a change viewer is shown: those of writers it is shown
// (shownTo), on thread only when it is not "", and for an agent none said on a thread it
// does not reach (reach, nil for the user). left are the change's threads on lines before the
// change (LEFT), by id: a message said on one is shown with its side.
type messageScope struct {
	viewer actor.Actor
	thread review.ThreadID
	reach  map[review.ThreadID]bool
	left   map[review.ThreadID]review.Thread
}

// leftThreads are those of ths on lines before the change.
func leftThreads(ths []review.Thread) map[review.ThreadID]review.Thread {
	out := map[review.ThreadID]review.Thread{}
	for _, th := range ths {
		if th.Anchor != nil && th.Anchor.Side == anchor.Left {
			out[th.ID] = th
		}
	}
	return out
}

// scopeOf reads viewer's messageScope of change id, on thread threadRef ("" for all): a
// thread not of the change, or one an agent does not reach, is not found.
func scopeOf(tx ReadTx, viewer actor.Actor, id review.ChangeID, threadRef string) (messageScope, error) {
	sc := messageScope{viewer: viewer}
	if threadRef != "" {
		th, err := loadThreadOnly(tx, threadRef)
		if err != nil {
			return sc, err
		}
		if th.ChangeID != id {
			return sc, inputErr("thread", ErrThreadNotFound)
		}
		sc.thread = th.ID
	}
	if viewer.IsUser() {
		ths, err := tx.Threads(id)
		sc.left = leftThreads(ths)
		return sc, err
	}
	c, err := tx.Change(id)
	if err != nil {
		return sc, err
	}
	v, err := loadView(tx, c)
	if err != nil {
		return sc, err
	}
	sc.left = leftThreads(v.threads)
	sc.reach = make(map[review.ThreadID]bool, len(v.threads))
	for _, th := range v.threads {
		if draftReachable(th, c, v.comments[th.ID], v.talks[th.ID], viewer) {
			sc.reach[th.ID] = true
		}
	}
	if sc.thread != "" && !sc.reach[sc.thread] {
		return sc, inputErr("thread", ErrThreadNotFound)
	}
	return sc, nil
}

// in reports whether a message of author on thread th is of the scope, and whether it is
// left out only for being on a thread the agent does not reach (hidden).
func (sc messageScope) in(author actor.Actor, th review.ThreadID) (shown, hidden bool) {
	if !shownTo(sc.viewer, author) {
		return false, false
	}
	if sc.thread != "" && th != sc.thread {
		return false, false
	}
	if sc.reach != nil && th != "" && !sc.reach[th] {
		return false, true
	}
	return true, false
}

// of are ms of the scope (the order kept), and how many were hidden.
func (sc messageScope) of(ms []review.Message) ([]review.Message, int) {
	var out []review.Message
	hidden := 0
	for _, m := range ms {
		ok, h := sc.in(m.Author, m.ThreadID)
		if h {
			hidden++
		}
		if ok {
			out = append(out, m)
		}
	}
	return out, hidden
}

// shownMessages are ms as the scope's viewer is shown them (Messages), whether some were
// left out to keep an agent's answer small, and how many were hidden before that.
func (sc messageScope) shownMessages(ms []review.Message) ([]readmodel.Message, bool, int) {
	out := []readmodel.Message{}
	size, hidden := 0, 0
	for _, m := range ms {
		ok, h := sc.in(m.Author, m.ThreadID)
		if h {
			hidden++
		}
		if !ok {
			continue
		}
		// An agent's answer is kept within the MCP tool's limit: the rest is read with after.
		// The user's screen reads them all (it shows the last ones).
		size += listedBytes(m.Body, m.Path)
		if !sc.viewer.IsUser() && size > listBodyBudget && len(out) > 0 {
			return out, true, hidden
		}
		if th, ok := sc.left[m.ThreadID]; ok {
			m.OnSideOf(th)
		}
		out = append(out, readmodel.MessageOf(m))
	}
	return out, false, hidden
}

// shownTo reports whether viewer is shown a message of author: the user all, an agent only a
// user's, an agent's or yugao's own request (not agent:ask's, nor a writer of no known kind).
func shownTo(viewer, author actor.Actor) bool {
	return viewer.IsUser() || author.IsUser() || author.IsAgent() || author == actor.UserAuto
}

// MaxMessageWait is the longest WaitMessages waits (list_messages' wait_sec).
const MaxMessageWait = 600 * time.Second

var (
	tMessageWaitRange   = i18n.New("1〜600 秒です", "1 to 600 seconds")
	errMessageWaitRange = i18n.Errorf(tMessageWaitRange)
)

// WaitMessages waits, at most timeout (1 second to 10 minutes), until the user says or asks
// something (a user's say or request) after the message after, and returns the messages
// after it as Messages does, with Status said and Cursor the last one's id; Status timeout,
// no messages and Cursor the after used when none came (design-wait.md 2.3). after "" is
// the last message when called (from now), MessagesFromStart the conversation's start. An
// agent's message (the waiting agent's own included) does not end the wait. It reads on
// from the position after had when it started, so a message removed meanwhile does not stop
// it; it holds no transaction while it waits and stops when ctx is done. A user's word on a
// thread an agent does not reach does not end the agent's wait (it is not shown to it).
func (q *Query) WaitMessages(ctx context.Context, viewer actor.Actor, changeRef, after string, timeout time.Duration) (readmodel.Messages, error) {
	return q.WaitThreadMessages(ctx, viewer, changeRef, "", after, timeout)
}

// WaitThreadMessages is WaitMessages, of thread threadRef only when it is not "": it ends on
// the user's word on that thread, and returns what was said on it (design-thread.md 5 章).
// Which threads an agent reaches is read again at each look.
func (q *Query) WaitThreadMessages(ctx context.Context, viewer actor.Actor, changeRef, threadRef, after string, timeout time.Duration) (res readmodel.Messages, err error) {
	if timeout < MinWait || timeout > MaxMessageWait {
		return readmodel.Messages{}, inputErr("timeout", errMessageWaitRange)
	}
	id, err := q.messagesChange(ctx, changeRef, threadRef)
	if err != nil {
		return readmodel.Messages{}, err
	}
	var row int64
	var thread review.ThreadID
	cursor := after
	err = q.store.View(ctx, func(tx ReadTx) error {
		sc, err := scopeOf(tx, viewer, id, threadRef)
		if err != nil {
			return err
		}
		// The thread as its id, so that each look needs not resolve the reference again.
		thread, threadRef = sc.thread, string(sc.thread)
		switch after {
		case readmodel.MessagesFromStart:
		case "":
			// From the last row; the cursor is the last message viewer is shown (not an
			// agent:ask it is not to see, nor one on a thread it does not reach), or the start.
			row, cursor, err = tx.LastMessageRow(id, func(a actor.Actor, th review.ThreadID) bool {
				ok, _ := sc.in(a, th)
				return ok
			})
			if cursor == "" {
				cursor = readmodel.MessagesFromStart
			}
		default:
			row, err = tx.MessageRow(id, after)
		}
		return err
	})
	if errors.Is(err, review.ErrNoMessage) {
		return readmodel.Messages{}, inputErr("after", err)
	}
	if err != nil {
		return readmodel.Messages{}, err
	}
	end := q.watchStart(ctx, viewer, WatchViaMessages, "", id, timeout)
	defer func() { end(err != nil || res.Status != readmodel.MessagesSaid) }()
	look := func() (readmodel.Messages, bool, error) {
		out := readmodel.Messages{SchemaVersion: 1, ChangeID: string(id), Messages: []readmodel.Message{},
			Status: readmodel.MessagesTimeout, Cursor: cursor}
		var ms []review.Message
		var sc messageScope
		err := q.store.View(ctx, func(tx ReadTx) error {
			after, err := tx.MessagesAfterRow(id, row)
			if err != nil {
				return err
			}
			// The whole change is read only when there is a word to end the wait with: most
			// writes of the change are of something else (#273).
			if said, err := saidTo(tx, viewer, id, thread, after); err != nil || !said {
				return err
			}
			ms = after
			sc, err = scopeOf(tx, viewer, id, threadRef)
			return err
		})
		if err != nil {
			return out, false, err
		}
		// Only a word the viewer is shown ends the wait: one on another thread, or on a
		// thread an agent does not reach, does not.
		if mine, _ := sc.of(ms); !userSpoke(mine) {
			return out, false, nil
		}
		out.Messages, out.More, out.Hidden = sc.shownMessages(ms)
		out.Status, out.Cursor = readmodel.MessagesSaid, out.Messages[len(out.Messages)-1].ID
		return out, true, nil
	}
	return pollUntil(ctx, q, timeout, look)
}

// saidTo reports whether ms have a word that ends viewer's wait on change id (on thread only
// when it is not ""), as scopeOf and userSpoke tell it, reading but the threads the words
// are on. It is asked again on every write, so that a word on a thread an agent comes to
// reach later ends its wait then. A thread gone, or one an agent no longer reaches, is not
// found, as scopeOf has it.
func saidTo(tx ReadTx, viewer actor.Actor, id review.ChangeID, thread review.ThreadID, ms []review.Message) (bool, error) {
	c, err := tx.Change(id)
	if err != nil {
		return false, err
	}
	known := map[review.ThreadID]bool{}
	reached := func(ref review.ThreadID) (bool, error) {
		if ok, seen := known[ref]; seen {
			return ok, nil
		}
		th, err := tx.Thread(ref)
		if err != nil && !errors.Is(err, review.ErrNotFound) {
			return false, err
		}
		ok := err == nil && th.ChangeID == id
		if ok && !viewer.IsUser() {
			if ok, err = draftReached(tx, th, c, viewer); err != nil {
				return false, err
			}
		}
		known[ref] = ok
		return ok, nil
	}
	if thread != "" {
		if ok, err := reached(thread); err != nil {
			return false, err
		} else if !ok {
			return false, inputErr("thread", ErrThreadNotFound)
		}
	}
	for _, m := range ms {
		if !shownTo(viewer, m.Author) || thread != "" && m.ThreadID != thread || !userSpoke([]review.Message{m}) {
			continue
		}
		if m.ThreadID == "" || viewer.IsUser() {
			return true, nil
		}
		if ok, err := reached(m.ThreadID); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// draftReached is draftReachable of thread th of change c, read in tx. The change's talks are
// read only for a local thread none of whose comments viewer sees: nothing else asks them.
func draftReached(tx ReadTx, th review.Thread, c review.Change, viewer actor.Actor) (bool, error) {
	cms, err := tx.Comments(th.ID)
	if err != nil {
		return false, err
	}
	var talk review.ThreadTalk
	if !th.IsGitHub() && !anyVisible(cms, viewer) {
		if talk, err = threadTalk(tx, th, c); err != nil {
			return false, err
		}
	}
	return draftReachable(th, c, cms, talk, viewer), nil
}

// userSpoke reports whether a user said or asked something in ms, or accepted a plan (as it
// is or edited; openspec/changes/archive/2026-12-22-review-layout design-local.md 4 章): the record of a plan
// accepted is the user's doing though its writer is the plan's. The other records of
// proposals (a plan thrown away, a reply draft's) are not.
func userSpoke(ms []review.Message) bool {
	for _, m := range ms {
		switch {
		case m.Author.IsUser() && (m.Kind == review.MessageSay || m.Kind == review.MessageRequest):
			return true
		case m.Author == actor.UserAuto && m.Kind == review.MessageRequest:
			// yugao asked by the user's setting (#257): an agent that waits here, not for a
			// request, wakes too.
			return true
		case m.ProposalKind == review.ProposalPlan && (m.Kind == review.MessageAccepted || m.Kind == review.MessageEdited):
			return true
		}
	}
	return false
}

// listBodyBudget is the most body bytes an agent's list of messages or drafts carries, well
// within the MCP tool's 512 KiB result: past it, messages are left for a next read (More)
// and drafts are listed without their bodies (BodyOmitted).
const listBodyBudget = 384 << 10

// listedBytes is about what an item of body and path takes in the JSON answer: the strings
// as escaped (a "<" is 6 bytes) and room for the item's other fields.
func listedBytes(body, path string) int {
	n := 256
	for _, s := range []string{body, path} {
		b, err := json.Marshal(s)
		if err != nil {
			return n + 6*len(s)
		}
		n += len(b)
	}
	return n
}

// Drafts are the change's drafts to GitHub not sent, with their states as proposals. An
// agent (any viewer but user:tui) is shown those of the threads it reaches (draftReachable:
// the threads handed to it, the conversation and the line drafts' threads); the others are
// only counted.
func (q *Query) Drafts(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Drafts, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.Drafts{}, err
	}
	// The change and the requests its drafts answer (design-agent.md 3.1), in one reading.
	var v *changeView
	reqs := map[string]string{}
	err = q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if v, err = loadView(tx, c); err != nil {
			return err
		}
		for _, rp := range v.replies {
			if rp == nil {
				continue
			}
			if reqs[rp.ID], err = tx.ReplyRequest(rp.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return readmodel.Drafts{}, err
	}
	subjects := q.planFixSubjects(ctx, v)
	out := readmodel.Drafts{SchemaVersion: 1, ChangeID: string(v.change.ID), Drafts: []readmodel.DraftItem{}}
	size := 0
	add := func(it readmodel.DraftItem, body string) {
		if viewer != actor.UserTUI {
			size += listedBytes(body, it.Path.String())
			for _, f := range it.Fixes {
				size += listedBytes(f.Subject.String(), f.OID)
			}
			switch {
			case size <= listBodyBudget:
			case len(out.Drafts) > 0:
				it.Body, it.BodyOmitted, it.Fixes = termsafe.TextOf(""), true, nil
			default:
				// The first keeps its body (one is within the tool's limit), and its fixes
				// without their subjects, whose length nothing bounds.
				for i := range it.Fixes {
					it.Fixes[i].Subject = termsafe.TextOf("")
				}
			}
		}
		out.Drafts = append(out.Drafts, it)
	}
	for _, th := range v.threads {
		rp := v.replies[th.ID]
		plan, hasPlan := v.plans[th.ID]
		if rp == nil && !hasPlan {
			continue
		}
		if viewer != actor.UserTUI && !draftReachable(th, v.change, v.comments[th.ID], v.talks[th.ID], viewer) {
			out.Hidden++
			if rp != nil && hasPlan {
				out.Hidden++
			}
			continue
		}
		if rp != nil {
			it := draftItemOf(th, v.change, *rp, reqs[rp.ID])
			it.WithdrawSuggested = v.drafts[th.ID].suggestion != nil
			add(it, rp.Body)
		}
		if hasPlan {
			// The plan (design-thread.md 4.2), after the thread's reply draft.
			it := readmodel.DraftItem{Thread: string(th.ID), Kind: "plan", Version: plan.Version, Body: termsafe.TextOf(plan.Body),
				WrittenBy: termsafe.TextOf(string(plan.WrittenBy)), AuthorKind: string(plan.WrittenBy.Kind()),
				Proposal: string(plan.State), Request: plan.RequestID, Rewrite: planRewrite(plan, v.body)}
			if !plan.AcceptedAt.IsZero() {
				at := plan.AcceptedAt.UTC()
				it.AcceptedAt = &at
			}
			it.SetPlanFixes(v.links[th.ID], subjects)
			if th.Anchor != nil {
				it.Path, it.Line = termsafe.PathText(th.Anchor.Path), th.Anchor.Line
			}
			add(it, plan.Body)
		}
	}
	return out, nil
}

// planFixSubjects are the subjects of the commits linked after v's plans were accepted, read
// from git outside any transaction (git is not asked when there are none). The drafts are
// listed without them when git does not read.
func (q *Query) planFixSubjects(ctx context.Context, v *changeView) map[string]string {
	var oids []string
	seen := map[string]bool{}
	for id, p := range v.plans {
		for _, l := range review.FixesSince(v.links[id], p.AcceptedAt) {
			if !seen[l.OID] {
				seen[l.OID] = true
				oids = append(oids, l.OID)
			}
		}
	}
	if len(oids) == 0 {
		return nil
	}
	subjects, err := q.git.Subjects(ctx, oids)
	if err != nil {
		return nil
	}
	return subjects
}

// draftItemOf is reply draft rp of thread th of change c as listed, tied to request req.
func draftItemOf(th review.Thread, c review.Change, rp review.GHReply, req string) readmodel.DraftItem {
	it := readmodel.DraftItem{Thread: string(th.ID), ReplyID: rp.ID, Body: termsafe.TextOf(rp.Body),
		WrittenBy: termsafe.TextOf(string(rp.WrittenBy)), AuthorKind: string(rp.WrittenBy.Kind()),
		Proposal: string(rp.ProposalState()), Picked: rp.Picked, Memo: rp.Memo, Request: req, Version: max(rp.Version, 1)}
	switch {
	case th.IsGitHub() && th.GH.Subject == review.SubjectConversation:
		it.Kind = "review_body"
	case th.IsGitHub():
		it.Kind = "thread_reply"
		it.Path = termsafe.PathText(th.GH.Path)
	case th.IsOwnLineThread(c):
		it.Kind = "memo"
	default:
		it.Kind = "line"
	}
	if th.Anchor != nil {
		it.Path, it.Line = termsafe.PathText(th.Anchor.Path), th.Anchor.Line
	}
	return it
}
