package wire

import (
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The reviewers asked when the pull request is made (openspec/changes/archive/2026-12-05-request-reviewers):
// the agent proposes, the user approves on the confirmation screen, and the request goes
// after the create.

func TestPublishAsksProposedReviewers(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.AddUser("octocat")
	f.pulls.AddTeam("core")
	before := len(f.fake.Queries())
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"@OctoCat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	if n := len(f.fake.Queries()); n != before {
		t.Fatalf("proposing asked GitHub %d times", n-before)
	}
	p := f.prepare(t)
	if len(p.Reviewers) != 2 {
		t.Fatalf("reviewers = %+v", p.Reviewers)
	}
	for _, r := range p.Reviewers {
		if !r.Selected || r.Source != readmodel.SourceAgent || !r.CanPick() {
			t.Errorf("row = %+v", r)
		}
	}
	in := approveInput(p)
	in.Reviewers = p.Reviewers
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.Sent != 3 || r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if got := f.states(t); got != "done,done,done" {
		t.Fatalf("ops = %s", got)
	}
	var asked bool
	for _, w := range f.pulls.Writes() {
		if w.Op == "RequestReviews" {
			asked = slices.Equal(w.Users, []string{"U_octocat"}) && slices.Equal(w.Teams, []string{"T_core"}) && w.Target != ""
		}
	}
	if !asked {
		t.Fatalf("writes = %+v", f.pulls.Writes())
	}
	d, err := f.s.Query.Detail(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.ProposedReviewers) != 0 {
		t.Errorf("the proposals are still there: %v", d.ProposedReviewers)
	}
	// Sent once: nothing more.
	if r := f.send(t); r.Sent != 0 {
		t.Errorf("sent again: %+v", r)
	}
}
