package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The second review of another person's pull request at 120 columns (openspec/changes/archive/
// 2026-12-23-review-parity design.md 3.5): the agent's body of the earlier head is not listed, its
// warning is one line of its own, and the overview says what was sent. -v logs the screens.
func TestSecondReviewScreens(t *testing.T) {
	t.Parallel()
	reply := func(id, label, body string, resolve bool) readmodel.RespondItem {
		return readmodel.RespondItem{ThreadID: id, NodeID: "N" + id, Kind: "reply_thread", Label: termsafe.Text(label), ReplyID: "rp_" + id,
			WrittenBy: "user:tui", AuthorKind: "user", Body: termsafe.Text(body), CanSend: true, Selected: true, CanResolve: true, Mine: true, Resolve: resolve}
	}
	m := theirsModel(120, 34, "list Foo で foo も出るようにします。", sentThreads()...)
	const warn = "前の head (67e61e0) への agent の案は使っていません。レビュー全体のコメントは 5 agent で (a / x)"
	pv := readmodel.ReviewPreview{ChangeID: "chg_a", Repo: "acme/tasknote", Number: 42, Title: "絞り込みで大文字と小文字を区別しない", Author: "octocat",
		HeadOID: strings.Repeat("a", 40), SendMode: readmodel.SendSubmit, Event: readmodel.ReviewApprove,
		Replies: []readmodel.RespondItem{reply("th_A", "filter.go:9 (you)", "確認しました。ありがとうございます。", true),
			reply("th_B", "main.go:6 (you)", "直っています。", true), reply("th_C", "filter.go:9 (you)", "この版で大丈夫です。", false)},
		Warnings: []termsafe.Text{warn}, OldBody: readmodel.OldBodyUnused,
		Proposal: &readmodel.ReviewProposalView{Event: readmodel.ReviewRequestChanges, By: "agent:cli"}}
	m.stack = append(m.stack, reviewSend(pv))
	send := ansi.Strip(m.renderView(reviewSendOf(m)))
	t.Logf("\n%s", send)
	for _, s := range []string{"(3/3)", "⚠ " + warn, "承認 (Approve)", "filter.go:9 (you)"} {
		if !strings.Contains(send, s) {
			t.Errorf("no %q", s)
		}
	}
	for _, s := range []string{"[✓] レビュー全体のコメント", "[ ] レビュー全体のコメント", "前の head への agent の案があります"} {
		if strings.Contains(send, s) {
			t.Errorf("%q is shown", s)
		}
	}

	m.stack = m.stack[:2]
	m.ov.Outbox = []readmodel.PublishOp{{Kind: "submit_review", State: "done", Approval: "review_pr", Event: "REQUEST_CHANGES", HasBody: true, Lines: 3}}
	m.ov.OutboxFingerprint = strings.Repeat("3f9a1c0b77de", 6)
	ov := ansi.Strip(m.renderView(m.stack[1]))
	t.Logf("\n%s", ov)
	if !strings.Contains(ov, "行のコメント 3) ✓") {
		t.Error("the mark is apart from the counts")
	}
}
