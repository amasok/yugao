package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The reviewers asked when the pull request is made and when the user responds
// (openspec/changes/archive/2026-12-05-request-reviewers) on the ports' fakes: the agent
// proposes, the user approves on the confirmation screen, and the request goes after the
// create. The agents' tools (MCP, CLI) are wire's.

// approveAsking proposes names GitHub knows, opens the screen and approves it as it is.
func (f *sendFix) approveAsking(t *testing.T, names ...string) readmodel.PublishPreview {
	t.Helper()
	f.hub.knows(names...)
	if _, err := f.review.ProposeReviewers(context.Background(), pubAgent, f.change, names); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	in := pubApproveInput(p)
	in.Reviewers = p.Reviewers
	if _, err := f.publish.Approve(context.Background(), pubUser, in); err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *sendFix) proposed(t *testing.T) []string {
	t.Helper()
	d, err := f.query.Detail(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return d.ProposedReviewers
}

func TestPublishAsksProposedReviewers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.hub.knows("octocat", "octo/core")
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"@OctoCat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	if n := f.remote.called("LookupReviewers"); n != 0 {
		t.Fatalf("proposing asked GitHub %d times", n)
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
	in := pubApproveInput(p)
	in.Reviewers = p.Reviewers
	if _, err := f.publish.Approve(ctx, pubUser, in); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.Sent != 3 || r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if got := f.states(t); got != "done,done,done" {
		t.Fatalf("ops = %s", got)
	}
	ws := f.hub.writesOf()
	if len(ws) != 1 || ws[0].op != "RequestReviews" || !slices.Equal(ws[0].users, []string{"U_octocat"}) ||
		!slices.Equal(ws[0].teams, []string{"T_core"}) || ws[0].target != "PR_1" {
		t.Fatalf("writes = %+v", ws)
	}
	if got := f.proposed(t); len(got) != 0 {
		t.Errorf("the proposals are still there: %v", got)
	}
	// Sent once: nothing more.
	if r := f.send(t); r.Sent != 0 {
		t.Errorf("sent again: %+v", r)
	}
}

func TestPublishWithoutReviewersIsTwoOps(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.hub.knows("hubot")
	f.withReviewers("hubot")
	p := f.prepare(t)
	if len(p.Reviewers) != 1 || p.Reviewers[0].Selected || p.Reviewers[0].Source != readmodel.SourceSettings {
		t.Fatalf("reviewers = %+v", p.Reviewers)
	}
	in := pubApproveInput(p)
	in.Reviewers = p.Reviewers
	ops, err := f.publish.Approve(context.Background(), pubUser, in)
	if err != nil || len(ops) != 2 {
		t.Fatalf("ops = %d, %v", len(ops), err)
	}
}

func TestPublishRefusesReviewerNotShown(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	in := pubApproveInput(f.prepare(t))
	in.Reviewers = []readmodel.PublishReviewer{{ID: "U_evil", Name: "evil", Selected: true, Source: readmodel.SourceAgent}}
	if _, err := f.publish.Approve(context.Background(), pubUser, in); !errors.Is(err, ErrPickedUnknown) {
		t.Fatalf("approve = %v", err)
	}
}

// The viewer (who makes the pull request) is never offered: GitHub refuses to ask the
// author, and the whole request would fail.
func TestPublishLeavesTheViewerOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.hub.knows("me", "octocat")
	f.withReviewers("ME")
	if _, err := f.publish.LookupReviewer(ctx, pubUser, f.change, "octocat"); !errors.Is(err, ErrPickedUnknown) {
		t.Errorf("typed before the screen opened: %v", err)
	}
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"me", "octocat"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	if len(p.Reviewers) != 1 || p.Reviewers[0].Name != "octocat" {
		t.Fatalf("reviewers = %+v", p.Reviewers)
	}
	if _, err := f.publish.LookupReviewer(ctx, pubUser, f.change, "@Me"); !errors.Is(err, ErrAskSelf) {
		t.Errorf("typed the viewer: %v", err)
	}
}

func TestProposeReviewersRefusesAll(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	for _, names := range [][]string{{"octocat2", "-bad\x1b[31m"}, {"other/core"}} {
		if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, names); err == nil {
			t.Errorf("%q: not refused", names)
		}
	}
	if _, err := f.review.ProposeReviewers(ctx, pubUser, f.change, []string{"hubot"}); err == nil {
		t.Error("the user proposed")
	}
	if got := f.proposed(t); !slices.Equal(got, []string{"octocat"}) {
		t.Fatalf("proposals = %v", got)
	}
}

// Approving again keeps the earlier approval's choice (design.md 9.1): a proposal the user
// left out then is not picked again.
func TestReapproveKeepsProposalLeftOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.hub.knows("octocat", "hubot")
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat", "hubot"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	in := pubApproveInput(p)
	for _, r := range p.Reviewers {
		if r.Name == "hubot" {
			r.Selected = false
		}
		in.Reviewers = append(in.Reviewers, r)
	}
	if _, err := f.publish.Approve(ctx, pubUser, in); err != nil {
		t.Fatal(err)
	}
	f.hub.refuseRequests("Reviewer is not a collaborator")
	f.send(t)
	if s := f.requestState(t); s != "failed" {
		t.Fatalf("request = %s (%s)", s, f.rows(t))
	}
	// The pull request is made: the request failed is approved again on the screen to
	// respond.
	f.reviewed()
	f.viewerStarts()
	f.syncPR(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.hub.refuseRequests("")
	if _, _, err := f.review.RequestReview(ctx, respMCP, "", f.change, "お願いします"); err != nil {
		t.Fatal(err)
	}
	again, err := f.publish.PrepareRespond(ctx, pubUser, f.change, true)
	if err != nil {
		t.Fatalf("prepare respond: %v", err)
	}
	picked := map[string]bool{}
	for _, r := range again.Reviewers {
		picked[r.Login.String()] = r.Selected
	}
	if !picked["octocat"] || picked["hubot"] {
		t.Fatalf("reviewers approving again = %+v", again.Reviewers)
	}
}

// Approving again after an approval that asked no one: the proposals are not picked.
func TestReapproveWithoutRequestPicksNoProposal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.hub.knows("octocat")
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	in := pubApproveInput(p)
	for _, r := range p.Reviewers {
		r.Selected = false
		in.Reviewers = append(in.Reviewers, r)
	}
	if _, err := f.publish.Approve(ctx, pubUser, in); err != nil {
		t.Fatal(err)
	}
	// The pull request cannot be made: the approval is held or failed.
	f.remote.on("Create", func(outbox.Op) (outbox.Report, bool) {
		return outbox.Report{Outcome: outbox.Refused, Message: "Validation Failed"}, true
	})
	f.send(t)
	again, err := f.publish.Prepare(ctx, pubUser, f.change, true)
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

// LookupReviewer takes "cannot be confirmed" as an error (its kind, not its words), in the
// language asked; a name GitHub does not know is a row with the reason.
func TestLookupReviewerUnconfirmedIsAnError(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.prepare(t) // the screen is opened: only then is a typed name looked up
	f.hub.hmu.Lock()
	f.hub.lookupFails = true
	f.hub.hmu.Unlock()
	_, err := f.publish.LookupReviewer(context.Background(), pubUser, f.change, "octocat")
	if err == nil {
		t.Fatal("an unconfirmed name was taken")
	}
	if got, want := i18n.Message(i18n.En, err), review.WhyUnconfirmed.In(i18n.En)+": octocat"; got != want || i18n.HasJapanese(got) {
		t.Errorf("err = %q, want %q", got, want)
	}
	if want := review.WhyUnconfirmed.In(i18n.Ja) + ": octocat"; err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

// A name GitHub does not know is a row with the reason (not an error), in English too.
// Serial: the reason is written in the default language.
func TestEnglishLookupReviewerUnknownNameIsARowWithAReason(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	f := newSendFix(t)
	f.prepare(t)
	row, err := f.publish.LookupReviewer(context.Background(), pubUser, f.change, "ghost")
	if err != nil {
		t.Fatalf("unknown name: %v", err)
	}
	if row.CanPick() || !strings.Contains(row.Why.String(), review.WhyNoUser.In(i18n.En)) || i18n.HasJapanese(row.Why.String()) {
		t.Errorf("row = %+v", row)
	}
}
