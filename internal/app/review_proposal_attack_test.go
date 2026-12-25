package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attack tests of an agent's proposal of the review (#168 a, openspec/changes/
// review-proposal-web-picks design.md 2〜4・6・9・11 章): who may write it, what it may
// never do, and what is read back from a store anyone can write.

// submitSend is approval show's submit_review of the change, and the whole JSON as an
// agent reads it.
func (w *theirsFix) submitSend(t *testing.T, id string) (readmodel.ApprovalSend, string) {
	t.Helper()
	w.change = id
	a, _ := w.showAndList(t, readmodel.ApprovalSchemaVersion)
	s := screenOf(a, readmodel.ScreenReview)
	if s == nil {
		t.Fatalf("no review screen: %+v", a.Screens)
	}
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range s.Sends {
		if x.Op == string(outbox.KindSubmitReview) {
			return x, string(raw)
		}
	}
	t.Fatalf("no submit_review in %+v", s.Sends)
	return readmodel.ApprovalSend{}, ""
}

func (w *theirsFix) exec(t *testing.T, q string, args ...any) error {
	t.Helper()
	_, err := w.sendFix.db(t).Exec(q, args...)
	return err
}

// Writers that only look like an agent, or are none, can neither put nor take away.
func TestProposeReviewForgedWritersAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	for _, by := range []actor.Actor{"", "AGENT:cli", "agent:", "agent:mcp:", "agent:mcp: x", "agent:mcp:x\x1b[2J", "agent:cli ",
		"agent:other", "user:tui ", "user:other", "github:octocat", "user:web\x00"} {
		if _, err := w.review.ProposeReview(ctx, by, "", id, ProposeReviewInput{Event: review.EventComment}); err == nil {
			t.Errorf("%q proposed", by)
		}
		if _, err := w.review.DiscardReviewProposal(ctx, by, id); err == nil {
			t.Errorf("%q discarded", by)
		}
	}
	if _, ok := w.storedProposal(t, id); ok {
		t.Error("a row written")
	}
	// A real agent's proposal is not taken away by a person.
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges})
	for _, by := range []actor.Actor{actor.UserTUI, actor.UserWeb, "AGENT:cli"} {
		if _, err := w.review.DiscardReviewProposal(ctx, by, id); err == nil {
			t.Errorf("%q discarded the agent's", by)
		}
	}
	if _, ok := w.storedProposal(t, id); !ok {
		t.Error("the proposal is gone")
	}
}

// A change without a head, or one that is closed, takes no proposal and nothing is written.
func TestProposeReviewNoHeadAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	if err := w.exec(t, `UPDATE changes SET head_oid = '' WHERE id = ?`, id); err != nil {
		t.Skipf("the table does not let a change without a head in: %v", err)
	}
	_, err := w.review.ProposeReview(ctx, pubAgent, "", id, ProposeReviewInput{Event: review.EventComment})
	if !errors.Is(err, review.ErrProposalNoHead) {
		t.Errorf("no head: %v", err)
	}
	if _, ok := w.storedProposal(t, id); ok {
		t.Error("written on a change without a head")
	}
}

// Rows written to the store from outside: the table refuses a writer that is no agent and a
// value out of the table; the ones it lets in (a broken head, time or writer) are none for
// the screen, which opens as it does without a proposal, in the TUI's and approval show.
func TestProposeReviewRowsFromOutsideAttack(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	ins := func(event, mode, by string) error {
		return w.exec(t, `INSERT INTO review_proposals (change_id, event, send_mode, reason, head_oid, proposed_by, proposed_at)
  VALUES (?, ?, ?, 'x', ?, ?, '2026-12-04T01:02:03Z')`, id, event, mode, w.head, by)
	}
	for _, tc := range [][3]string{{"COMMENT", "", "user:tui"}, {"COMMENT", "", "user:web"}, {"COMMENT", "", "AGENT:x"},
		{"COMMENT", "", ""}, {"DISMISS", "", "agent:cli"}, {"approve", "", "agent:cli"}, {"", "later", "agent:cli"}, {"", "", "agent:cli"}} {
		if err := ins(tc[0], tc[1], tc[2]); err == nil {
			t.Errorf("%q taken", tc)
			_ = w.exec(t, `DELETE FROM review_proposals`)
		}
	}
	base, _ := w.submitSend(t, id)
	for name, q := range map[string]string{
		"bad head":      `UPDATE review_proposals SET head_oid = 'HEAD'`,
		"empty head":    `UPDATE review_proposals SET head_oid = ''`,
		"bad time":      `UPDATE review_proposals SET proposed_at = 'yesterday'`,
		"zero time":     `UPDATE review_proposals SET proposed_at = '0001-01-01T00:00:00Z'`,
		"short writer":  `UPDATE review_proposals SET proposed_by = 'agent:'`,
		"unknown agent": `UPDATE review_proposals SET proposed_by = 'agent:tui'`,
	} {
		if err := ins("REQUEST_CHANGES", "pending", "agent:cli"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := w.exec(t, q); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		pv := w.prepareReview(t, id)
		if pv.Proposal != nil || pv.Event != readmodel.ReviewComment || pv.SendMode != readmodel.SendSubmit {
			t.Errorf("%s: the screen = %q %q %+v", name, pv.Event, pv.SendMode, pv.Proposal)
		}
		got, raw := w.submitSend(t, id)
		if strings.Contains(raw, "proposed_") || got.Event != base.Event || got.SendMode != base.SendMode {
			t.Errorf("%s: approval show %q %q", name, got.Event, got.SendMode)
		}
		_ = w.exec(t, `DELETE FROM review_proposals`)
	}
}

// The TUI's screen (PrepareReview) and approval show begin alike, for every proposal.
func TestProposeReviewScreensBeginAlikeAttack(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		in           ProposeReviewInput
		event, mode  string
		proposed     string // proposed_event in approval show
		wantProposed bool
	}{
		{"request changes + pending", ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending},
			readmodel.ReviewRequestChanges, readmodel.SendPending, readmodel.ReviewRequestChanges, true},
		{"comment + submit", ProposeReviewInput{Event: review.EventComment, SendMode: review.SendModeSubmit},
			readmodel.ReviewComment, readmodel.SendSubmit, readmodel.ReviewComment, true},
		{"request changes only", ProposeReviewInput{Event: review.EventRequestChanges},
			readmodel.ReviewRequestChanges, readmodel.SendSubmit, readmodel.ReviewRequestChanges, true},
		{"pending only", ProposeReviewInput{SendMode: review.SendModePending},
			readmodel.ReviewComment, readmodel.SendPending, "", true},
		{"approve is not the first choice", ProposeReviewInput{Event: review.EventApprove},
			readmodel.ReviewComment, readmodel.SendSubmit, readmodel.ReviewApprove, true},
		{"approve + pending", ProposeReviewInput{Event: review.EventApprove, SendMode: review.SendModePending},
			readmodel.ReviewComment, readmodel.SendPending, readmodel.ReviewApprove, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w, id, _ := drafted(t)
			w.propose(t, id, tc.in)
			pv := w.prepareReview(t, id)
			if pv.Event != tc.event || pv.SendMode != tc.mode {
				t.Errorf("TUI: %q %q, want %q %q", pv.Event, pv.SendMode, tc.event, tc.mode)
			}
			got, _ := w.submitSend(t, id)
			if got.Event != tc.event || got.SendMode != tc.mode {
				t.Errorf("approval show: %q %q, want %q %q", got.Event, got.SendMode, tc.event, tc.mode)
			}
			if got.ProposedEvent != tc.proposed {
				t.Errorf("proposed_event = %q, want %q", got.ProposedEvent, tc.proposed)
			}
			if got.Event == readmodel.ReviewApprove {
				t.Error("APPROVE became the first choice")
			}
		})
	}
}

// After the author pushes or after a review is approved, approval show has no proposed_*
// key, and the screens begin as if there were none.
func TestProposeReviewStaleHasNoKeysAttack(t *testing.T) {
	t.Parallel()
	t.Run("push", func(t *testing.T) {
		t.Parallel()
		w, id, _ := drafted(t)
		w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending, Reason: "古い"})
		if got, raw := w.submitSend(t, id); got.ProposedEvent == "" || !strings.Contains(raw, "proposed_reason") {
			t.Fatalf("not shown while current: %+v", got)
		}
		w.push(addedFile("b.go", 1))
		w.syncTheirs(t, id)
		got, raw := w.submitSend(t, id)
		if strings.Contains(raw, "proposed_") || got.Event != readmodel.ReviewComment || got.SendMode != readmodel.SendSubmit {
			t.Errorf("after a push: %q %q %q", got.Event, got.SendMode, raw)
		}
		// Put again on the new head, it is the first choice again.
		w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges})
		if got, _ := w.submitSend(t, id); got.Event != readmodel.ReviewRequestChanges {
			t.Errorf("put on the new head: %q", got.Event)
		}
	})
	t.Run("approved", func(t *testing.T) {
		t.Parallel()
		w, id, _ := drafted(t)
		w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending})
		w.approveLine(t, id, "")
		w.send(t)
		got, raw := w.submitSend(t, id)
		if strings.Contains(raw, "proposed_") || got.Event != readmodel.ReviewComment || got.SendMode != readmodel.SendSubmit {
			t.Errorf("after the approval: %q %q %q", got.Event, got.SendMode, raw)
		}
	})
}

// A pending proposal while the viewer has a pending review of an old commit: the lines are
// not picked in the TUI's screen and in approval show alike (design.md 11 章). Approval
// show reads the store's copy, which has no pending review of the viewer's (storedRead
// never sets PRRead.Pending), so it cannot unpick: a mismatch to settle with the design.
func TestProposeReviewPendingUnpicksInBothAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread := drafted(t)
	if _, err := w.review.PickReply(ctx, pubUser, thread, true); err != nil {
		t.Fatal(err)
	}
	w.hub.edit(2, func(p *hubPR) { p.pending = &hubPending{id: "PRR_old", commit: strings.Repeat("9", 40)} })
	selected := func() (tui, show []bool) {
		for _, l := range w.prepareReview(t, id).Lines {
			tui = append(tui, l.Selected)
		}
		w.change = id
		a, _ := w.showAndList(t, readmodel.ApprovalSchemaVersion)
		for _, x := range screenOf(a, readmodel.ScreenReview).Sends {
			if x.Op == string(outbox.KindReviewThread) && x.Selected != nil {
				show = append(show, *x.Selected)
			}
		}
		return
	}
	tui, show := selected()
	if len(tui) != 1 || len(show) != 1 || tui[0] != show[0] {
		t.Fatalf("without a proposal: %v %v", tui, show)
	}
	// The TUI's screen knows the viewer's pending review (read from GitHub) and puts the line
	// out. approval show reads the store only: the pending review is memory only, so it is
	// left to the TUI (left_to_tui: pending_review) and the line stays as the store has it.
	w.propose(t, id, ProposeReviewInput{SendMode: review.SendModePending})
	tui, show = selected()
	if len(tui) != 1 || len(show) != 1 || tui[0] || !show[0] {
		t.Errorf("with a pending proposal: TUI %v, approval show %v", tui, show)
	}
	a, _ := w.showAndList(t, readmodel.ApprovalSchemaVersion)
	if s := screenOf(a, readmodel.ScreenReview); s == nil || !slices.Contains(s.LeftToTUI, readmodel.LeftPendingReview) {
		t.Errorf("pending_review not left to the TUI: %+v", s)
	}
	// The proposal made the screens differ from the user's own p only by what was blocked.
	w.propose(t, id, ProposeReviewInput{SendMode: review.SendModeSubmit})
	tui, show = selected()
	if len(tui) != 1 || len(show) != 1 || tui[0] != show[0] {
		t.Errorf("with a submit proposal: TUI %v, approval show %v", tui, show)
	}
}

// The agent cannot change what the user picked: not by putting a proposal after the screen
// is open, nor after the approval; and a proposal reaches GitHub with nothing.
func TestProposeReviewCannotRewriteThePicksAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	pv := w.prepareReview(t, id) // COMMENT, submit
	opsBefore := w.hub.opsOf()
	// The agent proposes after the screen opened.
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending, Reason: "RC"})
	w.propose(t, id, ProposeReviewInput{Event: review.EventApprove, SendMode: review.SendModePending})
	if ws := w.hub.writesOf(); len(ws) != 0 || w.hub.opsOf() != opsBefore {
		t.Fatalf("a proposal reached GitHub: %s", w.hub.opsOf())
	}
	if n := len(w.reviewOps(t, id)); n != 0 {
		t.Fatalf("a proposal made %d operations", n)
	}
	if r := w.send(t); len(w.hub.writesOf()) != 0 {
		t.Fatalf("sent without an approval: %+v", r)
	}
	pv.Lines[0].Selected = true
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	// And after the approval, before it is sent.
	w.propose(t, id, ProposeReviewInput{Event: review.EventApprove, SendMode: review.SendModePending})
	w.send(t)
	ws := w.hub.reviewWrites()
	var submits []hubWrite
	for _, x := range ws {
		if x.op == "SubmitReview" {
			submits = append(submits, x)
		}
	}
	if len(submits) != 1 || submits[0].event != "COMMENT" {
		t.Fatalf("writes = %+v", ws)
	}
	// The user picked APPROVE on the screen: that is sent, whatever the proposal says.
	w2, id2, _ := drafted(t)
	pv = w2.prepareReview(t, id2)
	w2.propose(t, id2, ProposeReviewInput{Event: review.EventComment, SendMode: review.SendModeSubmit})
	pv.Event = readmodel.ReviewApprove
	pv.Lines[0].Selected = true
	if _, err := w2.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	w2.send(t)
	if ws := w2.hub.reviewWrites(); len(ws) == 0 || ws[len(ws)-1].event != "APPROVE" {
		t.Errorf("the user's APPROVE: %+v", ws)
	}
}

// What is typed as a reason goes to approval show without a terminal control or a
// character that turns the text around; the edges of its size.
func TestProposeReviewReasonAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	for name, reason := range map[string]string{
		"escape":   "a\x1b[2Jb",
		"osc":      "a\x1b]0;title\x07b",
		"bell":     "a\x07b",
		"C1 CSI":   "a\u009b2Jb",
		"DEL":      "a\x7fb",
		"bidi":     "a‮cba‬⁦x⁩‏",
		"tags":     "a\U000e0041\U000e007fb",
		"newlines": "a\r\nb\vc\fd e\u0085f",
	} {
		if _, err := w.review.ProposeReview(ctx, pubAgent, "", id, ProposeReviewInput{Event: review.EventComment, Reason: reason}); err != nil {
			t.Errorf("%s refused: %v", name, err)
			continue
		}
		got, raw := w.submitSend(t, id)
		for _, r := range string(got.ProposedReason) {
			if (unicode.IsControl(r) && r != '\n') || r == '‮' || r == '⁦' || r == '⁩' || r == '‏' ||
				r == '‬' || r == ' ' || (r >= 0xe0000 && r <= 0xe007f) {
				t.Errorf("%s: proposed_reason %q has %U", name, got.ProposedReason, r)
			}
		}
		for _, bad := range []string{`\u001b`, `‮`, `⁦`, `\u0007`} {
			if strings.Contains(raw, bad) {
				t.Errorf("%s: the JSON has %s", name, bad)
			}
		}
		if !strings.HasPrefix(string(got.ProposedReason), "a") {
			t.Errorf("%s: the reason is lost: %q", name, got.ProposedReason)
		}
		if pv := w.prepareReview(t, id); pv.Proposal == nil || strings.ContainsAny(pv.Proposal.Reason.String(), "\x1b\x07‮⁦") {
			t.Errorf("%s: the screen's reason %+v", name, pv.Proposal)
		}
	}
	// The edges: 1,024 bytes are taken, one more is not; NUL and bad UTF-8 never.
	for _, tc := range []struct {
		name   string
		reason string
		ok     bool
	}{
		{"1024 ascii", strings.Repeat("x", 1024), true},
		{"1025 ascii", strings.Repeat("x", 1025), false},
		{"1024 multi", strings.Repeat("あ", 341) + "x", true},
		{"1025 multi", strings.Repeat("あ", 341) + "xy", false},
		{"1026 multi", strings.Repeat("あ", 342), false},
		{"NUL", "a\x00b", false},
		{"NUL at the end of 1024", strings.Repeat("x", 1023) + "\x00", false},
		{"lone continuation", "a\x80b", false},
		{"overlong", "a\xc0\xafb", false},
		{"surrogate", "a\xed\xa0\x80b", false},
		{"truncated", "あ"[:2], false},
		{"empty", "", true},
	} {
		_, err := w.review.ProposeReview(ctx, pubAgent, "", id, ProposeReviewInput{Event: review.EventComment, Reason: tc.reason})
		var ie *InputError
		switch {
		case tc.ok && err != nil:
			t.Errorf("%s refused: %v", tc.name, err)
		case !tc.ok && (!errors.As(err, &ie) || ie.Field != "reason"):
			t.Errorf("%s: %v", tc.name, err)
		}
		if tc.ok {
			if p, ok := w.storedProposal(t, id); !ok || p.Reason != tc.reason {
				t.Errorf("%s: stored %v %d", tc.name, ok, len(p.Reason))
			}
		}
	}
	// A refusal leaves the earlier proposal as it was.
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, Reason: "keep"})
	if _, err := w.review.ProposeReview(ctx, pubAgent, "", id, ProposeReviewInput{Event: review.EventComment, Reason: "a\x00"}); err == nil {
		t.Fatal("NUL taken")
	}
	if p, ok := w.storedProposal(t, id); !ok || p.Event != review.EventRequestChanges || p.Reason != "keep" {
		t.Errorf("after a refusal: %+v", p)
	}
}

// A reason of 1,024 bytes of controls is shown clean and whole of what stays.
func TestProposeReviewReasonOfOnlyControlsAttack(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.propose(t, id, ProposeReviewInput{Event: review.EventComment, Reason: strings.Repeat("\x1b", 1024)})
	got, _ := w.submitSend(t, id)
	if strings.ContainsRune(string(got.ProposedReason), 0x1b) {
		t.Errorf("%q", got.ProposedReason)
	}
}

// Agents put and take away at the same moment as the user opens the screen: no error, no
// mixed row, no race.
func TestProposeReviewConcurrentAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := 0; i < 8; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			_, err := w.review.ProposeReview(ctx, actor.AgentMCP(fmt.Sprintf("a%d", i)), "", id, ProposeReviewInput{
				Event: []string{review.EventComment, review.EventRequestChanges}[i%2], SendMode: review.SendModePending,
				Reason: fmt.Sprintf("r%d", i)})

			errs <- err
		}()
		go func() {
			defer wg.Done()
			_, err := w.publish.PrepareReview(ctx, pubUser, id, false)
			errs <- err
		}()
		go func() {
			defer wg.Done()
			if i%4 == 3 {
				_, err := w.review.DiscardReviewProposal(ctx, pubAgent, id)
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("%v", err)
		}
	}
	if p, ok := w.storedProposal(t, id); ok {
		i := strings.TrimPrefix(string(p.ProposedBy), "agent:mcp:a")
		want := []string{review.EventComment, review.EventRequestChanges}
		var n int
		if _, err := fmt.Sscanf(i, "%d", &n); err != nil || p.Event != want[n%2] || p.Reason != fmt.Sprintf("r%d", n) {
			t.Errorf("a mixed row: %+v", p)
		}
	}
}
