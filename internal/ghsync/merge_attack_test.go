package ghsync

import (
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the deletion of GitHub's branch after a merge (#258, openspec/changes/
// archive/2026-12-23-pr-followup design-merge.md 4 章).

// A read that fails, or does not say what keeps the branch, sends no deletion.
func TestDeleteBranchOnBadReads(t *testing.T) {
	head := strings.Repeat("a", 40)
	for name, tc := range map[string]struct {
		set func(srv *fakegithub.Server, id string)
		why review.CleanupReason // "" for a read that failed
	}{
		"429": {set: func(s *fakegithub.Server, _ string) {
			s.Fail("HeadBranch", http.StatusTooManyRequests, "rate limited")
		}},
		"401": {set: func(s *fakegithub.Server, _ string) { s.Fail("HeadBranch", http.StatusUnauthorized, "bad token") }},
		"502": {set: func(s *fakegithub.Server, _ string) { s.Fail("HeadBranch", http.StatusBadGateway, "bad gateway") }},
		"a field's error": {set: func(s *fakegithub.Server, _ string) {
			s.Fail("HeadBranch", http.StatusOK, "something went wrong")
		}},
		"wrong types": {set: func(s *fakegithub.Server, id string) {
			s.Answer("HeadBranch", `{"node":{"__typename":"PullRequest","id":"`+id+`","merged":"yes"}}`)
		}},
		"no repository": {why: review.KeptMoved, set: func(s *fakegithub.Server, id string) {
			s.Answer("HeadBranch", `{"node":{"__typename":"PullRequest","id":"`+id+`","state":"MERGED","merged":true,`+
				`"headRefOid":"`+head+`","headRefName":"feat/x","baseRefName":"main","isCrossRepository":false}}`)
		}},
		"no rules": {why: review.KeptProtected, set: func(s *fakegithub.Server, id string) {
			s.Answer("HeadBranch", branchAnswer(id, head, `"based":{"totalCount":0},"from":{"totalCount":0,"nodes":[]}`,
				`{"target":{"oid":"`+head+`"},"associatedPullRequests":{"totalCount":0,"nodes":[]}}`))
		}},
		"more rules than read": {why: review.KeptProtected, set: func(s *fakegithub.Server, id string) {
			s.Answer("HeadBranch", branchAnswer(id, head, `"based":{"totalCount":0},"from":{"totalCount":0,"nodes":[]}`,
				`{"target":{"oid":"`+head+`"},"rules":{"totalCount":101,"nodes":[]},"associatedPullRequests":{"totalCount":0,"nodes":[]}}`))
		}},
		"more pulls than read": {why: review.KeptOtherPR, set: func(s *fakegithub.Server, id string) {
			s.Answer("HeadBranch", branchAnswer(id, head, `"based":{"totalCount":0},"from":{"totalCount":1000000,"nodes":[]}`,
				`{"target":{"oid":"`+head+`"},"rules":{"totalCount":0,"nodes":[]},"associatedPullRequests":{"totalCount":0,"nodes":[]}}`))
		}},
		"pulls not said": {why: review.KeptOtherPR, set: func(s *fakegithub.Server, id string) {
			s.Answer("HeadBranch", branchAnswer(id, head, `"based":null,"from":null`,
				`{"target":{"oid":"`+head+`"},"rules":{"totalCount":0,"nodes":[]},"associatedPullRequests":{"totalCount":0,"nodes":[]}}`))
		}},
		"a pull whose repository is not said": {why: review.KeptOtherPR, set: func(s *fakegithub.Server, id string) {
			s.Answer("HeadBranch", branchAnswer(id, head, `"based":{"totalCount":0},"from":{"totalCount":1,"nodes":[{"id":"PR_other"}]}`,
				`{"target":{"oid":"`+head+`"},"rules":{"totalCount":0,"nodes":[]},"associatedPullRequests":{"totalCount":0,"nodes":[]}}`))
		}},
		"a head with control characters": {why: review.KeptMoved, set: func(s *fakegithub.Server, id string) {
			s.Answer("HeadBranch", branchAnswer(id, head, `"based":{"totalCount":0},"from":{"totalCount":0,"nodes":[]}`,
				`{"target":{"oid":"\u001b]0;x\u0007"},"rules":{"totalCount":0,"nodes":[]},"associatedPullRequests":{"totalCount":0,"nodes":[]}}`))
		}},
	} {
		s, srv, p := senderWithServer(t)
		pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", State: "MERGED"})
		p.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadOID = head })
		tc.set(srv, pr.ID)
		r := s.DeleteBranch(ctx, vf(t, deleteOp(pr, head)))
		if len(p.Deletions()) != 0 {
			t.Errorf("%s: deleted: %+v", name, r)
		}
		if tc.why == "" {
			if r.Outcome == outbox.Sent {
				t.Errorf("%s: a read that failed is done: %+v", name, r)
			}
		} else if r.Outcome != outbox.Sent || r.Cleanup != tc.why {
			t.Errorf("%s: %+v, want kept for %s", name, r, tc.why)
		}
	}
}

func branchAnswer(id, head, pulls, ref string) string {
	return `{"node":{"__typename":"PullRequest","id":"` + id + `","state":"MERGED","merged":true,"headRefOid":"` + head +
		`","headRefName":"feat/x","baseRefName":"main","isCrossRepository":false,"baseRepository":{"id":"R_1",` +
		`"nameWithOwner":"octo/hello","defaultBranchRef":{"name":"main"},"ref":` + ref + `,` + pulls + `}}}`
}

// A deletion GitHub fails or cuts is not taken as done, and a refusal's control characters
// do not reach the message.
func TestDeleteBranchOnBadDeletions(t *testing.T) {
	head := strings.Repeat("a", 40)
	for name, tc := range map[string]struct {
		status int
		msg    string
	}{
		"429":     {http.StatusTooManyRequests, "rate limited"},
		"500":     {http.StatusInternalServerError, "boom"},
		"403":     {http.StatusForbidden, "Resource not accessible"},
		"control": {http.StatusOK, "no \x1b[31m\u202e way"},
	} {
		s, srv, p := senderWithServer(t)
		pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", State: "MERGED"})
		p.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadOID = head })
		srv.Fail("DeleteBranch", tc.status, tc.msg)
		r := s.DeleteBranch(ctx, vf(t, deleteOp(pr, head)))
		if r.Outcome == outbox.Sent {
			t.Errorf("%s: %+v", name, r)
		}
		if strings.ContainsAny(r.Message, "\x1b\u202e") {
			t.Errorf("%s: message %q", name, r.Message)
		}
	}
}
