package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
)

// Attacks on the fixes linked after a plan was accepted (openspec/changes/archive/2026-12-22-review-layout
// design-thread.md 4.3).

func draftsJSON(t *testing.T, q *Query, f *refFix) string {
	t.Helper()
	ds, err := q.Drafts(context.Background(), pubAgent, string(f.c.ID))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(ds)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The first draft is shown whole because one draft is within the tool's limit (512 KiB):
// with the plan's fixes it must still be, or list_drafts fails altogether.
func TestAttackPlanFixesFirstDraftWithinToolLimit(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	id := string(f.th.ID)
	f.planOn(t, "案", true)
	// 200 links a thread at most; a subject is not bounded short of the commit's size.
	for i := range 200 {
		f.fix(fmt.Sprintf("fix %03d %s", i, strings.Repeat("x", 3000)), id)
	}
	f.refresh(t)
	if n := len(f.thread(t, id).Plan.Fixes); n != 200 {
		t.Fatalf("linked %d", n)
	}
	if n := len(draftsJSON(t, f.query, f)); n > 512<<10 {
		t.Errorf("list_drafts is %d bytes, past the tool's 512 KiB", n)
	}
}

// noSubjects is a git that does not read subjects.
type noSubjects struct{ *refGit }

func (noSubjects) Subjects(context.Context, []string) (map[string]string, error) {
	return nil, errors.New("git is gone")
}

// The drafts are listed, with the fixes and no subject, when git does not read them.
func TestAttackPlanFixesSubjectsUnread(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	id := string(f.th.ID)
	f.planOn(t, "案", true)
	oid := f.fix("fix: after", id)
	f.refresh(t)
	_, q := New(testStore{f.st}, noSubjects{f.git}, f.clock, fakeLinks{})
	ds, err := q.Drafts(context.Background(), pubAgent, string(f.c.ID))
	if err != nil || len(ds.Drafts) != 1 {
		t.Fatalf("drafts = %+v %v", ds, err)
	}
	if fx := ds.Drafts[0].Fixes; len(fx) != 1 || fx[0].OID != oid || fx[0].Subject != "" {
		t.Errorf("fixes = %+v", fx)
	}
}

// A subject with control and bidirectional characters does not reach the answers, and the
// answers' keys are plan.fixes and fixes; a waiting plan has neither.
func TestAttackPlanFixesJSON(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	id := string(f.th.ID)
	f.planOn(t, "案", false)
	if s := draftsJSON(t, f.query, f); strings.Contains(s, `"fixes"`) || strings.Contains(s, `"accepted_at"`) {
		t.Errorf("a waiting plan: %s", s)
	}
	if _, err := acceptPlanV(f.review, ctx, pubUser, "", id, 1); err != nil {
		t.Fatal(err)
	}
	if s := draftsJSON(t, f.query, f); strings.Contains(s, `"fixes"`) || !strings.Contains(s, `"accepted_at"`) {
		t.Errorf("accepted, nothing linked: %s", s)
	}
	f.fix("fix \x1b[31mred\x07 \u202egnp.exe \U000E0041", id)
	f.refresh(t)
	ths, err := f.query.Threads(ctx, actor.Actor("agent:mcp:claude"), string(f.c.ID), ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(ths)
	if err != nil {
		t.Fatal(err)
	}
	for what, s := range map[string]string{"list_drafts": draftsJSON(t, f.query, f), "list_threads": string(b)} {
		for _, bad := range []string{`\u001b`, `\u0007`, "\u202e", "\U000E0041"} {
			if strings.Contains(s, bad) {
				t.Errorf("%s has %q: %s", what, bad, s)
			}
		}
		if !strings.Contains(s, `"fixes":[{"oid":`) {
			t.Errorf("%s: no fixes: %s", what, s)
		}
	}
}

// A fix linked after the plan and then dropped from the branch stays the plan's, as lost.
func TestAttackPlanFixesLost(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	id := string(f.th.ID)
	base := f.git.oid("feat/x")
	f.planOn(t, "案", true)
	oid := f.fix("fix: after")
	f.refresh(t)
	// (an explicit link: a trailer's goes with its commit)
	if _, err := f.review.MarkAddressed(context.Background(), pubAgent, id, []string{oid}, ""); err != nil {
		t.Fatal(err)
	}
	f.git.setBranch("feat/x", base)
	f.fix("another")
	f.refresh(t)
	th := f.thread(t, id)
	if p := th.Plan; p == nil || len(p.Fixes) != 1 || p.Fixes[0].OID != oid || !p.Fixes[0].Lost {
		t.Fatalf("plan = %+v", th.Plan)
	}
	if o := th.OtherFixes(); len(o) != 0 {
		t.Errorf("others = %+v", o)
	}
}
