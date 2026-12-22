package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on the threads' plans and the proposals' versions (openspec/changes/archive/2026-12-22-review-layout
// design-thread.md 3・4・6 章, design-local.md 4・9 章).

func (f *sendFix) putPlan(t *testing.T, by actor.Actor, id, body string) error {
	t.Helper()
	_, err := f.review.DraftReplyFor(context.Background(), by, id, "", body, "")
	return err
}

// The plan's size: 16 KiB exactly is taken (counted in bytes, not characters), a byte more
// is not; invalid UTF-8, NUL and blank text are refused. A refused plan writes nothing.
func TestPlanAttackBodyBounds(t *testing.T) {
	t.Parallel()
	f, id := localTalk(t)
	max := review.MaxPlanBytes
	// 5461 three-byte characters and one ASCII byte: 16384 bytes, 5462 characters.
	atLimit := strings.Repeat("あ", 5461) + "a"
	if len(atLimit) != max {
		t.Fatalf("setup: %d bytes", len(atLimit))
	}
	for name, body := range map[string]string{
		"one byte over":  atLimit + "a",
		"over in runes":  strings.Repeat("あ", 5462),
		"invalid utf-8":  "ok\xff\xfe",
		"nul":            "a\x00b",
		"blank":          " \t\n ",
		"ideographic sp": "　",
	} {
		err := f.putPlan(t, pubMCP, id, body)
		if name == "ideographic sp" {
			if err == nil {
				t.Errorf("%s: a plan of white space only was taken", name)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if n := f.countRows(t, `SELECT count(*) FROM thread_plans`); n != 0 {
		t.Fatalf("%d plans after the refused ones", n)
	}
	if err := f.putPlan(t, pubMCP, id, atLimit); err != nil {
		t.Fatalf("16 KiB exactly: %v", err)
	}
	// A rewrite past the limit is refused and leaves the plan and its versions as they were.
	if err := f.putPlan(t, pubMCP, id, atLimit+"a"); !errors.Is(err, review.ErrPlanTooLong) {
		t.Errorf("rewrite one byte over: %v", err)
	}
	if p := f.plan(t, id); p.Version != 1 || p.Body.String() != atLimit {
		t.Errorf("plan moved by a refused rewrite: v%d", p.Version)
	}
	if n := f.countRows(t, `SELECT count(*) FROM proposal_versions`); n != 0 {
		t.Errorf("%d versions kept by a refused rewrite", n)
	}
	// The user's edit is bound the same.
	if _, err := f.review.EditPlan(context.Background(), pubUser, "", id, 1, atLimit+"a"); !errors.Is(err, review.ErrPlanTooLong) {
		t.Errorf("edit one byte over: %v", err)
	}
	if _, err := f.review.EditPlan(context.Background(), pubUser, "", id, 1, " "); err == nil {
		t.Error("edit to blank")
	}
	if p := f.plan(t, id); p.State != string(review.PlanWaiting) {
		t.Errorf("refused edits accepted the plan: %+v", p)
	}
}

// A body and a plan go in one transaction: a refused plan (an accepted one, or one that is
// too long) leaves the reply draft unwritten, and a refused body leaves the plan so.
func TestPlanAttackBodyAndPlanAtomic(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line.ID, "", "案", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := acceptPlanV(f.review, ctx, pubUser, "", line.ID, 1); err != nil {
		t.Fatal(err)
	}
	// The plan is accepted: a body with another plan is refused as a whole.
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line.ID, "返信", "別の案", ""); !errors.Is(err, review.ErrAcceptedPlan) {
		t.Fatalf("body with a plan over an accepted one: %v", err)
	}
	if got := f.thread(t, line.ID); got.ReplyDraft != nil {
		t.Errorf("the reply was written though its plan was refused: %+v", got.ReplyDraft)
	}
	if n := f.countRows(t, `SELECT count(*) FROM gh_replies`); n != 0 {
		t.Errorf("%d reply rows", n)
	}
	// The same text again over an accepted plan is refused too (not a quiet no-op).
	if err := f.putPlan(t, pubMCP, line.ID, "案"); !errors.Is(err, review.ErrAcceptedPlan) {
		t.Errorf("the same text over an accepted plan: %v", err)
	}
	// A body alone is still fine on that thread.
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line.ID, "返信だけ", "", ""); err != nil {
		t.Errorf("body only: %v", err)
	}
	// A bad body with a good plan: neither is written.
	f2, id2 := localTalk(t)
	if _, err := f2.review.DraftReplyFor(ctx, pubMCP, id2, "\x00", "案", ""); err == nil {
		t.Error("bad body taken")
	}
	if n := f2.countRows(t, `SELECT count(*) FROM thread_plans`); n != 0 {
		t.Errorf("a plan was written with a refused body")
	}
}

// An accepted plan cannot be rewritten by anyone but the user, by any route: another agent,
// a request, the same text, the CLI's agent; the user's own plan is no different. The
// user's own plan is not the agent's to rewrite, and the user does not write over an
// agent's plan waiting.
func TestPlanAttackAcceptedPlanRoutes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	// The user's own plan: accepted as written.
	if err := f.putPlan(t, pubUser, id, "人の案"); err != nil {
		t.Fatalf("the user's plan: %v", err)
	}
	if p := f.plan(t, id); p.State != string(review.PlanAccepted) || p.AuthorKind != "user" {
		t.Fatalf("the user's plan = %+v", p)
	}
	for _, by := range []actor.Actor{pubMCP, pubAgent, actor.AgentMCP("another")} {
		for _, body := range []string{"人の案", "agent の案"} {
			if err := f.putPlan(t, by, id, body); !errors.Is(err, review.ErrAcceptedPlan) {
				t.Errorf("%s rewrote the user's plan with %q: %v", by, body, err)
			}
		}
		// With a request (not taken, not existing): refused whichever way, never written.
		if _, err := f.review.DraftReplyFor(ctx, by, id, "", "agent の案", reqID(1)); err == nil {
			t.Errorf("%s rewrote an accepted plan with a request", by)
		}
	}
	if p := f.plan(t, id); p.Body.String() != "人の案" || p.Version != 1 {
		t.Fatalf("the user's plan moved: %+v", p)
	}
	if n := f.countRows(t, `SELECT count(*) FROM proposal_versions`); n != 0 {
		t.Errorf("%d versions kept by refused rewrites", n)
	}
	// The user rewrites own plan: text changes, version stays, no version kept.
	if err := f.putPlan(t, pubUser, id, "人の案 2"); err != nil {
		t.Fatalf("the user rewrote own plan: %v", err)
	}
	if p := f.plan(t, id); p.Body.String() != "人の案 2" || p.Version != 1 || p.State != string(review.PlanAccepted) {
		t.Errorf("after the user's rewrite: %+v", p)
	}
	// The user cannot accept, edit or discard what is accepted already.
	if _, err := acceptPlanV(f.review, ctx, pubUser, "", id, 1); !errors.Is(err, review.ErrNotProposal) {
		t.Errorf("accept of an accepted plan: %v", err)
	}
	if _, err := f.review.EditPlan(ctx, pubUser, "", id, 1, "x"); !errors.Is(err, review.ErrNotProposal) {
		t.Errorf("edit of an accepted plan: %v", err)
	}

	// An agent's plan waiting: the user's write-over is refused (accept/edit takes it).
	f2, id2 := localTalk(t)
	if err := f2.putPlan(t, pubMCP, id2, "agent の案"); err != nil {
		t.Fatal(err)
	}
	if err := f2.putPlan(t, pubUser, id2, "人が上書き"); !errors.Is(err, review.ErrPlanWaiting) {
		t.Errorf("the user over an agent's plan waiting: %v", err)
	}
	if p := f2.plan(t, id2); p.Body.String() != "agent の案" || p.State != string(review.PlanWaiting) {
		t.Errorf("plan = %+v", p)
	}
}

// A row that says waiting but was written by the user is the user's: no agent rewrites it.
func TestPlanAttackWaitingRowOfTheUser(t *testing.T) {
	t.Parallel()
	f, id := localTalk(t)
	if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sqlDB(t).Exec(`UPDATE thread_plans SET written_by = 'user:tui'`); err != nil {
		t.Fatal(err)
	}
	if err := f.putPlan(t, pubMCP, id, "上書き"); !errors.Is(err, review.ErrAcceptedPlan) {
		t.Errorf("agent over a plan written by the user: %v", err)
	}
}

// Another agent may rewrite an agent's plan waiting (it is not owned by a name); each
// rewrite keeps the text before with its writer.
func TestPlanAttackOtherAgentRewritesWaiting(t *testing.T) {
	t.Parallel()
	f, id := localTalk(t)
	other := actor.AgentMCP("another")
	if err := f.putPlan(t, pubMCP, id, "案 1"); err != nil {
		t.Fatal(err)
	}
	if err := f.putPlan(t, other, id, "案 2"); err != nil {
		t.Fatal(err)
	}
	p := f.plan(t, id)
	if p.Version != 2 || p.WrittenBy.String() != string(other) {
		t.Fatalf("plan = %+v", p)
	}
	var by string
	if err := f.sqlDB(t).QueryRow(`SELECT written_by FROM proposal_versions WHERE thread_id = ? AND kind='plan' AND version=1`, id).Scan(&by); err != nil || by != string(pubMCP) {
		t.Errorf("version 1 written_by = %q %v", by, err)
	}
}

// The versions are kept per (thread, kind), at most MaxProposalVersions before the current;
// 20 rewrites past the first make no cut, the 21st makes one; the next number goes on from
// the largest kept or current after a discard; reply and plan do not share the count.
func TestPlanAttackPruneBoundary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	put := func(i int) {
		t.Helper()
		if err := f.putPlan(t, pubMCP, id, fmt.Sprintf("案 %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	count := func() (n, lo, hi int) {
		t.Helper()
		if err := f.sqlDB(t).QueryRow(`SELECT count(*), ifnull(min(version),0), ifnull(max(version),0) FROM proposal_versions WHERE thread_id = ? AND kind = 'plan'`, id).Scan(&n, &lo, &hi); err != nil {
			t.Fatal(err)
		}
		return
	}
	for i := 1; i <= review.MaxProposalVersions+1; i++ { // versions 1..21: 20 kept (1..20)
		put(i)
	}
	if n, lo, hi := count(); n != 20 || lo != 1 || hi != 20 {
		t.Errorf("at 21 versions: %d kept, %d..%d; want 20 kept, 1..20", n, lo, hi)
	}
	put(22) // version 22: kept 2..21
	if n, lo, hi := count(); n != 20 || lo != 2 || hi != 21 {
		t.Errorf("at 22 versions: %d kept, %d..%d; want 20 kept, 2..21", n, lo, hi)
	}
	// Discard the current (v22): kept 3..22, no plan, then the next goes on at 23.
	if err := f.review.DiscardPlan(ctx, pubUser, id, 22); err != nil {
		t.Fatal(err)
	}
	if n, lo, hi := count(); n != 20 || lo != 3 || hi != 22 {
		t.Errorf("after the discard: %d kept, %d..%d; want 20 kept, 3..22", n, lo, hi)
	}
	put(99)
	if p := f.plan(t, id); p.Version != 23 {
		t.Errorf("the plan after a discard is v%d, want 23", p.Version)
	}
	// Two threads do not share the versions.
	f2 := f
	th2, _, err := f2.review.StartThread(ctx, pubUser, CommentInput{Change: f2.change, Body: "もう一つ", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	if err := f2.putPlan(t, pubMCP, string(th2.ID), "別のスレッドの案"); err != nil {
		t.Fatal(err)
	}
	if p := f2.plan(t, string(th2.ID)); p.Version != 1 {
		t.Errorf("another thread's plan starts at v%d", p.Version)
	}
}

// Reply drafts and plans keep 20 each, independently.
func TestPlanAttackPruneKindsApart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 25; i++ {
		if _, err := f.review.DraftReplyFor(ctx, pubMCP, line.ID, fmt.Sprintf("返信 %d", i), fmt.Sprintf("案 %d", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"reply", "plan"} {
		if n := f.countRows(t, `SELECT count(*) FROM proposal_versions WHERE thread_id = ? AND kind = ?`, line.ID, kind); n != 20 {
			t.Errorf("%s: %d versions kept, want 20", kind, n)
		}
		if n := f.countRows(t, `SELECT min(version) FROM proposal_versions WHERE thread_id = ? AND kind = ?`, line.ID, kind); n != 5 {
			t.Errorf("%s: oldest kept = %d, want 5", kind, n)
		}
	}
	got := f.thread(t, line.ID)
	if got.ReplyDraft.Version != 25 || got.Plan.Version != 25 {
		t.Errorf("versions = %d, %d", got.ReplyDraft.Version, got.Plan.Version)
	}
}

// The user decides only on the version read, whatever the number: nonsense versions are
// refused, and the plan is untouched.
func TestPlanAttackSeenVersions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
		t.Fatal(err)
	}
	before := f.countRows(t, `SELECT count(*) FROM agent_messages`)
	for _, seen := range []int{0, -1, 2, 1 << 30} {
		if _, err := acceptPlanV(f.review, ctx, pubUser, "", id, seen); !errors.Is(err, review.ErrProposalMoved) {
			t.Errorf("accept seen=%d: %v", seen, err)
		}
		if _, err := f.review.EditPlan(ctx, pubUser, "", id, seen, "x"); !errors.Is(err, review.ErrProposalMoved) {
			t.Errorf("edit seen=%d: %v", seen, err)
		}
		if err := f.review.DiscardPlan(ctx, pubUser, id, seen); !errors.Is(err, review.ErrProposalMoved) {
			t.Errorf("discard seen=%d: %v", seen, err)
		}
	}
	if p := f.plan(t, id); p == nil || p.State != string(review.PlanWaiting) || p.Version != 1 {
		t.Errorf("plan = %+v", p)
	}
	if n := f.countRows(t, `SELECT count(*) FROM agent_messages`); n != before {
		t.Errorf("%d records written by refused acts", n-before)
	}
	// A thread without a plan.
	f2, id2 := localTalk(t)
	if _, err := acceptPlanV(f2.review, ctx, pubUser, "", id2, 1); !errors.Is(err, review.ErrNoPlan) {
		t.Errorf("accept without a plan: %v", err)
	}
	if err := f2.review.DiscardPlan(ctx, pubUser, id2, 1); !errors.Is(err, review.ErrNoPlan) {
		t.Errorf("discard without a plan: %v", err)
	}
	if _, err := acceptPlanV(f2.review, ctx, pubUser, "", "thr_nope", 1); err == nil {
		t.Error("accept on a thread that is not there")
	}
}

// Edit-and-accept keeps the version and records the agent's text before in the
// conversation; after it the agent cannot rewrite, and a thread of a second round trip
// (the user's reply plan) is not touched.
func TestPlanAttackEditRecord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	if err := f.putPlan(t, pubMCP, id, "agent の案"); err != nil {
		t.Fatal(err)
	}
	if err := f.putPlan(t, pubMCP, id, "agent の案 2"); err != nil {
		t.Fatal(err)
	}
	p, err := f.review.EditPlan(ctx, pubUser, "", id, 2, "人が直した")
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != 2 || p.Body != "人が直した" || p.State != review.PlanAccepted || p.WrittenBy != pubUser {
		t.Errorf("edited plan = %+v", p)
	}
	ms, err := f.query.Messages(ctx, pubMCP, f.change, "")
	if err != nil {
		t.Fatal(err)
	}
	var rec *string
	for _, m := range ms.Messages {
		if m.Kind == "edited" {
			if m.ProposalKind != "plan" || m.ProposalVersion != 2 || m.Thread != id {
				t.Errorf("record = %+v", m)
			}
			s := m.Body.String()
			rec = &s
		}
	}
	if rec == nil || *rec != "agent の案 2" {
		t.Errorf("the edited record carries %v, want the agent's text before", rec)
	}
	if err := f.putPlan(t, pubMCP, id, "agent の案 3"); !errors.Is(err, review.ErrAcceptedPlan) {
		t.Errorf("rewrite after the edit: %v", err)
	}
}

// Many agents rewriting while the user accepts: the plan ends in one consistent state. If
// the accept (of version 1) won, no rewrite got in; otherwise it was refused as moved.
func TestPlanAttackConcurrentAcceptAndRewrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for round := 0; round < 5; round++ {
		f, id := localTalk(t)
		if err := f.putPlan(t, pubMCP, id, "案 0"); err != nil {
			t.Fatal(err)
		}
		const writers = 6
		var wg sync.WaitGroup
		start := make(chan struct{})
		werrs := make([]error, writers)
		var aerr error
		for i := 0; i < writers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				werrs[i] = f.putPlan(t, actor.AgentMCP(fmt.Sprintf("a%d", i)), id, fmt.Sprintf("案 %d", i+1))
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, aerr = acceptPlanV(f.review, ctx, pubUser, "", id, 1)
		}()
		close(start)
		wg.Wait()
		p := f.plan(t, id)
		ok := 0
		for _, e := range werrs {
			switch {
			case e == nil:
				ok++
			case errors.Is(e, review.ErrAcceptedPlan):
			default:
				t.Fatalf("a rewrite failed oddly: %v", e)
			}
		}
		switch {
		case aerr == nil:
			// Accepted at version 1: it was before every rewrite that got in.
			if p.State != string(review.PlanAccepted) || p.Version != 1 || p.Body.String() != "案 0" || ok != 0 {
				t.Errorf("accept won but plan = %+v, %d rewrites went in", p, ok)
			}
		case errors.Is(aerr, review.ErrProposalMoved):
			if p.State != string(review.PlanWaiting) || p.Version != 1+ok {
				t.Errorf("accept lost: plan = %+v, %d rewrites went in", p, ok)
			}
		default:
			t.Fatalf("accept failed oddly: %v", aerr)
		}
		if n := f.countRows(t, `SELECT count(*) FROM proposal_versions WHERE kind = 'plan'`); n != p.Version-1 {
			t.Errorf("%d versions kept for a plan of v%d", n, p.Version)
		}
	}
}

// An agent reaches only the threads it may draft on: a GitHub thread not handed to it is
// not found to it, for a plan too, and with a reply nothing is written.
func TestPlanAttackUnreachableThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t) // not handed
	for _, by := range []actor.Actor{pubMCP, pubAgent} {
		if err := f.putPlan(t, by, line.ID, "案"); !errors.Is(err, ErrThreadNotFound) {
			t.Errorf("%s: plan on an unhanded thread: %v", by, err)
		}
		if _, err := f.review.DraftReplyFor(ctx, by, line.ID, "返信", "案", ""); !errors.Is(err, ErrThreadNotFound) {
			t.Errorf("%s: body and plan on an unhanded thread: %v", by, err)
		}
	}
	if n := f.countRows(t, `SELECT count(*) FROM thread_plans`) + f.countRows(t, `SELECT count(*) FROM gh_replies`); n != 0 {
		t.Errorf("%d rows written to an unreachable thread", n)
	}
	// A local thread with only the user's draft comment (never handed, nothing said) is
	// not reached either.
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err == nil {
		if err := f.putPlan(t, pubMCP, string(th.ID), "案"); err == nil {
			t.Errorf("a plan on a thread of the user's drafts alone")
		}
	}
	// An agent cannot decide on a plan, and the web user's writing is the user's.
	f2, id2 := localTalk(t)
	if err := f2.putPlan(t, pubMCP, id2, "案"); err != nil {
		t.Fatal(err)
	}
	if _, err := acceptPlanV(f2.review, ctx, actor.AgentMCP("x"), "", id2, 1); err == nil {
		t.Error("an agent accepted")
	}
	// A thread ref of another change's thread through the other change's plan: unknown refs.
	for _, ref := range []string{"", " ", "thr_", "../x", strings.Repeat("a", 5000)} {
		if err := f2.putPlan(t, pubMCP, ref, "案"); err == nil {
			t.Errorf("plan on thread %q", ref[:min(len(ref), 10)])
		}
	}
}

// Deleting the last draft comment of a local thread that has a plan (the user wrote it
// there; the user may write on any thread) takes the plan and its versions with it, with the
// foreign keys on.
func TestPlanAttackDeleteLastDraftWithPlan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	id := string(th.ID)
	if err := f.putPlan(t, pubUser, id, "人の案"); err != nil {
		t.Fatalf("the user's plan: %v", err)
	}
	// Keep a version of the plan, too (the user's own plan has none): put and rewrite as an
	// agent on a second thread is not possible here, so write a version row by hand.
	if _, err := f.sqlDB(t).Exec(`INSERT INTO proposal_versions (thread_id, kind, version, body, written_by, created_at)
  VALUES (?, 'plan', 1, 'old', 'agent:cli', '2026-01-01T00:00:00Z')`, id); err != nil {
		t.Fatal(err)
	}
	cm := f.thread(t, id).Comments[0].ID
	gone, err := f.review.DeleteDraft(ctx, pubUser, cm)
	if err != nil {
		t.Fatalf("deleting the last draft of a thread with a plan: %v", err)
	}
	if !gone {
		// The thread stays (a plan counts as a talk): then the plan stays with it.
		if n := f.countRows(t, `SELECT count(*) FROM thread_plans WHERE thread_id = ?`, id); n != 1 {
			t.Errorf("the thread stays but its plan went")
		}
		return
	}
	for _, q := range []string{`SELECT count(*) FROM threads WHERE id = ?`, `SELECT count(*) FROM thread_plans WHERE thread_id = ?`,
		`SELECT count(*) FROM proposal_versions WHERE thread_id = ?`} {
		if n := f.countRows(t, q, id); n != 0 {
			t.Errorf("%s = %d after the thread went", q, n)
		}
	}
}

// list_drafts counts what it hides: a reply draft and a plan on a thread the agent does not
// reach are two hidden, and neither is shown.
func TestPlanAttackDraftsHidden(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t) // not handed: the agent does not reach it
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, "私の返信"); err != nil {
		t.Fatal(err)
	}
	if err := f.putPlan(t, pubUser, line.ID, "私の案"); err != nil {
		t.Fatalf("the user's plan on any thread: %v", err)
	}
	ds, err := f.query.Drafts(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if len(ds.Drafts) != 0 || ds.Hidden != 2 {
		t.Errorf("agent's list = %+v hidden %d, want none shown and 2 hidden", ds.Drafts, ds.Hidden)
	}
	us, err := f.query.Drafts(ctx, pubUser, f.change)
	if err != nil || len(us.Drafts) != 2 || us.Hidden != 0 {
		t.Fatalf("user's list = %+v %v", us, err)
	}
	if us.Drafts[0].Kind == "plan" || us.Drafts[1].Kind != "plan" {
		t.Errorf("order = %s, %s: the reply goes before the plan", us.Drafts[0].Kind, us.Drafts[1].Kind)
	}
}

// The rows are not trusted: a plan whose version, state or request does not read, a reply
// draft whose version is no positive integer, and a record whose kind or version does not
// read, are all read as something safe, and the user can still decide on them.
func TestPlanAttackUntrustedRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("plan version not a number", func(t *testing.T) {
		t.Parallel()
		f, id := localTalk(t)
		if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
			t.Fatal(err)
		}
		// 'abc' passes version >= 1 (text sorts above numbers).
		if _, err := f.sqlDB(t).Exec(`UPDATE thread_plans SET version = 'abc'`); err != nil {
			t.Fatal(err)
		}
		if p := f.plan(t, id); p == nil || p.Version != 1 {
			t.Fatalf("plan = %+v", p)
		}
		if _, err := acceptPlanV(f.review, ctx, pubUser, "", id, 1); err != nil {
			t.Errorf("accept of a plan of a version that does not read: %v", err)
		}
	})
	t.Run("plan version huge", func(t *testing.T) {
		t.Parallel()
		f, id := localTalk(t)
		if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.sqlDB(t).Exec(`UPDATE thread_plans SET version = 9223372036854775807`); err != nil {
			t.Fatal(err)
		}
		if p := f.plan(t, id); p == nil || p.Version != 1 {
			t.Fatalf("plan = %+v", p)
		}
		// A rewrite must not overflow into a broken row.
		if err := f.putPlan(t, pubMCP, id, "案 2"); err != nil {
			t.Fatalf("rewrite: %v", err)
		}
		if p := f.plan(t, id); p == nil || p.Version < 1 {
			t.Fatalf("plan after = %+v", p)
		}
	})
	t.Run("plan row of another change", func(t *testing.T) {
		t.Parallel()
		f, id := localTalk(t)
		if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.sqlDB(t).Exec(`UPDATE thread_plans SET change_id = 'chg_01J0000000000000000000000Z'`); err != nil {
			t.Skipf("cannot plant it: %v", err)
		}
		// Whatever the rows say, accepting must not put a record into a change the thread
		// is not of.
		_, _ = acceptPlanV(f.review, ctx, pubUser, "", id, 1)
		if n := f.countRows(t, `SELECT count(*) FROM agent_messages WHERE change_id <> ?`, f.change); n != 0 {
			t.Errorf("%d records written into another change", n)
		}
	})
	t.Run("reply version", func(t *testing.T) {
		t.Parallel()
		for _, v := range []string{"0", "-3", "'x'", "NULL"} {
			f := publishedReviewed(t, false)
			line := f.lineThread(t)
			if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
				t.Fatal(err)
			}
			if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "案"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.sqlDB(t).Exec(`UPDATE gh_replies SET version = ` + v); err != nil {
				continue // NOT NULL refuses NULL
			}
			if d := f.thread(t, line.ID).ReplyDraft; d == nil || d.Version != 1 {
				t.Errorf("version %s read as %+v", v, d)
			}
			ds, err := f.query.Drafts(ctx, pubMCP, f.change)
			if err != nil || len(ds.Drafts) != 1 || ds.Drafts[0].Version != 1 {
				t.Errorf("version %s listed as %+v %v", v, ds.Drafts, err)
			}
			if _, err := f.review.AcceptSeen(ctx, pubUser, line.ID, "案", 1); err != nil {
				t.Errorf("version %s: accept as read: %v", v, err)
			}
		}
	})
	t.Run("record kind and version", func(t *testing.T) {
		t.Parallel()
		f, id := localTalk(t)
		if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
			t.Fatal(err)
		}
		if _, err := acceptPlanV(f.review, ctx, pubUser, "", id, 1); err != nil {
			t.Fatal(err)
		}
		db := f.sqlDB(t)
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = ON`); err != nil {
			t.Fatal(err)
		}
		for _, set := range []string{`proposal_kind = 'bogus', proposal_version = -4`, `proposal_kind = 'plan', proposal_version = 'x'`,
			`proposal_kind = NULL, proposal_version = 7`} {
			if _, err := conn.ExecContext(ctx, `UPDATE agent_messages SET `+set); err != nil {
				t.Fatal(err)
			}
			ms, err := f.query.Messages(ctx, pubMCP, f.change, "")
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range ms.Messages {
				if m.ProposalKind != "" && m.ProposalKind != "plan" && m.ProposalKind != "reply" {
					t.Errorf("%s: kind %q", set, m.ProposalKind)
				}
				if m.ProposalVersion < 0 || (m.ProposalKind == "" && m.ProposalVersion != 0) {
					t.Errorf("%s: record = %+v", set, m)
				}
			}
		}
	})
	t.Run("plan state not known", func(t *testing.T) {
		t.Parallel()
		f, id := localTalk(t)
		if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
			t.Fatal(err)
		}
		conn, err := f.sqlDB(t).Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = ON`); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.ExecContext(ctx, `UPDATE thread_plans SET state = 'rejected'`); err != nil {
			t.Fatal(err)
		}
		if p := f.plan(t, id); p != nil {
			t.Errorf("a plan of an unknown state is shown: %+v", p)
		}
		if got := f.talkState(t, id); got == string(review.TalkPlanWaiting) {
			t.Errorf("talk state = %s with a plan of no known state", got)
		}
		if _, err := f.ListAfterBadPlan(ctx); err != nil {
			t.Errorf("listing drafts: %v", err)
		}
		// The agent may put its plan again: the row is there, so it is refused cleanly
		// or taken, but never panics.
		_ = f.putPlan(t, pubMCP, id, "案 2")
	})
}

// ListAfterBadPlan reads the drafts as the agent, to see that a bad plan row does not break
// the list.
func (f *sendFix) ListAfterBadPlan(ctx context.Context) (int, error) {
	ds, err := f.query.Drafts(ctx, pubMCP, f.change)
	return len(ds.Drafts), err
}

// The talk state follows the plan: waiting, then the agent's turn once accepted, and not
// "plan_waiting" after a discard.
func TestPlanAttackTalkState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	if err := f.putPlan(t, pubMCP, id, "案"); err != nil {
		t.Fatal(err)
	}
	if got := f.talkState(t, id); got != string(review.TalkPlanWaiting) {
		t.Fatalf("with a plan waiting: %s", got)
	}
	if err := f.review.DiscardPlan(ctx, pubUser, id, 1); err != nil {
		t.Fatal(err)
	}
	if got := f.talkState(t, id); got == string(review.TalkPlanWaiting) {
		t.Errorf("after a discard: %s", got)
	}
	if err := f.putPlan(t, pubMCP, id, "案 2"); err != nil {
		t.Fatal(err)
	}
	if got := f.talkState(t, id); got != string(review.TalkPlanWaiting) {
		t.Errorf("the plan again: %s", got)
	}
	if _, err := acceptPlanV(f.review, ctx, pubUser, "", id, 2); err != nil {
		t.Fatal(err)
	}
	if got := f.talkState(t, id); got != string(review.TalkAwaitingAgent) {
		t.Errorf("after accepting: %s", got)
	}
}
