package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// #81: on another person's pull request, a line comment the agent drafted (draft_reply
// with a place) is shown under its line in the diff and on the thread screen, marked as
// not sent, with the control characters of the agent's text dropped.

func TestTheirsAgentLineDraftOnDiffAndThread(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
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
	r.waitFor("t スレッド一覧")

	// The diff: the draft under line 3, marked as not sent, with who wrote it.
	r.key("d")
	r.waitFor("行のコメントの下書き (未送信)")
	r.waitFor("◆ " + string(agent))
	r.waitFor("ここは nil を見ていません")
	assertNoControls(t, r.raw())
	r.key("q")
	r.waitFor("t スレッド一覧")

	// The thread list shows its first line; the thread screen shows the body.
	r.key("t")
	r.waitFor("ここは nil を見ていません")
	r.waitFor("スレッド (2)")
	r.key("j") // past the conversation thread
	r.key("enter")
	r.waitFor("行のコメントの下書き (未送信)")
	r.waitFor("(S のレビューの確認の画面で、送るに入れて送ります)")
	r.waitFor("ここは nil を見ていません")
	assertNoControls(t, r.raw())
}

func assertNoControls(t *testing.T, raw string) {
	t.Helper()
	for _, bad := range []string{"\x1b[2J", "\x07", "‮"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("the screen has %q of the agent's text", bad)
		}
	}
}
