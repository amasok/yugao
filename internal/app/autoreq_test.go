package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What yugao asks by itself (#257, openspec/changes/archive/2026-12-23-pr-followup design-respond.md 2 章, 8 章
// の段 2).

func autoThread(n int) review.ThreadID {
	s := fmt.Sprint(n)
	return review.ThreadID(review.PrefixThread + strings.Repeat("0", 26-len(s)) + s)
}

func autoReqID(n int) string {
	s := fmt.Sprint(n)
	return review.PrefixRequest + strings.Repeat("0", 26-len(s)) + s
}

// autoComment is a comment of login copied here at the time at; insider, of the
// repository's people. GitHub's time of it is on (the plan must not look at it).
func autoComment(login string, insider bool, at, on time.Time) review.Comment {
	return review.Comment{State: review.SentLocal, Origin: review.OriginGitHub, Author: actor.Actor("github:" + login), Body: "why?",
		CreatedAt: on, UpdatedAt: on, ImportedAt: at,
		GH: review.GHComment{Kind: review.KindReviewComment, AuthorType: "User", Insider: insider}}
}

// autoCase is one thread with a new comment of a member, imported at planNow, the setting on
// an hour before.
func autoCase() autoState {
	th := review.Thread{ID: autoThread(1), Origin: review.OriginGitHub, State: review.ThreadOpen}
	return autoState{
		change: review.Change{ID: "ch_x", State: review.StatePublished, PRNumber: 1},
		open:   true, viewer: "me", threads: []review.Thread{th}, since: planNow.Add(-time.Hour),
		comments: map[review.ThreadID][]review.Comment{th.ID: {autoComment("rev", true, planNow, planNow)}},
	}
}

func autoReq(n int, by actor.Actor, kind review.RequestKind, state review.RequestState, at time.Time, ths ...review.ThreadID) review.Request {
	return review.Request{ID: autoReqID(n), Kind: kind, State: state, CreatedBy: by, CreatedAt: at, Threads: ths}
}

func TestPlanAutoRequest(t *testing.T) {
	t.Parallel()
	one, two := autoThread(1), autoThread(2)
	last := func(st *autoState, fn func(c *review.Comment)) { fn(&st.comments[one][len(st.comments[one])-1]) }
	before, after := planNow.Add(-time.Minute), planNow.Add(time.Minute)
	yes := autoPlan{Threads: []review.ThreadID{one}}
	for name, tc := range map[string]struct {
		edit func(st *autoState)
		want autoPlan
	}{
		"a member":  {func(st *autoState) {}, yes},
		"addressed": {func(st *autoState) { st.threads[0].State = review.ThreadAddressed }, yes},
		"a bot": {func(st *autoState) {
			last(st, func(c *review.Comment) { c.GH.AuthorType = "Bot" })
		}, autoPlan{}},
		"an outsider": {func(st *autoState) { last(st, func(c *review.Comment) { c.GH.Insider = false }) }, autoPlan{}},
		"an outsider on a thread given": {func(st *autoState) {
			st.threads[0].Hold = review.HoldGive
			last(st, func(c *review.Comment) { c.GH.Insider = false })
		}, autoPlan{}},
		"an outsider after a member": {func(st *autoState) {
			st.comments[one] = append(st.comments[one], autoComment("x", false, planNow, planNow))
		}, autoPlan{}},
		"the viewer after a member": {func(st *autoState) {
			st.comments[one] = append(st.comments[one], autoComment("ME", true, planNow, planNow))
		}, autoPlan{}},
		"an approval with no words": {func(st *autoState) {
			last(st, func(c *review.Comment) { c.GH.Kind, c.GH.ReviewState = review.KindReviewBody, "APPROVED" })
		}, autoPlan{}},
		"held back":              {func(st *autoState) { st.threads[0].Hold = review.HoldHold }, autoPlan{}},
		"resolved":               {func(st *autoState) { st.threads[0].State = review.ThreadResolved }, autoPlan{}},
		"gone":                   {func(st *autoState) { st.threads[0].GH.Gone = true }, autoPlan{}},
		"local":                  {func(st *autoState) { st.threads[0].Origin = review.OriginLocal }, autoPlan{}},
		"the viewer not known":   {func(st *autoState) { st.viewer = "" }, autoPlan{}},
		"another person's":       {func(st *autoState) { st.change.Role = review.RoleTheirs }, autoPlan{}},
		"the change closed":      {func(st *autoState) { st.change.State = review.StateClosed }, autoPlan{}},
		"merged":                 {func(st *autoState) { st.open = false }, autoPlan{}},
		"there before it was on": {func(st *autoState) { st.since = planNow }, autoPlan{}},
		"shown to the agent":     {func(st *autoState) { last(st, func(c *review.Comment) { c.AgentVisible = true }) }, autoPlan{}},
		"GitHub's clock an hour ahead": {func(st *autoState) {
			last(st, func(c *review.Comment) { c.CreatedAt = planNow.Add(time.Hour); c.UpdatedAt = c.CreatedAt })
		}, yes},
		"GitHub's clock an hour behind": {func(st *autoState) {
			last(st, func(c *review.Comment) { c.CreatedAt = planNow.Add(-2 * time.Hour); c.UpdatedAt = c.CreatedAt })
		}, yes},
		"written before the link made without asking": {func(st *autoState) { st.linkedAt = planNow }, autoPlan{}},
		"written after the link made without asking":  {func(st *autoState) { st.linkedAt = before }, yes},
		"canceled, no comment since": {func(st *autoState) {
			st.requests = []review.Request{autoReq(1, actor.UserAuto, review.RequestReply, review.RequestCanceled, after, one)}
		}, autoPlan{}},
		"canceled, a comment since": {func(st *autoState) {
			st.requests = []review.Request{autoReq(1, actor.UserAuto, review.RequestReply, review.RequestCanceled, before, one)}
		}, yes},
		"a fix done, no comment since": {func(st *autoState) {
			st.requests = []review.Request{autoReq(1, actor.UserTUI, review.RequestFix, review.RequestDone, after, one),
				autoReq(2, actor.UserTUI, review.RequestReply, review.RequestDone, before, one)}
		}, autoPlan{}},
		"in an open fix": {func(st *autoState) {
			st.requests = []review.Request{autoReq(1, actor.UserTUI, review.RequestFix, review.RequestTaken, before, one)}
		}, autoPlan{}},
		"yugao's queued": {func(st *autoState) {
			st.requests = []review.Request{autoReq(1, actor.UserAuto, review.RequestReply, review.RequestQueued, before, two)}
		}, autoPlan{Threads: []review.ThreadID{one}, Into: autoReqID(1)}},
		"yugao's queued has it": {func(st *autoState) {
			st.requests = []review.Request{autoReq(1, actor.UserAuto, review.RequestReply, review.RequestQueued, before, one)}
		}, autoPlan{}},
		"the user's queued": {func(st *autoState) {
			st.requests = []review.Request{autoReq(1, actor.UserTUI, review.RequestReply, review.RequestQueued, before, two)}
		}, autoPlan{}},
		"yugao's taken": {func(st *autoState) {
			st.requests = []review.Request{autoReq(1, actor.UserAuto, review.RequestReply, review.RequestTaken, before, two)}
		}, autoPlan{}},
		"the user's taken": {func(st *autoState) {
			st.requests = []review.Request{autoReq(1, actor.UserTUI, review.RequestReply, review.RequestTaken, before, two)}
		}, autoPlan{}},
		// What an open request kept back is asked once it ended: the comment is newer than any
		// request with its thread.
		"the user's ended": {func(st *autoState) {
			st.requests = []review.Request{autoReq(1, actor.UserTUI, review.RequestReply, review.RequestDone, after, two)}
		}, yes},
		"as many open as may be": {func(st *autoState) {
			for i, k := range []review.RequestKind{review.RequestFix, review.RequestReview, review.RequestAsk} {
				st.requests = append(st.requests, autoReq(i+1, actor.UserTUI, k, review.RequestQueued, before))
			}
		}, autoPlan{}},
	} {
		st := autoCase()
		tc.edit(&st)
		got := planAutoRequest(st)
		if got.Into != tc.want.Into || !slices.Equal(got.Threads, tc.want.Threads) {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
}

// Past the most threads of a request, the rest is left for a later one.
func TestPlanAutoRequestBounds(t *testing.T) {
	t.Parallel()
	st := autoCase()
	st.threads = nil
	for i := range review.MaxRequestThreads + 5 {
		id := autoThread(i + 1)
		st.threads = append(st.threads, review.Thread{ID: id, Origin: review.OriginGitHub, State: review.ThreadOpen})
		st.comments[id] = []review.Comment{autoComment("rev", true, planNow, planNow)}
	}
	if got := planAutoRequest(st); len(got.Threads) != review.MaxRequestThreads || got.Into != "" {
		t.Errorf("new: %d threads into %q", len(got.Threads), got.Into)
	}
	full := autoReq(1, actor.UserAuto, review.RequestReply, review.RequestQueued, planNow.Add(-time.Minute))
	for i := range review.MaxRequestThreads - 2 {
		full.Threads = append(full.Threads, autoThread(1000+i))
	}
	st.requests = []review.Request{full}
	if got := planAutoRequest(st); len(got.Threads) != 2 || got.Into != full.ID {
		t.Errorf("added: %d threads into %q", len(got.Threads), got.Into)
	}
	full.Threads = append(full.Threads, autoThread(2000), autoThread(2001))
	st.requests = []review.Request{full}
	if got := planAutoRequest(st); len(got.Threads) != 0 {
		t.Errorf("full: %+v", got)
	}
}

// fakeAuto is the setting of the tests.
type fakeAuto struct {
	since time.Time
	on    bool
	err   error
}

func (a *fakeAuto) Since(time.Time) (time.Time, bool, error) { return a.since, a.on, a.err }

// autoFix is a change with a review on GitHub not synced yet, and the setting on since
// before.
type autoFix struct {
	*syncFix
	auto *fakeAuto
}

func newAutoFix(t *testing.T) *autoFix {
	t.Helper()
	f := &autoFix{syncFix: newSyncFix(t)}
	f.clock.mu.Lock()
	f.clock.tick = time.Millisecond // each time read is after the one before, as real ones are
	f.clock.mu.Unlock()
	f.auto = &fakeAuto{since: f.clock.Now(), on: true}
	f.reviewed()
	return f
}

// syncAuto is a sync by the user with the setting.
func (f *autoFix) syncAuto(t *testing.T) readmodel.SyncResult {
	t.Helper()
	res, err := f.tui().WithAutoRequest(f.auto).SyncPR(context.Background(), pubUser, f.change, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (f *autoFix) requests(t *testing.T) []readmodel.Request {
	t.Helper()
	rs, err := f.query.Requests(context.Background(), pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return rs.Requests
}

// says adds a comment of login to the line thread on GitHub.
func (f *autoFix) says(node, login string, insider bool, min int) {
	f.edit(1, func(r *review.PRRead) {
		c := ghComment(node, node+" says")
		c.Author, c.Insider, c.CreatedAt = actor.Actor("github:"+login), insider, ghAt(min)
		r.Threads[0].Comments = append(slices.Clone(r.Threads[0].Comments), c)
	})
}

// A sync that brings a member's comment asks an agent for a reply, as the user's setting
// says: yugao's own request, in the conversation and the events, waking the agents that
// wait, with only the threads asked about shown to them.
func TestAutoRequestAfterSync(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	first, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Body: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	said := startWait(t, f.query, f.st, func(q *Query) (readmodel.Messages, error) {
		return q.WaitMessages(ctx, pubMCP, f.change, first.ID, 10*time.Second)
	})
	turn := func() string {
		o, err := f.query.Overview(ctx, pubUser, f.change)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(o.Turn, o.Round)
	}
	was := turn()
	res := f.syncAuto(t)
	line := f.line(t)
	rs := f.requests(t)
	if len(res.Warnings) != 0 || len(rs) != 1 {
		t.Fatalf("requests = %+v, warnings %q", rs, res.Warnings)
	}
	r := rs[0]
	if r.Kind != "reply" || r.Origin != readmodel.OriginAuto || r.State != "queued" || r.Note != "" || !slices.Equal(r.Threads, []string{string(line.ID)}) {
		t.Errorf("request = %+v", r)
	}
	// The conversation thread waits for no answer (a bot wrote last): it is not shown.
	if res.NotHanded != 1 || res.PR.NotHanded != 1 {
		t.Errorf("not handed = %d, %d", res.NotHanded, res.PR.NotHanded)
	}
	ths, err := f.query.Threads(ctx, pubMCP, f.change, ThreadFilter{State: "all"})
	if err != nil || len(ths) != 1 || ths[0].ID != line.ID || len(ths[0].Comments) != 1 || !ths[0].Comments[0].External {
		t.Errorf("shown to the agent: %+v, %v", ths, err)
	}
	if now := turn(); now != was {
		t.Errorf("turn and round %s, was %s", now, was)
	}
	// list_messages' wait ends on it.
	a := said.end(t)
	if a.err != nil || a.res.Status != readmodel.MessagesSaid || len(a.res.Messages) != 1 || a.res.Messages[0].Kind != "request" ||
		a.res.Messages[0].AuthorKind == "user" || a.res.Messages[0].AuthorKind == "agent" {
		t.Errorf("the wait for a message = %+v, %v", a.res, a.err)
	}
	w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{}, time.Second)
	if err != nil || len(w.Requests) != 1 || w.Requests[0].Origin != readmodel.OriginAuto {
		t.Errorf("the wait for a request = %+v, %v", w, err)
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE kind = 'agent_request' AND by = 'user'`); n != 1 {
		t.Errorf("%d events", n)
	}
	// Synced again with nothing new: nothing more.
	f.syncAuto(t)
	if n := len(f.requests(t)); n != 1 {
		t.Errorf("%d requests after a second sync", n)
	}
	// The user cancels it (c): not asked again until a new comment.
	if _, err := f.review.Cancel(ctx, pubUser, r.ID); err != nil {
		t.Fatal(err)
	}
	f.syncAuto(t)
	if n := len(f.requests(t)); n != 1 {
		t.Errorf("%d requests after it was canceled", n)
	}
	f.says("PRRC_2", "rev", true, 5)
	f.syncAuto(t)
	if rs := f.requests(t); len(rs) != 2 || rs[1].State != "queued" {
		t.Errorf("after a new comment: %+v", rs)
	}
}

// Off (or not given), nothing is asked, whoever syncs; an agent's sync asks too when on.
func TestAutoRequestOffAndByAnAgent(t *testing.T) {
	t.Parallel()
	f := newAutoFix(t)
	f.auto.on = false
	f.syncAuto(t)
	if n := len(f.requests(t)); n != 0 {
		t.Fatalf("off asked %d", n)
	}
	f.auto.on = true
	f.clock.add(2 * time.Minute)
	if _, err := f.mcp(fakeLinks{}).WithAutoRequest(f.auto).SyncPR(context.Background(), syncMCP, f.change, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if rs := f.requests(t); len(rs) != 1 || rs[0].Origin != readmodel.OriginAuto {
		t.Errorf("an agent's sync asked %+v", rs)
	}
}

// The setting not read, or a request the bounds refuse: the sync stands.
func TestAutoRequestNeverFailsTheSync(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	f.auto.err = errors.New("no \x1b[31mfile")
	res := f.syncAuto(t)
	if res.NewThreads != 1 || len(res.Warnings) != 1 || strings.Contains(res.Warnings[0], "\x1b") {
		t.Fatalf("sync = %+v", res)
	}
	if n := len(f.requests(t)); n != 0 {
		t.Errorf("asked %d", n)
	}
	// As many requests open as may be: skipped without a word, and asked once one ended.
	f.auto.err = nil
	line := string(f.line(t).ID)
	fill := []string{"fix", "review", "ask"}
	for i, k := range fill {
		f.sqlExec(t, `INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES (?, ?, ?, 'x', '[]', ?, 'queued', 'user:tui', '2020-01-01T00:00:00.000000000Z', '2020-01-01T00:00:00.000000000Z')`,
			autoReqID(i+1), f.change, k, strings.Repeat("a", 40))
	}
	res = f.syncAuto(t)
	if len(res.Warnings) != 0 || len(f.requests(t)) != len(fill) {
		t.Fatalf("at the bound: %+v, %d requests", res.Warnings, len(f.requests(t)))
	}
	if ths, _ := f.query.Threads(ctx, pubMCP, f.change, ThreadFilter{State: "all"}); len(ths) != 0 {
		t.Errorf("shown though not asked: %+v", ths)
	}
	if _, err := f.review.Cancel(ctx, pubUser, autoReqID(1)); err != nil {
		t.Fatal(err)
	}
	f.syncAuto(t)
	if rs := f.requests(t); len(rs) != len(fill)+1 || !slices.Equal(rs[len(fill)].Threads, []string{line}) {
		t.Errorf("after one ended: %+v", rs)
	}
}

// Merged on GitHub in the very sync that brings the comment: copied, nothing asked.
func TestAutoRequestNotWhenMerged(t *testing.T) {
	t.Parallel()
	f := newAutoFix(t)
	f.edit(1, func(r *review.PRRead) { r.Snapshot.State = review.PRMerged })
	res := f.syncAuto(t)
	if res.NewThreads != 1 || len(res.Warnings) != 0 || len(f.requests(t)) != 0 {
		t.Errorf("sync = %+v, requests %+v", res, f.requests(t))
	}
}

// A second thread is added to yugao's own request while no agent took it, and is not once
// one did: then it is asked after that one ended. The user's own request is never changed.
func TestAutoRequestAddsToItsOwnOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	f.syncAuto(t)
	more := func(node string, line int) {
		head := f.git.oid("feat/x")
		f.edit(1, func(r *review.PRRead) {
			r.Threads = append(slices.Clone(r.Threads), ghLine(node, line, head, ghComment(node+"_c", "and this?")))
		})
	}
	more("PRRT_b", 1)
	f.syncAuto(t)
	rs := f.requests(t)
	if len(rs) != 1 || len(rs[0].Threads) != 2 {
		t.Fatalf("queued: %+v", rs)
	}
	if n := f.count(t, `SELECT count(*) FROM agent_messages WHERE kind = 'request'`); n != 1 {
		t.Errorf("%d messages of one request", n)
	}
	if _, err := f.review.Take(ctx, pubMCP, rs[0].ID); err != nil {
		t.Fatal(err)
	}
	more("PRRT_c", 1)
	f.syncAuto(t)
	if rs := f.requests(t); len(rs) != 1 || len(rs[0].Threads) != 2 {
		t.Fatalf("taken: %+v", rs)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: rs[0].ID, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	f.syncAuto(t)
	// Only the one kept back: the one added after the request was made is not asked twice.
	if rs = f.requests(t); len(rs) != 2 || len(rs[1].Threads) != 1 || slices.Contains(rs[0].Threads, rs[1].Threads[0]) {
		t.Fatalf("after it ended: %+v", rs)
	}
	if _, err := f.review.Cancel(ctx, pubUser, rs[1].ID); err != nil {
		t.Fatal(err)
	}
	mine, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: rs[1].Threads, Note: "short"})
	if err != nil {
		t.Fatal(err)
	}
	more("PRRT_d", 1)
	f.syncAuto(t)
	if rs = f.requests(t); len(rs) != 3 || rs[2].ID != mine.ID || len(rs[2].Threads) != 1 || rs[2].Note != "short" || rs[2].Origin != readmodel.OriginUser {
		t.Errorf("the user's own: %+v", rs)
	}
}

// AddRequestThreads changes only a queued request of yugao's own.
func TestAddRequestThreadsOnlyQueuedAuto(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	f.syncAuto(t)
	id := f.requests(t)[0].ID
	add := func() bool {
		var ok bool
		if err := (testStore{f.st}).Update(ctx, func(tx Tx) error {
			var err error
			ok, err = tx.AddRequestThreads(id, []review.ThreadID{autoThread(1), autoThread(2)}, f.clock.Now())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !add() {
		t.Error("not added while queued")
	}
	f.sqlExec(t, `UPDATE agent_requests SET created_by = 'user:tui'`)
	if add() {
		t.Error("added to the user's own")
	}
	f.sqlExec(t, `UPDATE agent_requests SET created_by = 'user:auto'`)
	if _, err := f.review.Take(ctx, pubMCP, id); err != nil {
		t.Fatal(err)
	}
	if add() {
		t.Error("added once taken")
	}
}

// A thread the user holds back stays held when a new comment comes while the setting is on
// or is not known, however often it is synced: nothing of it is asked nor shown. Off, it goes
// back to auto as before, which hands nothing over.
func TestAutoRequestKeepsHeldThreads(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	f.auto.on = false
	f.syncAuto(t)
	hold := func() string {
		t.Helper()
		var h string
		if err := f.db(t).QueryRow(`SELECT hold FROM threads WHERE id = ?`, f.line(t).ID).Scan(&h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	f.sqlExec(t, `UPDATE threads SET hold = 'hold' WHERE origin = 'github'`)
	f.auto.on = true
	for i, node := range []string{"PRRC_2", "PRRC_3"} {
		f.says(node, "rev", true, 5+i)
		f.syncAuto(t)
		f.syncAuto(t)
	}
	f.auto.on, f.auto.err = false, errors.New("not read")
	f.says("PRRC_4", "rev", true, 8)
	f.syncAuto(t)
	if h := hold(); h != "hold" || len(f.requests(t)) != 0 {
		t.Errorf("hold = %q, requests %+v", h, f.requests(t))
	}
	if ths, err := f.query.Threads(ctx, pubMCP, f.change, ThreadFilter{State: "all"}); err != nil || len(ths) != 0 {
		t.Errorf("shown: %+v, %v", ths, err)
	}
	f.auto.err = nil
	f.says("PRRC_5", "rev", true, 9)
	f.syncAuto(t)
	if h := hold(); h != "auto" || len(f.requests(t)) != 0 {
		t.Errorf("off: hold = %q, requests %+v", h, f.requests(t))
	}
}

// yugao's own request that an agent released is as new again when threads are added: an
// agent that waits for any request gets it.
func TestAutoRequestAddedToReleased(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	f.syncAuto(t)
	id := f.requests(t)[0].ID
	if _, err := f.review.Take(ctx, pubMCP, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: id, Result: "release", Note: "not mine"}); err != nil {
		t.Fatal(err)
	}
	wait := func() readmodel.RequestWait {
		t.Helper()
		w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{}, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	if w := wait(); len(w.Requests) != 0 {
		t.Fatalf("released: %+v", w)
	}
	head := f.git.oid("feat/x")
	f.edit(1, func(r *review.PRRead) {
		r.Threads = append(slices.Clone(r.Threads), ghLine("PRRT_b", 1, head, ghComment("PRRC_b", "and this?")))
	})
	f.syncAuto(t)
	w := wait()
	if len(w.Requests) != 1 || w.Requests[0].ID != id || len(w.Requests[0].Threads) != 2 || w.Requests[0].ReleasedBy != "" || w.Requests[0].ResultNote != "" {
		t.Errorf("with a thread added: %+v", w)
	}
}

// The user's own @r is refused while yugao's is open, in words that say whose it is, and
// may be asked once it is canceled.
func TestUserAsksOverAutoRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	f.syncAuto(t)
	r := f.requests(t)[0]
	in := RequestInput{Change: f.change, Kind: "reply", Threads: r.Threads, Note: "short"}
	if _, err := f.review.Request(ctx, pubUser, in); !errors.Is(err, review.ErrRequestAutoOpen) {
		t.Errorf("over yugao's: %v", err)
	}
	if _, err := f.review.Cancel(ctx, pubUser, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Request(ctx, pubUser, in); err != nil {
		t.Errorf("after it was canceled: %v", err)
	}
}

// A bot's and an outsider's comments of a thread are not shown to the agent by yugao, even
// on a thread the user gave it.
func TestAutoRequestShowsInsidersOnly(t *testing.T) {
	t.Parallel()
	f := newAutoFix(t)
	f.says("PRRC_x", "stranger", false, 5)
	f.says("PRRC_y", "rev", true, 6)
	f.auto.on = false
	f.syncAuto(t)
	f.sqlExec(t, `UPDATE threads SET hold = 'give' WHERE origin = 'github'`)
	f.auto.on = true
	f.syncAuto(t)
	if len(f.requests(t)) != 1 {
		t.Fatal("not asked")
	}
	ths, err := f.query.Threads(context.Background(), pubMCP, f.change, ThreadFilter{State: "all"})
	if err != nil || len(ths) != 1 {
		t.Fatalf("threads = %+v, %v", ths, err)
	}
	for _, c := range ths[0].Comments {
		if c.Author != "github:rev" {
			t.Errorf("%s's comment was shown", c.Author)
		}
	}
	if len(ths[0].Comments) != 2 {
		t.Errorf("%d comments", len(ths[0].Comments))
	}
}
