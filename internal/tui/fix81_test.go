package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// #81: on another person's pull request, a line comment the agent drafted (draft_reply
// with a place) is shown under its line in the diff and on the thread screen, marked as
// not sent, with the control characters of the agent's text dropped.

func TestTheirsAgentLineDraftOnDiffAndThread(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	id := theirsEmpty(t, f)
	body := "ここは nil を見ていません\x1b[2J\x07‮逆"
	if _, _, err := f.tui.Review.DraftReplyAt(context.Background(), agent, app.DraftAtInput{
		Change: id, Path: "a.go", Line: 3, Body: body}); err != nil {
		t.Fatal(err)
	}
	r := start(t, f.syncOptions())
	r.waitFor("Fix parser")
	r.key("j")
	r.key("enter")
	r.waitFor("PR #2  作った人 octocat")
	r.waitFor("t コメント")

	// The diff: the draft under line 3, marked as not sent, with who wrote it.
	r.key("d")
	r.waitFor("行のコメントの下書き (未送信)")
	r.waitFor("◆ " + string(agent))
	r.waitFor("ここは nil を見ていません")
	assertNoControls(t, r.raw())
	r.key("1") // the overview's tab
	r.waitFor("t コメント")

	// The thread list shows its first line; the thread screen shows the body.
	r.key("t")
	r.waitFor("ここは nil を見ていません")
	r.waitFor("スレッド (2)")
	r.key("enter") // the line thread: the conversation (on no line) is last
	r.waitFor("行のコメントの下書き (未送信)")
	r.waitFor("(S のレビューの確認の画面で、送るに入れて送ります)")
	r.waitFor("ここは nil を見ていません")
	assertNoControls(t, r.raw())
}

// A line draft gone with the pending review: its first line in the lists, marked as not
// reached (not as a draft); folded too.
func TestTheirsLostLineDraftMarkedNotReached(t *testing.T) {
	t.Parallel()
	lost := &readmodel.ReplyDraft{Body: "消えた本文\n2 行目", WrittenBy: "claude", AuthorKind: "agent",
		State: "posted", PendingGone: true}
	th := localDraftThread(lost)
	if got := firstLine(th); got != "消えた本文" {
		t.Errorf("firstLine = %q", got)
	}
	if threadMark(th) != "!" || stateWord(i18n.Ja, th) != "(届いていません)" {
		t.Errorf("mark %q, state %q", threadMark(th), stateWord(i18n.Ja, th))
	}
	if s := rowsText(threadRows(0, th, true, 100)); !strings.Contains(s, "届いていません") || strings.Contains(s, "未送信") {
		t.Errorf("folded row %q", s)
	}
}

// A GitHub thread's reply draft is not its first line: the lists' column is GitHub's
// comment, and the agent's text there would read as GitHub's.
func TestGitHubThreadFirstLineIsNotTheReplyDraft(t *testing.T) {
	t.Parallel()
	th := readmodel.Thread{ID: "thr_1", State: "open", Origin: string(review.OriginGitHub), ReplyDraft: agentDraft("エージェントの文")}
	if got := firstLine(th); got != "" {
		t.Errorf("firstLine = %q", got)
	}
}

func assertNoControls(t *testing.T, raw string) {
	t.Helper()
	for _, bad := range []string{"\x1b[2J", "\x07", "‮"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("the screen has %q of the agent's text", bad)
		}
	}
}
