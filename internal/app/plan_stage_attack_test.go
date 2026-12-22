package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The thread's state in the agent tab as app gives it (readmodel.Thread.Stage) and the
// versions' reading (openspec/changes/archive/2026-12-22-review-layout design-thread.md 3・4 章).

func (f *sendFix) wantStage(t *testing.T, id, when string, want review.TalkState) {
	t.Helper()
	if got := f.thread(t, id).Stage; got != string(want) {
		t.Errorf("%s: stage %q, want %q", when, got, want)
	}
	ov, err := f.query.Overview(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ov.Threads {
		if th.ID == id && th.Stage != string(want) {
			t.Errorf("%s: the overview's stage %q, want %q", when, th.Stage, want)
		}
	}
}

// A GitHub thread of the real store goes through the four states by its question, its
// reply proposal and its plan; throwing a proposal away is no one's move, and throwing one
// of the two away leaves the other.
func TestPlanAttackStageOfGitHubThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	f.clock.tick = time.Second
	id := f.lineThread(t).ID
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.wantStage(t, id, "handed off", review.TalkOpen)
	if _, err := f.review.Say(ctx, pubUser, SayInput{Change: f.change, Thread: id, Body: "どう直す?", Show: true}); err != nil {
		t.Fatal(err)
	}
	f.wantStage(t, id, "asked", review.TalkAwaitingAgent)
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "返信", "対応", ""); err != nil {
		t.Fatal(err)
	}
	f.wantStage(t, id, "both proposed", review.TalkPlanWaiting)
	// The user throws the reply away: the plan still waits.
	if err := f.review.Discard(ctx, pubUser, id, 1); err != nil {
		t.Fatal(err)
	}
	if th := f.thread(t, id); th.Plan == nil || th.Plan.State != "waiting" || th.ReplyDraft != nil {
		t.Fatalf("after the reply's discard: plan %+v reply %+v", th.Plan, th.ReplyDraft)
	}
	f.wantStage(t, id, "reply thrown away", review.TalkPlanWaiting)
	if _, err := f.review.DraftReply(ctx, pubMCP, id, "返信 2"); err != nil {
		t.Fatal(err)
	}
	if err := f.review.DiscardPlan(ctx, pubUser, id, 1); err != nil {
		t.Fatal(err)
	}
	if th := f.thread(t, id); th.Plan != nil || th.ReplyDraft == nil || th.ReplyDraft.Version != 2 {
		t.Fatalf("after the plan's discard: plan %+v reply %+v", th.Plan, th.ReplyDraft)
	}
	f.wantStage(t, id, "plan thrown away", review.TalkPlanWaiting)
	if _, err := f.review.AcceptSeen(ctx, pubUser, id, "返信 2", 2); err != nil {
		t.Fatal(err)
	}
	f.wantStage(t, id, "reply accepted", review.TalkAwaitingAgent)
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", "対応 2", ""); err != nil {
		t.Fatal(err)
	}
	f.wantStage(t, id, "a plan after the accepted reply", review.TalkPlanWaiting)
	// The agent moved last: only the plan's acceptance makes it the user's move again.
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Thread: id, Body: "見てください"}); err != nil {
		t.Fatal(err)
	}
	f.wantStage(t, id, "the agent said more", review.TalkPlanWaiting)
	if _, err := acceptPlanV(f.review, ctx, pubUser, "", id, 2); err != nil {
		t.Fatal(err)
	}
	f.wantStage(t, id, "plan accepted", review.TalkAwaitingAgent)
}

// The versions kept are read with their control characters gone, and a thread that is not
// there is an error, not an empty list.
func TestPlanAttackVersionsRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	evil := "\x1b[2J\x1b]52;c;x\x07一行目\r上書き\n‮逆"
	if err := f.putPlan(t, pubMCP, id, evil); err != nil {
		t.Fatal(err)
	}
	if err := f.putPlan(t, pubMCP, id, "次の案"); err != nil {
		t.Fatal(err)
	}
	vs, err := f.query.ProposalVersions(ctx, pubUser, id)
	if err != nil || len(vs) != 1 {
		t.Fatalf("versions = %+v %v", vs, err)
	}
	if s := vs[0].Body.String(); !termsafe.Safe(s) || strings.ContainsAny(s, "\x1b\x07\r") {
		t.Errorf("unsafe version body %q", s)
	}
	for _, ref := range []string{"th_nothing", "", "%", id + "' OR 1=1 --"} {
		if vs, err := f.query.ProposalVersions(ctx, pubUser, ref); err == nil || len(vs) != 0 {
			t.Errorf("%q: %+v, %v", ref, vs, err)
		}
	}
}

// Accepting, throwing away and putting again past the versions kept: the numbers go on,
// only the newest MaxProposalVersions stay (the accepted texts too), oldest first.
func TestPlanAttackAcceptDiscardCycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	const rounds = review.MaxProposalVersions + 5
	for i := 1; i <= rounds; i++ {
		if err := f.putPlan(t, pubMCP, id, fmt.Sprintf("案 %d", i)); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		if _, err := acceptPlanV(f.review, ctx, pubUser, "", id, i); err != nil {
			t.Fatalf("round %d accept: %v", i, err)
		}
		if err := f.review.DiscardAcceptedPlan(ctx, pubUser, id, i); err != nil {
			t.Fatalf("round %d discard: %v", i, err)
		}
	}
	vs, err := f.query.ProposalVersions(ctx, pubUser, id)
	if err != nil || len(vs) != review.MaxProposalVersions {
		t.Fatalf("%d versions, %v", len(vs), err)
	}
	for i, v := range vs {
		want := rounds - review.MaxProposalVersions + 1 + i
		if v.Version != want || v.Body.String() != fmt.Sprintf("案 %d", want) {
			t.Errorf("versions[%d] = v%d %q, want v%d", i, v.Version, v.Body, want)
		}
	}
	if err := f.putPlan(t, pubMCP, id, "次"); err != nil {
		t.Fatal(err)
	}
	if p := f.plan(t, id); p.Version != rounds+1 || p.State != string(review.PlanWaiting) {
		t.Errorf("next plan = %+v", p)
	}
}
