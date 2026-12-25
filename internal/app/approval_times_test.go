package app

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// When a proposal was put goes with its kind (openspec/changes/archive/2026-12-25-approval-times design.md
// 2・3 章): of one with no kind too, and of none once a review was approved after it. The
// dashboard's marks take the same; the item's own time is not of these.
func TestReviewMarksProposedAt(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 25, 5, 3, 11, 0, time.UTC)
	head := strings.Repeat("a", 40)
	id := review.ChangeID("chg_01J00000000000000000000AT1")
	c := review.Change{ID: id, Role: review.RoleTheirs, State: review.StateOpen, Turn: review.TurnUser, HeadOID: head}
	drafts := review.ReviewDrafts{Waiting: 1, WaitingSeen: 1, UpdatedAt: at.Add(time.Minute), UpdatedAtSeen: at.Add(time.Minute)}
	cand := func(event string, has bool, approved time.Time) review.ApprovalCandidate {
		return review.ApprovalCandidate{ID: string(id), Role: "theirs", State: "open", Turn: "user", HeadOID: head, CreatedAt: at.Add(-time.Hour),
			HasProposal: has, Proposal: review.ReviewProposal{ChangeID: id, Event: event, HeadOID: head, ProposedAt: at},
			ReviewApprovedAt: approved, Drafts: drafts}
	}
	for name, tc := range map[string]struct {
		cd    review.ApprovalCandidate
		event string
		at    time.Time
	}{
		"a kind":              {cand(review.EventApprove, true, time.Time{}), review.EventApprove, at},
		"only a way":          {cand("", true, time.Time{}), "", at},
		"approved before":     {cand(review.EventComment, true, at.Add(-time.Second)), review.EventComment, at},
		"approved after":      {cand(review.EventComment, true, at.Add(time.Second)), "", time.Time{}},
		"a way, approved":     {cand("", true, at.Add(time.Second)), "", time.Time{}},
		"a row not of a form": {cand(review.EventComment, false, time.Time{}), "", time.Time{}},
	} {
		in := reviewMarks(c, tc.cd)
		if in.Event != tc.event || !in.ProposedAt.Equal(tc.at) || in.Drafts != drafts {
			t.Errorf("%s: %+v, want %q at %s", name, in, tc.event, tc.at)
		}
	}
	ms, err := ListedReviews(review.ApprovalCandidates{Changes: []review.ApprovalCandidate{cand(review.EventApprove, true, time.Time{})}})
	if err != nil {
		t.Fatal(err)
	}
	if m := ms[string(id)]; !m.ProposedAt.Equal(at) || !m.DraftsAt.Equal(at.Add(time.Minute)) {
		t.Errorf("the dashboard's = %+v", m)
	}
}
