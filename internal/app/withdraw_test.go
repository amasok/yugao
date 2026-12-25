package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

const wdReason = "取り込んだ版でエラーを返すようになった"

// again is the user asking pubAgent to review the change once more after the author pushed,
// and pubAgent taking it: the drafts before are of an earlier head and an earlier time.
func (w *theirsFix) again(t *testing.T, id string) string {
	t.Helper()
	w.clock.add(time.Minute)
	w.authorPushes(t, id)
	return w.asked(t, id, "review", pubAgent)
}

func (w *theirsFix) asked(t *testing.T, id, kind string, by actor.Actor) string {
	t.Helper()
	ctx := context.Background()
	w.clock.add(time.Minute)
	note := ""
	if kind == "ask" {
		note = "見て"
	}
	req, err := w.review.Request(ctx, pubUser, RequestInput{Change: id, Kind: kind, Note: note})
	if err != nil {
		t.Fatal(err)
	}
	w.clock.add(time.Minute)
	if _, err := w.review.Take(ctx, by, req.ID); err != nil {
		t.Fatal(err)
	}
	return req.ID
}

func (w *theirsFix) withdraw(by actor.Actor, thread, req string) error {
	_, err := w.review.WithdrawDraft(context.Background(), by, WithdrawInput{Thread: thread, Reason: wdReason, Request: req})
	return err
}

// rows are the rows of what a refused withdrawing must leave as they were.
func (w *theirsFix) rows(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for _, q := range []string{
		`SELECT ifnull(group_concat(id || body || written_by || picked || version || updated_at || ifnull(request_id, '')), '') FROM gh_replies`,
		`SELECT ifnull(group_concat(id || state || updated_at), '') FROM agent_requests`,
		`SELECT ifnull(group_concat(reply_id || reason || ifnull(restored_at, '')), '') FROM withdrawn_drafts`,
		`SELECT ifnull(group_concat(thread_id || version), '') FROM proposal_versions`,
		`SELECT ifnull(group_concat(reply_id || reason || ifnull(decision, '')), '') FROM withdraw_suggestions`,
	} {
		b.WriteString(w.query1(t, q) + "\n")
	}
	return b.String()
}

func (w *theirsFix) replyID(t *testing.T, thread string) string {
	t.Helper()
	return w.query1(t, `SELECT id FROM gh_replies WHERE thread_id = ?`, thread)
}

// The draft goes to the withdrawn ones with its values, the thread and the turn stay, and
// the request goes on: it may not be released now, and is finished.
func TestWithdrawDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread := drafted(t)
	first := w.head
	req := w.again(t, id)
	reply := w.replyID(t, thread)
	state := func() string {
		return w.query1(t, `SELECT state || resolve_on_send || updated_at FROM threads WHERE id = ?`, thread) +
			w.query1(t, `SELECT turn || round || updated_at FROM changes WHERE id = ?`, id) +
			w.query1(t, `SELECT count(*) FROM agent_messages`) + w.query1(t, `SELECT count(*) FROM events`)
	}
	before := state()
	w.clock.add(time.Minute)
	if err := w.withdraw(pubAgent, thread, req); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != before {
		t.Errorf("the thread, the turn, the talk or the events moved:\n%s\n%s", before, got)
	}
	if d := w.draftOf(t, thread); d != nil {
		t.Errorf("still a draft: %+v", d)
	}
	ws, err := w.query.WithdrawnDrafts(ctx, pubUser, id)
	if err != nil || ws.Total != 1 || len(ws.Drafts) != 1 {
		t.Fatalf("withdrawn = %+v, %v", ws, err)
	}
	d := ws.Drafts[0]
	if d.ID != reply || d.ThreadID != thread || d.Body.String() != "名前が分かりにくい" || d.Reason.String() != wdReason ||
		d.WrittenBy.String() != string(pubAgent) || d.WithdrawnBy.String() != string(pubAgent) || d.Version != 1 ||
		d.Head != first || d.WithdrawnHead != w.head || d.Request != req || d.At.IsZero() {
		t.Errorf("withdrawn = %+v", d)
	}
	if err := w.withdraw(pubAgent, thread, req); !errors.Is(err, review.ErrWithdrawNone) {
		t.Errorf("again: %v", err)
	}
	if _, err := w.review.Finish(ctx, pubAgent, FinishInput{Request: req, Result: "release", Note: "x"}); !errors.Is(err, review.ErrRequestReleaseMade) {
		t.Errorf("released after withdrawing: %v", err)
	}
	if _, err := w.review.Finish(ctx, pubAgent, FinishInput{Request: req, Result: "done"}); err != nil {
		t.Errorf("finish: %v", err)
	}
	// The next draft on the thread goes on from its version.
	if r, err := w.review.DraftReply(ctx, pubAgent, thread, "今の版での指摘"); err != nil || r.Version != 2 {
		t.Errorf("the next draft = %+v, %v", r, err)
	}
}

// Every other draft, thread, change, request and writer is refused, and nothing is written.
func TestWithdrawDraftRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	type call struct {
		by          actor.Actor
		thread, req string
		reason      string
	}
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, w *theirsFix, id string, c *call)
		want error
	}{
		{"the user", func(_ *testing.T, _ *theirsFix, _ string, c *call) { c.by = pubUser }, actor.ErrAgentOnly},
		{"the web", func(_ *testing.T, _ *theirsFix, _ string, c *call) { c.by = actor.UserWeb }, actor.ErrAgentOnly},
		{"another agent", func(_ *testing.T, _ *theirsFix, _ string, c *call) { c.by = pubMCP }, nil},
		{"no reason", func(_ *testing.T, _ *theirsFix, _ string, c *call) { c.reason = "" }, review.ErrWithdrawReason},
		{"a long reason", func(_ *testing.T, _ *theirsFix, _ string, c *call) { c.reason = strings.Repeat("x", 1025) }, review.ErrWithdrawReason},
		{"no request", func(_ *testing.T, _ *theirsFix, _ string, c *call) { c.req = "" }, review.ErrWithdrawNoRequest},
		{"a request of no form", func(_ *testing.T, _ *theirsFix, _ string, c *call) { c.req = "x' OR 1" }, review.ErrNoRequest},
		{"a request not there", func(_ *testing.T, _ *theirsFix, _ string, c *call) { c.req = "req_01J0000000000000000000ZZZZ" }, review.ErrNoRequest},
		{"no thread", func(_ *testing.T, _ *theirsFix, _ string, c *call) { c.thread = "th_01J0000000000000000000ZZZZ" }, ErrThreadNotFound},
		{"the conversation", func(t *testing.T, w *theirsFix, id string, c *call) {
			c.thread = w.convOf(t, id).ID
			_, err := w.review.DraftReply(ctx, pubAgent, c.thread, "全体の意見")
			must(t, err)
		}, review.ErrWithdrawNotLine},
		{"a finished request", func(t *testing.T, w *theirsFix, _ string, c *call) {
			_, err := w.review.Finish(ctx, pubAgent, FinishInput{Request: c.req, Result: "done"})
			must(t, err)
		}, nil},
		{"a canceled request", func(t *testing.T, w *theirsFix, _ string, c *call) {
			_, err := w.review.Cancel(ctx, pubUser, c.req)
			must(t, err)
		}, review.ErrRequestCanceled},
		{"an ask", func(t *testing.T, w *theirsFix, id string, c *call) { c.req = w.asked(t, id, "ask", pubAgent) }, review.ErrWithdrawNotReview},
		{"a closed change, the request still taken", func(t *testing.T, w *theirsFix, id string, _ *call) {
			w.exec(t, `UPDATE changes SET state = 'closed' WHERE id = '`+id+`'`)
		}, review.ErrChangeClosed},
		{"edited", func(t *testing.T, w *theirsFix, _ string, c *call) {
			_, err := w.review.EditAccept(ctx, pubUser, c.thread, "直した文", 1)
			must(t, err)
		}, review.ErrWithdrawPicked},
		{"thrown away", func(t *testing.T, w *theirsFix, _ string, c *call) {
			must(t, w.review.Discard(ctx, pubUser, c.thread, 1))
		}, review.ErrWithdrawNone},
		{"rewritten", func(t *testing.T, w *theirsFix, _ string, c *call) {
			_, err := w.review.DraftReply(ctx, pubAgent, c.thread, "今の版での指摘")
			must(t, err)
		}, review.ErrWithdrawSameHead},
		{"rewritten by another agent", func(t *testing.T, w *theirsFix, _ string, c *call) {
			_, err := w.review.DraftReply(ctx, pubMCP, c.thread, "別の書き手の指摘")
			must(t, err)
		}, review.ErrWithdrawOther},
		{"put in this request, then a push", func(t *testing.T, w *theirsFix, id string, c *call) {
			th, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "新しい指摘", Request: c.req})
			must(t, err)
			c.thread = string(th.ID)
			w.authorPushes(t, id)
		}, review.ErrWithdrawSameRequest},
		{"put in this request, its clock behind", func(t *testing.T, w *theirsFix, id string, c *call) {
			w.exec(t, `UPDATE gh_replies SET request_id = '`+c.req+`'`)
		}, review.ErrWithdrawSameRequest},
		{"no head", func(t *testing.T, w *theirsFix, _ string, _ *call) {
			w.exec(t, `UPDATE gh_replies SET head_oid = NULL`)
		}, review.ErrWithdrawNoHead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w, id, thread := drafted(t)
			c := call{by: pubAgent, thread: thread, req: w.again(t, id), reason: wdReason}
			tc.do(t, w, id, &c)
			before := w.rows(t)
			_, err := w.review.WithdrawDraft(ctx, c.by, WithdrawInput{Thread: c.thread, Reason: c.reason, Request: c.req})
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if got := w.rows(t); got != before {
				t.Errorf("written though refused:\n%s\n%s", before, got)
			}
		})
	}
}

// On one's own pull request, and on a GitHub thread, nothing is withdrawn.
func TestWithdrawDraftOnesOwn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Take(ctx, pubAgent, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubAgent, line.ID, "直しました"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.WithdrawDraft(ctx, pubAgent, WithdrawInput{Thread: line.ID, Reason: "x", Request: req.ID}); !errors.Is(err, review.ErrNotTheirs) {
		t.Errorf("one's own: %v", err)
	}
}

// withdrawn is a change with its one line draft withdrawn, and the draft's id.
func withdrawnFix(t *testing.T) (w *theirsFix, id, thread, reply, req string) {
	t.Helper()
	w, id, thread = drafted(t)
	req = w.again(t, id)
	reply = w.replyID(t, thread)
	w.clock.add(time.Minute)
	if err := w.withdraw(pubAgent, thread, req); err != nil {
		t.Fatal(err)
	}
	w.clock.add(time.Minute)
	return w, id, thread, reply, req
}

// Put back, the draft is what it was, waiting and not taken; no agent withdraws it again,
// not even once rewritten.
func TestRestoreDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread := drafted(t)
	row := func() string {
		return w.query1(t, `SELECT id || body || written_by || picked || version || head_oid || created_at || updated_at ||
  ifnull(accepted_at, '-') || memo || ifnull(request_id, '-') FROM gh_replies WHERE thread_id = ?`, thread)
	}
	req := w.again(t, id)
	reply, was := w.replyID(t, thread), row()
	if err := w.withdraw(pubAgent, thread, req); err != nil {
		t.Fatal(err)
	}
	if th, err := w.query.Thread(ctx, pubUser, thread); err != nil || !th.Withdrawn {
		t.Errorf("the thread is not marked: %+v, %v", th, err)
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP, actor.UserWeb, actor.UserChrome} {
		if _, err := w.review.RestoreDraft(ctx, by, reply); err == nil {
			t.Errorf("%s put it back", by)
		}
		if _, err := w.query.WithdrawnDrafts(ctx, by, id); err == nil {
			t.Errorf("%s read the withdrawn drafts", by)
		}
	}
	w.clock.add(time.Minute)
	r, err := w.review.RestoreDraft(ctx, pubUser, reply)
	if err != nil || !r.IsProposal() || r.ID != reply {
		t.Fatalf("restore = %+v, %v", r, err)
	}
	if got := row(); got != was {
		t.Errorf("put back = %s\nwas %s", got, was)
	}
	d := w.draftOf(t, thread)
	if d == nil || d.Picked || d.Proposal != "waiting" || !d.Restored {
		t.Errorf("the draft = %+v", d)
	}
	if th, err := w.query.Thread(ctx, pubUser, thread); err != nil || th.Withdrawn {
		t.Errorf("still marked: %+v, %v", th, err)
	}
	if pv := w.prepareReview(t, id); len(pv.Lines) != 1 || pv.Lines[0].Selected || !pv.Lines[0].Proposal {
		t.Errorf("the screen to send = %+v", pv.Lines)
	}
	if _, err := w.review.RestoreDraft(ctx, pubUser, reply); !errors.Is(err, review.ErrAlreadyRestored) {
		t.Errorf("again: %v", err)
	}
	if err := w.withdraw(pubAgent, thread, req); !errors.Is(err, review.ErrWithdrawRestored) {
		t.Errorf("withdrawn again: %v", err)
	}
	if _, err := w.review.DraftReply(ctx, pubAgent, thread, "書き直し"); err != nil {
		t.Fatal(err)
	}
	if d := w.draftOf(t, thread); d == nil || d.Restored || d.Version != 2 {
		t.Errorf("rewritten = %+v", d)
	}
	if _, err := w.review.Finish(ctx, pubAgent, FinishInput{Request: req, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	req = w.again(t, id)
	if err := w.withdraw(pubAgent, thread, req); !errors.Is(err, review.ErrWithdrawRestored) {
		t.Errorf("withdrawn once rewritten: %v", err)
	}
}

func TestRestoreDraftRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, w *theirsFix, id, thread string)
		want error
	}{
		{"a new draft", func(t *testing.T, w *theirsFix, _, thread string) {
			if _, err := w.review.DraftReply(ctx, pubAgent, thread, "新しい案"); err != nil {
				t.Fatal(err)
			}
		}, review.ErrRestoreHasDraft},
		{"resolved", func(t *testing.T, w *theirsFix, _, thread string) {
			w.exec(t, `UPDATE threads SET state = 'resolved' WHERE id = '`+thread+`'`)
		}, review.ErrRestoreResolved},
		{"closed", func(t *testing.T, w *theirsFix, id, _ string) {
			w.exec(t, `UPDATE changes SET state = 'closed' WHERE id = '`+id+`'`)
		}, review.ErrChangeClosed},
		{"100 line drafts", func(t *testing.T, w *theirsFix, id, thread string) {
			w.exec(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 100)
  INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, base_oid, created_by, created_at, updated_at)
  SELECT printf('th_01J00000000000000000001%03d', i), change_id, state, path, side, start_line, line, commit_oid, base_oid, created_by, created_at, updated_at
  FROM threads, n WHERE id = '`+thread+`'`)
			w.exec(t, `INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at)
  SELECT 'rp_' || substr(id, 4), change_id, id, 'x', 'agent:cli', 0, 'draft', created_at, updated_at FROM threads WHERE id LIKE 'th_01J00000000000000000001%'`)
		}, review.ErrTooManyLineDrafts},
		{"a row not of its form", func(t *testing.T, w *theirsFix, _, _ string) {
			w.exec(t, `UPDATE withdrawn_drafts SET head_oid = 'x'`)
		}, review.ErrNoWithdrawn},
		{"an empty text", func(t *testing.T, w *theirsFix, _, _ string) {
			w.exec(t, `UPDATE withdrawn_drafts SET body = ''`)
		}, review.ErrRestoreNotReadable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w, id, thread, reply, _ := withdrawnFix(t)
			tc.do(t, w, id, thread)
			before := w.rows(t)
			if _, err := w.review.RestoreDraft(ctx, pubUser, reply); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if got := w.rows(t); got != before {
				t.Errorf("written though refused:\n%s\n%s", before, got)
			}
		})
	}
	w, _, _, _, _ := withdrawnFix(t)
	for _, id := range []string{"", "rp_01J0000000000000000000ZZZZ", "x' OR 1"} {
		if _, err := w.review.RestoreDraft(ctx, pubUser, id); !errors.Is(err, review.ErrNoWithdrawn) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

// The user's choices on a screen that still shows the draft tell that it was withdrawn, only
// for that very version and while it is not put back.
func TestWithdrawnDraftTold(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, _, thread, reply, _ := withdrawnFix(t)
	try := func(name string, version int, want error) {
		t.Helper()
		_, a := w.review.AcceptSeen(ctx, pubUser, thread, "名前が分かりにくい", version)
		_, e := w.review.EditAccept(ctx, pubUser, thread, "直した文", version)
		x := w.review.Discard(ctx, pubUser, thread, version)
		for k, err := range map[string]error{"a": a, "e": e, "x": x} {
			if !errors.Is(err, want) {
				t.Errorf("%s, %s: %v, want %v", name, k, err, want)
			}
		}
	}
	try("withdrawn", 1, review.ErrDraftWithdrawn)
	try("another version", 2, review.ErrNoReply)
	if _, err := w.review.RestoreDraft(ctx, pubUser, reply); err != nil {
		t.Fatal(err)
	}
	if err := w.review.Discard(ctx, pubUser, thread, 1); err != nil {
		t.Fatal(err)
	}
	try("put back and thrown away", 1, review.ErrNoReply)
}

// A thread whose last comment goes stays while it has a withdrawn draft.
func TestWithdrawnKeepsTheThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread, reply, _ := withdrawnFix(t)
	drop := func() bool {
		t.Helper()
		w.exec(t, `INSERT INTO comments (id, thread_id, author, body, state, created_at, updated_at)
  VALUES ('cm_01J00000000000000000000001', '`+thread+`', 'user:tui', '下書き', 'draft', '2031-05-05T12:00:00Z', '2031-05-05T12:00:00Z')`)
		gone, err := w.review.DeleteDraft(ctx, pubUser, "cm_01J00000000000000000000001")
		if err != nil {
			t.Fatal(err)
		}
		return gone
	}
	if drop() {
		t.Fatal("the thread went with its withdrawn draft")
	}
	if _, err := w.review.RestoreDraft(ctx, pubUser, reply); err != nil {
		t.Fatalf("restore in %s: %v", id, err)
	}
}

// Two writers at once: one wins, and the draft is in exactly one of the two tables (or, once
// thrown away, in neither).
func TestWithdrawRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		do   func(w *theirsFix, thread, reply, req string) error
	}{
		{"accept", func(w *theirsFix, thread, _, _ string) error {
			_, err := w.review.AcceptSeen(ctx, pubUser, thread, "名前が分かりにくい", 1)
			return err
		}},
		{"edit", func(w *theirsFix, thread, _, _ string) error {
			_, err := w.review.EditAccept(ctx, pubUser, thread, "直した文", 1)
			return err
		}},
		{"discard", func(w *theirsFix, thread, _, _ string) error { return w.review.Discard(ctx, pubUser, thread, 1) }},
		{"cancel", func(w *theirsFix, _, _, req string) error {
			_, err := w.review.Cancel(ctx, pubUser, req)
			return err
		}},
		{"withdraw", func(w *theirsFix, thread, _, req string) error { return w.withdraw(pubAgent, thread, req) }},
		{"restore", func(w *theirsFix, _, reply, _ string) error {
			_, err := w.review.RestoreDraft(ctx, pubUser, reply)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for range 4 {
				w, id, thread := drafted(t)
				req := w.again(t, id)
				reply := w.replyID(t, thread)
				var wg sync.WaitGroup
				var withdrew, other error
				start := make(chan struct{})
				wg.Go(func() { <-start; withdrew = w.withdraw(pubAgent, thread, req) })
				wg.Go(func() { <-start; other = tc.do(w, thread, reply, req) })
				close(start)
				wg.Wait()
				live := w.query1(t, `SELECT count(*) FROM gh_replies WHERE id = ?`, reply)
				kept := w.query1(t, `SELECT count(*) FROM withdrawn_drafts WHERE reply_id = ? AND restored_at IS NULL`, reply)
				switch {
				case tc.name == "discard" && other == nil:
					if live != "0" || kept != "0" || withdrew == nil {
						t.Errorf("thrown away: live %s, withdrawn %s, %v", live, kept, withdrew)
					}
				case live == kept:
					t.Errorf("live %s, withdrawn %s (%v, %v)", live, kept, withdrew, other)
				}
				if tc.name == "withdraw" && (withdrew == nil) == (other == nil) {
					t.Errorf("both or neither withdrew: %v, %v", withdrew, other)
				}
				if tc.name == "edit" && (withdrew == nil) == (other == nil) {
					t.Errorf("taken and withdrawn: %v, %v", withdrew, other)
				}
				// Accepted first, withdrawing it is only suggested (#318): never both.
				if tc.name == "accept" && (withdrew != nil || (other == nil) != (live == "1")) {
					t.Errorf("accepted and withdrawn: %v, %v, live %s", withdrew, other, live)
				}
			}
		})
	}
}

// Withdrawn, a draft is in nothing that is sent or counted; a screen open since before sends
// nothing, had it in or not, until it is opened again and tells of it.
func TestWithdrawnNotSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, selected := range []bool{true, false} {
		w, id, thread := drafted(t)
		req := w.again(t, id)
		if _, _, err := w.review.DraftReplyAt(ctx, pubUser, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "自分の指摘"}); err != nil {
			t.Fatal(err)
		}
		pv := w.prepareReview(t, id)
		if len(pv.Lines) != 2 {
			t.Fatalf("lines = %+v", pv.Lines)
		}
		for i := range pv.Lines {
			pv.Lines[i].Selected = pv.Lines[i].ThreadID != thread || selected
		}
		if err := w.withdraw(pubAgent, thread, req); err != nil {
			t.Fatal(err)
		}
		_, err := w.publish.ApproveReview(ctx, pubUser, pv)
		if selected {
			if !errors.Is(err, ErrChanged) {
				t.Errorf("sent with a withdrawn draft: %v", err)
			}
			if w.send(t); len(w.hub.reviewWrites()) != 0 {
				t.Errorf("writes = %s", w.hub.opsOf())
			}
			continue
		}
		// Not in: still not sent before the screen told of it, for the approval ends the word.
		if !errors.Is(err, ErrChanged) {
			t.Fatalf("approved without being told: %v", err)
		}
		ov, err := w.query.Overview(ctx, pubUser, id)
		if err != nil || ov.Withdrawn != 1 {
			t.Errorf("the overview tells %d (%v)", ov.Withdrawn, err)
		}
		pv = w.prepareReview(t, id)
		if !slices.Contains(strs(pv.Warnings), WithdrawnNote(i18n.Ja, 1)) {
			t.Errorf("warnings = %q", pv.Warnings)
		}
		if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
			t.Fatalf("told: %v", err)
		}
		w.send(t)
		ws := w.hub.reviewWrites()
		if len(ws) != 1 || len(ws[0].lines) != 1 || !strings.Contains(ws[0].lines[0].body, "自分の指摘") {
			t.Errorf("writes = %+v", ws)
		}
	}

	w, id, thread, _, _ := withdrawnFix(t)
	if pv := w.prepareReview(t, id); len(pv.Lines) != 0 {
		t.Errorf("on the screen: %+v", pv.Lines)
	}
	// Nothing of it in any reading of an agent's.
	reads := map[string]any{}
	read := func(name string, v any, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		reads[name] = v
	}
	var q AgentQuery = w.query
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		n := string(by) + " "
		v1, err := q.Changes(ctx, by)
		read(n+"changes", v1, err)
		v2, err := q.Summary(ctx, by, id)
		read(n+"summary", v2, err)
		v3, err := q.Detail(ctx, by, id)
		read(n+"detail", v3, err)
		v4, err := q.Threads(ctx, by, id, ThreadFilter{State: "all"})
		read(n+"threads", v4, err)
		v5, err := q.Thread(ctx, by, thread)
		read(n+"thread", v5, err)
		if v5.ReplyDraft != nil || v5.Withdrawn {
			t.Errorf("%s: the thread = %+v", by, v5)
		}
		v6, err := q.Drafts(ctx, by, id)
		read(n+"drafts", v6, err)
		if len(v6.Drafts) != 0 {
			t.Errorf("%s: drafts = %+v", by, v6)
		}
		v7, err := q.ThreadMessages(ctx, by, id, "", "")
		read(n+"messages", v7, err)
		v8, err := q.Requests(ctx, by, id)
		read(n+"requests", v8, err)
		v9, err := q.AskText(ctx, by, AskInput{Target: AskTarget{Change: id}, Question: "?"})
		read(n+"ask", v9, err)
		ov, err := w.query.Overview(ctx, by, id)
		read(n+"overview", ov, err)
		if ov.Withdrawn != 0 || slices.ContainsFunc(ov.Threads, func(th readmodel.Thread) bool { return th.Withdrawn }) {
			t.Errorf("%s is told of it: %+v", by, ov.Withdrawn)
		}
	}
	for name, v := range reads {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if s := string(b); strings.Contains(s, "名前が分かりにくい") || strings.Contains(s, wdReason) {
			t.Errorf("%s has it: %s", name, s)
		}
	}
}

// The count of the overview and of the screen to send are one: it stays through a push, goes
// down by putting back and ends when the next review is approved.
func TestWithdrawnCounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread, reply, req := withdrawnFix(t)
	told := func(step string, want int) {
		t.Helper()
		ov, err := w.query.Overview(ctx, pubUser, id)
		if err != nil {
			t.Fatal(err)
		}
		if ov.Withdrawn != want {
			t.Errorf("%s: the overview tells %d, want %d", step, ov.Withdrawn, want)
		}
		note := WithdrawnNote(i18n.Ja, want)
		if got := slices.Contains(strs(w.prepareReview(t, id).Warnings), note); got != (want > 0) {
			t.Errorf("%s: the screen's warnings = %q", step, w.prepareReview(t, id).Warnings)
		}
	}
	told("withdrawn", 1)
	if got := w.prepareReview(t, id).Warnings[0]; got != "エージェントが案を 1 件取り下げています (agent タブで読んで戻せます)" {
		t.Errorf("the warning = %q", got)
	}
	w.authorPushes(t, id)
	told("after a push", 1)
	if _, err := w.review.RestoreDraft(ctx, pubUser, reply); err != nil {
		t.Fatal(err)
	}
	told("put back", 0)
	if _, err := w.review.AcceptSeen(ctx, pubUser, thread, "名前が分かりにくい", 1); err != nil {
		t.Fatal(err)
	}
	// Another draft of an earlier head, withdrawn too; then a review is approved.
	if _, err := w.review.Finish(ctx, pubAgent, FinishInput{Request: req, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	th, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "二つ目"})
	if err != nil {
		t.Fatal(err)
	}
	req = w.again(t, id)
	if err := w.withdraw(pubAgent, string(th.ID), req); err != nil {
		t.Fatal(err)
	}
	told("the second", 1)
	w.clock.add(time.Minute)
	w.approveLine(t, id, "")
	if ov, err := w.query.Overview(ctx, pubUser, id); err != nil || ov.Withdrawn != 0 {
		t.Errorf("after approving: %d, %v", ov.Withdrawn, err)
	}
	// It stays among the withdrawn, to read and put back.
	if ws, err := w.query.WithdrawnDrafts(ctx, pubUser, id); err != nil || ws.Total != 1 {
		t.Errorf("withdrawn = %+v, %v", ws, err)
	}

	// Withdrawn after that approval by an agent whose clock is an hour behind: told too.
	if _, err := w.review.Finish(ctx, pubAgent, FinishInput{Request: req, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	if th, _, err = w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "三つ目"}); err != nil {
		t.Fatal(err)
	}
	req = w.again(t, id)
	w.clock.add(-time.Hour)
	if err := w.withdraw(pubAgent, string(th.ID), req); err != nil {
		t.Fatal(err)
	}
	w.clock.add(time.Hour)
	if ov, err := w.query.Overview(ctx, pubUser, id); err != nil || ov.Withdrawn != 1 {
		t.Errorf("withdrawn by a clock behind: %d, %v", ov.Withdrawn, err)
	}
}

// Taking a review tells the taker its own drafts it may withdraw, and only those.
func TestTakenOldDrafts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	taken := func(t *testing.T, w *theirsFix, by actor.Actor, req string) readmodel.RequestTaken {
		t.Helper()
		out, err := w.query.RequestTaken(ctx, by, req)
		if err != nil || out.Request.ID != req {
			t.Fatalf("taken = %+v, %v", out, err)
		}
		if (len(out.OldDrafts) > 0) != (out.OldDraftsHint != "") {
			t.Errorf("%d old drafts, hint %q", len(out.OldDrafts), out.OldDraftsHint)
		}
		return out
	}
	w, id, thread := drafted(t)
	req := w.again(t, id)
	// Another writer's draft, and one of the head now, are not told.
	if _, _, err := w.review.DraftReplyAt(ctx, pubMCP, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "別の書き手"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "今の版"}); err != nil {
		t.Fatal(err)
	}
	out := taken(t, w, pubAgent, req)
	if len(out.OldDrafts) != 1 || out.OldDrafts[0].Thread != thread || out.OldDrafts[0].Path.String() != "b.go" ||
		out.OldDrafts[0].Side != "RIGHT" || out.OldDrafts[0].Line != 1 {
		t.Fatalf("old drafts = %+v", out.OldDrafts)
	}
	if !strings.Contains(out.OldDraftsHint, "--discard") {
		t.Errorf("the CLI's hint = %q", out.OldDraftsHint)
	}
	if out := taken(t, w, pubMCP, req); len(out.OldDrafts) != 0 {
		t.Errorf("another agent is told %+v", out.OldDrafts)
	}
	// Withdrawn and put back: not told again.
	reply := w.replyID(t, thread)
	if err := w.withdraw(pubAgent, thread, req); err != nil {
		t.Fatal(err)
	}
	if out := taken(t, w, pubAgent, req); len(out.OldDrafts) != 0 {
		t.Errorf("withdrawn, told %+v", out.OldDrafts)
	}
	if _, err := w.review.RestoreDraft(ctx, pubUser, reply); err != nil {
		t.Fatal(err)
	}
	if out := taken(t, w, pubAgent, req); len(out.OldDrafts) != 0 {
		t.Errorf("put back, told %+v", out.OldDrafts)
	}

	// One the user accepted is told as accepted, until it is suggested (#318).
	w, id, thread = drafted(t)
	req = w.again(t, id)
	if out := taken(t, w, pubAgent, req); len(out.OldDrafts) != 1 || out.OldDrafts[0].Accepted {
		t.Errorf("waiting, told %+v", out.OldDrafts)
	}
	if _, err := w.review.AcceptSeen(ctx, pubUser, thread, "名前が分かりにくい", 1); err != nil {
		t.Fatal(err)
	}
	if out := taken(t, w, pubAgent, req); len(out.OldDrafts) != 1 || !out.OldDrafts[0].Accepted {
		t.Errorf("accepted, told %+v", out.OldDrafts)
	}
	if err := w.withdraw(pubAgent, thread, req); err != nil {
		t.Fatal(err)
	}
	if out := taken(t, w, pubAgent, req); len(out.OldDrafts) != 0 {
		t.Errorf("suggested, told %+v", out.OldDrafts)
	}

	// An ask tells none, and a store whose withdrawn drafts do not read still answers.
	w, id, _ = drafted(t)
	req = w.again(t, id)
	if out := taken(t, w, pubAgent, w.asked(t, id, "ask", pubAgent)); len(out.OldDrafts) != 0 {
		t.Errorf("an ask told %+v", out.OldDrafts)
	}
	w.exec(t, `ALTER TABLE withdrawn_drafts RENAME TO gone`)
	if out := taken(t, w, pubAgent, req); len(out.OldDrafts) != 0 {
		t.Errorf("not readable, told %+v", out.OldDrafts)
	}
}
