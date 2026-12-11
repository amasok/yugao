package wire

import (
	"errors"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/app"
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

func TestPublishWithoutReviewersIsTwoOps(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.AddUser("hubot")
	f.s.Publish.WithReviewers([]string{"hubot"})
	p := f.prepare(t)
	if len(p.Reviewers) != 1 || p.Reviewers[0].Selected || p.Reviewers[0].Source != readmodel.SourceSettings {
		t.Fatalf("reviewers = %+v", p.Reviewers)
	}
	in := approveInput(p)
	in.Reviewers = p.Reviewers
	ops, err := f.s.Publish.Approve(ctx, user, in)
	if err != nil || len(ops) != 2 {
		t.Fatalf("ops = %d, %v", len(ops), err)
	}
}

func TestPublishRefusesReviewerNotShown(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	p := f.prepare(t)
	in := approveInput(p)
	in.Reviewers = []readmodel.PublishReviewer{{ID: "U_evil", Name: "evil", Selected: true, Source: readmodel.SourceAgent}}
	if _, err := f.s.Publish.Approve(ctx, user, in); !errors.Is(err, app.ErrPickedUnknown) {
		t.Fatalf("approve = %v", err)
	}
}

// The viewer (who makes the pull request) is never offered: GitHub refuses to ask the
// author, and the whole request would fail.
func TestPublishLeavesTheViewerOut(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.AddUser("me")
	f.pulls.AddUser("octocat")
	f.s.Publish.WithReviewers([]string{"ME"})
	if _, err := f.s.Publish.LookupReviewer(ctx, user, f.change, "octocat"); !errors.Is(err, app.ErrPickedUnknown) {
		t.Errorf("typed before the screen opened: %v", err)
	}
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"me", "octocat"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	if len(p.Reviewers) != 1 || p.Reviewers[0].Name != "octocat" {
		t.Fatalf("reviewers = %+v", p.Reviewers)
	}
	if _, err := f.s.Publish.LookupReviewer(ctx, user, f.change, "@Me"); !errors.Is(err, app.ErrAskSelf) {
		t.Errorf("typed the viewer: %v", err)
	}
}

func TestProposeReviewersRefusesAll(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	for _, names := range [][]string{{"octocat2", "-bad\x1b[31m"}, {"other/core"}} {
		if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, names); err == nil {
			t.Errorf("%q: not refused", names)
		}
	}
	if _, err := f.s.Review.ProposeReviewers(ctx, user, f.change, []string{"hubot"}); err == nil {
		t.Error("the user proposed")
	}
	d, err := f.s.Query.Detail(ctx, user, f.change)
	if err != nil || !slices.Equal(d.ProposedReviewers, []string{"octocat"}) {
		t.Fatalf("proposals = %v, %v", d.ProposedReviewers, err)
	}
}
