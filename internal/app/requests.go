package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// What the user asks an agent (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 3 章, decision
// 1 A): the user asks (Request) and cancels (Cancel); an agent connected over MCP or the
// CLI waits for one (Query.WaitRequests), takes one queued (Take: one agent only) and ends
// the one it took (Finish). The threads asked about are handed to the agent as a hand-off
// hands them: their comments of the repository's people (a bot's or an outsider's only
// when the user gave the thread), never a thread the user holds back.

var (
	tRequestThreadHeld        = i18n.New("agent に渡さない印のスレッドは頼めません", "a thread held back from the agent cannot be asked about")
	errRequestThreadHeld      = i18n.Errorf(tRequestThreadHeld)
	tRequestThreadNotGitHub   = i18n.New("対象にできるのは GitHub のスレッドだけです", "only GitHub threads can be asked about")
	errRequestThreadNotGitHub = i18n.Errorf(tRequestThreadNotGitHub)
	tRequestThreadNotLocal    = i18n.New("PR の前に直すのを頼めるのは、この変更のローカルのスレッドだけです", "before the pull request, a fix is asked on the change's local threads only")
	errRequestThreadNotLocal  = i18n.Errorf(tRequestThreadNotLocal)
	tRequestThreadResolved    = i18n.New("解決したスレッドは対象にできません", "a resolved thread cannot be asked about")
	errRequestThreadResolved  = i18n.Errorf(tRequestThreadResolved)
	tRequestThreadAbout       = i18n.New("題・本文のスレッドは、コミットで直すのを頼めません。スレッドの会話で頼んでください",
		"a thread about the title or the body is not fixed by a commit; ask on the thread itself")
	errRequestThreadAbout = i18n.Errorf(tRequestThreadAbout)
)

// RequestInput is what the user asks: the change, the kind (reply, fix, review), the
// threads (ids, none for a review) and a note (up to 2 KiB).
type RequestInput struct {
	Change  string
	Kind    string
	Threads []string
	Note    string
	// Show is the user's yes to handing the drafts of the user's on the local threads of a
	// fix before the pull request (ErrThreadHasDrafts without it, as SayInput.Show).
	Show bool
	// Lane is the lane of the TUI the user asked from: put on the change when it has none
	// (an agent's lane is not changed; openspec/changes/archive/2026-12-22-agent-watch design-wait.md 3.3).
	Lane review.Lane
}

// Request asks an agent: the request is queued, the threads are handed to the agent, and
// the request is kept in the conversation as the user's message.
func (r *Review) Request(ctx context.Context, by actor.Actor, in RequestInput) (review.Request, error) {
	if err := actor.Check(by, actor.OpRequest); err != nil {
		return review.Request{}, err
	}
	kind := review.RequestKind(in.Kind)
	if !review.ValidRequestKind(kind) {
		return review.Request{}, inputErr("kind", review.ErrRequestKind)
	}
	if err := review.ValidateRequestNote(in.Note); err != nil {
		return review.Request{}, inputErr("note", err)
	}
	if len(in.Threads) > review.MaxRequestThreads {
		return review.Request{}, inputErr("threads", review.ErrRequestThreads)
	}
	if err := checkLane(in.Lane); err != nil {
		return review.Request{}, err
	}
	var ths []review.ThreadID
	seen := map[review.ThreadID]bool{}
	for _, s := range in.Threads {
		id, err := review.ParseThreadID(s)
		if err != nil {
			return review.Request{}, inputErr("threads", ErrThreadNotFound)
		}
		if !seen[id] {
			seen[id] = true
			ths = append(ths, id)
		}
	}
	id, err := r.changeID(ctx, in.Change)
	if err != nil {
		return review.Request{}, err
	}
	reqID, err := r.newID(review.PrefixRequest)
	if err != nil {
		return review.Request{}, err
	}
	msgID, err := r.newID(review.PrefixMessage)
	if err != nil {
		return review.Request{}, err
	}
	// A fix of a pull request asks in a worktree yugao makes first: not made, not asked
	// (design-agent.md 3 章). Before the pull request nothing is made: the agent commits on
	// the change's own branch (local-canvas design-ask.md 4 章).
	hasPR := false
	if kind == review.RequestFix {
		if err := r.store.View(ctx, func(tx ReadTx) error {
			c, err := tx.Change(id)
			hasPR = c.PRNumber > 0
			return err
		}); err != nil {
			return review.Request{}, err
		}
	}
	worktree, made, fixHead := "", fixMade{}, ""
	if hasPR {
		if worktree, made, fixHead, err = r.makeFixWorktree(ctx, by, id, ths, in.Note); err != nil {
			return review.Request{}, err
		}
	}
	var out review.Request
	err = r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if kind == review.RequestFix && (c.PRNumber > 0) != hasPR {
			// Linked to a pull request meanwhile: its fix needs the worktree not made.
			return ErrChanged
		}
		now := r.now()
		req, err := review.NewRequest(reqID, c, by, kind, ths, in.Note, now)
		if err != nil {
			return err
		}
		if err := checkLocal(tx, c); err != nil {
			return err
		}
		have, err := tx.Requests(id)
		if err != nil {
			return err
		}
		if err := review.CheckOpenRequests(have, kind); err != nil {
			return err
		}
		if kind == review.RequestFix && !hasPR {
			err = r.handLocalThreads(tx, c, ths, in.Show, now)
		} else {
			err = handRequestThreads(tx, c, ths)
		}
		if err != nil {
			return err
		}
		if err := tx.InsertRequest(req); err != nil {
			return err
		}
		if err := fillLane(tx, id, in.Lane); err != nil {
			return err
		}
		if worktree != "" {
			// The head the worktree was made at is the one asked on (the change read again).
			if req.HeadOID != fixHead {
				return ErrChanged
			}
			if err := tx.SetRequestWorktree(reqID, worktree); err != nil {
				return err
			}
			req.Worktree = worktree
		}
		out = req
		return recordRequest(tx, req, msgID, now)
	})
	if err != nil && made.tree {
		// Not asked: the worktree made for it goes (nothing records it), and its branch only
		// when it was made now and is still where it was made: a branch there before, or
		// moved meanwhile, stays.
		if c, m, ok := r.changeAndMeta(ctx, id); ok {
			if path, branch, perr := fixPlace(r.fix, c, m); perr == nil && path == worktree {
				_ = r.fix.RemoveFixWorktree(ctx, path, branch, !made.branch, fixHead)
			}
		}
	}
	return out, err
}

// recordRequest keeps the new request req in its change's conversation, as message msgID of
// who asked, and tells the event of it.
func recordRequest(tx Tx, req review.Request, msgID string, now time.Time) error {
	body := req.Note
	if body == "" {
		body = "@" + string(req.Kind)
	}
	m, err := review.NewMessage(msgID, req.ChangeID, req.CreatedBy, review.MessageRequest, body, now)
	if err != nil {
		return err
	}
	m.RequestID = req.ID
	if err := tx.InsertMessage(m); err != nil {
		return err
	}
	return requestEvent(tx, req, now)
}

// requestEvent tells that req was asked, or given more threads: its id and kind and how many
// threads, never its note (openspec/changes/archive/2026-12-17-external-tools design.md 7.1).
func requestEvent(tx Tx, req review.Request, now time.Time) error {
	return addEvent(tx, req.CreatedBy, now, req.ChangeID, review.Event{Kind: review.EventAgentRequest, Request: req.ID,
		RequestKind: req.Kind, Count: min(len(req.Threads), review.MaxEventCount)})
}

// changeAndMeta reads change id and the repository (false when they cannot be read).
func (r *Review) changeAndMeta(ctx context.Context, id review.ChangeID) (review.Change, review.RepoMeta, bool) {
	var c review.Change
	var m review.RepoMeta
	err := r.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		m, _, err = tx.RepoMeta()
		return err
	})
	return c, m, err == nil
}

// handRequestThreads shows the agent the GitHub comments of threads ths of change c, as a
// hand-off would (review.HandedComments). Each must be a GitHub thread of c, not held back.
func handRequestThreads(tx Tx, c review.Change, ths []review.ThreadID) error {
	if len(ths) == 0 {
		return nil
	}
	v, err := loadView(tx, c)
	if err != nil {
		return err
	}
	byID := map[review.ThreadID]review.Thread{}
	for _, th := range v.threads {
		byID[th.ID] = th
	}
	for _, id := range ths {
		th, ok := byID[id]
		switch {
		case !ok:
			return inputErr("threads", ErrThreadNotFound)
		case !th.IsGitHub():
			return inputErr("threads", errRequestThreadNotGitHub)
		case th.Hold == review.HoldHold:
			return inputErr("threads", errRequestThreadHeld)
		}
		if err := tx.ShowGitHubComments(th.ID, review.HandedComments(th, v.comments[th.ID], v.viewer)); err != nil {
			return err
		}
	}
	return nil
}

// handLocalThreads checks the local threads ths a fix before the pull request of change c
// names (local-canvas design-ask.md 4.1): of c, not GitHub's, not about the title or the
// body (no commit fixes them), not resolved, and reached by the agents. The user's drafts on
// them are handed to the agent when show says so (ErrThreadHasDrafts when it does not), as a
// word of the user's hands them.
func (r *Review) handLocalThreads(tx Tx, c review.Change, ths []review.ThreadID, show bool, now time.Time) error {
	v, err := loadView(tx, c)
	if err != nil {
		return err
	}
	byID := map[review.ThreadID]review.Thread{}
	for _, th := range v.threads {
		byID[th.ID] = th
	}
	for _, id := range ths {
		th, ok := byID[id]
		switch {
		case !ok:
			return inputErr("threads", ErrThreadNotFound)
		case !th.IsTalkThread(c):
			return inputErr("threads", errRequestThreadNotLocal)
		case th.About != nil:
			return inputErr("threads", errRequestThreadAbout)
		case th.State == review.ThreadResolved:
			return inputErr("threads", errRequestThreadResolved)
		}
		cms := v.comments[id]
		if slices.ContainsFunc(cms, func(cm review.Comment) bool { return cm.State == review.Draft && cm.Author.IsUser() }) {
			if err := r.handDrafts(tx, &th, c, cms, show, now); err != nil {
				return err
			}
			continue
		}
		if !draftReachable(th, c, cms, v.talks[id], anyAgent) {
			return inputErr("threads", ErrThreadNotReachable)
		}
	}
	return nil
}

// Cancel takes the request id back (the user's c): a queued or taken one is canceled, and
// its agent may not finish it then.
func (r *Review) Cancel(ctx context.Context, by actor.Actor, id string) (review.Request, error) {
	if err := actor.Check(by, actor.OpCancelRequest); err != nil {
		return review.Request{}, err
	}
	if !review.ValidID(review.PrefixRequest, id) {
		return review.Request{}, inputErr("request", review.ErrNoRequest)
	}
	var out review.Request
	err := r.store.Update(ctx, func(tx Tx) error {
		now := r.now()
		ok, err := tx.CancelRequest(id, now)
		if err != nil {
			return err
		}
		if out, err = requestOf(tx, id); err != nil {
			return err
		}
		if !ok {
			return review.ErrRequestNotOpen
		}
		return returnTurn(tx, by, out.ChangeID, now)
	})
	return out, err
}

// requestOf is request id, an input error when there is none.
func requestOf(tx ReadTx, id string) (review.Request, error) {
	req, err := tx.Request(id)
	if errors.Is(err, review.ErrNoRequest) {
		return req, inputErr("request", err)
	}
	return req, err
}

// Take takes the queued request id as by's: when two agents take it at once, only one
// does (review.ErrRequestTaken to the other).
func (r *Review) Take(ctx context.Context, by actor.Actor, id string) (review.Request, error) {
	if err := actor.Check(by, actor.OpTakeRequest); err != nil {
		return review.Request{}, err
	}
	if !review.ValidID(review.PrefixRequest, id) {
		return review.Request{}, inputErr("request", review.ErrNoRequest)
	}
	var out review.Request
	err := r.store.Update(ctx, func(tx Tx) error {
		ok, err := tx.TakeRequest(id, by, r.now())
		if err != nil {
			return err
		}
		if out, err = requestOf(tx, id); err != nil {
			return err
		}
		switch {
		case ok:
			return nil
		case out.State == review.RequestCanceled:
			return review.ErrRequestCanceled
		}
		// Taken already, even by a writer of the same name (two sessions of one client
		// are one writer): only the first take gets it.
		return review.ErrRequestTaken
	})
	return out, err
}

// FinishInput is how an agent ends a request it took: done, failed or withdraw, its own
// note (up to 4 KiB) and, for a fix, the commit (stage 11).
type FinishInput struct {
	Request string
	Result  string
	Note    string
	Commit  string
}

// Finish ends the request by took: only by, only while it is taken (after the user canceled
// it, review.ErrRequestCanceled).
func (r *Review) Finish(ctx context.Context, by actor.Actor, in FinishInput) (review.Request, error) {
	if err := actor.Check(by, actor.OpFinishRequest); err != nil {
		return review.Request{}, err
	}
	if !review.ValidID(review.PrefixRequest, in.Request) {
		return review.Request{}, inputErr("request", review.ErrNoRequest)
	}
	state := review.FinishResult(in.Result).State()
	if state == "" {
		return review.Request{}, inputErr("result", review.ErrRequestResultKind)
	}
	if err := review.ValidateRequestResult(in.Note); err != nil {
		return review.Request{}, inputErr("note", err)
	}
	if review.FinishResult(in.Result) == review.FinishRelease {
		return r.release(ctx, by, in)
	}
	// A fix's commit is checked before the transaction (git reads the objects): the request
	// as read then, and read again in the transaction.
	var before review.Request
	if err := r.store.View(ctx, func(tx ReadTx) error {
		var err error
		before, err = requestOf(tx, in.Request)
		return err
	}); err != nil {
		return review.Request{}, err
	}
	if err := before.CheckFinish(by); err != nil {
		return review.Request{}, err
	}
	commit, note, refused := "", in.Note, ""
	if in.Commit != "" {
		if before.Kind != review.RequestFix {
			return review.Request{}, inputErr("commit", review.ErrRequestCommit)
		}
		if before.Worktree == "" {
			// Asked before the pull request: no result to accept. Nothing is written, and the
			// request stays taken (local-canvas design-ask.md 4 章).
			return review.Request{}, inputErr("commit", review.ErrRequestCommitHere)
		}
		if state == review.RequestDone {
			why, err := r.checkFinishFix(ctx, before, in.Commit)
			if err != nil {
				return review.Request{}, err
			}
			if why != "" {
				// Not checked out: the request fails, with why (design-agent.md 5.2).
				state, note, refused = review.RequestFailed, fixFailNote(why, in.Note), why
			} else {
				commit = in.Commit
			}
		}
	}
	var out review.Request
	err := r.store.Update(ctx, func(tx Tx) error {
		cur, err := requestOf(tx, in.Request)
		if err != nil {
			return err
		}
		if err := cur.CheckFinish(by); err != nil {
			return err
		}
		if cur.Worktree != before.Worktree || cur.HeadOID != before.HeadOID {
			return ErrChanged
		}
		now := r.now()
		ok, err := tx.FinishRequest(in.Request, by, state, note, commit, now)
		if err != nil {
			return err
		}
		if !ok {
			return review.ErrRequestEnded
		}
		if out, err = requestOf(tx, in.Request); err != nil {
			return err
		}
		return returnTurn(tx, by, out.ChangeID, now)
	})
	if err == nil && refused != "" {
		return out, inputErr("commit", i18n.Errorf(tFixRefused, refused))
	}
	return out, err
}

// release puts the request by took back in the queue for another agent (Finish's release,
// openspec/changes/archive/2026-12-22-agent-watch design-wait.md 4 章): a note saying why, no commit, and
// nothing tied to it since it was taken (a draft or a proposal: finish it done or failed
// then). The fix's worktree stays; no event is written (4.3).
func (r *Review) release(ctx context.Context, by actor.Actor, in FinishInput) (review.Request, error) {
	if in.Note == "" {
		return review.Request{}, inputErr("note", review.ErrRequestReleaseNote)
	}
	if in.Commit != "" {
		return review.Request{}, inputErr("commit", review.ErrRequestReleaseCommit)
	}
	var out review.Request
	err := r.store.Update(ctx, func(tx Tx) error {
		cur, err := requestOf(tx, in.Request)
		if err != nil {
			return err
		}
		if err := cur.CheckFinish(by); err != nil {
			return err
		}
		if cur.Made() {
			return review.ErrRequestReleaseMade
		}
		ok, err := tx.ReleaseRequest(in.Request, by, in.Note, r.now())
		if err != nil {
			return err
		}
		if !ok {
			return review.ErrRequestReleaseMade
		}
		out, err = requestOf(tx, in.Request)
		return err
	})
	return out, err
}

// tieToRequest checks that by took request id of change c and is still on it, ties reply
// draft replyID to it and records the move.
func (r *Review) tieToRequest(tx Tx, by actor.Actor, id string, c review.ChangeID, replyID string) error {
	if err := r.touchRequest(tx, by, id, c); err != nil {
		return err
	}
	return tx.SetReplyRequest(replyID, id)
}

// touchRequest checks that by took request id of change c and is still on it, and records
// the move (it is not stuck).
func (r *Review) touchRequest(tx Tx, by actor.Actor, id string, c review.ChangeID) error {
	if !review.ValidID(review.PrefixRequest, id) {
		return inputErr("request", review.ErrNoRequest)
	}
	req, err := requestOf(tx, id)
	if err != nil {
		return err
	}
	if err := req.CheckLink(by, c); err != nil {
		return inputErr("request", err)
	}
	// After when it was taken, even when the clock went back or did not move: a request
	// something was tied to is then not released (Request.Made).
	now := r.now()
	if !now.After(req.TakenAt) {
		now = req.TakenAt.Add(time.Nanosecond)
	}
	return tx.TouchRequest(id, by, now)
}

// listRequests are the requests as shown, within the MCP tool's limit (More past it):
// those keep keeps, given the request's change.
func (q *Query) listRequests(tx ReadTx, rs []review.Request, keep func(review.Request, review.Change) bool) ([]readmodel.Request, bool, error) {
	out := []readmodel.Request{}
	type changeOf struct {
		c    review.Change
		gone bool
	}
	changes := map[review.ChangeID]changeOf{}
	size := 0
	now := q.now()
	for _, r := range rs {
		ch, ok := changes[r.ChangeID]
		if !ok {
			c, err := tx.Change(r.ChangeID)
			if err != nil && !errors.Is(err, review.ErrNotFound) {
				return nil, false, err
			}
			ch = changeOf{c: c, gone: err != nil}
			changes[r.ChangeID] = ch
		}
		if ch.gone || !keep(r, ch.c) {
			continue
		}
		if size += listedBytes(r.Note, r.ResultNote); size > listBodyBudget && len(out) > 0 {
			return out, true, nil
		}
		out = append(out, readmodel.RequestOf(r, ch.c.PRNumber, ch.c.HeadBranch, ch.c.Refs, now))
	}
	return out, false, nil
}

// Requests are the requests in the order asked: change changeRef's, or all of the
// repository's when changeRef is "".
func (q *Query) Requests(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Requests, error) {
	var id review.ChangeID
	if changeRef != "" {
		var err error
		if id, err = q.changeID(ctx, changeRef); err != nil {
			return readmodel.Requests{}, err
		}
	}
	out := readmodel.Requests{SchemaVersion: 1, Requests: []readmodel.Request{}}
	err := q.store.View(ctx, func(tx ReadTx) error {
		rs, err := tx.Requests(id)
		if err != nil {
			return err
		}
		out.Requests, out.More, err = q.listRequests(tx, rs, func(review.Request, review.Change) bool { return true })
		return err
	})
	return out, err
}

// RequestTaken is request id with the threads it names as viewer may read them (take's
// answer): only the comments handed to the agent.
func (q *Query) RequestTaken(ctx context.Context, viewer actor.Actor, id string) (readmodel.RequestTaken, error) {
	if !review.ValidID(review.PrefixRequest, id) {
		return readmodel.RequestTaken{}, inputErr("request", review.ErrNoRequest)
	}
	var req review.Request
	var c review.Change
	err := q.store.View(ctx, func(tx ReadTx) error {
		var err error
		if req, err = requestOf(tx, id); err != nil {
			return err
		}
		c, err = tx.Change(req.ChangeID)
		return err
	})
	if err != nil {
		return readmodel.RequestTaken{}, err
	}
	out := readmodel.RequestTaken{Request: readmodel.RequestOf(req, c.PRNumber, c.HeadBranch, c.Refs, q.now()), Threads: []readmodel.Thread{}}
	for _, th := range req.Threads {
		t, err := q.Thread(ctx, viewer, string(th))
		var ie *InputError
		if errors.As(err, &ie) {
			continue // gone, or not the agent's to see
		}
		if err != nil {
			return readmodel.RequestTaken{}, err
		}
		out.Threads = append(out.Threads, t)
	}
	// The request is taken already: old drafts that cannot be read are left out.
	var old []readmodel.OldDraft
	if err := q.store.View(ctx, func(tx ReadTx) error {
		cur, err := tx.Change(req.ChangeID)
		if err != nil {
			return err
		}
		old, err = oldDrafts(tx, viewer, cur, req)
		return err
	}); err == nil && len(old) > 0 {
		out.OldDrafts, out.OldDraftsHint = old, readmodel.OldDraftsHint(i18n.Default(), viewer)
	}
	return out, nil
}

// RequestFilter narrows what WaitRequests waits for (openspec/changes/archive/2026-12-22-agent-watch
// design-wait.md 3 章): the change's requests (Change, a change reference; "" any change)
// and those of changes whose lane is Lane exactly ("" any lane).
type RequestFilter struct {
	Change string
	Lane   review.Lane
}

// narrows reports whether f narrows at all.
func (f RequestFilter) narrows() bool { return f.Change != "" || f.Lane != "" }

// WaitRequests waits, at most timeout (1 second to 10 minutes), until a request is queued
// in the repository (of the change and the lane f names), and returns those queued; timeout
// when none came. A request released by an agent is returned only to a wait that narrows
// (design-wait.md 4.1). It holds no transaction while it waits and stops when ctx is done.
func (q *Query) WaitRequests(ctx context.Context, viewer actor.Actor, f RequestFilter, timeout time.Duration) (out readmodel.RequestWait, err error) {
	if timeout < MinWait || timeout > MaxRequestWait {
		return readmodel.RequestWait{}, inputErr("timeout", errRequestWaitRange)
	}
	if err := checkLane(f.Lane); err != nil {
		return readmodel.RequestWait{}, err
	}
	// The change is looked up before the wait (one not there is refused, not waited for);
	// none named narrows to no change (not the branch's).
	var id review.ChangeID
	if f.Change != "" {
		var err error
		if id, err = q.changeID(ctx, f.Change); err != nil {
			return readmodel.RequestWait{}, err
		}
	}
	keep := func(r review.Request, c review.Change) bool {
		switch {
		case r.State != review.RequestQueued:
			return false
		case f.Lane != "" && c.Lane != f.Lane:
			return false
		}
		return f.narrows() || !r.Released()
	}
	end := q.watchStart(ctx, viewer, WatchViaRequest, f.Lane, id, timeout)
	defer func() { end(err != nil || out.Status != readmodel.RequestWaitQueued) }()
	look := func() (readmodel.RequestWait, bool, error) {
		res := readmodel.RequestWait{Status: readmodel.RequestWaitTimeout, Requests: []readmodel.Request{}}
		err := q.store.View(ctx, func(tx ReadTx) error {
			rs, err := tx.Requests(id)
			if err != nil {
				return err
			}
			res.Requests, res.More, err = q.listRequests(tx, rs, keep)
			return err
		})
		if len(res.Requests) > 0 {
			res.Status = readmodel.RequestWaitQueued
		}
		return res, err == nil && len(res.Requests) > 0, err
	}
	return pollUntil(ctx, q, timeout, look)
}

// MaxRequestWait is the longest WaitRequests waits (wait_for_request's timeout).
const MaxRequestWait = 600 * time.Second

var (
	tRequestWaitRange   = i18n.New("1〜600 秒です", "1 to 600 seconds")
	errRequestWaitRange = i18n.Errorf(tRequestWaitRange)
)

// pollUntil calls look when the store changed (and at the start and the end), until it is
// done, timeout passes or ctx is done: Wait's way of waiting.
func pollUntil[T any](ctx context.Context, q *Query, timeout time.Duration, look func() (T, bool, error)) (T, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	poll := q.waitPoll
	if poll <= 0 {
		poll = time.Second
	}
	tick := time.NewTicker(poll)
	defer tick.Stop()
	dv, _ := q.store.(DataVersioner)
	var last int64
	seen := false
	for {
		again := true
		if dv != nil {
			if v, err := dv.DataVersion(ctx); err == nil {
				again = !seen || v != last
				last, seen = v, true
			}
		}
		if again {
			res, done, err := look()
			if err != nil || done {
				return res, err
			}
		}
		select {
		case <-ctx.Done():
			var zero T
			return zero, ctx.Err()
		case <-deadline.C:
			res, _, err := look()
			return res, err
		case <-tick.C:
		}
	}
}

// queuedRequests are the ids of change id's requests waiting to be taken (wait_for_review's
// requests).
func queuedRequests(tx ReadTx, id review.ChangeID) ([]string, error) {
	rs, err := tx.Requests(id)
	var out []string
	for _, r := range rs {
		if r.State == review.RequestQueued {
			out = append(out, r.ID)
		}
	}
	return out, err
}
