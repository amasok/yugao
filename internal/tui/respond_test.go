package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The screen to send the replies (openspec/changes/archive/2026-12-04-review-response design.md 5.4): S opens
// it from the overview of a published change, it shows the raw body with the hidden parts
// marked, space puts a row out, and y sends what is left, the progress in the overview.

// draftedOnScreen is reviewedOnScreen with the agent's reply drafted (with a hidden part
// and an outside image) and asked back, and the user's picking it.
func draftedOnScreen(t *testing.T, f *pubFixture, r *run) {
	t.Helper()
	reviewedOnScreen(t, f, r)
	r.key("s")
	r.waitFor("GitHub の指摘 1 件を渡します")
	r.key("y")
	r.waitFor("T 取り戻す")
	ths, err := f.other.Query.Threads(context.Background(), agent, "feat/x", app.ThreadFilter{State: "all", Origin: "github"})
	if err != nil || len(ths) != 1 {
		t.Fatalf("agent's threads = %+v, %v", ths, err)
	}
	body := "3 にしました\n\n[//]: # (secret)\n![x](https://evil.example/p.png)"
	if _, err := f.other.Review.DraftReply(context.Background(), agent, ths[0].ID, body); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.other.Review.RequestReview(context.Background(), agent, "", f.change, "返信を書きました"); err != nil {
		t.Fatal(err)
	}
	r.waitFor("◆ 返信の下書き")
	r.key("enter")
	r.waitFor("指摘 (GitHub)")
	r.key("a")
	r.waitFor("[✓] 送る")
	r.key("q")
	r.waitFor("S 送るもの")
}

func TestSendRepliesOnScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	draftedOnScreen(t, f, r)
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "CHANGES_REQUESTED"}}
	})
	r.key("S")
	r.waitFor("送るもの ─ octo/hello #1")
	r.waitFor("@me として送る")
	r.waitFor("[✓] 返信      a.go:3 (rev)")
	r.waitFor("◆ agent:mcp:claude-code が書いた")
	r.waitFor("送る文 (原文)")
	r.waitFor("[//]: # (secret)")
	r.waitFor("⚠ GitHub では見えない部分・外の画像を含む")
	r.waitFor("[✓] 依頼      @rev (前にレビューした人)")
	// space puts the reviewer out: only the reply is sent.
	r.key("j")
	r.key("space")
	r.waitFor("[ ] 依頼      @rev")
	r.waitFor("y 1 件を承認して送る")
	r.yAgain()
	// Nothing is asked after it, and the list stays to say what became of it.
	r.waitFor("1 件を送りました")
	r.waitFor("送るもの ─ octo/hello #1")
	r.key("esc")
	r.waitFor("返信 ✓")
	ws := f.pulls.Writes()
	if len(ws) != 1 || ws[0].Op != "AddThreadReply" || !strings.HasPrefix(ws[0].Body, "3 にしました\n\n[//]: # (secret)") {
		t.Fatalf("writes = %+v", ws)
	}
}

// The agent's turn: S says why it does not open.
func TestSendRepliesAgentTurn(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	reviewedOnScreen(t, f, r)
	r.key("s")
	r.waitFor("GitHub の指摘 1 件を渡します")
	r.key("y")
	r.waitFor("T 取り戻す")
	r.key("S")
	r.waitFor("エージェントの番です")
	if len(f.pulls.Writes()) != 0 {
		t.Errorf("writes = %+v", f.pulls.Writes())
	}
}
