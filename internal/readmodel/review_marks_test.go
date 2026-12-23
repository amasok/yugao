package readmodel

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The number and the review's marks of an item (openspec/changes/archive/2026-12-23-approval-marks design.md 5.1).
func TestApprovalItemReview(t *testing.T) {
	marks := ReviewMarksIn{Event: review.EventRequestChanges, Old: true,
		Drafts: review.ReviewDrafts{Waiting: 4, WaitingSeen: 3, Accepted: 1, AcceptedSeen: 1}}
	it := ApprovalItemOf(ApprovalItemIn{ChangeID: "chg_1", Kind: ScreenReview, PRNumber: 90, Review: marks})
	b, _ := json.Marshal(it)
	if !strings.Contains(string(b), `"pr_number":90,"review":{"proposed_event":"REQUEST_CHANGES","proposal_old":true,"drafts":{"waiting":3,"accepted":1,"hidden":1}}`) {
		t.Errorf("item = %s", b)
	}
	// Nothing there: review still, no hidden, no number.
	b, _ = json.Marshal(ApprovalItemOf(ApprovalItemIn{ChangeID: "chg_1", Kind: ScreenReview, PRNumber: review.MaxPRNumber + 1}))
	if !strings.Contains(string(b), `"review":{"proposed_event":"","proposal_old":false,"drafts":{"waiting":0,"accepted":0}}`) ||
		strings.Contains(string(b), "pr_number") {
		t.Errorf("empty = %s", b)
	}
	for _, kind := range []string{ScreenPublish, ScreenRespond, ScreenMerge, ScreenEdit, ScreenLink, "BOSS"} {
		if it := ApprovalItemOf(ApprovalItemIn{ChangeID: "chg_1", Kind: kind, PRNumber: 7, Review: marks}); it.Review != nil || it.PRNumber != 7 {
			t.Errorf("%s: %+v", kind, it)
		}
	}
	// Values not of their form: no kind (then never old), the counts within bounds.
	got := reviewMarksOf(ReviewMarksIn{Event: "BOSS", Old: true, Drafts: review.ReviewDrafts{Waiting: 1 << 60, WaitingSeen: 1 << 60, AcceptedSeen: 3}})
	if want := (&ReviewMarks{Drafts: ReviewDrafts{Waiting: MaxCount + 1, Accepted: 3}}); !reflect.DeepEqual(got, want) {
		t.Errorf("marks = %+v, want %+v", got, want)
	}
	if ProposedText(i18n.Ja, "BOSS") != "案なし" || ProposedText(i18n.En, review.EventApprove) != "proposed: approve" {
		t.Error("the kind's words")
	}
}

// A list of as many items as may be, each with its marks, fits the MCP server's bound.
func TestApprovalListWithReviewsFits(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	var items []ApprovalItem
	for i := range MaxApprovalListItems {
		items = append(items, ApprovalItemOf(ApprovalItemIn{Scope: "acme/api", ChangeID: fmt.Sprintf("chg_01J0000000000000000000%04d", i),
			Kind: ScreenReview, Summary: strings.Repeat("題", 60), CreatedBy: "agent:mcp:claude-code", CreatedAt: now, AsOf: now,
			PRNumber: review.MaxPRNumber, Review: ReviewMarksIn{Event: review.EventRequestChanges, Old: true,
				Drafts: review.ReviewDrafts{Waiting: 1 << 40, WaitingSeen: 1 << 39, Accepted: 1 << 39, AcceptedSeen: 1 << 39}}}))
	}
	l := ApprovalListOf(StatusRepo, now, "", items, []ApprovalListRepo{{Scope: "acme/api", Status: CrossOK}}, 0)
	b, _ := json.Marshal(l)
	if len(l.Approvals) != MaxApprovalListItems || len(b) > MaxApprovalOutput {
		t.Errorf("%d items, %d bytes (at most %d)", len(l.Approvals), len(b), MaxApprovalOutput)
	}
}
