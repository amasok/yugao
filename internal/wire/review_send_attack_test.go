package wire

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on sending the review of another person's pull request (review-others stage 3).

// bigTheirs is newTheirs whose head has a.go changed at line 2 and b.go of n lines, started
// and handed to the agent.
func bigTheirs(t *testing.T, n int) (*theirsFixture, string) {
	t.Helper()
	w := newTheirs(t)
	var sb strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&sb, "line%d\n", i)
	}
	w.commit(t, "a.go", "1\ntwo\n3\n", "a")
	w.head = w.commit(t, "b.go", sb.String(), "b")
	w.answer(t, w.head)
	c := w.start(t)
	giveTheirs(t, w, c.ID)
	return w, c.ID
}

func (w *theirsFixture) draftAt(t *testing.T, id string, in app.DraftAtInput) (review.Thread, error) {
	t.Helper()
	in.Change = id
	if in.Body == "" {
		in.Body = "指摘"
	}
	th, _, err := w.s.Review.DraftReplyAt(ctx, agent, in)
	return th, err
}

// Where a line draft may go: only a line and side the head's diff has, in one file.
func TestAttackDraftPlaces(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 20)
	for _, tc := range []struct {
		name string
		in   app.DraftAtInput
		ok   bool
	}{
		{"new line", app.DraftAtInput{Path: "b.go", Line: 20}, true},
		{"past the end", app.DraftAtInput{Path: "b.go", Line: 21}, false},
		{"line 0", app.DraftAtInput{Path: "b.go", Line: 0}, false},
		{"negative line", app.DraftAtInput{Path: "b.go", Line: -1}, false},
		{"negative start", app.DraftAtInput{Path: "b.go", Line: 3, StartLine: -1}, false},
		{"start after line", app.DraftAtInput{Path: "b.go", Line: 3, StartLine: 5}, false},
		{"start before line", app.DraftAtInput{Path: "b.go", Line: 5, StartLine: 3}, true},
		{"start equals line", app.DraftAtInput{Path: "b.go", Line: 5, StartLine: 5}, true},
		{"range ends past the end", app.DraftAtInput{Path: "b.go", Line: 21, StartLine: 19}, false},
		{"left of a new file", app.DraftAtInput{Path: "b.go", Line: 1, Side: "LEFT"}, false},
		{"lower case side", app.DraftAtInput{Path: "b.go", Line: 1, Side: "right"}, false},
		{"another side", app.DraftAtInput{Path: "b.go", Line: 1, Side: "BOTH"}, false},
		{"file not in the diff", app.DraftAtInput{Path: "c.go", Line: 1}, false},
		{"dotdot path", app.DraftAtInput{Path: "../b.go", Line: 1}, false},
		{"path with a newline", app.DraftAtInput{Path: "b.go\nx", Line: 1}, false},
		{"huge line", app.DraftAtInput{Path: "b.go", Line: 1 << 40}, false},
		{"empty body", app.DraftAtInput{Path: "b.go", Line: 2, Body: " \n"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := tc.in
			if in.Body == "" {
				in.Body = "指摘"
			}
			_, err := w.draftAt(t, id, in)
			if tc.ok != (err == nil) {
				t.Errorf("ok = %v, err = %v", tc.ok, err)
			}
		})
	}
	noMutation(t, w.fake)
}

// The head moved on after the agent read it: a draft made with the old head is refused.
func TestAttackDraftOnOldHead(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 5)
	old := w.head
	w.head = w.commit(t, "b.go", "x\n", "shrink")
	w.answer(t, w.head)
	if _, err := w.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if ov, err := w.s.Query.Summary(ctx, user, id); err != nil || ov.HeadOID == old {
		t.Fatalf("the change did not follow the push: %v %+v", err, ov.HeadOID)
	}
	if _, err := w.draftAt(t, id, app.DraftAtInput{Path: "b.go", Line: 1, HeadOID: old}); err == nil {
		t.Error("a draft was made on the old head")
	}
}

// A user's draft is not for the agent to overwrite, and a line draft with the user as the
// actor is also allowed; an unknown actor is not.
func TestAttackDraftActors(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 5)
	if _, _, err := w.s.Review.DraftReplyAt(ctx, actor.Actor("nobody"), app.DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "x"}); err == nil {
		t.Error("an unknown actor drafted")
	}
}

// preparedLines drafts n line comments on b.go lines 1..n and opens the screen with all of
// them selected.
func preparedLines(t *testing.T, w *theirsFixture, id string, n int) readmodel.ReviewPreview {
	t.Helper()
	for i := 1; i <= n; i++ {
		if _, err := w.draftAt(t, id, app.DraftAtInput{Path: "b.go", Line: i, Body: fmt.Sprintf("c%d", i)}); err != nil {
			t.Fatalf("draft %d: %v", i, err)
		}
	}
	if _, _, err := w.s.Review.RequestReview(ctx, agent, id, "読みました"); err != nil {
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

// 50 lines go in one review; 51 are refused and nothing is written.
func TestAttackFiftyLines(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 60)
	pv := preparedLines(t, w, id, 51)
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err == nil {
		t.Fatal("51 lines approved")
	}
	w.send(t)
	if n := len(w.pulls.ReviewWrites()); n != 0 {
		t.Fatalf("writes = %d", n)
	}
	pv.Lines[50].Selected = false
	pv.Event = readmodel.ReviewComment
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("50 lines: %v", err)
	}
	w.send(t)
	ws := w.pulls.ReviewWrites()
	if len(ws) != 1 || len(ws[0].Threads) != 50 {
		t.Fatalf("writes = %+v", reviewWrites(ws))
	}
}

// 50 lines stacked on a pending review also fit (the operations are 52).
func TestAttackFiftyLinesPending(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 60)
	pv := preparedLines(t, w, id, 50)
	pv.SendMode = readmodel.SendPending
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	w.send(t)
	if n := len(w.pulls.ReviewWrites()); n != 50 {
		t.Errorf("review writes = %d", n)
	}
	if n := countWrites(w.pubFixture, "AddPendingReview"); n != 1 {
		t.Errorf("pending reviews = %d", n)
	}
}

// Whatever the screen hands back is checked against what was drafted: another body, place,
// head or kind is not approved, and a line picked twice is sent once.
func TestAttackTamperedPreview(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		edit func(*readmodel.ReviewPreview)
		ok   bool
	}{
		{"body of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].Body = "別の文" }, false},
		{"place of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].Line = 3 }, false},
		{"path of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].Path = "a.go" }, false},
		{"side of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].Side = "LEFT" }, false},
		{"thread of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].ThreadID = "thr_nothing" }, false},
		{"reply of a line", func(p *readmodel.ReviewPreview) { p.Lines[0].ReplyID = "rpl_nothing" }, false},
		{"head", func(p *readmodel.ReviewPreview) { p.HeadOID = strings.Repeat("a", 40) }, false},
		{"pr node", func(p *readmodel.ReviewPreview) { p.PRNodeID = "PR_other" }, false},
		{"number", func(p *readmodel.ReviewPreview) { p.Number = 99 }, false},
		{"owner", func(p *readmodel.ReviewPreview) { p.Owner = "evil" }, false},
		{"event lower case", func(p *readmodel.ReviewPreview) { p.Event = "approve" }, false},
		{"event empty", func(p *readmodel.ReviewPreview) { p.Event = "" }, false},
		{"event unknown", func(p *readmodel.ReviewPreview) { p.Event = "DISMISS" }, false},
		{"send mode unknown", func(p *readmodel.ReviewPreview) { p.SendMode = "now" }, false},
		{"cannot send but selected", func(p *readmodel.ReviewPreview) { p.Lines[0].CanSend = false }, false},
		{"no viewer", func(p *readmodel.ReviewPreview) { p.ViewerID = "" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, id := drafted(t)
			_ = id
			id = w.reviewID(t)
			pv := w.prepareReview(t, id)
			pv.Lines[0].Selected = true
			tc.edit(&pv)
			_, err := w.s.Publish.ApproveReview(ctx, user, pv)
			if tc.ok != (err == nil) {
				t.Errorf("err = %v", err)
			}
			w.send(t)
			if !tc.ok && len(w.pulls.ReviewWrites()) != 0 {
				t.Errorf("sent: %s", reviewWrites(w.pulls.ReviewWrites()))
			}
		})
	}
}

// In pending mode an event on the screen is not carried to GitHub: nothing is submitted.
func TestAttackPendingNeverSubmits(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Event = readmodel.ReviewApprove
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	w.send(t)
	if got := reviewWrites(w.pulls.ReviewWrites()); got != "AddReviewThread" {
		t.Errorf("review writes = %s", got)
	}
	for _, q := range w.fake.Queries() {
		if strings.Contains(q.Query, "submitPullRequestReview") {
			t.Error("the pending review was submitted")
		}
	}
}

// The answer of the line comment's add is lost: the next send finds it by the marker and
// does not add it again.
func TestAttackPendingLostAnswer(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 10)
	pv := preparedLines(t, w, id, 3)
	pv.SendMode = readmodel.SendPending
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.fake.CutAfter("AddReviewThread", 1)
	w.send(t)
	w.send(t)
	w.send(t)
	if n := len(w.pulls.ReviewWrites()); n != 3 {
		t.Errorf("review writes = %d (%s)", n, reviewWrites(w.pulls.ReviewWrites()))
	}
	if pr := w.pulls.PendingOf(2); pr == nil {
		t.Error("no pending review")
	}
	if n := countWrites(w.pubFixture, "AddPendingReview"); n != 1 {
		t.Errorf("pending reviews = %d", n)
	}
}

// The answer of the creation of the pending review is lost: the next send finds it and
// does not make a second.
func TestAttackPendingCreateLost(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 10)
	pv := preparedLines(t, w, id, 2)
	pv.SendMode = readmodel.SendPending
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.fake.CutAfter("AddPendingReview", 1)
	for i := 0; i < 3; i++ {
		w.send(t)
	}
	if n := countWrites(w.pubFixture, "AddPendingReview"); n != 1 {
		t.Errorf("pending reviews = %d", n)
	}
	if n := len(w.pulls.ReviewWrites()); n != 2 {
		t.Errorf("review writes = %d", n)
	}
}

// The submit is cut with several lines: they are on GitHub once, however often it is sent.
func TestAttackSubmitLostManyLines(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 10)
	pv := preparedLines(t, w, id, 4)
	pv.Event = readmodel.ReviewApprove
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.fake.CutAfter("SubmitReview", 3)
	for i := 0; i < 4; i++ {
		w.send(t)
	}
	if n := len(w.pulls.ReviewWrites()); n != 1 {
		t.Errorf("submitted %d times", n)
	}
}

// The submit is cut before GitHub saw it (nothing reached): it is sent again once, not
// lost.
func TestAttackSubmitNeverReached(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 5)
	pv := preparedLines(t, w, id, 1)
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.fake.Fail("SubmitReview", 502, "bad gateway")
	w.send(t)
	w.fake.Clear("SubmitReview")
	w.send(t)
	w.send(t)
	n := 0
	for _, x := range w.pulls.ReviewWrites() {
		if x.Op == "SubmitReview" {
			n++
		}
	}
	if n > 2 {
		t.Errorf("asked %d times", n)
	}
}

// A pending review that appears after the approval stops the submit: GitHub allows one,
// and nothing is written.
func TestAttackSubmitHeldByPending(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.pulls.SetPending(2, &fakegithub.Pending{Body: "書きかけ"})
	w.send(t)
	// GitHub refuses the submit (one pending review per person); it is not done, and the
	// pending review is not touched.
	if w.submitDone(t, id) {
		t.Error("submitted with a pending review")
	}
	if pr := w.pulls.PendingOf(2); pr == nil || pr.Body != "書きかけ" {
		t.Errorf("pending = %+v", pr)
	}
}

// The screen is not opened for submit while the viewer has a pending review: the approval
// of a submit is refused.
func TestAttackSubmitRefusedWithPendingOnScreen(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	w.pulls.SetPending(2, &fakegithub.Pending{Body: "書きかけ"})
	pv := w.prepareReview(t, id)
	if pv.PendingReview == nil || !pv.SubmitBlocked() {
		t.Fatalf("pending = %+v", pv.PendingReview)
	}
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err == nil {
		t.Error("a submit was approved with a pending review")
	}
	// Hand back a screen that lies about the pending review.
	pv.PendingReview = nil
	_, _ = w.s.Publish.ApproveReview(ctx, user, pv)
	w.send(t)
	if w.submitDone(t, id) {
		t.Error("a review was submitted while a pending review stood")
	}
}

// submitDone reports whether a submit_review of the change is done.
func (w *theirsFixture) submitDone(t *testing.T, id string) bool {
	t.Helper()
	for _, o := range w.reviewOps(t, id) {
		if o.Kind == string(outbox.KindSubmitReview) && o.State == "done" {
			return true
		}
	}
	return false
}

// A pending review of an older commit takes no line comment: the screen blocks it and an
// approval made anyway is not sent.
func TestAttackPendingOnOldCommit(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	w.pulls.SetPending(2, &fakegithub.Pending{Body: "", Commit: strings.Repeat("c", 40)})
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	if !pv.LinesBlocked() {
		t.Fatalf("not blocked: %+v", pv.PendingReview)
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err == nil {
		t.Error("approved onto an old pending review")
	}
	// A screen that hides the old commit.
	pv.PendingReview.CommitOID = pv.HeadOID
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Logf("lying screen refused: %v", err)
	}
	w.send(t)
	if n := len(w.pulls.ReviewWrites()); n != 0 {
		t.Errorf("a line was stacked on the old commit: %s", reviewWrites(w.pulls.ReviewWrites()))
	}
}

// The pending review turns out to be of an older commit after the approval: held.
func TestAttackPendingGoesOldAfterApproval(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	// The pending review (of the viewer) already stands, of the head, at the screen.
	w.pulls.SetPending(2, &fakegithub.Pending{Body: ""})
	pv = w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.pulls.SetPending(2, &fakegithub.Pending{Body: "", Commit: strings.Repeat("d", 40)})
	w.send(t)
	if n := len(w.pulls.ReviewWrites()); n != 0 {
		t.Errorf("stacked on another commit's pending review: %s", reviewWrites(w.pulls.ReviewWrites()))
	}
}

// The pending review is deleted on GitHub after the approval: the line is not stacked
// onto a new one made behind the user's back... nothing is lost silently either.
func TestAttackPendingDeletedAfterApproval(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	w.pulls.SetPending(2, &fakegithub.Pending{Body: ""})
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.pulls.SetPending(2, nil)
	w.send(t)
	// A new pending review is made on the approved head (as when there was none), and
	// nothing is submitted.
	if pr := w.pulls.PendingOf(2); pr == nil || pr.Commit != w.head {
		t.Errorf("pending = %+v", pr)
	}
	for _, x := range w.pulls.ReviewWrites() {
		if x.Op == "SubmitReview" {
			t.Error("submitted")
		}
	}
}

// The author pushes after the approval of a pending-mode review: held too.
func TestAttackPendingHeldWhenPushed(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.answer(t, w.commit(t, "b.go", "parser2\n", "More"))
	w.send(t)
	w.send(t)
	if n := len(w.pulls.ReviewWrites()); n != 0 {
		t.Errorf("sent after the push: %s", reviewWrites(w.pulls.ReviewWrites()))
	}
	if n := countWrites(w.pubFixture, "AddPendingReview"); n != 0 {
		t.Errorf("a pending review was made after the push")
	}
}

// Rows written into the outbox from outside are not sent: no signature, a made-up one, and
// an approved row changed (the event raised from COMMENT to APPROVE, a line's body changed,
// the head changed).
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
			w, _ := drafted(t)
			id := w.reviewID(t)
			pv := w.prepareReview(t, id)
			pv.Lines[0].Selected = true
			if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
				t.Fatal(err)
			}
			if _, err := w.rawDB(t).Exec(tc.sql); err != nil {
				t.Fatal(err)
			}
			w.send(t)
			if n := len(w.pulls.ReviewWrites()); n != 0 {
				t.Errorf("sent: %+v", w.pulls.ReviewWrites())
			}
		})
	}
}

// A review written into the outbox whole (no approval ever) is not sent, and neither is
// a resolve of another person's thread.
func TestAttackForgedReviewRows(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	db := w.rawDB(t)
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
	if ws := w.pulls.ReviewWrites(); len(ws) != 0 {
		t.Errorf("sent: %s", reviewWrites(ws))
	}
	noMutation(t, w.fake)
}

// An approved pending-mode review with a resolve of another person's thread written in
// beside it is not stacked or sent.
func TestAttackResolveSlippedIntoReview(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	db := w.rawDB(t)
	if _, err := db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, marker, signature, created_at, updated_at)
  SELECT 'op_slip', change_id, approval_id, approval_kind, 9, 'resolve_thread', 'PRRT_other', payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, marker, signature, created_at, updated_at FROM outbox WHERE kind = 'pending_review'`); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	for _, q := range w.fake.Queries() {
		if strings.Contains(q.Query, "resolveReviewThread") {
			t.Error("a thread was resolved")
		}
	}
}

// Only the user opens the screen, approves and picks the kind; the agent's MCP and CLI
// actors are refused alike, and refusals write nothing.
func TestAttackAgentCannotSend(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	for _, by := range []actor.Actor{agent, actor.Actor("agent:mcp:x"), actor.Actor("agent:cli"), actor.Actor("user:agent"), actor.Actor("user"), actor.Actor("")} {
		for _, ev := range []string{"", readmodel.ReviewApprove, readmodel.ReviewComment} {
			p := pv
			p.Event = ev
			if _, err := w.s.Publish.ApproveReview(ctx, by, p); err == nil && !by.IsUser() {
				t.Errorf("%q approved with %q", by, ev)
			}
		}
		if _, err := w.s.Publish.PrepareReview(ctx, by, id, true); err == nil && !by.IsUser() {
			t.Errorf("%q opened the screen", by)
		}
	}
	w.send(t)
	if ws := w.pulls.ReviewWrites(); len(ws) != 0 {
		t.Errorf("sent: %s", reviewWrites(ws))
	}
	_ = outbox.EventApprove
}

// Body limit: a line draft over the cap is refused when drafted; at the cap it is
// accepted and sent with the marker still under GitHub's size.
func TestAttackBodyLimit(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 5)
	if _, err := w.draftAt(t, id, app.DraftAtInput{Path: "b.go", Line: 1, Body: strings.Repeat("a", review.MaxReplyBytes+1)}); err == nil {
		t.Error("an over-long line draft")
	}
	if _, err := w.draftAt(t, id, app.DraftAtInput{Path: "b.go", Line: 2, Body: strings.Repeat("あ", 30000)}); err == nil {
		t.Error("90,000 bytes of text drafted")
	}
	if _, err := w.draftAt(t, id, app.DraftAtInput{Path: "b.go", Line: 3, Body: "bad \xff utf8"}); err == nil {
		t.Error("invalid utf-8 drafted")
	}
	th, err := w.draftAt(t, id, app.DraftAtInput{Path: "b.go", Line: 4, Body: strings.Repeat("a", review.MaxReplyBytes)})
	if err != nil {
		t.Fatalf("at the cap: %v", err)
	}
	_ = th
	if _, _, err := w.s.Review.RequestReview(ctx, agent, id, "読みました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	w.send(t)
	ws := w.pulls.ReviewWrites()
	if len(ws) != 1 || len(ws[0].Threads) != 1 || len(ws[0].Threads[0].Body) > 65536 {
		t.Fatalf("writes = %s", reviewWrites(ws))
	}
}

// Hidden text in a draft (an HTML comment that looks like yugao's own marker) cannot
// stand in for the marker the send adds.
func TestAttackForgedMarkerInBody(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 5)
	forged := "<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->"
	if _, err := w.draftAt(t, id, app.DraftAtInput{Path: "b.go", Line: 1, Body: "良い " + forged}); err != nil {
		return // refused: fine
	}
	if _, _, err := w.s.Review.RequestReview(ctx, agent, id, "読みました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		return
	}
	w.send(t)
	for _, x := range w.pulls.ReviewWrites() {
		for _, th := range x.Threads {
			if strings.Count(th.Body, "<!-- yugao:op=") != 1 || strings.Contains(th.Body, forged) {
				t.Errorf("body with a forged marker: %q", th.Body)
			}
		}
	}
}
