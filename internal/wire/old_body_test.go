package wire

import (
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// A body drafted at an earlier head (openspec/changes/archive/2026-12-23-review-parity design.md 3.5): the
// TUI's screen, approval show (get_approval reads the same) and the browser's list the same
// things to send and warn the same.
func TestOldBodySameOnEveryScreen(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	conv := ""
	ths, err := w.s.Query.Threads(ctx, user, id, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.GitHub != nil && th.GitHub.Subject == "conversation" {
			conv = th.ID
		}
	}
	const text = "全体に良さそうです"
	if _, err := w.s.Review.DraftReply(ctx, agent, conv, text); err != nil {
		t.Fatal(err)
	}
	old := w.ref(t, "refs/yugao/pr/2/head")
	w.answer(t, w.commit(t, "c.go", "package c\n", "More"))
	if _, err := w.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	same := func(name string, body bool, warn string) {
		t.Helper()
		pv := w.prepareReview(t, id)
		if (pv.Body != nil) != body || !slices.Equal(strs(pv.Warnings), []string{warn}) {
			t.Errorf("%s: the TUI's: body %+v, warnings %q", name, pv.Body, pv.Warnings)
		}
		web, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, app.WebPicks{})
		if err != nil {
			t.Fatal(err)
		}
		for at, s := range map[string]readmodel.ApprovalScreen{
			"approval show": screenOf(t, showApproval(t, w.repo.Dir, id), readmodel.ScreenReview),
			"web":           web.Screen.ApprovalScreen,
		} {
			has := slices.ContainsFunc(s.Sends, func(x readmodel.ApprovalSend) bool { return x.Op == "review_body" })
			if has != body {
				t.Errorf("%s: %s: body = %v", name, at, has)
			}
			var got []string
			for _, x := range s.Warnings {
				got = append(got, x.String())
			}
			if !slices.Contains(got, warn) {
				t.Errorf("%s: %s: warnings = %q", name, at, got)
			}
		}
	}
	same("waiting", false, "前の head ("+old[:7]+") への agent の案は使っていません。レビュー全体のコメントは 5 agent で (a / x)")
	if _, err := w.s.Review.AcceptSeen(ctx, user, conv, text, 1); err != nil {
		t.Fatal(err)
	}
	same("taken", true, "レビュー全体のコメントは前の head ("+old[:7]+") のときの文です。今の版に合うか確かめてください")
}
