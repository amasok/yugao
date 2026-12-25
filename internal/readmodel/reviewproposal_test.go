package readmodel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// An agent's proposal of the review in approval show (#168,
// openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 6 章).

func theirsOf() review.Change {
	return review.Change{ID: "c_2", Role: review.RoleTheirs, State: review.StateOpen, PRNumber: 42}
}

func reviewIn(p *ReviewProposalView) ApprovalScreenIn {
	return ApprovalScreenIn{Kind: ScreenReview, AsOf: approvalAt, Review: &ReviewPreview{Repo: "octo/api", Number: 42,
		Title: "Fix parser", Author: "octocat", HeadOID: strings.Repeat("a", 40), SendMode: SendPending,
		Event: ReviewRequestChanges, Lines: []ReviewItem{}, Proposal: p}}
}

func submitOf(t *testing.T, a Approval) ApprovalSend {
	t.Helper()
	for _, s := range a.Screens {
		for _, x := range s.Sends {
			if x.Op == string(outbox.KindSubmitReview) {
				return x
			}
		}
	}
	t.Fatalf("no submit_review: %+v", a.Screens)
	return ApprovalSend{}
}

func TestApprovalShowsTheReviewProposal(t *testing.T) {
	p := &ReviewProposalView{Event: ReviewRequestChanges, SendMode: SendPending, Reason: "境界の値で落ちる",
		By: "agent:mcp:claude", At: approvalAt, Current: true}
	a := ApprovalOf(approvalAt, theirsOf(), []ApprovalScreenIn{reviewIn(p)}, map[string]bool{}, nil, ApprovalSchemaVersion)
	x := submitOf(t, a)
	if x.ProposedEvent != ReviewRequestChanges || x.ProposedSendMode != SendPending || x.ProposedBy != "agent:mcp:claude" ||
		x.ProposedReason != "境界の値で落ちる" || x.Event != ReviewRequestChanges || x.SendMode != SendPending {
		t.Errorf("%+v", x)
	}
	// APPROVE is shown as proposed, never as the first choice.
	p.Event, p.SendMode = ReviewApprove, ""
	in := reviewIn(p)
	in.Review.Event, in.Review.SendMode = ReviewComment, SendSubmit
	x = submitOf(t, ApprovalOf(approvalAt, theirsOf(), []ApprovalScreenIn{in}, map[string]bool{}, nil, ApprovalSchemaVersion))
	if x.ProposedEvent != ReviewApprove || x.ProposedSendMode != "" || x.Event != ReviewComment {
		t.Errorf("approve: %+v", x)
	}
}

// An old proposal (of another head) and one a review was approved after are not shown:
// the keys are left out.
func TestApprovalHidesAnUnusedReviewProposal(t *testing.T) {
	for name, p := range map[string]*ReviewProposalView{
		"none":       nil,
		"old":        {Event: ReviewRequestChanges, By: "agent:cli", At: approvalAt},
		"sent after": {Event: ReviewRequestChanges, By: "agent:cli", At: approvalAt, Current: true, SentAfter: true},
	} {
		a := ApprovalOf(approvalAt, theirsOf(), []ApprovalScreenIn{reviewIn(p)}, map[string]bool{}, nil, ApprovalSchemaVersion)
		b, err := json.Marshal(submitOf(t, a))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "proposed_") {
			t.Errorf("%s: %s", name, b)
		}
	}
}

// The agent's reason and writer are made safe: no terminal control nor direction mark, and
// the values out of the table are "?".
func TestApprovalReviewProposalIsSafe(t *testing.T) {
	p := &ReviewProposalView{Event: "DISMISS", SendMode: "later", Reason: termsafe.Text("ok\x1b[2J‮gnp.exe\x07" + strings.Repeat("x", 5000)),
		By: "agent:cli\x1b]0;t\x07", At: approvalAt, Current: true}
	x := submitOf(t, ApprovalOf(approvalAt, theirsOf(), []ApprovalScreenIn{reviewIn(p)}, map[string]bool{}, nil, ApprovalSchemaVersion))
	for _, s := range []string{string(x.ProposedReason), string(x.ProposedBy)} {
		if strings.ContainsAny(s, "\x1b\x07‮") {
			t.Errorf("not safe: %q", s)
		}
	}
	if len(x.ProposedReason) > MaxApprovalBody+len("…") {
		t.Errorf("reason of %d bytes", len(x.ProposedReason))
	}
	if x.ProposedEvent != "?" || x.ProposedSendMode != "?" {
		t.Errorf("%q %q", x.ProposedEvent, x.ProposedSendMode)
	}
}

func TestReviewProposalViewUsed(t *testing.T) {
	var none *ReviewProposalView
	if none.Used() || (&ReviewProposalView{}).Used() || (&ReviewProposalView{Current: true, SentAfter: true}).Used() ||
		!(&ReviewProposalView{Current: true}).Used() {
		t.Error("Used")
	}
}

// UnpickBlocked puts out the lines and the body that cannot be stacked on the pending
// review as it is, and calling it again changes nothing.
func TestReviewPreviewUnpickBlocked(t *testing.T) {
	head := strings.Repeat("a", 40)
	pv := ReviewPreview{HeadOID: head, SendMode: SendPending,
		PendingReview: &RespondPending{CommitOID: strings.Repeat("b", 40)},
		Lines:         []ReviewItem{{Selected: true}, {Selected: true}}, Body: &ReviewItem{Selected: true}}
	submit := pv
	submit.SendMode = SendSubmit
	submit.Lines = []ReviewItem{{Selected: true}}
	submit.Body = &ReviewItem{Selected: true}
	pv.UnpickBlocked()
	pv.UnpickBlocked()
	if pv.Lines[0].Selected || pv.Lines[1].Selected || pv.Body.Selected {
		t.Errorf("%+v", pv)
	}
	submit.UnpickBlocked()
	if !submit.Lines[0].Selected || !submit.Body.Selected {
		t.Errorf("submit: %+v", submit)
	}
	// A pending review of the head keeps the lines (the body is still put out).
	same := ReviewPreview{HeadOID: head, SendMode: SendPending, PendingReview: &RespondPending{CommitOID: head},
		Lines: []ReviewItem{{Selected: true}}, Body: &ReviewItem{Selected: true}}
	same.UnpickBlocked()
	if !same.Lines[0].Selected || same.Body.Selected {
		t.Errorf("same head: %+v", same)
	}
}
