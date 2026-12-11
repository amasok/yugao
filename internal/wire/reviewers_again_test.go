package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Approving again keeps the earlier approval's choice (openspec/changes/archive/2026-12-05-request-reviewers
// design.md 9.1): a proposal the user left out then is not picked again.
func TestReapproveKeepsProposalLeftOut(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.knows("octocat", "hubot")
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"octocat", "hubot"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	in := approveInput(p)
	for _, r := range p.Reviewers {
		if r.Name == "hubot" {
			r.Selected = false
		}
		in.Reviewers = append(in.Reviewers, r)
	}
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatal(err)
	}
	f.pulls.RefuseRequests("Reviewer is not a collaborator")
	f.send(t)
	if s := f.requestState(t); s != "failed" {
		t.Fatalf("request = %s (%s)", s, f.requestRows(t))
	}
	// The pull request is made: the request failed is approved again on the screen to
	// respond (S).
	f.reviewed(t)
	f.viewerStarts()
	f.sync(t)
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	f.pulls.RefuseRequests("")
	if _, _, err := f.s.Review.RequestReview(ctx, mcp, f.change, "お願いします"); err != nil {
		t.Fatal(err)
	}
	again, err := f.s.Publish.PrepareRespond(ctx, user, f.change, true)
	if err != nil {
		t.Fatalf("prepare respond: %v", err)
	}
	picked := map[string]bool{}
	for _, r := range again.Reviewers {
		picked[r.Login] = r.Selected
	}
	if !picked["octocat"] || picked["hubot"] {
		t.Fatalf("reviewers approving again = %+v", again.Reviewers)
	}
}

// Approving again after an approval that asked no one: the proposals are not picked.
func TestReapproveWithoutRequestPicksNoProposal(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.knows("octocat")
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	in := approveInput(p)
	for _, r := range p.Reviewers {
		r.Selected = false
		in.Reviewers = append(in.Reviewers, r)
	}
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatal(err)
	}
	// The pull request cannot be made: the approval is held or failed.
	f.fake.Fail("CreatePullRequest", 422, "not allowed")
	f.send(t)
	again, err := f.s.Publish.Prepare(ctx, user, f.change, true)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Reapprove {
		t.Fatalf("not approving again: %+v", again)
	}
	for _, r := range again.Reviewers {
		if r.Selected {
			t.Fatalf("picked approving again: %+v", r)
		}
	}
	if len(again.Reviewers) != 1 || again.Reviewers[0].Source != readmodel.SourceAgent {
		t.Fatalf("reviewers approving again = %+v", again.Reviewers)
	}
}
