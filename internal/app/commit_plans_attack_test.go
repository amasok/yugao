package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// A plan thrown away takes its mark with it; the next version marks only the commits linked
// after it was accepted.
func TestCommitPlansOfTheNextVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	id := f.planThread(t, "直して", true)
	f.git.commit("feat/x", "v1fix", id)
	f.refreshed(t)
	th, err := f.query.Thread(ctx, pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.review.DiscardAcceptedPlan(ctx, pubUser, id, th.Plan.Version); err != nil {
		t.Fatal(err)
	}
	f.clock.add(time.Second)
	if _, err := f.review.DraftReplyFor(ctx, pubAgent, id, "", "別の直し方", ""); err != nil {
		t.Fatal(err)
	}
	// Waiting: no mark at all.
	if got, _ := f.shownPlans(t); got != "two in English= v1fix=" {
		t.Errorf("v2 waiting: %q", got)
	}
	f.acceptPlan(t, id)
	f.clock.add(time.Second)
	f.git.commit("feat/x", "v2fix", id)
	want := fmt.Sprintf("two in English= v1fix= v2fix=%s:v2", id)
	if got, _ := f.shownPlans(t); got != want {
		t.Errorf("approval show = %q, want %q", got, want)
	}
	if got := plansOf(f.prepare(t).Commits); got != want {
		t.Errorf("prepare = %q, want %q", got, want)
	}
}

// The history rewritten and not read yet: approval show, which writes nothing, gives what the
// TUI gives after writing.
func TestCommitPlansRewrittenNotReadYet(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	id := f.planThread(t, "直して", true)
	base := f.prepare(t).HeadOID
	old := f.git.commit("feat/x", "old", id)
	f.refreshed(t)
	f.git.setBranch("feat/x", base)
	f.git.commit("feat/x", "squashed", id)
	want := "two in English= squashed=" + id + ":v1"
	for _, step := range []string{"rewritten", "read"} {
		if got, _ := f.shownPlans(t); got != want {
			t.Errorf("%s: approval show = %q, want %q", step, got, want)
		}
		if got := plansOf(f.prepare(t).Commits); got != want {
			t.Errorf("%s: prepare = %q, want %q", step, got, want)
		}
	}
	// The old commit is back: its link is found again, with its mark.
	f.git.setBranch("feat/x", old)
	want = "two in English= old=" + id + ":v1"
	if got, _ := f.shownPlans(t); got != want {
		t.Errorf("back: approval show = %q, want %q", got, want)
	}
	if got := plansOf(f.prepare(t).Commits); got != want {
		t.Errorf("back: prepare = %q, want %q", got, want)
	}
}

// A plan the user wrote on a thread not handed over is the user's screen's only: the id of
// that thread is in nothing an agent reads.
func TestCommitPlansOfAThreadNotHandedOver(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "自分のメモ", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	id := string(th.ID)
	if _, err := f.review.DraftReplyFor(ctx, pubUser, id, "", "自分で直す", ""); err != nil {
		t.Fatalf("the user's plan: %v", err)
	}
	f.clock.add(time.Second)
	f.git.commit("feat/x", "mine", id)
	if got := plansOf(f.prepare(t).Commits); !strings.Contains(got, "mine="+id+":v1") {
		t.Fatalf("the user's screen: %q", got)
	}
	got, js := f.shownPlans(t)
	if strings.Contains(got, id) || strings.Contains(js, id) || strings.Contains(js, `"plans"`) {
		t.Errorf("an agent reads the thread's id: %q %s", got, js)
	}
}
