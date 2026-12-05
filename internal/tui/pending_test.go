package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

func writeOps(ws []fakegithub.Write) string {
	var s []string
	for _, w := range ws {
		s = append(s, w.Op)
	}
	return strings.Join(s, ",")
}

// The send mode on the screen to send the replies (openspec/changes/review-others
// design-pending.md 1・4 章): p stacks the replies on the pending review for this approval,
// and the progress and the end say so.
func TestSendPendingOnScreen(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	draftedOnScreen(t, f, r)
	r.key("S")
	r.waitFor("返信を送る ─ octo/hello PR #1")
	r.waitFor("◉ すぐ送る")
	r.waitFor("y 承認して送る  p 送り方")
	r.key("p")
	r.waitFor("◉ 下書きのレビューに積む (pending)")
	r.waitFor("GitHub の下書きのレビュー: なし (作ります)")
	r.waitFor("返信は GitHub で Submit するまで相手に見えません")
	r.waitFor("y 承認して積む")
	r.key("y")
	r.waitFor("GitHub の下書きのレビューに積みました。Submit は GitHub で")
	ws := f.pulls.Writes()
	if got := writeOps(ws); got != "AddPendingReview,AddThreadReply" {
		t.Fatalf("writes = %s", got)
	}
	if pr := f.pulls.PendingOf(1); pr == nil || ws[1].Review != pr.ID {
		t.Fatalf("pending = %+v, reply to %q", pr, ws[1].Review)
	}
	r.waitFor("GitHub の下書きのレビューに積んだ (未提出)")
}

// The settings' "pending" opens the screen stacking; p sends at once; a pending review there
// is shown with its comments and commit.
func TestSendPendingFromSettings(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f := newPubFixture(t)
	f.tui.Publish.WithSendMode("pending")
	r := start(t, f.syncOptions())
	draftedOnScreen(t, f, r)
	f.pulls.SetPending(1, &fakegithub.Pending{ID: "PRR_b", Commit: "1a2b3c4d5e6f1a2b3c4d5e6f1a2b3c4d5e6f1a2b"})
	r.key("S")
	r.waitFor("◉ 下書きのレビューに積む (pending)")
	r.waitFor("あり (コメント 0 件、コミット 1a2b3c4 のもの) → 足します")
	r.key("p")
	r.waitFor("◉ すぐ送る")
	r.key("y")
	r.waitFor("返信を送りました")
	if got := writeOps(f.pulls.Writes()); got != "AddThreadReply" {
		t.Fatalf("writes = %s", got)
	}
	if ws := f.pulls.Writes(); ws[0].Review != "" {
		t.Errorf("sent at once went to %q", ws[0].Review)
	}
}
