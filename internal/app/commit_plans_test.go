package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The accepted plan a commit was linked after, on the screen to publish and in approval
// show (openspec/changes/local-canvas design-publish.md 1.1・3 章).

// planThread is a thread of the user's handed to the agent, which puts a plan on it; with
// accept the user accepts it. The turn is the user's again.
func (f *sendFix) planThread(t *testing.T, body string, accept bool) string {
	t.Helper()
	ctx := context.Background()
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: body, Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubAgent, string(th.ID), "", "最後に並べる", ""); err != nil {
		t.Fatal(err)
	}
	if accept {
		f.acceptPlan(t, string(th.ID))
	}
	// (it is already when no other thread awaits the agent)
	if _, err := f.review.TakeBackRound(ctx, pubUser, f.change, f.turn(t).Round); err != nil {
		t.Fatal(err)
	}
	return string(th.ID)
}

func (f *sendFix) acceptPlan(t *testing.T, id string) {
	t.Helper()
	th, err := f.query.Thread(context.Background(), pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acceptPlanV(f.review, context.Background(), pubUser, "", id, th.Plan.Version); err != nil {
		t.Fatal(err)
	}
}

func (f *sendFix) refreshed(t *testing.T) {
	t.Helper()
	if _, err := f.review.Refresh(context.Background(), pubAgent, f.change); err != nil {
		t.Fatal(err)
	}
}

// plansOf is the plans of each commit by its subject: "subject=thread:v1,thread:v1".
func plansOf(cs []readmodel.PublishCommit) string {
	var out []string
	for _, c := range cs {
		var ps []string
		for _, p := range c.Plans {
			ps = append(ps, fmt.Sprintf("%s:v%d", p.Thread, p.Version))
		}
		out = append(out, c.Subject.String()+"="+strings.Join(ps, ","))
	}
	return strings.Join(out, " ")
}

// shownPlans are the plans approval show gives, and its JSON.
func (f *sendFix) shownPlans(t *testing.T) (string, string) {
	t.Helper()
	show := NewApprovalShow(approvalOpenerFix{f}, f.hgit, f.clock, "/home/x", nil)
	a, err := show.Show(context.Background(), f.change)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range a.Screens {
		if s.Kind != readmodel.ScreenPublish || s.Push == nil {
			continue
		}
		var cs []readmodel.PublishCommit
		for _, c := range s.Push.Commits {
			cs = append(cs, readmodel.PublishCommit{OID: c.OID, Subject: c.Subject, Plans: c.Plans})
		}
		b, err := json.Marshal(s.Push)
		if err != nil {
			t.Fatal(err)
		}
		return plansOf(cs), string(b)
	}
	t.Fatalf("no screen to publish: %+v", a.Screens)
	return "", ""
}

// Only the commits linked after the plan was accepted have it: not those linked before, nor
// those of a plan waiting or thrown away; one after two threads' plans has both.
func TestCommitPlans(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	one := f.planThread(t, "一つ目", false)
	f.git.commit("feat/x", "before", one)
	f.refreshed(t)
	if got, want := plansOf(f.prepare(t).Commits), "two in English= before="; got != want {
		t.Fatalf("a waiting plan: %q, want %q", got, want)
	}
	f.acceptPlan(t, one)
	two := f.planThread(t, "二つ目", true)
	f.git.commit("feat/x", "after", one)
	f.git.commit("feat/x", "both", one, two)
	f.git.commit("feat/x", "none")

	want := fmt.Sprintf("two in English= before= after=%s:v1 both=%s:v1,%s:v1 none=", one, one, two)
	// approval show reads the links the head would make, and writes nothing: the same as the
	// TUI's, which links them first.
	if got, _ := f.shownPlans(t); got != want {
		t.Errorf("approval show, not linked yet = %q, want %q", got, want)
	}
	if got := plansOf(f.prepare(t).Commits); got != want {
		t.Errorf("prepare = %q, want %q", got, want)
	}
	got, js := f.shownPlans(t)
	if got != want {
		t.Errorf("approval show = %q, want %q", got, want)
	}
	if n := strings.Count(js, `"plans"`); n != 2 {
		t.Errorf("%d commits have plans in the JSON, want 2 (left out for none): %s", n, js)
	}

	th, err := f.query.Thread(ctx, pubUser, two)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.review.DiscardAcceptedPlan(ctx, pubUser, two, th.Plan.Version); err != nil {
		t.Fatal(err)
	}
	want = fmt.Sprintf("two in English= before= after=%s:v1 both=%s:v1 none=", one, one)
	if got := plansOf(f.prepare(t).Commits); got != want {
		t.Errorf("thrown away = %q, want %q", got, want)
	}
}

// A commit a rewritten history lost is not pushed: its plan is on no commit, and the one
// that took its place has it once linked.
func TestCommitPlansOfALostCommit(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	id := f.planThread(t, "直して", true)
	head := f.prepare(t).HeadOID
	f.git.commit("feat/x", "old", id)
	f.refreshed(t)
	f.git.setBranch("feat/x", head)
	f.git.commit("feat/x", "rewritten")
	if got, want := plansOf(f.prepare(t).Commits), "two in English= rewritten="; got != want {
		t.Errorf("lost = %q, want %q", got, want)
	}
	f.git.commit("feat/x", "again", id)
	if got, want := plansOf(f.prepare(t).Commits), "two in English= rewritten= again="+id+":v1"; got != want {
		t.Errorf("linked again = %q, want %q", got, want)
	}
}

// The plans are only shown: the approval made with them on the screen has the fingerprint of
// the one made with none, and is accepted.
func TestCommitPlansNotApproved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	id := f.planThread(t, "直して", true)
	f.git.commit("feat/x", "after", id)
	with := f.prepare(t)
	if !strings.Contains(plansOf(with.Commits), id) {
		t.Fatalf("no plan: %s", plansOf(with.Commits))
	}
	a, err := f.publish.ApprovalDigests(ctx, pubUser, with)
	if err != nil {
		t.Fatal(err)
	}
	without := with
	without.Commits = nil
	for _, c := range with.Commits {
		c.Plans = nil
		without.Commits = append(without.Commits, c)
	}
	b, err := f.publish.ApprovalDigests(ctx, pubUser, without)
	if err != nil {
		t.Fatal(err)
	}
	if a.Fingerprint == "" || a.Fingerprint != b.Fingerprint {
		t.Errorf("fingerprints %q and %q", a.Fingerprint, b.Fingerprint)
	}
	// The plan thrown away after the screen was read changes nothing approved.
	th, err := f.query.Thread(ctx, pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.review.DiscardAcceptedPlan(ctx, pubUser, id, th.Plan.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := f.publish.Approve(ctx, pubUser, pubApproveInput(with)); err != nil {
		t.Errorf("approve = %v", err)
	}
}
