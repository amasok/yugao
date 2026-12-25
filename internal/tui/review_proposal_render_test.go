package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The agent's proposal on the review's screen (#168 design.md 5.1): the mark only while
// the choice is the proposal's, the reason on one line cut to 120 characters with its
// writer, APPROVE as a note (not the first choice without approve_proposal), and a proposal
// not used as a note.
func TestReviewProposalMarks(t *testing.T) {
	t.Parallel()
	pv := reviewPV()
	pv.Event = readmodel.ReviewRequestChanges
	pv.Proposal = &readmodel.ReviewProposalView{Event: readmodel.ReviewRequestChanges, SendMode: readmodel.SendSubmit,
		Reason: termsafe.Text("境界の値で落ちる\nテストがない " + strings.Repeat("あ", 200)), By: "agent:mcp:claude", Current: true}
	m := reviewModel(pv)
	out := m.renderView(reviewSendOf(m))
	if n := strings.Count(out, "[agent の案]"); n != 2 {
		t.Errorf("marks = %d: %s", n, out)
	}
	if !strings.Contains(out, "agent:mcp:claude の理由: 境界の値で落ちる テストがない") || strings.Contains(out, strings.Repeat("あ", 120)) {
		t.Errorf("reason: %s", out)
	}
	reviewSendOf(m).key(m, "v") // REQUEST_CHANGES → COMMENT
	out = m.renderView(reviewSendOf(m))
	if n := strings.Count(out, "[agent の案]"); n != 1 {
		t.Errorf("marks after v = %d: %s", n, out)
	}
	reviewSendOf(m).key(m, "v")
	reviewSendOf(m).key(m, "v") // back to REQUEST_CHANGES
	if n := strings.Count(m.renderView(reviewSendOf(m)), "[agent の案]"); n != 2 {
		t.Errorf("marks back = %d", n)
	}
}

func TestReviewProposalApproveIsANote(t *testing.T) {
	t.Parallel()
	pv := reviewPV() // COMMENT: approve_proposal is not set
	pv.Proposal = &readmodel.ReviewProposalView{Event: readmodel.ReviewApprove, Reason: "直っている", By: "agent:mcp:claude", Current: true}
	m := reviewModel(pv)
	out := m.renderView(reviewSendOf(m))
	if !strings.Contains(out, "agent は承認を勧めています") || !strings.Contains(out, "(agent:mcp:claude)") ||
		!strings.Contains(out, "理由: 直っている") || strings.Contains(out, "[agent の案]") {
		t.Errorf("screen = %s", out)
	}
	reviewSendOf(m).key(m, "v") // COMMENT → APPROVE: the user picked it
	out = m.renderView(reviewSendOf(m))
	if strings.Contains(out, "勧めています") || strings.Contains(out, "[agent の案]") || strings.Contains(out, "案のまま") {
		t.Errorf("after picking APPROVE = %s", out)
	}
}

// Stacking on the pending review, the kind is picked on GitHub: the recommendation to
// approve is still noted, as the browser notes it.
func TestReviewProposalApproveNotedWhenPending(t *testing.T) {
	t.Parallel()
	pv := reviewPV()
	pv.SendMode = readmodel.SendPending
	pv.Proposal = &readmodel.ReviewProposalView{Event: readmodel.ReviewApprove, SendMode: readmodel.SendPending, By: "agent:cli", Current: true}
	m := reviewModel(pv)
	if out := m.renderView(reviewSendOf(m)); !strings.Contains(out, "agent は承認を勧めています") {
		t.Errorf("screen = %s", out)
	}
}

// A body of an earlier head (openspec/changes/archive/2026-12-23-review-parity design.md 3.5): the warning of
// one left out says the earlier proposal of the kind too; the user's text's does not.
func TestReviewOldBodyNotes(t *testing.T) {
	t.Parallel()
	const note = "前の head への agent の案があります"
	for _, tc := range []struct {
		name string
		old  readmodel.OldBody
		v    *readmodel.ReviewProposalView
		note bool
	}{
		{"left out, with an earlier kind", readmodel.OldBodyUnused, &readmodel.ReviewProposalView{By: "agent:cli"}, false},
		{"left out alone", readmodel.OldBodyUnused, nil, false},
		{"kept, with an earlier kind", readmodel.OldBodyKept, &readmodel.ReviewProposalView{By: "agent:cli"}, true},
		{"none, with an earlier kind", "", &readmodel.ReviewProposalView{By: "agent:cli"}, true},
	} {
		pv := reviewPV()
		pv.OldBody, pv.Proposal, pv.Warnings = tc.old, tc.v, []termsafe.Text{"注意の文"}
		m := reviewModel(pv)
		out := m.renderView(reviewSendOf(m))
		if strings.Contains(out, note) != tc.note || strings.Count(out, "⚠ 注意の文") != 1 {
			t.Errorf("%s: %s", tc.name, out)
		}
	}
	// A proposal of this head put before the review sent last is another thing to say.
	pv := reviewPV()
	pv.OldBody, pv.Proposal = readmodel.OldBodyUnused, &readmodel.ReviewProposalView{By: "agent:cli", Current: true, SentAfter: true}
	m := reviewModel(pv)
	if out := m.renderView(reviewSendOf(m)); !strings.Contains(out, "この案のあとに送ったレビューがあります") {
		t.Errorf("sent after: %s", out)
	}
}

func TestReviewProposalNotUsedIsANote(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		v    readmodel.ReviewProposalView
		want string
	}{
		{readmodel.ReviewProposalView{Event: readmodel.ReviewRequestChanges, Reason: "古い", By: "agent:cli"}, "前の head への agent の案があります"},
		{readmodel.ReviewProposalView{Event: readmodel.ReviewRequestChanges, Reason: "古い", By: "agent:cli", Current: true, SentAfter: true},
			"この案のあとに送ったレビューがあります"},
	} {
		pv := reviewPV()
		pv.Proposal = &tc.v
		m := reviewModel(pv)
		out := m.renderView(reviewSendOf(m))
		if !strings.Contains(out, tc.want) || strings.Contains(out, "[agent の案]") || strings.Contains(out, "古い") {
			t.Errorf("%+v: %s", tc.v, out)
		}
	}
}
