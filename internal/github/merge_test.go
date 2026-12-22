package github

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The read of a pull request before a merge, and the merge with expectedHeadOid
// (openspec/changes/archive/2026-12-04-review-response design.md 6.6).
func TestPullRequestStateAndMerge(t *testing.T) {
	f, p, c := fakePulls(t)
	ctx := context.Background()
	head := strings.Repeat("a", 40)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	p.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadOID = head })

	st, err := c.PullRequestState(ctx, pr.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := PRState{Found: true, ID: pr.ID, State: "OPEN", HeadOID: head, BaseBranch: "main", BaseRepo: "octo/hello", Date: githubDate}
	if st != want {
		t.Fatalf("state = %+v, want %+v", st, want)
	}
	// Another head: refused, nothing merged.
	if _, err := c.MergePullRequest(ctx, pr.ID, strings.Repeat("b", 40), "SQUASH"); DeliveryOf(err) != Refused {
		t.Fatalf("merge at another head = %v", err)
	}
	made := strings.Repeat("c", 40)
	p.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.MergeCommit = made })
	got, err := c.MergePullRequest(ctx, pr.ID, head, "SQUASH")
	if err != nil || !got.Date.Equal(githubDate) || got.Commit != made {
		t.Fatalf("merge = %+v %v", got, err)
	}
	ms := p.Merges()
	if len(ms) != 2 || ms[1] != (fakegithub.Merge{PRID: pr.ID, HeadOID: head, Method: "SQUASH"}) {
		t.Fatalf("merges = %+v", ms)
	}
	for _, q := range f.Queries() {
		if q.Operation == "MergePullRequest" && (!strings.Contains(q.Query, "expectedHeadOid: $h") || strings.Contains(q.Query, head)) {
			t.Errorf("the mutation does not take the head as a variable: %s", q.Query)
		}
	}
	if st, err = c.PullRequestState(ctx, pr.ID); err != nil || st.State != "MERGED" || st.MergeCommit != made {
		t.Fatalf("after the merge: %+v %v", st, err)
	}
	// A refusal (a protection rule) is refused, with GitHub's words.
	pr2 := p.Add(fakegithub.PR{Head: "feat/y", Base: "main"})
	p.EditReview(pr2.Number, func(r *fakegithub.ReviewData) { r.HeadOID, r.MergeRefusal = head, "Required status check is expected" })
	_, err = c.MergePullRequest(ctx, pr2.ID, head, "MERGE")
	var ae *APIError
	if DeliveryOf(err) != Refused || !errors.As(err, &ae) || !strings.Contains(ae.Message, "Required status check") {
		t.Fatalf("refused merge = %v", err)
	}
}

// What is not of its form is not sent; a node GitHub does not have, or that is not a pull
// request, is not found; values not of their form are not kept.
func TestPullRequestStateChecks(t *testing.T) {
	f, _, c := fakePulls(t)
	ctx := context.Background()
	head := strings.Repeat("a", 40)
	for _, bad := range []struct{ id, head, method string }{
		{"", head, "SQUASH"}, {"PR 1", head, "SQUASH"}, {"PR_1", "abc", "SQUASH"}, {"PR_1", strings.ToUpper(head), "SQUASH"},
		{"PR_1", head, "squash"}, {"PR_1", head, "FAST_FORWARD"},
	} {
		if _, err := c.MergePullRequest(ctx, bad.id, bad.head, bad.method); !errors.Is(err, ErrInvalid) {
			t.Errorf("merge %+v = %v", bad, err)
		}
	}
	if _, err := c.PullRequestState(ctx, "bad id"); !errors.Is(err, ErrInvalid) {
		t.Errorf("state of a bad id = %v", err)
	}
	if st, err := c.PullRequestState(ctx, "PR_404"); err != nil || st.Found {
		t.Errorf("a pull request GitHub does not have = %+v %v", st, err)
	}
	f.Answer("PullRequestState", `{"node":{"__typename":"Issue","id":"PR_1"}}`)
	if st, err := c.PullRequestState(ctx, "PR_1"); err != nil || st.Found {
		t.Errorf("an issue = %+v %v", st, err)
	}
	f.Answer("PullRequestState", `{"node":{"__typename":"PullRequest","id":"PR_2","state":"OPEN"}}`)
	if st, err := c.PullRequestState(ctx, "PR_1"); err != nil || st.Found {
		t.Errorf("another node = %+v %v", st, err)
	}
	f.Answer("PullRequestState", `{"node":{"__typename":"PullRequest","id":"PR_1","state":"OPEN","merged":false,`+
		`"headRefOid":"zz","baseRefName":"../x","baseRepository":{"nameWithOwner":"a/b/c"}}}`)
	st, err := c.PullRequestState(ctx, "PR_1")
	if err != nil || !st.Found || st.HeadOID != "" || st.BaseBranch != "" || st.BaseRepo != "" {
		t.Errorf("values not of their form = %+v %v", st, err)
	}
	f.Answer("PullRequestState", `{"node":{"__typename":"PullRequest","id":"PR_1","state":"CLOSED","merged":true}}`)
	if st, _ := c.PullRequestState(ctx, "PR_1"); st.State != "MERGED" {
		t.Errorf("merged = %+v", st)
	}
	f.Answer("PullRequestState", `{"node":{"__typename":"PullRequest","id":"PR_1","state":"\u001b[31mOPEN"}}`)
	if st, _ := c.PullRequestState(ctx, "PR_1"); st.State != "UNKNOWN" {
		t.Errorf("a state not known = %+v", st)
	}
}
