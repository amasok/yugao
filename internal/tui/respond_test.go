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
	if _, _, err := f.other.Review.RequestReview(context.Background(), agent, f.change, "返信を書きました"); err != nil {
		t.Fatal(err)
	}
	r.waitFor("◆ 返信の下書き")
	r.key("enter")
	r.waitFor("指摘 (GitHub)")
	r.key("a")
	r.waitFor("[✓ 送るに入れた]")
	r.key("q")
	r.waitFor("S 返信を送る")
}

func TestSendRepliesOnScreen(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	draftedOnScreen(t, f, r)
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "CHANGES_REQUESTED"}}
	})
	r.key("S")
	r.waitFor("返信を送る ─ octo/hello PR #1")
	r.waitFor("@me として送る")
	r.waitFor("push       なし")
	r.waitFor("生の文字で表示 (m で整形)")
	r.waitFor("[✓] a.go:3 (rev)")
	r.waitFor("◆ agent の下書き")
	r.waitFor("[//]: # (secret)")
	r.waitFor("⚠ GitHub では見えない部分・外の画像を含む (リンクの参照の定義 1、github.com でない画像・URL 1)")
	r.waitFor("[✓] rev (変更の依頼)")
	// space puts the reviewer out: only the reply is sent.
	r.key("j")
	r.key("space")
	r.waitFor("[ ] rev (変更の依頼)")
	r.key("y")
	r.waitFor("返信を送りました")
	r.waitFor("返信を送る")
	r.waitFor("返信 ✓")
	ws := f.pulls.Writes()
	if len(ws) != 1 || ws[0].Op != "AddThreadReply" || !strings.HasPrefix(ws[0].Body, "3 にしました\n\n[//]: # (secret)") {
		t.Fatalf("writes = %+v", ws)
	}
}

// The agent's turn: S says why it does not open.
func TestSendRepliesAgentTurn(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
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
