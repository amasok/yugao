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
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

const sugBody = "名前が分かりにくい"

// accepted is drafted with its draft accepted, then the request req to review again taken by
// its writer: the draft may be suggested, not withdrawn.
func accepted(t *testing.T) (w *theirsFix, id, thread, req string) {
	t.Helper()
	w, id, thread = drafted(t)
	w.accept(t, thread, sugBody)
	return w, id, thread, w.again(t, id)
}

func (w *theirsFix) accept(t *testing.T, thread, body string) {
	t.Helper()
	if _, err := w.review.AcceptSeen(context.Background(), pubUser, thread, body, 1); err != nil {
		t.Fatal(err)
	}
}

// suggested is accepted with the withdrawing suggested.
func suggested(t *testing.T) (w *theirsFix, id, thread, req string) {
	t.Helper()
	w, id, thread, req = accepted(t)
	w.suggest(t, thread, req)
	return w, id, thread, req
}

func (w *theirsFix) suggest(t *testing.T, thread, req string) {
	t.Helper()
	w.clock.add(time.Minute)
	sug, err := w.review.WithdrawDraft(context.Background(), pubAgent, WithdrawInput{Thread: thread, Reason: wdReason, Request: req})
	if err != nil || !sug {
		t.Fatalf("suggest = %v, %v", sug, err)
	}
	w.clock.add(time.Minute)
}

// suggestions are the user's reading of them, and seen what a screen answers of them.
func (w *theirsFix) suggestions(t *testing.T, id string) []readmodel.WithdrawSuggestion {
	t.Helper()
	ss, err := w.query.WithdrawSuggestions(context.Background(), pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	return ss
}

func (w *theirsFix) seen(t *testing.T, id string) (out []review.SuggestionSeen) {
	t.Helper()
	for _, s := range w.suggestions(t, id) {
		out = append(out, s.Seen())
	}
	return out
}

// secondDraft is another line draft of the same agent's on the change, accepted.
func (w *theirsFix) secondDraft(t *testing.T, id string) string {
	t.Helper()
	th, _, err := w.review.DraftReplyAt(context.Background(), pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "二つ目"})
	if err != nil {
		t.Fatal(err)
	}
	w.accept(t, string(th.ID), "二つ目")
	return string(th.ID)
}

// two is a change with two accepted drafts, the withdrawing of both suggested.
func two(t *testing.T) (w *theirsFix, id string, threads [2]string) {
	t.Helper()
	w, id, threads[0] = drafted(t)
	w.accept(t, threads[0], sugBody)
	threads[1] = w.secondDraft(t, id)
	req := w.again(t, id)
	for _, th := range threads {
		w.suggest(t, th, req)
	}
	return w, id, threads
}

// Suggested, nothing of the draft, the thread or the turn moves; the user reads why, and it
// is suggested once.
func TestSuggestWithdraw(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread, req := accepted(t)
	reply := w.replyID(t, thread)
	state := func() string {
		return w.query1(t, `SELECT id || body || written_by || picked || memo || version || updated_at || accepted_at FROM gh_replies WHERE thread_id = ?`, thread) +
			w.query1(t, `SELECT state || resolve_on_send || updated_at FROM threads WHERE id = ?`, thread) +
			w.query1(t, `SELECT turn || round || updated_at FROM changes WHERE id = ?`, id) +
			w.query1(t, `SELECT count(*) FROM agent_messages`) + w.query1(t, `SELECT count(*) FROM withdrawn_drafts`)
	}
	before := state()
	w.suggest(t, thread, req)
	if got := state(); got != before {
		t.Errorf("moved:\n%s\n%s", before, got)
	}
	ss := w.suggestions(t, id)
	if len(ss) != 1 || ss[0].ID != reply || ss[0].ThreadID != thread || ss[0].Body.String() != sugBody || ss[0].Reason.String() != wdReason ||
		ss[0].SuggestedBy.String() != string(pubAgent) || ss[0].Request != req || ss[0].SuggestedHead != w.head || ss[0].Moved || ss[0].Memo {
		t.Fatalf("suggestions = %+v", ss)
	}
	rows := w.rows(t)
	if err := w.withdraw(pubAgent, thread, req); !errors.Is(err, review.ErrSuggested) || w.rows(t) != rows {
		t.Errorf("again: %v", err)
	}
	if _, err := w.review.Finish(ctx, pubAgent, FinishInput{Request: req, Result: "release", Note: "x"}); !errors.Is(err, review.ErrRequestReleaseMade) {
		t.Errorf("released after suggesting: %v", err)
	}
	if _, err := w.review.Finish(ctx, pubAgent, FinishInput{Request: req, Result: "done"}); err != nil {
		t.Errorf("finish: %v", err)
	}
	// The author pushes: it stands, and tells so.
	w.authorPushes(t, id)
	if ss := w.suggestions(t, id); len(ss) != 1 || !ss[0].Moved {
		t.Errorf("after a push: %+v", ss)
	}
}

// What the user wrote, a later head's draft, and a resolved thread's are not suggested, and
// nothing is written.
func TestSuggestWithdrawRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		do   func(t *testing.T, w *theirsFix, thread string)
		by   actor.Actor
		want error
	}{
		"edited by the user": {func(t *testing.T, w *theirsFix, _ string) {
			w.exec(t, `UPDATE gh_replies SET written_by = 'user:tui'`)
		}, pubAgent, review.ErrWithdrawPicked},
		"another agent": {func(*testing.T, *theirsFix, string) {}, pubMCP, nil},
		"resolved": {func(t *testing.T, w *theirsFix, thread string) {
			w.exec(t, `UPDATE threads SET state = 'resolved' WHERE id = ?`, thread)
		}, pubAgent, review.ErrSuggestResolved},
		"of the head now": {func(t *testing.T, w *theirsFix, _ string) {
			w.exec(t, `UPDATE gh_replies SET head_oid = ?`, w.head)
		}, pubAgent, review.ErrWithdrawSameHead},
		"no head": {func(t *testing.T, w *theirsFix, _ string) {
			w.exec(t, `UPDATE gh_replies SET head_oid = NULL`)
		}, pubAgent, review.ErrWithdrawNoHead},
		"a row of no form there": {func(t *testing.T, w *theirsFix, thread string) {
			w.exec(t, `INSERT INTO withdraw_suggestions (reply_id, change_id, thread_id, version, reason, suggested_by, request_id, head_oid, suggested_at)
  SELECT id, change_id, thread_id, 1, 'x', 'agent:cli', 'x', 'x', 'x' FROM gh_replies WHERE thread_id = ?`, thread)
		}, pubAgent, review.ErrSuggested},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _, thread, req := accepted(t)
			tc.do(t, w, thread)
			before := w.rows(t)
			_, err := w.review.WithdrawDraft(ctx, tc.by, WithdrawInput{Thread: thread, Reason: wdReason, Request: req})
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if got := w.rows(t); got != before {
				t.Errorf("written though refused:\n%s\n%s", before, got)
			}
		})
	}
}

// All of them, or one: withdrawn with the agent's reason, not told as an agent's, and put
// back among the proposals waiting, never withdrawn nor suggested by an agent again.
func TestTakeSuggestions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, threads := two(t)
	seen := w.seen(t, id)
	if len(seen) != 2 {
		t.Fatalf("seen = %+v", seen)
	}
	// One not as shown: nothing goes.
	for name, spoil := range map[string]func(s *review.SuggestionSeen){
		"version": func(s *review.SuggestionSeen) { s.Version++ },
		"reason":  func(s *review.SuggestionSeen) { s.Reason = "別の理由" },
		"time":    func(s *review.SuggestionSeen) { s.At = s.At.Add(time.Second) },
		"draft":   func(s *review.SuggestionSeen) { s.ReplyID = "rp_01J0000000000000000000ZZZZ" },
	} {
		old, before := slices.Clone(seen), w.rows(t)
		spoil(&old[1])
		if err := w.review.TakeSuggestions(ctx, pubUser, id, old); !errors.Is(err, review.ErrSuggestionMoved) || w.rows(t) != before {
			t.Errorf("another %s: %v", name, err)
		}
	}
	if err := w.review.TakeSuggestions(ctx, pubUser, id, nil); !errors.Is(err, review.ErrSuggestionMoved) {
		t.Errorf("none: %v", err)
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP, actor.UserWeb, actor.UserChrome} {
		before := w.rows(t)
		if err := w.review.TakeSuggestions(ctx, by, id, seen); err == nil || w.rows(t) != before {
			t.Errorf("%s withdrew", by)
		}
		if err := w.review.KeepSuggested(ctx, by, seen[0]); err == nil || w.rows(t) != before {
			t.Errorf("%s kept", by)
		}
		if _, err := w.query.WithdrawSuggestions(ctx, by, id); err == nil {
			t.Errorf("%s read the suggestions", by)
		}
	}
	first := w.replyID(t, threads[0])
	if err := w.review.TakeSuggestions(ctx, pubUser, id, seen); err != nil {
		t.Fatal(err)
	}
	if n := w.query1(t, `SELECT count(*) FROM gh_replies`); n != "0" {
		t.Errorf("%s drafts left", n)
	}
	ws, err := w.query.WithdrawnDrafts(ctx, pubUser, id)
	if err != nil || ws.Total != 2 || len(ws.Drafts) != 2 {
		t.Fatalf("withdrawn = %+v, %v", ws, err)
	}
	for _, d := range ws.Drafts {
		if !d.ByUser || d.Reason.String() != wdReason || d.WithdrawnBy.String() != string(pubAgent) {
			t.Errorf("withdrawn = %+v", d)
		}
	}
	ov, err := w.query.Overview(ctx, pubUser, id)
	if err != nil || ov.Withdrawn != 0 || ov.Suggested != 0 {
		t.Errorf("the overview tells %d withdrawn, %d suggested, %v", ov.Withdrawn, ov.Suggested, err)
	}
	if pv := w.prepareReview(t, id); len(pv.Warnings) != 0 || len(pv.Lines) != 0 {
		t.Errorf("the screen: %q, %+v", pv.Warnings, pv.Lines)
	}
	if len(w.suggestions(t, id)) != 0 {
		t.Error("still suggested")
	}

	w.clock.add(time.Minute)
	r, err := w.review.RestoreDraft(ctx, pubUser, first)
	if err != nil || !r.IsProposal() || r.Picked || r.Memo {
		t.Fatalf("put back = %+v, %v", r, err)
	}
	req := w.query1(t, `SELECT id FROM agent_requests WHERE state = 'taken'`)
	if err := w.withdraw(pubAgent, threads[0], req); !errors.Is(err, review.ErrWithdrawRestored) {
		t.Errorf("withdrawn again: %v", err)
	}
	w.accept(t, threads[0], sugBody)
	if err := w.withdraw(pubAgent, threads[0], req); !errors.Is(err, review.ErrWithdrawRestored) {
		t.Errorf("suggested again: %v", err)
	}
}

// Closed or being sent, nothing is withdrawn; a withdrawn row of no form of one draft keeps
// it from being suggested, and the others go.
func TestTakeSuggestionsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := two(t)
	seen := w.seen(t, id)
	w.exec(t, `UPDATE changes SET state = 'closed' WHERE id = ?`, id)
	before := w.rows(t)
	if err := w.review.TakeSuggestions(ctx, pubUser, id, seen); !errors.Is(err, review.ErrChangeClosed) || w.rows(t) != before {
		t.Errorf("closed: %v", err)
	}

	w, id, _, _ = suggested(t)
	seen = w.seen(t, id)
	w.approveLine(t, id, "")
	before = w.rows(t)
	if err := w.review.TakeSuggestions(ctx, pubUser, id, seen); !errors.Is(err, review.ErrReplySending) || w.rows(t) != before {
		t.Errorf("being sent: %v", err)
	}
	// Kept while being sent: only the answer is written.
	if err := w.review.KeepSuggested(ctx, pubUser, seen[0]); err != nil {
		t.Errorf("kept while being sent: %v", err)
	}

	w, id, threads := two(t)
	w.exec(t, `INSERT INTO withdrawn_drafts (reply_id, change_id, thread_id, body, written_by, version, head_oid, created_at, updated_at,
    reason, withdrawn_by, withdrawn_request, withdrawn_head, withdrawn_at)
  SELECT id, change_id, thread_id, 'x', 'agent:cli', 1, 'x', 'x', 'x', 'x', 'agent:cli', 'x', 'x', 'x' FROM gh_replies WHERE thread_id = ?`, threads[0])
	seen = w.seen(t, id)
	if len(seen) != 1 || seen[0].ReplyID != w.replyID(t, threads[1]) {
		t.Fatalf("suggested with a row of no form: %+v", seen)
	}
	if err := w.review.TakeSuggestions(ctx, pubUser, id, seen); err != nil {
		t.Errorf("the other: %v", err)
	}
}

// Kept, the draft stays in what to send and no agent suggests it again.
func TestKeepSuggested(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread, req := suggested(t)
	seen := w.seen(t, id)[0]
	old := seen
	old.Reason = "別の理由"
	if err := w.review.KeepSuggested(ctx, pubUser, old); !errors.Is(err, review.ErrSuggestionMoved) {
		t.Errorf("another reason: %v", err)
	}
	if err := w.review.KeepSuggested(ctx, pubUser, seen); err != nil {
		t.Fatal(err)
	}
	if d := w.draftOf(t, thread); d == nil || !d.Picked || d.WithdrawSuggested {
		t.Errorf("the draft = %+v", d)
	}
	if len(w.suggestions(t, id)) != 0 {
		t.Error("still suggested")
	}
	if err := w.review.KeepSuggested(ctx, pubUser, seen); !errors.Is(err, review.ErrSuggestionMoved) {
		t.Errorf("again: %v", err)
	}
	if err := w.withdraw(pubAgent, thread, req); !errors.Is(err, review.ErrSuggestionKept) {
		t.Errorf("suggested again: %v", err)
	}
	if _, err := w.review.Finish(ctx, pubAgent, FinishInput{Request: req, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	if err := w.withdraw(pubAgent, thread, w.again(t, id)); !errors.Is(err, review.ErrSuggestionKept) {
		t.Errorf("in another request: %v", err)
	}
}

// Edited, thrown away or taken out by the user, the draft's suggestion is gone.
func TestSuggestionGoesWithTheDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread, _ := suggested(t)
	if _, err := w.review.DraftReply(ctx, pubUser, thread, "自分の文"); err != nil {
		t.Fatal(err)
	}
	if ss := w.suggestions(t, id); len(ss) != 0 {
		t.Errorf("the user's text is suggested: %+v", ss)
	}
	w, id, thread, _ = suggested(t)
	if err := w.review.DeleteReply(ctx, pubUser, thread, sugBody, 1); err != nil {
		t.Fatal(err)
	}
	if ss := w.suggestions(t, id); len(ss) != 0 {
		t.Errorf("thrown away: %+v", ss)
	}
}

// Suggesting at once with another write: the draft is in one of the two tables at most.
func TestSuggestRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, do := range map[string]func(w *theirsFix, id, thread, req string, seen []review.SuggestionSeen) error{
		"edit": func(w *theirsFix, _, thread, _ string, _ []review.SuggestionSeen) error {
			_, err := w.review.DraftReply(ctx, pubUser, thread, "自分の文")
			return err
		},
		"delete": func(w *theirsFix, _, thread, _ string, _ []review.SuggestionSeen) error {
			return w.review.DeleteReply(ctx, pubUser, thread, sugBody, 1)
		},
		"cancel": func(w *theirsFix, _, _, req string, _ []review.SuggestionSeen) error {
			_, err := w.review.Cancel(ctx, pubUser, req)
			return err
		},
		"suggest": func(w *theirsFix, _, thread, req string, _ []review.SuggestionSeen) error {
			return w.withdraw(pubAgent, thread, req)
		},
		"take": func(w *theirsFix, id, _, _ string, seen []review.SuggestionSeen) error {
			return w.review.TakeSuggestions(ctx, pubUser, id, seen)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for range 4 {
				w, id, thread, req := accepted(t)
				reply := w.replyID(t, thread)
				var seen []review.SuggestionSeen
				first := func() error { return w.withdraw(pubAgent, thread, req) }
				if name == "take" {
					// Withdrawn and kept at once: one answer.
					w.suggest(t, thread, req)
					seen = w.seen(t, id)
					first = func() error { return w.review.KeepSuggested(ctx, pubUser, seen[0]) }
				}
				var wg sync.WaitGroup
				var a, b error
				start := make(chan struct{})
				wg.Go(func() { <-start; a = first() })
				wg.Go(func() { <-start; b = do(w, id, thread, req, seen) })
				close(start)
				wg.Wait()
				live := w.query1(t, `SELECT count(*) FROM gh_replies WHERE id = ?`, reply)
				kept := w.query1(t, `SELECT count(*) FROM withdrawn_drafts WHERE reply_id = ?`, reply)
				if live == "1" && kept == "1" || live == "0" && kept == "0" && name != "delete" {
					t.Errorf("live %s, withdrawn %s (%v, %v)", live, kept, a, b)
				}
				if (name == "suggest" || name == "take") && (a == nil) == (b == nil) {
					t.Errorf("both or neither: %v, %v", a, b)
				}
			}
		})
	}
}

// approvals are the ways a review's screen is approved: each stops at a suggestion the
// screen did not show.
func approvals(w *theirsFix) map[string]func(pv readmodel.ReviewPreview) error {
	ctx := context.Background()
	return map[string]func(pv readmodel.ReviewPreview) error{
		"tui": func(pv readmodel.ReviewPreview) error {
			_, err := w.publish.ApproveReview(ctx, pubUser, pv)
			return err
		},
		// What the browser's begin is bound to, by the approval's own calculation.
		"web": func(pv readmodel.ReviewPreview) error {
			_, err := w.publish.ApprovalDigests(ctx, actor.UserWeb, pv)
			return err
		},
	}
}

// A suggestion made after the screen was opened stops the approval, the row in or out; one
// shown does not, and changes no choice of the screen's.
func TestApproveSuggested(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, in := range []bool{true, false} {
		w, id, thread, req := accepted(t)
		if _, _, err := w.review.DraftReplyAt(ctx, pubUser, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "自分の指摘"}); err != nil {
			t.Fatal(err)
		}
		pv := w.prepareReview(t, id)
		if len(pv.Lines) != 2 {
			t.Fatalf("lines = %+v", pv.Lines)
		}
		chosen := pv.Lines[0].Selected
		for i := range pv.Lines {
			pv.Lines[i].Selected = pv.Lines[i].ThreadID != thread || in
		}
		w.suggest(t, thread, req)
		for name, approve := range approvals(w) {
			if err := approve(pv); !errors.Is(err, ErrChanged) {
				t.Errorf("%s, in %v: %v", name, in, err)
			}
		}
		if w.send(t); len(w.hub.reviewWrites()) != 0 {
			t.Fatalf("sent: %s", w.hub.opsOf())
		}
		// Read again, it is shown first, with the reason and the same choice.
		pv = w.prepareReview(t, id)
		if len(pv.Warnings) == 0 || pv.Warnings[0].String() != SuggestedNote(i18n.Ja, 1) {
			t.Errorf("warnings = %q", pv.Warnings)
		}
		var line *readmodel.ReviewItem
		for i := range pv.Lines {
			if pv.Lines[i].ThreadID == thread {
				line = &pv.Lines[i]
			}
		}
		if line == nil || line.Suggested == nil || line.Suggested.Reason.String() != wdReason || line.Selected != chosen {
			t.Fatalf("line = %+v", line)
		}
		line.Selected = in
		if ov := w.overview(t, id); ov.Suggested != 1 {
			t.Errorf("the overview tells %d", ov.Suggested)
		}
		for name, approve := range approvals(w) {
			if name == "tui" {
				continue
			}
			if err := approve(pv); err != nil {
				t.Errorf("%s, shown: %v", name, err)
			}
		}
		if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
			t.Fatalf("shown: %v", err)
		}
		w.send(t)
		ws := w.hub.reviewWrites()
		if want := map[bool]int{true: 2, false: 1}[in]; len(ws) != 1 || len(ws[0].lines) != want {
			t.Errorf("writes = %+v", ws)
		}
		if ov := w.overview(t, id); ov.Suggested != 0 {
			t.Errorf("sent (in %v), the overview still tells %d", in, ov.Suggested)
		}
		// Left out it is a memo, still suggested.
		if ss := w.suggestions(t, id); (len(ss) == 1 && ss[0].Memo) == in {
			t.Errorf("in %v: %+v", in, ss)
		}
	}

	// Kept on another screen meanwhile: no matter.
	w, id, _, _ := suggested(t)
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	if err := w.review.KeepSuggested(ctx, pubUser, pv.Lines[0].Suggested.Seen()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Errorf("kept meanwhile: %v", err)
	}
}

// A group's approval stops the same way.
func TestApproveSuggestedGroup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread, req := accepted(t)
	w.published(t)
	w.syncPR(t)
	w.sendFix.propose(t, pubAgent, ptr("new title"), nil)
	out, err := w.review.WithGroups(w.groups()).GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{
		{Change: id, Kind: readmodel.ScreenReview}, {Change: w.change, Kind: readmodel.ScreenEdit}}})
	if err != nil {
		t.Fatalf("group: %v", err)
	}
	rpv, epv := w.reviewPicked(t, id), w.prepareEdit(t)
	w.suggest(t, thread, req)
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, out.GroupID, 0, []readmodel.Screen{rpv, epv}); err == nil {
		t.Error("approved with a suggestion not shown")
	}
	if n := w.query1(t, `SELECT count(*) FROM outbox WHERE kind IN ('submit_review', 'update_pr')`); n != "0" {
		t.Errorf("%s operations queued", n)
	}
}

// A review GitHub refused is not sent again while withdrawing a draft of it is suggested:
// kept, it goes; withdrawn, it does not.
func TestRetrySuggested(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	failed := func(t *testing.T) (*theirsFix, string) {
		w, id, thread, req := accepted(t)
		w.hub.fail("SubmitReview", &outbox.Report{Outcome: outbox.Refused, Message: "no"})
		w.approveLine(t, id, "")
		w.send(t)
		if !w.opIn(t, id, "", "failed") {
			t.Fatalf("ops = %+v", w.reviewOps(t, id))
		}
		w.hub.fail("SubmitReview", nil)
		w.suggest(t, thread, req)
		if err := w.publish.Retry(ctx, pubUser, id); !errors.Is(err, ErrRetrySuggested) {
			t.Fatalf("retried: %v", err)
		}
		if w.send(t); len(w.hub.reviewWrites()) != 1 { // (the one refused)
			t.Fatalf("sent: %s", w.hub.opsOf())
		}
		return w, id
	}
	w, id := failed(t)
	if err := w.review.KeepSuggested(ctx, pubUser, w.seen(t, id)[0]); err != nil {
		t.Fatal(err)
	}
	if err := w.publish.Retry(ctx, pubUser, id); err != nil {
		t.Fatalf("kept: %v", err)
	}
	if w.send(t); len(w.hub.reviewWrites()) != 2 {
		t.Errorf("kept, not sent: %s", w.hub.opsOf())
	}

	w, id = failed(t)
	if err := w.review.TakeSuggestions(ctx, pubUser, id, w.seen(t, id)); err != nil {
		t.Fatal(err)
	}
	_ = w.publish.Retry(ctx, pubUser, id)
	if w.send(t); len(w.hub.reviewWrites()) != 1 {
		t.Errorf("withdrawn, yet sent: %s", w.hub.opsOf())
	}
}

// The agents read that it is suggested, never why nor what the user decided.
func TestSuggestedReads(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread, _ := suggested(t)
	var q AgentQuery = w.query
	check := func(name string, v any, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), wdReason) {
			t.Errorf("%s has the reason: %s", name, b)
		}
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		n := string(by) + " "
		v1, err := q.Changes(ctx, by)
		check(n+"changes", v1, err)
		v2, err := q.Summary(ctx, by, id)
		check(n+"summary", v2, err)
		v3, err := q.Detail(ctx, by, id)
		check(n+"detail", v3, err)
		v4, err := q.Threads(ctx, by, id, ThreadFilter{State: "all"})
		check(n+"threads", v4, err)
		v5, err := q.Thread(ctx, by, thread)
		check(n+"thread", v5, err)
		if v5.ReplyDraft == nil || !v5.ReplyDraft.WithdrawSuggested {
			t.Errorf("%s: the thread's draft = %+v", by, v5.ReplyDraft)
		}
		v6, err := q.Drafts(ctx, by, id)
		check(n+"drafts", v6, err)
		if len(v6.Drafts) != 1 || !v6.Drafts[0].WithdrawSuggested {
			t.Errorf("%s: drafts = %+v", by, v6.Drafts)
		}
		v7, err := q.ThreadMessages(ctx, by, id, "", "")
		check(n+"messages", v7, err)
		v8, err := q.Requests(ctx, by, id)
		check(n+"requests", v8, err)
		v9, err := q.AskText(ctx, by, AskInput{Target: AskTarget{Change: id}, Question: "?"})
		check(n+"ask", v9, err)
		ov, err := w.query.Overview(ctx, by, id)
		check(n+"overview", ov, err)
		if ov.Suggested != 0 {
			t.Errorf("%s: the overview tells %d", by, ov.Suggested)
		}
	}
	check("the screen", w.prepareReview(t, id), nil)
	if _, raw := w.submitSend(t, id); strings.Contains(raw, wdReason) || !strings.Contains(raw, `"withdraw_suggested":true`) {
		t.Errorf("approval show: %s", raw)
	}
	if err := w.review.KeepSuggested(ctx, pubUser, w.seen(t, id)[0]); err != nil {
		t.Fatal(err)
	}
	if th, err := q.Thread(ctx, pubAgent, thread); err != nil || th.ReplyDraft == nil || th.ReplyDraft.WithdrawSuggested {
		t.Errorf("kept: %+v, %v", th.ReplyDraft, err)
	}
}
