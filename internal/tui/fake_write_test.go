package tui

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// fakeReview is the use cases' writes of a thread and of the turn on a fakeQuery's
// changes (#147 段 6c), for the tests of keys and screens: no wire, no git, no store.
// The writes are the domain's (review.NewComment, Comment.Send, Thread.Resolve,
// Change.HandOff, ...) on the domain's thread, comments and change, and the fakeQuery
// reads them as the store's are read (readmodel.FromThread): what a key wrote shows as the
// real one would.
//
// It takes AddComment, Reply, EditDraft, DeleteDraft, Resolve, Reopen, HandOff and
// TakeBack. A write it does not take is the nil interface's: a call panics, so a test
// that reaches past what the fake holds fails instead of passing on nothing.
//
// It is kept to the real writes by TestFakeWritesMatchWire (fake_wire_test.go): the same
// writes on the fake and on wire leave the same threads, comments, turn and round, and
// fail with the same errors.
type fakeReview struct {
	Threads
	q *fakeQuery
}

// fakeIDs numbers the fakes' threads and comments.
var fakeIDs atomic.Int64

func fakeID(prefix string) string { return fmt.Sprintf("%s%012d", prefix, fakeIDs.Add(1)) }

// fakeThread is a thread the writes made: the domain's thread and its comments, oldest
// first.
type fakeThread struct {
	th   review.Thread
	cms  []review.Comment
	says []review.Message // the words said on it (StartThread, Say)
}

// writes are the fake's writes on q.
func (q *fakeQuery) writes() *fakeReview { return &fakeReview{q: q} }

// change is c as the domain has it (made from its overview on the first write).
func (c *fakeChange) change() *review.Change {
	if c.chg == nil {
		c.chg = &review.Change{ID: review.ChangeID(c.ov.ID), Role: review.Role(c.ov.Role), BaseBranch: string(c.ov.Base), HeadBranch: string(c.ov.Head), BaseOID: c.ov.BaseOID,
			HeadOID: c.ov.HeadOID, ReviewedOID: c.ov.ReviewedOID, Turn: review.Turn(c.ov.Turn), Round: c.ov.Round,
			State: review.State(c.ov.State), Title: string(c.ov.Title), Body: string(c.ov.Body), CreatedBy: actor.Actor(c.ov.CreatedBy),
			UpdatedAt: c.ov.UpdatedAt, Refs: refsOfSummary(c.ov.ChangeSummary)}
	}
	return c.chg
}

// current is c's overview with what the writes made, as the user reads it.
func (c *fakeChange) current() readmodel.Overview {
	ov := c.ov
	ov.Threads = append([]readmodel.Thread{}, c.ov.Threads...)
	for _, ft := range c.dom {
		// The store reads a local comment as seen (comments.seen is 1 unless a sync of
		// GitHub's writes 0), which the thread's new mark goes by while it has no marks.
		cms := append([]review.Comment{}, ft.cms...)
		for i := range cms {
			if !cms[i].IsGitHub() {
				cms[i].Seen = true
			}
		}
		side := c.side(ft)
		th := readmodel.FromThread(ft.th, cms, me, side)
		th.Reached = c.reaches(ft.th, cms, side.Talk)
		th.Messages = side.Talk.Says() // the user reads the count of every thread (app's changeView.thread)
		ov.Threads = append(ov.Threads, th)
	}
	if ch := c.chg; ch != nil {
		ov.Turn, ov.Round, ov.ReviewedOID, ov.UpdatedAt = string(ch.Turn), ch.Round, ch.ReviewedOID, ch.UpdatedAt.UTC()
		ov.State, ov.ClosedBy = string(ch.State), termsafe.String(ch.ClosedBy)
		ov.Refs, ov.RefsBy = ch.Refs.Values(), nil
		for _, x := range ch.Refs {
			if ov.RefsBy == nil {
				ov.RefsBy = map[string]string{}
			}
			ov.RefsBy[x.Key] = string(x.By)
		}
		ov.HandedOffAt = time.Time{}
		if r := c.open(); r != nil && ch.Turn == review.TurnAgent {
			ov.HandedOffAt = r.HandedOffAt.UTC()
		}
		for i := len(c.rounds) - 1; i >= 0; i-- {
			if r := c.rounds[i]; r.Closed() {
				ov.Returned = r.Returned() && r.Number == ch.Round && ch.Turn == review.TurnUser
				if r.ClosedBy == review.ClosedByRequest && !r.Returned() {
					ov.LastRoundMessage, ov.LastRound = termsafe.TextOf(r.Message), r.Number
				}
				break
			}
		}
	}
	return ov
}

// side is what the rules of thread ft read besides it, as app's loadView gives it: on one's
// own change a local thread is a talk (no says: the fake writes none).
func (c *fakeChange) side(ft *fakeThread) review.GHSide {
	t := review.ThreadTalk{Local: ft.th.IsTalkThread(*c.change())}
	for i, m := range ft.says {
		if m.Author.IsUser() {
			t.UserSays, t.UserAt = t.UserSays+1, m.CreatedAt
			if t.First == nil {
				t.First = &ft.says[i]
			}
		} else {
			t.AgentSays, t.AgentAt = t.AgentSays+1, m.CreatedAt
		}
	}
	return review.GHSide{Talk: t}
}

// reaches is app's draftReachable for any agent (agent:cli): whether the agents reach
// thread th of c, with comments cms and talk. A comment sent (or the agent's own draft), a
// GitHub one handed to it, or a local talk thread the user said a word on; on another
// person's pull request, not its conversation nor a line draft's empty thread.
func (c *fakeChange) reaches(th review.Thread, cms []review.Comment, talk review.ThreadTalk) bool {
	ch := c.change()
	conv := th.IsGitHub() && th.GH.Subject == review.SubjectConversation
	if ch.IsTheirs() && (conv || !th.IsGitHub() && len(cms) == 0) {
		return true
	}
	reach := talk.Local && !th.IsGitHub() && talk.UserSays > 0
	handed := false
	for i := range cms {
		reach = reach || cms[i].VisibleTo(actor.AgentCLI)
		handed = handed || cms[i].IsGitHub() && cms[i].AgentVisible
	}
	return reach && (!th.IsGitHub() || handed)
}

// returnTurn is app's returnTurn: the turn comes back once no local thread awaits the agent.
func (c *fakeChange) returnTurn() {
	waiting := 0
	for _, ft := range c.dom {
		if review.NeedsAgent(ft.th, ft.cms, c.side(ft)) {
			waiting++
		}
	}
	c.change().ReturnTurn(c.open(), waiting, time.Now())
}

// open is c's open round (nil: none).
func (c *fakeChange) open() *review.Round {
	if n := len(c.rounds); n > 0 && !c.rounds[n-1].Closed() {
		return &c.rounds[n-1]
	}
	return nil
}

// thread finds the thread id among q's changes' (q.mu held).
func (q *fakeQuery) thread(id string) (*fakeChange, int, error) {
	for _, c := range q.changes {
		for i, ft := range c.dom {
			if string(ft.th.ID) == id {
				return c, i, nil
			}
		}
	}
	return nil, 0, &app.InputError{Field: "thread", Err: app.ErrThreadNotFound}
}

// update runs fn on q as one write (q.mu held; data_version moves when fn writes).
func (w *fakeReview) update(by actor.Actor, op actor.Op, fn func() error) error {
	if err := actor.Check(by, op); err != nil {
		return err
	}
	w.q.mu.Lock()
	defer w.q.mu.Unlock()
	if err := fn(); err != nil {
		return err
	}
	w.q.version.Add(1)
	return nil
}

// diffFiles is c's diff as anchor.Validate reads it.
func (c *fakeChange) diffFiles() []anchor.File {
	var out []anchor.File
	for _, f := range c.diff.Files {
		af := anchor.File{Path: string(f.Path)}
		for _, h := range f.Hunks {
			af.Hunks = append(af.Hunks, anchor.Hunk{OldStart: h.OldStart, OldLines: h.OldLines, NewStart: h.NewStart, NewLines: h.NewLines})
		}
		out = append(out, af)
	}
	return out
}

func (w *fakeReview) AddComment(_ context.Context, by actor.Actor, in app.CommentInput) (th review.Thread, err error) {
	err = w.update(by, actor.OpComment, func() error {
		if err := review.ValidateCommentBody(in.Body); err != nil {
			return &app.InputError{Field: "body", Err: err}
		}
		c, err := w.q.find(in.Change)
		if err != nil {
			return err
		}
		now := time.Now()
		if th, err = c.newThread(by, in, now); err != nil {
			return err
		}
		cm, err := review.NewComment(review.CommentID(fakeID("cm_")), th.ID, by, in.Body, c.change().Round, now)
		if err != nil {
			return &app.InputError{Field: "body", Err: err}
		}
		c.dom = append(c.dom, &fakeThread{th: th, cms: []review.Comment{cm}})
		return nil
	})
	return th, err
}

// StartThread is app's: a local thread of one's own change and its first say, no comment
// (openspec/changes/archive/2026-12-22-review-layout design-local.md 3 章).
func (w *fakeReview) StartThread(_ context.Context, by actor.Actor, in app.CommentInput) (th review.Thread, m review.Message, err error) {
	err = w.update(by, actor.OpStartThread, func() error {
		c, err := w.q.find(in.Change)
		if err != nil {
			return err
		}
		now := time.Now()
		if th, err = c.newThread(by, in, now); err != nil {
			return err
		}
		if c.change().IsTheirs() {
			return &app.InputError{Field: "change", Err: errors.New("theirs")}
		}
		if m, err = review.NewMessage(fakeID("ms_"), th.ChangeID, by, review.MessageSay, in.Body, now); err != nil {
			return &app.InputError{Field: "body", Err: err}
		}
		m.ThreadID = th.ID
		if p := th.Current; p != nil {
			m.Path, m.Line = p.Path, p.Line
		}
		c.dom = append(c.dom, &fakeThread{th: th, says: []review.Message{m}})
		c.msgs = append(c.msgs, readmodel.MessageOf(m))
		return nil
	})
	return th, m, err
}

// Say is app's on a thread only (the change's conversation is convWrites', agent_test.go):
// on a local thread of one's own change the user's word is written at once (its drafts
// handed with Show, else ErrThreadHasDrafts); on another the agent must reach it (Show:
// it is shown first, else ErrThreadNotShown).
func (w *fakeReview) Say(_ context.Context, by actor.Actor, in app.SayInput) (m review.Message, err error) {
	err = w.update(by, actor.OpSay, func() error {
		c, i, err := w.q.thread(in.Thread)
		if err != nil {
			return err
		}
		if err := review.ValidateCommentBody(in.Body); err != nil {
			return &app.InputError{Field: "body", Err: err}
		}
		if in.Show && !by.IsUser() {
			return actor.ErrUserOnly
		}
		ft := c.dom[i]
		ch := c.change()
		if ch.State == review.StateClosed {
			return review.ErrChangeClosed
		}
		if ft.th.IsTalkThread(*ch) {
			if err := ch.CheckLocal(""); err != nil {
				return err
			}
			drafts := false
			for j := range ft.cms {
				drafts = drafts || ft.cms[j].State == review.Draft && ft.cms[j].Author.IsUser()
			}
			if drafts && !in.Show {
				return app.ErrThreadHasDrafts
			}
			for j := range ft.cms {
				if ft.cms[j].State == review.Draft && ft.cms[j].Author.IsUser() {
					ft.cms[j].Send(ch.Round, time.Now())
				}
			}
			ft.th.ReopenForUserReply(time.Now())
		} else if by.IsUser() && !c.reaches(ft.th, ft.cms, c.side(ft).Talk) {
			if !in.Show {
				return app.ErrThreadNotShown
			}
			// Shown as app's showThread: the GitHub comments handed to the agent.
			if ft.th.IsGitHub() {
				for _, id := range review.HandedComments(ft.th, ft.cms, "") {
					for j := range ft.cms {
						if ft.cms[j].ID == id {
							ft.cms[j].AgentVisible = true
						}
					}
				}
			}
			if !c.reaches(ft.th, ft.cms, c.side(ft).Talk) {
				return app.ErrThreadNotReachable
			}
		}
		if m, err = review.NewMessage(fakeID("ms_"), ch.ID, by, review.MessageSay, in.Body, time.Now()); err != nil {
			return &app.InputError{Field: "body", Err: err}
		}
		m.ThreadID = ft.th.ID
		if p := ft.th.Current; p != nil && !ft.th.Outdated {
			m.Path, m.Line = p.Path, p.Line
		}
		ft.says = append(ft.says, m)
		c.msgs = append(c.msgs, readmodel.MessageOf(m))
		if by.IsAgent() {
			c.returnTurn()
		}
		return nil
	})
	return m, err
}

// newThread is a thread on c as in says (its place checked as app's prepareThread does),
// with room on the change and the round trip going on (c.mu held).
func (c *fakeChange) newThread(by actor.Actor, in app.CommentInput, now time.Time) (th review.Thread, err error) {
	ch := c.change()
	if err := ch.CheckLocal(""); err != nil {
		return th, err
	}
	th = review.Thread{ID: review.ThreadID(fakeID("th_")), ChangeID: ch.ID, State: review.ThreadOpen, CreatedBy: by, CreatedAt: now, UpdatedAt: now}
	err = func() error {
		switch {
		case in.Path != "":
			if in.Line == 0 {
				return &app.InputError{Field: "line", Err: errors.New("no line")}
			}
			side, start := anchor.Side(in.Side), in.StartLine
			if side == "" {
				side = anchor.Right
			}
			if start == 0 {
				start = in.Line
			}
			if in.HeadOID != "" && in.HeadOID != ch.HeadOID {
				return &app.InputError{Field: "line", Err: app.ErrDiffMoved}
			}
			a := anchor.Anchor{Path: in.Path, Side: side, StartLine: start, Line: in.Line, CommitOID: ch.HeadOID}
			if err := anchor.Validate(a, c.diffFiles()); err != nil {
				field := "line"
				if errors.Is(err, anchor.ErrNotInDiff) {
					field = "path"
				} else if errors.Is(err, anchor.ErrBadSide) {
					field = "side"
				}
				return &app.InputError{Field: field, Err: err}
			}
			th.Anchor, th.BaseOID = &a, ch.BaseOID
			th.Current = &review.Position{Path: a.Path, StartLine: a.StartLine, Line: a.Line}
		case in.Line != 0 || in.StartLine != 0 || in.Side != "":
			return &app.InputError{Field: "path", Err: errors.New("a line without a path")}
		}
		if len(c.ov.Threads)+len(c.dom) >= review.MaxThreadsPerChange {
			return review.ErrTooManyThreads
		}
		return nil
	}()
	return th, err
}

func (w *fakeReview) Reply(_ context.Context, by actor.Actor, threadRef, body string) (cm review.Comment, err error) {
	err = w.update(by, actor.OpComment, func() error {
		if err := review.ValidateCommentBody(body); err != nil {
			return &app.InputError{Field: "body", Err: err}
		}
		c, i, err := w.q.thread(threadRef)
		if err != nil {
			return err
		}
		ft := c.dom[i]
		visible := false
		for j := range ft.cms {
			visible = visible || ft.cms[j].VisibleTo(by)
		}
		if !visible {
			return &app.InputError{Field: "thread", Err: app.ErrThreadNotFound}
		}
		ch := c.change()
		if err := ch.CheckLocal(""); err != nil {
			return err
		}
		if len(ft.cms) >= review.MaxCommentsPerThread {
			return review.ErrTooManyComments
		}
		if cm, err = review.NewComment(review.CommentID(fakeID("cm_")), ft.th.ID, by, body, ch.Round, time.Now()); err != nil {
			return &app.InputError{Field: "body", Err: err}
		}
		ft.cms = append(ft.cms, cm)
		if by.IsAgent() {
			c.returnTurn()
		}
		return nil
	})
	return cm, err
}

// draft finds the comment id, a draft of by's on a change that may still change.
func (q *fakeQuery) draft(by actor.Actor, id string) (*fakeChange, *fakeThread, int, error) {
	for _, c := range q.changes {
		for _, ft := range c.dom {
			for j := range ft.cms {
				if string(ft.cms[j].ID) != id {
					continue
				}
				if !ft.cms[j].VisibleTo(by) {
					break
				}
				if err := ft.cms[j].CheckDraftOf(by); err != nil {
					return nil, nil, 0, err
				}
				return c, ft, j, c.change().CheckLocal("")
			}
		}
	}
	return nil, nil, 0, &app.InputError{Field: "comment", Err: app.ErrCommentNotFound}
}

func (w *fakeReview) EditDraft(_ context.Context, by actor.Actor, commentRef, body string) (cm review.Comment, err error) {
	err = w.update(by, actor.OpEditDraft, func() error {
		_, ft, j, err := w.q.draft(by, commentRef)
		if err != nil {
			return err
		}
		if err := ft.cms[j].Edit(by, body, time.Now()); err != nil {
			return &app.InputError{Field: "body", Err: err}
		}
		cm = ft.cms[j]
		return nil
	})
	return cm, err
}

func (w *fakeReview) DeleteDraft(_ context.Context, by actor.Actor, commentRef string) (gone bool, err error) {
	err = w.update(by, actor.OpDeleteDraft, func() error {
		c, ft, j, err := w.q.draft(by, commentRef)
		if err != nil {
			return err
		}
		ft.cms = append(ft.cms[:j:j], ft.cms[j+1:]...)
		if len(ft.cms) == 0 {
			gone = true
			for i := range c.dom {
				if c.dom[i] == ft {
					c.dom = append(c.dom[:i:i], c.dom[i+1:]...)
					break
				}
			}
		}
		return nil
	})
	return gone, err
}

// threadOp applies fn to the thread ref on a change that may still change.
func (w *fakeReview) threadOp(by actor.Actor, op actor.Op, ref string, fn func(*review.Thread) error) (th review.Thread, err error) {
	err = w.update(by, op, func() error {
		c, i, err := w.q.thread(ref)
		if err != nil {
			return err
		}
		if err := c.change().CheckLocal(""); err != nil {
			return err
		}
		t := c.dom[i].th
		if err := fn(&t); err != nil {
			return err
		}
		c.dom[i].th, th = t, t
		if op == actor.OpResolve {
			c.returnTurn()
		}
		return nil
	})
	return th, err
}

func (w *fakeReview) Resolve(_ context.Context, by actor.Actor, ref string) (review.Thread, error) {
	return w.threadOp(by, actor.OpResolve, ref, func(th *review.Thread) error { return th.Resolve(time.Now()) })
}

func (w *fakeReview) Reopen(_ context.Context, by actor.Actor, ref string) (review.Thread, error) {
	return w.threadOp(by, actor.OpReopen, ref, func(th *review.Thread) error { return th.Reopen(time.Now()) })
}

// Refresh (ctrl+r) reads the head again: the fakes' head moves only by moveHead, so it
// reads nothing new.
func (w *fakeReview) Refresh(context.Context, actor.Actor, string) ([]string, error) {
	return nil, nil
}

func (w *fakeReview) HandOff(_ context.Context, by actor.Actor, ref string) (round review.Round, err error) {
	err = w.update(by, actor.OpHandOff, func() error {
		c, err := w.q.find(ref)
		if err != nil {
			return err
		}
		ch := c.change()
		if err := ch.CheckLocal(""); err != nil {
			return err
		}
		work := false
		for _, ft := range c.dom {
			for _, cm := range ft.cms {
				work = work || cm.State == review.Draft && cm.Author.IsUser()
			}
			work = work || review.NeedsAgent(ft.th, ft.cms, c.side(ft))
		}
		next := *ch
		now := time.Now()
		if round, err = next.HandOff(work, now); err != nil {
			return err
		}
		*ch = next
		for _, ft := range c.dom {
			sent := false
			for j := range ft.cms {
				if ft.cms[j].State == review.Draft && ft.cms[j].Author.IsUser() {
					ft.cms[j].Send(round.Number, now)
					sent = true
				}
			}
			if sent {
				ft.th.ReopenForUserReply(now)
			}
		}
		c.rounds = append(c.rounds, round)
		return nil
	})
	return round, err
}

// moved is app's check of the round asked about: whether it is still the agent's turn.
func (w *fakeReview) moved(ref string, round int) (agents bool, err error) {
	w.q.mu.Lock()
	defer w.q.mu.Unlock()
	c, err := w.q.find(ref)
	if err != nil {
		return false, err
	}
	if c.current().Round != round {
		return false, app.ErrRoundMoved
	}
	return c.current().Turn == "agent", nil
}

// TakeBackRound and HandOffAgain are in two steps here, not in one transaction as app's:
// nothing else writes between them in these tests.
func (w *fakeReview) TakeBackRound(ctx context.Context, by actor.Actor, ref string, round int) (bool, error) {
	agents, err := w.moved(ref, round)
	if err != nil || !agents {
		return false, err
	}
	return true, w.TakeBack(ctx, by, ref)
}

func (w *fakeReview) HandOffAgain(ctx context.Context, by actor.Actor, ref string, round int) (review.Round, error) {
	agents, err := w.moved(ref, round)
	if err != nil {
		return review.Round{}, err
	}
	if !agents {
		return w.HandOff(ctx, by, ref)
	}
	seen := w.q.fakeOverview(ref).ReviewedOID
	if err := w.TakeBack(ctx, by, ref); err != nil {
		return review.Round{}, err
	}
	r, err := w.HandOff(ctx, by, ref)
	if err == nil {
		w.q.write(ref, func(c *fakeChange) { c.change().ReviewedOID = seen })
	}
	return r, err
}

func (w *fakeReview) TakeBack(_ context.Context, by actor.Actor, ref string) error {
	return w.update(by, actor.OpTakeBack, func() error {
		c, err := w.q.find(ref)
		if err != nil {
			return err
		}
		ch := c.change()
		next := *ch
		var r *review.Round
		if o := c.open(); o != nil {
			cp := *o
			r = &cp
		}
		if err := next.TakeBack(r, time.Now()); err != nil {
			return err
		}
		*ch = next
		*c.open() = *r
		return nil
	})
}

// SetRefs writes a change's references as app's SetRefs does (review.PlanRefs); calls
// counts the calls (a test sees a write that should not have been made).
func (w *fakeReview) SetRefs(_ context.Context, by actor.Actor, ref string, in review.RefsInput) (review.Change, error) {
	var out review.Change
	err := w.update(by, actor.OpSetRefs, func() error {
		w.q.refsCalls++
		c, err := w.q.find(ref)
		if err != nil {
			return err
		}
		ch := c.change()
		next, err := review.PlanRefs(ch.Refs, by.Kind(), in)
		if err != nil {
			return err
		}
		ch.Refs = next
		out = *ch
		return nil
	})
	return out, err
}

// Close closes a change of the fake's (no pull request, nothing approved: CheckClosable's
// open change).
func (w *fakeReview) Close(_ context.Context, by actor.Actor, ref string) error {
	return w.update(by, actor.OpClose, func() error {
		c, err := w.q.find(ref)
		if err != nil {
			return err
		}
		next := *c.change()
		if err := next.CheckClosable("", false, false); err != nil {
			return err
		}
		if err := next.Close(time.Now()); err != nil {
			return err
		}
		next.ClosedBy = string(by)
		*c.chg = next
		return nil
	})
}

// The agent's writes, as another process makes them (data_version moves).

// moveHead moves the change id's head to oid with the diff files (the agent's new commit,
// read again: Review.Refresh's part that the TUI sees).
func (q *fakeQuery) moveHead(id, oid string, files []readmodel.DiffFile) {
	q.write(id, func(c *fakeChange) {
		c.change().HeadOID = oid
		c.ov.HeadOID = oid
		c.diff.Files = files
	})
}

// markAddressed is the agent's "dealt with" on the thread id, with its comment body (no
// fix commits: those are git's).
func (q *fakeQuery) markAddressed(id, body string) error {
	return q.writes().update(agent, actor.OpMarkAddressed, func() error {
		if err := review.ValidateCommentBody(body); err != nil {
			return &app.InputError{Field: "body", Err: err}
		}
		c, i, err := q.thread(id)
		if err != nil {
			return err
		}
		ft := c.dom[i]
		visible := false
		for j := range ft.cms {
			visible = visible || ft.cms[j].VisibleTo(agent)
		}
		if !visible {
			return &app.InputError{Field: "thread", Err: app.ErrThreadNotFound}
		}
		ch := c.change()
		if err := ch.CheckLocal(""); err != nil {
			return err
		}
		if len(ft.cms) >= review.MaxCommentsPerThread {
			return review.ErrTooManyComments
		}
		th := ft.th
		now := time.Now()
		if err := th.MarkAddressed(now); err != nil {
			return err
		}
		cm, err := review.NewComment(review.CommentID(fakeID("cm_")), th.ID, agent, body, ch.Round, now)
		if err != nil {
			return &app.InputError{Field: "body", Err: err}
		}
		ft.th, ft.cms = th, append(ft.cms, cm)
		c.returnTurn()
		return nil
	})
}

// agentComment is the agent's thread on the whole change id with body (sent at once).
func (q *fakeQuery) agentComment(id, body string) string {
	th, err := q.writes().AddComment(context.Background(), agent, app.CommentInput{Change: id, Body: body})
	if err != nil {
		panic(err)
	}
	return string(th.ID)
}

// agentReply is the agent's reply on the thread id.
func (q *fakeQuery) agentReply(id, body string) {
	if _, err := q.writes().Reply(context.Background(), agent, id, body); err != nil {
		panic(err)
	}
}

// requestReview is the agent's request of a review on the change id, with message.
func (q *fakeQuery) requestReview(id, message string) {
	if err := q.tryRequest(id, message); err != nil {
		panic(err)
	}
}

// tryRequest is requestReview's write, with its error.
func (q *fakeQuery) tryRequest(id, message string) error {
	w := q.writes()
	return w.update(agent, actor.OpRequestReview, func() error {
		if err := review.ValidateMessage(message); err != nil {
			return &app.InputError{Field: "message", Err: err}
		}
		c, err := q.find(id)
		if err != nil {
			return err
		}
		ch := c.change()
		next := *ch
		if n := len(c.rounds); n > 0 && ch.Turn == review.TurnUser && c.rounds[n-1].Returned() {
			return ch.AddRequest(&c.rounds[n-1], message, time.Now())
		}
		var r *review.Round
		if o := c.open(); o != nil {
			cp := *o
			r = &cp
		}
		if err := next.RequestReview(r, message, time.Now()); err != nil {
			return err
		}
		*ch = next
		*c.open() = *r
		return nil
	})
}

// fakeThreads are the threads of the change id as the user reads them (the store's, for
// a test's checks).
func (q *fakeQuery) fakeThreads(id string) []readmodel.Thread {
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(id)
	if err != nil {
		panic(err)
	}
	return c.current().Threads
}

// fakeOverview is the change id's overview as the user reads it.
func (q *fakeQuery) fakeOverview(id string) readmodel.Overview {
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(id)
	if err != nil {
		panic(err)
	}
	return withCounts(c.current())
}

// writeOptions are the TUI's options on the fakes: it reads q and writes through q's
// writes.
func (q *fakeQuery) writeOptions() Options {
	return Options{Review: q.writes(), Query: q, DataVersion: q.DataVersion, Now: time.Now}
}

// errText is err's kind for a comparison: the sentinel or the input error's field and
// sentinel, without the text.
func errKind(err error) string {
	if err == nil {
		return "nil"
	}
	var in *app.InputError
	field := ""
	if errors.As(err, &in) {
		field = in.Field + ":"
	}
	for _, s := range []error{review.ErrNothingToHandOff, review.ErrAgentTurn, review.ErrUserTurn, review.ErrNoOpenRound,
		review.ErrChangeClosed, review.ErrAlreadyResolved, review.ErrAlreadyAddressed, review.ErrAlreadyOpen, review.ErrNotDraft, review.ErrNotYourDraft,
		review.ErrBodyEmpty, review.ErrBodyTooLong, review.ErrNotUTF8, review.ErrTooManyThreads, review.ErrTooManyComments,
		app.ErrThreadNotFound, app.ErrCommentNotFound, app.ErrDiffMoved, app.ErrRoundMoved, anchor.ErrNotInDiff, anchor.ErrOutsideHunk,
		anchor.ErrBadRange, anchor.ErrBadSide, actor.ErrUserOnly, actor.ErrAgentOnly, actor.ErrTUIOnly} {
		if errors.Is(err, s) {
			return field + s.Error()
		}
	}
	return field + "other"
}
