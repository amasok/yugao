package ghsync

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// deleteOp is the deletion of merged pull request pr's branch at head.
func deleteOp(pr fakegithub.PR, head string) outbox.Op {
	return outbox.Op{ID: "op_2", ApprovalKind: outbox.ApprovalMerge, Kind: outbox.KindDeleteBranch, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Merge: &outbox.MergePayload{Owner: "octo", Name: "hello", Number: pr.Number, PRNodeID: pr.ID, Branch: pr.Head, HeadOID: head,
			BaseBranch: pr.Base, BaseRepo: "octo/hello", Method: "SQUASH"}}
}

// GitHub's branch is deleted only when the pull request is merged at the approved head and
// nothing keeps the branch; nothing is sent to GitHub otherwise (#258,
// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 4.1).
func TestDeleteBranch(t *testing.T) {
	head, other := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for name, tc := range map[string]struct {
		state   string
		edit    func(r *fakegithub.ReviewData)
		add     *fakegithub.PR
		outcome outbox.Outcome
		why     review.CleanupReason
		sent    int
	}{
		"merged":             {outcome: outbox.Sent, sent: 1},
		"not merged yet":     {state: "OPEN", outcome: outbox.Retryable},
		"closed":             {state: "CLOSED", outcome: outbox.Retryable},
		"merged elsewhere":   {edit: func(r *fakegithub.ReviewData) { r.HeadOID = other }, outcome: outbox.Sent, why: review.KeptMoved},
		"pushed to since":    {edit: func(r *fakegithub.ReviewData) { r.Branch.OID = other }, outcome: outbox.Sent, why: review.KeptMoved},
		"a fork's":           {edit: func(r *fakegithub.ReviewData) { r.HeadRepo = "other/hello" }, outcome: outbox.Sent, why: review.KeptFork},
		"the default branch": {edit: func(r *fakegithub.ReviewData) { r.Branch.Default = "feat/x" }, outcome: outbox.Sent, why: review.KeptBaseBranch},
		"gone already":       {edit: func(r *fakegithub.ReviewData) { r.Branch.Gone = true }, outcome: outbox.Sent},
		"protected":          {edit: func(r *fakegithub.ReviewData) { r.Branch.Protected = true }, outcome: outbox.Sent, why: review.KeptProtected},
		"a ruleset":          {edit: func(r *fakegithub.ReviewData) { r.Branch.NoDeletions = true }, outcome: outbox.Sent, why: review.KeptProtected},
		"another's base":     {add: &fakegithub.PR{Head: "feat/y", Base: "feat/x"}, outcome: outbox.Sent, why: review.KeptOtherPR},
		"refused": {edit: func(r *fakegithub.ReviewData) { r.Branch.Refusal = "Cannot delete this protected ref" }, outcome: outbox.Refused,
			why: review.KeptProtected, sent: 1},
		"refused otherwise": {edit: func(r *fakegithub.ReviewData) { r.Branch.Refusal = "Something else" }, outcome: outbox.Refused,
			why: review.FailedStep, sent: 1},
	} {
		s, p := sender(t)
		if tc.state == "" {
			tc.state = "MERGED"
		}
		pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", State: tc.state})
		p.EditReview(pr.Number, func(r *fakegithub.ReviewData) {
			r.HeadOID = head
			if tc.edit != nil {
				tc.edit(r)
			}
		})
		if tc.add != nil {
			p.Add(*tc.add)
		}
		r := s.DeleteBranch(ctx, vf(t, deleteOp(pr, head)))
		if r.Outcome != tc.outcome || r.Cleanup != tc.why || len(p.Deletions()) != tc.sent {
			t.Errorf("%s: %+v (%d deletions)", name, r, len(p.Deletions()))
		}
	}
}

// A deletion whose answer was lost is unsure; sent again, it finds the branch gone and is
// done. An operation that is not a deletion is refused before GitHub is asked.
func TestDeleteBranchAgain(t *testing.T) {
	s, srv, p := senderWithServer(t)
	head := strings.Repeat("a", 40)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", State: "MERGED"})
	p.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadOID = head })
	o := deleteOp(pr, head)
	srv.CutAfter("DeleteBranch", 1)
	if r := s.DeleteBranch(ctx, vf(t, o)); r.Outcome != outbox.Unsure {
		t.Fatalf("a lost answer = %+v", r)
	}
	if r := s.DeleteBranch(ctx, vf(t, o)); r.Outcome != outbox.Sent || r.Cleanup != "" || len(p.Deletions()) != 1 {
		t.Fatalf("again = %+v (%d deletions)", r, len(p.Deletions()))
	}
	o.Kind = outbox.KindMerge
	if r := s.DeleteBranch(ctx, vf(t, o)); r.Outcome != outbox.Refused {
		t.Errorf("a merge's = %+v", r)
	}
}
