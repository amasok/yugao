package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The threads' plans and the proposals' versions (openspec/changes/archive/2026-12-22-review-layout
// design-thread.md 3・4 章 and 8 章 段 6, design-local.md 4 章 and 9 章 段 6).

// localTalk is a local thread the user started with c on a line of an unpublished change.
func localTalk(t *testing.T) (*sendFix, string) {
	t.Helper()
	f := newSendFix(t)
	th, _, err := f.review.StartThread(context.Background(), pubUser, CommentInput{Change: f.change, Body: "ここはどう直す?", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	return f, string(th.ID)
}

func (f *sendFix) plan(t *testing.T, id string) *readmodel.Plan {
	t.Helper()
	th, ok := talkThread(t, f.query, pubUser, f.change, id)
	if !ok {
		t.Fatalf("thread %s not listed", id)
	}
	return th.Plan
}

func (f *sendFix) talkState(t *testing.T, id string) string {
	t.Helper()
	th, ok := talkThread(t, f.query, pubUser, f.change, id)
	if !ok || th.Talk == nil {
		t.Fatalf("thread %s: %+v %v", id, th.Talk, ok)
	}
	return th.Talk.State
}

// On a local thread an agent places a plan but no reply (nothing goes to GitHub from it);
// neither body nor plan is refused and writes nothing.
func TestPlanOnLocalThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "返信", "", ""); err == nil {
		t.Error("a reply drafted on a local thread")
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", "", ""); !errors.Is(err, review.ErrNoProposalText) {
		t.Errorf("neither body nor plan: %v", err)
	}
	if n := f.countRows(t, `SELECT count(*) FROM thread_plans`); n != 0 {
		t.Fatalf("%d plans after the refused calls", n)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", "nil を返す前に確かめる", ""); err != nil {
		t.Fatalf("plan: %v", err)
	}
	p := f.plan(t, id)
	if p == nil || p.Body.String() != "nil を返す前に確かめる" || p.Version != 1 || p.State != string(review.PlanWaiting) || p.AuthorKind != "agent" {
		t.Fatalf("plan = %+v", p)
	}
	if got := f.talkState(t, id); got != string(review.TalkPlanWaiting) {
		t.Errorf("talk state with a plan waiting = %s", got)
	}
	ds, err := f.query.Drafts(ctx, pubMCP, f.change)
	if err != nil || len(ds.Drafts) != 1 || ds.Drafts[0].Kind != "plan" || ds.Drafts[0].Version != 1 ||
		ds.Drafts[0].Proposal != "waiting" || ds.Drafts[0].Thread != id {
		t.Fatalf("drafts = %+v %v", ds, err)
	}
}

// body and plan in one call write both; only body, only the reply.
func TestPlanWithReplyAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line.ID, "直します", "上限を 5 分に", ""); err != nil {
		t.Fatal(err)
	}
	got := f.thread(t, line.ID)
	if got.ReplyDraft == nil || got.ReplyDraft.Body != "直します" || got.ReplyDraft.Version != 1 {
		t.Errorf("reply = %+v", got.ReplyDraft)
	}
	if got.Plan == nil || got.Plan.Body.String() != "上限を 5 分に" || got.Plan.Version != 1 {
		t.Errorf("plan = %+v", got.Plan)
	}
	// A refused plan leaves the reply as it was (one transaction).
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line.ID, "書き直し", "\x00", ""); err == nil {
		t.Error("a plan with NUL")
	}
	if got := f.thread(t, line.ID).ReplyDraft; got == nil || got.Body != "直します" {
		t.Errorf("the reply moved with a refused plan: %+v", got)
	}
	ds, err := f.query.Drafts(ctx, pubUser, f.change)
	if err != nil || len(ds.Drafts) != 2 {
		t.Fatalf("drafts = %+v %v", ds, err)
	}
}

// Each rewrite by the agent raises the version and keeps the text before; a version thrown
// away is kept too, and the next plan goes on from it; the user decides only on the version
// read.
func TestPlanVersions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	put := func(body string) {
		t.Helper()
		if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", body, ""); err != nil {
			t.Fatal(err)
		}
	}
	put("案 1")
	put("案 1") // the same text: nothing moves
	if p := f.plan(t, id); p.Version != 1 {
		t.Fatalf("the same text raised the version: %+v", p)
	}
	put("案 2")
	if p := f.plan(t, id); p.Version != 2 || p.Body.String() != "案 2" {
		t.Fatalf("after the rewrite: %+v", p)
	}
	if n := f.countRows(t, `SELECT count(*) FROM proposal_versions WHERE thread_id = ? AND kind = 'plan' AND version = 1 AND body = '案 1'`, id); n != 1 {
		t.Errorf("version 1 kept %d times", n)
	}
	// The version read was 1: refused, nothing moves.
	if _, err := acceptPlanV(f.review, ctx, pubUser, "", id, 1); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("accept of a version before: %v", err)
	}
	if _, err := f.review.EditPlan(ctx, pubUser, "", id, 1, "直した"); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("edit of a version before: %v", err)
	}
	if err := f.review.DiscardPlan(ctx, pubUser, id, 1); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("discard of a version before: %v", err)
	}
	if p := f.plan(t, id); p == nil || p.Version != 2 || p.State != string(review.PlanWaiting) {
		t.Fatalf("refused acts moved the plan: %+v", p)
	}
	if err := f.review.DiscardPlan(ctx, pubUser, id, 2); err != nil {
		t.Fatal(err)
	}
	if p := f.plan(t, id); p != nil {
		t.Fatalf("plan after discarding = %+v", p)
	}
	put("案 3")
	if p := f.plan(t, id); p.Version != 3 {
		t.Errorf("the plan after a discard is version %d, want 3", p.Version)
	}
	// The versions kept, read by the user's screen (the rewritten and the thrown away);
	// an agent is not given their texts.
	vs, err := f.query.ProposalVersions(ctx, pubUser, id)
	if err != nil || len(vs) != 2 {
		t.Fatalf("versions = %+v, %v", vs, err)
	}
	for i, want := range []string{"案 1", "案 2"} {
		if v := vs[i]; v.Kind != "plan" || v.Version != i+1 || v.Body.String() != want || v.AuthorKind != "agent" {
			t.Errorf("version %d = %+v", i+1, v)
		}
	}
	for _, by := range []actor.Actor{pubMCP, pubAgent} {
		if vs, err := f.query.ProposalVersions(ctx, by, id); err == nil || len(vs) != 0 {
			t.Errorf("%s read the versions: %+v", by, vs)
		}
	}
}

// Only up to MaxProposalVersions versions are kept per thread and kind, the oldest going.
func TestPlanVersionsPruned(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	for i := 1; i <= review.MaxProposalVersions+3; i++ {
		if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", fmt.Sprintf("案 %d", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.countRows(t, `SELECT count(*) FROM proposal_versions WHERE thread_id = ?`, id); n != review.MaxProposalVersions {
		t.Errorf("%d versions kept, want %d", n, review.MaxProposalVersions)
	}
	if n := f.countRows(t, `SELECT min(version) FROM proposal_versions WHERE thread_id = ?`, id); n != 3 {
		t.Errorf("the oldest kept is %d, want 3", n)
	}
	if p := f.plan(t, id); p.Version != review.MaxProposalVersions+3 {
		t.Errorf("plan version = %d", p.Version)
	}
}

// An accepted plan is the user's: no agent rewrites it, whether accepted as is or edited.
// Only the user accepts or throws a plan away.
func TestAcceptedPlanNotRewritten(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, accept := range map[string]func(f *sendFix, id string) error{
		"accept": func(f *sendFix, id string) error {
			_, err := acceptPlanV(f.review, ctx, pubUser, "", id, 1)
			return err
		},
		"edit": func(f *sendFix, id string) error {
			_, err := f.review.EditPlan(ctx, pubUser, "", id, 1, "人の案")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, id := localTalk(t)
			if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", "agent の案", ""); err != nil {
				t.Fatal(err)
			}
			for _, by := range []actor.Actor{pubMCP, pubAgent, actor.AgentMCP("other"), actor.UserWeb} {
				if _, err := acceptPlanV(f.review, ctx, by, "", id, 1); err == nil {
					t.Errorf("%s accepted", by)
				}
				if _, err := f.review.EditPlan(ctx, by, "", id, 1, "x"); err == nil {
					t.Errorf("%s edited", by)
				}
				if err := f.review.DiscardPlan(ctx, by, id, 1); err == nil {
					t.Errorf("%s discarded", by)
				}
			}
			if err := accept(f, id); err != nil {
				t.Fatal(err)
			}
			before := f.plan(t, id)
			if before == nil || before.State != string(review.PlanAccepted) || before.Version != 1 {
				t.Fatalf("accepted = %+v", before)
			}
			for _, by := range []actor.Actor{pubMCP, pubAgent, actor.AgentMCP("other")} {
				if _, err := f.review.DraftReplyFor(ctx, by, id, "", "書き換え", ""); !errors.Is(err, review.ErrAcceptedPlan) {
					t.Errorf("%s rewrote an accepted plan: %v", by, err)
				}
			}
			if after := f.plan(t, id); after.Body != before.Body || after.Version != 1 {
				t.Errorf("accepted plan moved: %+v", after)
			}
			// Accepted: the agent's turn.
			if got := f.talkState(t, id); got != string(review.TalkAwaitingAgent) {
				t.Errorf("talk state after accepting = %s", got)
			}
			// The user may throw an accepted plan away (L3), as the version read only and
			// never an agent; its text is kept as a version, and the agent may put a new one,
			// the next version.
			for _, by := range []actor.Actor{pubMCP, pubAgent} {
				if err := f.review.DiscardAcceptedPlan(ctx, by, id, 1); !errors.Is(err, actor.ErrUserOnly) {
					t.Errorf("%s discarded an accepted plan: %v", by, err)
				}
			}
			if err := f.review.DiscardAcceptedPlan(ctx, pubUser, id, 2); !errors.Is(err, review.ErrProposalMoved) {
				t.Errorf("discarded an accepted plan of another version: %v", err)
			}
			// As one waiting (a screen read before it was accepted): refused, nothing changed.
			if err := f.review.DiscardPlan(ctx, pubUser, id, 1); !errors.Is(err, review.ErrPlanDecided) {
				t.Errorf("discarded an accepted plan without asking: %v", err)
			}
			if p := f.plan(t, id); p == nil || p.State != "accepted" {
				t.Fatalf("plan after the refusal = %+v", p)
			}
			if err := f.review.DiscardAcceptedPlan(ctx, pubUser, id, 1); err != nil {
				t.Fatalf("the user's discard of an accepted plan: %v", err)
			}
			if p := f.plan(t, id); p != nil {
				t.Errorf("plan after the discard = %+v", p)
			}
			if n := f.countRows(t, `SELECT count(*) FROM proposal_versions WHERE kind = 'plan' AND version = 1`); n != 1 {
				t.Errorf("%d versions kept of the accepted plan", n)
			}
			if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", "新しい案", ""); err != nil {
				t.Fatalf("a new plan after the discard: %v", err)
			}
			if p := f.plan(t, id); p == nil || p.Version != 2 || p.State != string(review.PlanWaiting) {
				t.Errorf("new plan = %+v", p)
			}
		})
	}
}

// Accepting a plan (as is or edited) wakes an agent waiting on the conversation; throwing it
// away does not. The record carries the plan's kind and version.
func TestPlanAcceptWakesWait(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, edit := range []bool{false, true} {
		t.Run(fmt.Sprint("edit=", edit), func(t *testing.T) {
			t.Parallel()
			f, id := localTalk(t)
			if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", "案", ""); err != nil {
				t.Fatal(err)
			}
			ch := f.waitAsync("", 10*time.Second)
			time.Sleep(200 * time.Millisecond)
			var err error
			if edit {
				_, err = f.review.EditPlan(ctx, pubUser, "", id, 1, "直した案")
			} else {
				_, err = acceptPlanV(f.review, ctx, pubUser, "", id, 1)
			}
			if err != nil {
				t.Fatal(err)
			}
			a := <-ch
			if a.err != nil || a.res.Status != readmodel.MessagesSaid || len(a.res.Messages) != 1 {
				t.Fatalf("wait = %+v %v", a.res, a.err)
			}
			m := a.res.Messages[0]
			want := "accepted"
			if edit {
				want = "edited"
			}
			if m.Kind != want || m.Thread != id || m.ProposalKind != "plan" || m.ProposalVersion != 1 {
				t.Errorf("the record = %+v", m)
			}
		})
	}
	t.Run("discard", func(t *testing.T) {
		t.Parallel()
		f, id := localTalk(t)
		if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", "案", ""); err != nil {
			t.Fatal(err)
		}
		ch := f.waitAsync("", 1500*time.Millisecond)
		time.Sleep(200 * time.Millisecond)
		if err := f.review.DiscardPlan(ctx, pubUser, id, 1); err != nil {
			t.Fatal(err)
		}
		a := <-ch
		if a.err != nil || a.res.Status != readmodel.MessagesTimeout {
			t.Fatalf("wait after a discard = %+v %v", a.res, a.err)
		}
		ms, err := f.query.Messages(ctx, pubMCP, f.change, "")
		if err != nil {
			t.Fatal(err)
		}
		last := ms.Messages[len(ms.Messages)-1]
		if last.Kind != "discarded" || last.ProposalKind != "plan" || last.ProposalVersion != 1 || last.Body.String() != "案" {
			t.Errorf("the discard's record = %+v", last)
		}
	})
}

// A reply proposal's accept, edit and discard also go only as the version read.
func TestReplyProposalVersionRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "案 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "案 2"); err != nil {
		t.Fatal(err)
	}
	if d := f.thread(t, line.ID).ReplyDraft; d == nil || d.Version != 2 {
		t.Fatalf("after the rewrite: %+v", d)
	}
	// The same text as read, an older version: refused.
	if _, err := f.review.AcceptSeen(ctx, pubUser, line.ID, "案 2", 1); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("accept of version 1: %v", err)
	}
	if _, err := f.review.EditAccept(ctx, pubUser, line.ID, "x", 1); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("edit of version 1: %v", err)
	}
	if err := f.review.Discard(ctx, pubUser, line.ID, 1); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("discard of version 1: %v", err)
	}
	if err := f.review.Discard(ctx, pubUser, line.ID, 2); err != nil {
		t.Fatal(err)
	}
	ms, err := f.query.Messages(ctx, pubMCP, f.change, "")
	if err != nil || len(ms.Messages) != 1 || ms.Messages[0].ProposalKind != "reply" || ms.Messages[0].ProposalVersion != 2 {
		t.Fatalf("the discard's record = %+v %v", ms.Messages, err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "案 3"); err != nil {
		t.Fatal(err)
	}
	if d := f.thread(t, line.ID).ReplyDraft; d == nil || d.Version != 3 {
		t.Errorf("after a discard: %+v", d)
	}
}
