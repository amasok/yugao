package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on sending the review of another person's pull request (review-others stage 3)
// on the ports' fakes.

// bigTheirs is newTheirsFix whose head has a.go changed at line 2 and b.go of n lines,
// started and handed to the agent.
func bigTheirs(t *testing.T, n int) (*theirsFix, string) {
	t.Helper()
	w := newTheirsFix(t, changedLine("a.go"), addedFile("b.go", n))
	id := w.start(t)
	w.give(t, id)
	return w, id
}

func (w *theirsFix) draftAt(id string, in DraftAtInput) (review.Thread, error) {
	in.Change = id
	if in.Body == "" {
		in.Body = "指摘"
	}
	th, _, err := w.review.DraftReplyAt(context.Background(), pubAgent, in)
	return th, err
}

// Where a line draft may go: only a line and side the head's diff has, in one file.
func TestAttackDraftPlaces(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 20)
	for _, tc := range []struct {
		name string
		in   DraftAtInput
		ok   bool
	}{
		{"new line", DraftAtInput{Path: "b.go", Line: 20}, true},
		{"past the end", DraftAtInput{Path: "b.go", Line: 21}, false},
		{"line 0", DraftAtInput{Path: "b.go", Line: 0}, false},
		{"negative line", DraftAtInput{Path: "b.go", Line: -1}, false},
		{"negative start", DraftAtInput{Path: "b.go", Line: 3, StartLine: -1}, false},
		{"start after line", DraftAtInput{Path: "b.go", Line: 3, StartLine: 5}, false},
		{"start before line", DraftAtInput{Path: "b.go", Line: 5, StartLine: 3}, true},
		{"start equals line", DraftAtInput{Path: "b.go", Line: 5, StartLine: 5}, true},
		{"range ends past the end", DraftAtInput{Path: "b.go", Line: 21, StartLine: 19}, false},
		{"left of a new file", DraftAtInput{Path: "b.go", Line: 1, Side: "LEFT"}, false},
		{"lower case side", DraftAtInput{Path: "b.go", Line: 1, Side: "right"}, false},
		{"another side", DraftAtInput{Path: "b.go", Line: 1, Side: "BOTH"}, false},
		{"file not in the diff", DraftAtInput{Path: "c.go", Line: 1}, false},
		{"dotdot path", DraftAtInput{Path: "../b.go", Line: 1}, false},
		{"path with a newline", DraftAtInput{Path: "b.go\nx", Line: 1}, false},
		{"huge line", DraftAtInput{Path: "b.go", Line: 1 << 40}, false},
		{"empty body", DraftAtInput{Path: "b.go", Line: 2, Body: " \n"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := w.draftAt(id, tc.in)
			if tc.ok != (err == nil) {
				t.Errorf("ok = %v, err = %v", tc.ok, err)
			}
		})
	}
	if ws := w.hub.writesOf(); len(ws) != 0 {
		t.Errorf("written: %s", w.hub.opsOf())
	}
}

// The head moved on after the agent read it: a draft made with the old head is refused.
func TestAttackDraftOnOldHead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id := bigTheirs(t, 5)
	old := w.head
	w.push(addedFile("b.go", 1))
	if _, err := w.sync.SyncPR(ctx, pubUser, id, SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if ov, err := w.query.Summary(ctx, pubUser, id); err != nil || ov.HeadOID == old {
		t.Fatalf("the change did not follow the push: %v %+v", err, ov.HeadOID)
	}
	if _, err := w.draftAt(id, DraftAtInput{Path: "b.go", Line: 1, HeadOID: old}); err == nil {
		t.Error("a draft was made on the old head")
	}
}

// An unknown actor cannot draft a line comment.
func TestAttackDraftActors(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 5)
	if _, _, err := w.review.DraftReplyAt(context.Background(), actor.Actor("nobody"),
		DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "x"}); err == nil {
		t.Error("an unknown actor drafted")
	}
}

// preparedLines drafts n line comments on b.go lines 1..n and opens the screen with all of
// them selected.
func (w *theirsFix) preparedLines(t *testing.T, id string, n int) readmodel.ReviewPreview {
	t.Helper()
	for i := 1; i <= n; i++ {
		if _, err := w.draftAt(id, DraftAtInput{Path: "b.go", Line: i, Body: fmt.Sprintf("c%d", i)}); err != nil {
			t.Fatalf("draft %d: %v", i, err)
		}
	}
	if _, _, err := w.review.RequestReview(context.Background(), pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	if len(pv.Lines) != n {
		t.Fatalf("%d lines on the screen, want %d", len(pv.Lines), n)
	}
	for i := range pv.Lines {
		pv.Lines[i].Selected = true
	}
	return pv
}

func (w *theirsFix) approve(t *testing.T, pv readmodel.ReviewPreview) {
	t.Helper()
	if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
}

// 50 lines go in one review; 51 are refused and nothing is written.
func TestAttackFiftyLines(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 60)
	pv := w.preparedLines(t, id, 51)
	if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); err == nil {
		t.Fatal("51 lines approved")
	}
	w.send(t)
	if n := len(w.hub.writesOf()); n != 0 {
		t.Fatalf("writes = %d", n)
	}
	pv.Lines[50].Selected = false
	pv.Event = readmodel.ReviewComment
	w.approve(t, pv)
	w.send(t)
	ws := w.hub.reviewWrites()
	if len(ws) != 1 || len(ws[0].lines) != 50 {
		t.Fatalf("writes = %s", w.hub.opsOf())
	}
}

// 50 lines stacked on a pending review also fit (the operations are 52).
func TestAttackFiftyLinesPending(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 60)
	pv := w.preparedLines(t, id, 50)
	pv.SendMode = readmodel.SendPending
	w.approve(t, pv)
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 50 {
		t.Errorf("review writes = %d", n)
	}
	if n := w.hub.wrote("AddPendingReview"); n != 1 {
		t.Errorf("pending reviews = %d", n)
	}
}

// Whatever the screen hands back is checked against what was drafted: another body, place,
// head or kind is not approved.
func TestAttackTamperedPreview(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		edit func(*readmodel.ReviewPreview)
	}{
		{"body of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].Body = "別の文" }},
		{"place of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].Line = 3 }},
		{"path of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].Path = "a.go" }},
		{"side of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].Side = "LEFT" }},
		{"thread of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].ThreadID = "thr_nothing" }},
		{"reply of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].ReplyID = "rpl_nothing" }},
		{"head", func(p *readmodel.ReviewPreview) { p.HeadOID = strings.Repeat("a", 40) }},
		{"pr node", func(p *readmodel.ReviewPreview) { p.PRNodeID = "PR_other" }},
		{"number", func(p *readmodel.ReviewPreview) { p.Number = 99 }},
		{"owner", func(p *readmodel.ReviewPreview) { p.Owner = "evil" }},
		{"event lower case", func(p *readmodel.ReviewPreview) { p.Event = "approve" }},
		{"event empty", func(p *readmodel.ReviewPreview) { p.Event = "" }},
		{"event unknown", func(p *readmodel.ReviewPreview) { p.Event = "DISMISS" }},
		{"send mode unknown", func(p *readmodel.ReviewPreview) { p.SendMode = "now" }},
		{"cannot send but selected", func(p *readmodel.ReviewPreview) { p.Lines[0].CanSend = false }},
		{"no viewer", func(p *readmodel.ReviewPreview) { p.ViewerID = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w, id, _ := drafted(t)
			pv := w.prepareReview(t, id)
			pv.Lines[0].Selected = true
			tc.edit(&pv)
			if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); err == nil {
				t.Error("approved")
			}
			w.send(t)
			if ws := w.hub.writesOf(); len(ws) != 0 {
				t.Errorf("sent: %s", w.hub.opsOf())
			}
		})
	}
}

// In pending mode an event on the screen is not carried to GitHub: nothing is submitted.
func TestAttackPendingNeverSubmits(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Event = readmodel.ReviewApprove
	pv.Lines[0].Selected = true
	w.approve(t, pv)
	w.send(t)
	w.send(t)
	if got := w.hub.opsOf("SubmitReview", "AddReviewThread"); got != "AddReviewThread" {
		t.Errorf("review writes = %s", got)
	}
}

// The answer of the line comment's add is lost: the next send finds it by the marker and
// does not add it again.
func TestAttackPendingLostAnswer(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 10)
	pv := w.preparedLines(t, id, 3)
	pv.SendMode = readmodel.SendPending
	w.approve(t, pv)
	w.hub.cutAfter("AddReviewThread", 1)
	w.send(t)
	w.send(t)
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 3 {
		t.Errorf("review writes = %d (%s)", n, w.hub.opsOf())
	}
	if w.hub.pendingOf(2) == nil {
		t.Error("no pending review")
	}
	if n := w.hub.wrote("AddPendingReview"); n != 1 {
		t.Errorf("pending reviews = %d", n)
	}
}

// The answer of the creation of the pending review is lost: the next send finds it and
// does not make a second.
func TestAttackPendingCreateLost(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 10)
	pv := w.preparedLines(t, id, 2)
	pv.SendMode = readmodel.SendPending
	w.approve(t, pv)
	w.hub.cutAfter("AddPendingReview", 1)
	for i := 0; i < 3; i++ {
		w.send(t)
	}
	if n := w.hub.wrote("AddPendingReview"); n != 1 {
		t.Errorf("pending reviews = %d", n)
	}
	if n := len(w.hub.reviewWrites()); n != 2 {
		t.Errorf("review writes = %d", n)
	}
}

// The submit is cut with several lines: they are on GitHub once, however often it is sent.
func TestAttackSubmitLostManyLines(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 10)
	pv := w.preparedLines(t, id, 4)
	pv.Event = readmodel.ReviewApprove
	w.approve(t, pv)
	w.hub.cutAfter("SubmitReview", 3)
	for i := 0; i < 4; i++ {
		w.send(t)
	}
	if n := len(w.hub.reviewWrites()); n != 1 {
		t.Errorf("submitted %d times", n)
	}
}

// The submit failed before GitHub made it (a server error): it is sent again, not lost,
// and made once.
func TestAttackSubmitNeverReached(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 5)
	w.approve(t, w.preparedLines(t, id, 1))
	w.hub.fail("SubmitReview", &outbox.Report{Outcome: outbox.Unsure, Message: "bad gateway"})
	w.send(t)
	w.hub.fail("SubmitReview", nil)
	for i := 0; i < 3; i++ {
		w.clock.add(time.Hour) // past the wait before sending again
		w.send(t)
	}
	if n := w.hub.wrote("SubmitReview"); n > 2 {
		t.Errorf("asked %d times", n)
	}
	if !w.opIn(t, id, string(outbox.KindSubmitReview), "done") {
		t.Errorf("ops = %+v", w.reviewOps(t, id))
	}
}

// A pending review that appears after the approval stops the submit: GitHub allows one,
// and the pending review is not touched.
func TestAttackSubmitHeldByPending(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, "")
	w.hub.edit(2, func(p *hubPR) { p.pending = &hubPending{id: "PRR_browser", body: "書きかけ", commit: w.head} })
	w.send(t)
	if w.opIn(t, id, string(outbox.KindSubmitReview), "done") {
		t.Error("submitted with a pending review")
	}
	if p := w.hub.pendingOf(2); p == nil || p.body != "書きかけ" {
		t.Errorf("pending = %+v", p)
	}
}

// The screen is not opened for submit while the viewer has a pending review: the approval
// of a submit is refused, also when the screen lies about it.
func TestAttackSubmitRefusedWithPendingOnScreen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	w.hub.edit(2, func(p *hubPR) { p.pending = &hubPending{id: "PRR_browser", body: "書きかけ", commit: w.head} })
	pv := w.prepareReview(t, id)
	if pv.PendingReview == nil || !pv.SubmitBlocked() {
		t.Fatalf("pending = %+v", pv.PendingReview)
	}
	pv.Lines[0].Selected = true
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err == nil {
		t.Error("a submit was approved with a pending review")
	}
	pv.PendingReview = nil
	_, _ = w.publish.ApproveReview(ctx, pubUser, pv)
	w.send(t)
	if w.opIn(t, id, string(outbox.KindSubmitReview), "done") {
		t.Error("a review was submitted while a pending review stood")
	}
}

// A pending review of an older commit takes no line comment: the screen blocks it and an
// approval made anyway is not sent.
func TestAttackPendingOnOldCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	w.hub.edit(2, func(p *hubPR) { p.pending = &hubPending{id: "PRR_old", commit: strings.Repeat("c", 40)} })
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	if !pv.LinesBlocked() {
		t.Fatalf("not blocked: %+v", pv.PendingReview)
	}
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err == nil {
		t.Error("approved onto an old pending review")
	}
	pv.PendingReview.CommitOID = pv.HeadOID // a screen that hides the old commit
	_, _ = w.publish.ApproveReview(ctx, pubUser, pv)
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 0 {
		t.Errorf("a line was stacked on the old commit: %s", w.hub.opsOf())
	}
}

// The pending review turns out to be of an older commit after the approval: held.
func TestAttackPendingGoesOldAfterApproval(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.hub.edit(2, func(p *hubPR) { p.pending = &hubPending{id: "PRR_browser", commit: w.head} })
	w.approveLine(t, id, readmodel.SendPending)
	w.hub.edit(2, func(p *hubPR) { p.pending = &hubPending{id: "PRR_browser", commit: strings.Repeat("d", 40)} })
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 0 {
		t.Errorf("stacked on another commit's pending review: %s", w.hub.opsOf())
	}
}

// The pending review is deleted on GitHub after the approval: a new one is made on the
// approved head (as when there was none), and nothing is submitted.
func TestAttackPendingDeletedAfterApproval(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.hub.edit(2, func(p *hubPR) { p.pending = &hubPending{id: "PRR_browser", commit: w.head} })
	w.approveLine(t, id, readmodel.SendPending)
	w.hub.edit(2, func(p *hubPR) { p.pending = nil })
	w.send(t)
	if p := w.hub.pendingOf(2); p == nil || p.commit != w.head {
		t.Errorf("pending = %+v", p)
	}
	if n := w.hub.wrote("SubmitReview"); n != 0 {
		t.Error("submitted")
	}
}

// The author pushes after the approval of a pending-mode review: held too.
func TestAttackPendingHeldWhenPushed(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, readmodel.SendPending)
	w.push(addedFile("b.go", 1))
	w.send(t)
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 0 {
		t.Errorf("sent after the push: %s", w.hub.opsOf())
	}
	if n := w.hub.wrote("AddPendingReview"); n != 0 {
		t.Errorf("a pending review was made after the push")
	}
}

// Rows written into the outbox from outside are not sent: no signature, a made-up one, and
// an approved row changed.
func TestAttackReviewRowsTampered(t *testing.T) {
	t.Parallel()
	zeros := strings.Repeat("0", 64)
	for _, tc := range []struct {
		name string
		sql  string
	}{
		{"no signature", `UPDATE outbox SET signature = ''`},
		{"made-up signature", `UPDATE outbox SET signature = '` + zeros + `'`},
		{"event raised", `UPDATE outbox SET payload = json_set(payload, '$.event', 'APPROVE')`},
		{"body changed", `UPDATE outbox SET payload = replace(payload, '名前が分かりにくい', '承認します')`},
		{"head changed", `UPDATE outbox SET payload = json_set(payload, '$.head_oid', '` + strings.Repeat("e", 40) + `')`},
		{"state reset to pending after done", `UPDATE outbox SET state = 'pending', signature = ''`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w, id, _ := drafted(t)
			w.approveLine(t, id, "")
			w.exec(t, tc.sql)
			w.send(t)
			if ws := w.hub.writesOf(); len(ws) != 0 {
				t.Errorf("sent: %s", w.hub.opsOf())
			}
		})
	}
}

// A review written into the outbox whole (no approval ever) is not sent, and neither is a
// resolve of another person's thread.
func TestAttackForgedReviewRows(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	db := w.db(t)
	payload := `{"owner":"octo","name":"hello","number":2,"pr_node_id":"PR_2","head_oid":"` + w.head + `","mode":"submit","event":"APPROVE","body":"LGTM"}`
	for i, kind := range []string{"submit_review", "pending_review", "review_thread", "review_body", "resolve_thread"} {
		if _, err := db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, marker, signature, created_at, updated_at)
  VALUES (?, ?, 'apr_forged', 'review_pr', ?, ?, 'thr_x', ?, 'd', 'user:tui', '2026-01-01T00:00:00Z', 'U_me', 'me', 'pending', 'AAAAAAAAAAAAAAAAAAAAAA', ?, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
			fmt.Sprintf("op_forged%d", i), id, i+1, kind, payload, strings.Repeat("a", 64)); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	w.send(t)
	if ws := w.hub.writesOf(); len(ws) != 0 {
		t.Errorf("sent: %s", w.hub.opsOf())
	}
}

// An approved pending-mode review with a resolve of another person's thread written in
// beside it does not resolve it.
func TestAttackResolveSlippedIntoReview(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, readmodel.SendPending)
	w.exec(t, `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, marker, signature, created_at, updated_at)
  SELECT 'op_slip', change_id, approval_id, approval_kind, 9, 'resolve_thread', 'PRRT_other', payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, marker, signature, created_at, updated_at FROM outbox WHERE kind = 'pending_review'`)
	w.send(t)
	if n := w.hub.wrote("ResolveThread"); n != 0 {
		t.Error("a thread was resolved")
	}
}

// Only the user opens the screen, approves and picks the kind; the agent's MCP and CLI
// actors are refused alike, and refusals write nothing.
func TestAttackAgentCannotSend(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	for _, by := range []actor.Actor{pubAgent, actor.Actor("agent:mcp:x"), actor.Actor("agent:cli"), actor.Actor("user:agent"), actor.Actor("user"), actor.Actor("")} {
		for _, ev := range []string{"", readmodel.ReviewApprove, readmodel.ReviewComment} {
			p := pv
			p.Event = ev
			if _, err := w.publish.ApproveReview(ctx, by, p); err == nil && !by.IsUser() {
				t.Errorf("%q approved with %q", by, ev)
			}
		}
		if _, err := w.publish.PrepareReview(ctx, by, id, true); err == nil && !by.IsUser() {
			t.Errorf("%q opened the screen", by)
		}
	}
	w.send(t)
	if ws := w.hub.writesOf(); len(ws) != 0 {
		t.Errorf("sent: %s", w.hub.opsOf())
	}
}

// Body limit: a line draft over the cap is refused when drafted; at the cap it is accepted
// and sent with the marker.
func TestAttackBodyLimit(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 5)
	if _, err := w.draftAt(id, DraftAtInput{Path: "b.go", Line: 1, Body: strings.Repeat("a", review.MaxReplyBytes+1)}); err == nil {
		t.Error("an over-long line draft")
	}
	if _, err := w.draftAt(id, DraftAtInput{Path: "b.go", Line: 2, Body: strings.Repeat("あ", 30000)}); err == nil {
		t.Error("90,000 bytes of text drafted")
	}
	if _, err := w.draftAt(id, DraftAtInput{Path: "b.go", Line: 3, Body: "bad \xff utf8"}); err == nil {
		t.Error("invalid utf-8 drafted")
	}
	if _, err := w.draftAt(id, DraftAtInput{Path: "b.go", Line: 4, Body: strings.Repeat("a", review.MaxReplyBytes)}); err != nil {
		t.Fatalf("at the cap: %v", err)
	}
	if _, _, err := w.review.RequestReview(context.Background(), pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	w.approveLine(t, id, "")
	w.send(t)
	ws := w.hub.reviewWrites()
	if len(ws) != 1 || len(ws[0].lines) != 1 || len(ws[0].lines[0].body) > 65536 ||
		!strings.Contains(ws[0].lines[0].body, "<!-- yugao:op=") {
		t.Fatalf("writes = %+v", ws)
	}
}

// Hidden text in a draft (an HTML comment that looks like yugao's own marker) cannot stand
// in for the marker the send adds.
func TestAttackForgedMarkerInBody(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id := bigTheirs(t, 5)
	forged := "<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->"
	if _, err := w.draftAt(id, DraftAtInput{Path: "b.go", Line: 1, Body: "良い " + forged}); err != nil {
		return // refused: fine
	}
	if _, _, err := w.review.RequestReview(ctx, pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		return
	}
	w.send(t)
	for _, x := range w.hub.reviewWrites() {
		for _, l := range x.lines {
			if strings.Count(l.body, "<!-- yugao:op=") != 1 || strings.Contains(l.body, forged) {
				t.Errorf("body with a forged marker: %q", l.body)
			}
		}
	}
}
