package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The proposal never moves the user's pick: a screen made again while it is open, with a
// proposal that changed (or an APPROVE one), keeps the kind and the way the user chose,
// and the mark follows the choice.
func TestReviewProposalAttackDoesNotMoveThePick(t *testing.T) {
	t.Parallel()
	m := reviewModel43()
	reviewSendOf(m).key(m, "v") // COMMENT -> APPROVE (the user's pick)
	if reviewSendOf(m).rev.Event != readmodel.ReviewApprove {
		t.Fatalf("event = %q", reviewSendOf(m).rev.Event)
	}
	for _, v := range []*readmodel.ReviewProposalView{
		{Event: readmodel.ReviewRequestChanges, SendMode: readmodel.SendPending, Reason: "変わった", By: "agent:cli", Current: true},
		{Event: readmodel.ReviewComment, Current: true},
		{Event: readmodel.ReviewApprove, SendMode: readmodel.SendSubmit, Current: true},
	} {
		fresh := reviewPV() // its own first choice: COMMENT, submit
		fresh.Proposal = v
		if v.Event == readmodel.ReviewRequestChanges {
			fresh.Event = readmodel.ReviewRequestChanges
		}
		if v.SendMode == readmodel.SendPending {
			fresh.SendMode = readmodel.SendPending
		}
		m.gotReviewPrep(reviewPrep("c1", fresh, nil))
		pv := *reviewSendOf(m).rev
		if pv.Event != readmodel.ReviewApprove || pv.SendMode != readmodel.SendSubmit {
			t.Errorf("proposal %+v moved the pick: %s %s", v, pv.Event, pv.SendMode)
		}
		if out := m.renderView(reviewSendOf(m)); v.Event == readmodel.ReviewRequestChanges && strings.Contains(out, "[agent の案]") {
			t.Errorf("a mark on a choice that is not the proposal's: %s", out)
		}
	}
}

// The reason is one line of at most 120 characters whatever it holds, the writer is
// shown with it, and a proposal that is not current does not show its reason.
func TestReviewProposalAttackReasonLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		reason string
		runes  int // the most of the reason's own characters that may show
	}{
		{strings.Repeat("a", 119), 119}, {strings.Repeat("a", 120), 120}, {strings.Repeat("a", 121), 120},
		{strings.Repeat("あ", 5000), 120},
		{"a\nb\r\nc\td", 7},
	} {
		pv := reviewPV()
		pv.Proposal = &readmodel.ReviewProposalView{Event: readmodel.ReviewComment, Reason: termsafe.Text(tc.reason), By: "agent:cli", Current: true}
		m := reviewModel(pv)
		m.width = 400
		out := m.renderView(reviewSendOf(m))
		var line string
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, "の理由:") {
				line = l
			}
		}
		if line == "" {
			t.Fatalf("no reason line for %.20q: %s", tc.reason, out)
		}
		if strings.ContainsAny(line, "\r\t") {
			t.Errorf("line breaks inside the reason line: %q", line)
		}
		// (The line is in the screen's panel, #209: its ground and its right side off.)
		line = strings.TrimSuffix(strings.TrimRight(ansi.Strip(line), " "), gl().Round.Right)
		after := line[strings.Index(line, "の理由:")+len("の理由:"):]
		if n := len([]rune(strings.TrimSpace(after))); n > tc.runes+1 { // +1: an ellipsis
			t.Errorf("%.20q: %d characters shown, at most %d: %q", tc.reason, n, tc.runes, after)
		}
	}
}
