package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// approval show's text and approval list's text name the screen link_pr and show the
// proposal on one line (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 3 章).
func TestApprovalTextShowsTheLinkScreen(t *testing.T) {
	at := time.Date(2026, 12, 15, 1, 2, 3, 0, time.UTC)
	a := readmodel.Approval{Status: readmodel.ApprovalOK,
		Change: &readmodel.ApprovalChange{Head: termsafe.TextOf("fix-cache"), Base: termsafe.TextOf("main")},
		Screens: []readmodel.ApprovalScreen{{Kind: readmodel.ScreenLink, TUIKey: "B", Opens: true, AsOf: &at,
			Repo: termsafe.TextOf("acme/api"), PRNumber: 42,
			Link: &readmodel.ApprovalLink{Title: termsafe.TextOf("Fix cache"), Head: termsafe.TextOf("fix-cache"),
				Base: termsafe.TextOf("main"), Author: termsafe.TextOf("octocat"), ProposedBy: "agent:mcp:claude-code"}}}}
	var b strings.Builder
	writeApproval(&b, i18n.Ja, a)
	out := b.String()
	for _, want := range []string{"B PR をつなぐ", "の案の値で", "PR #42 fix-cache → main Fix cache (octocat、案: agent:mcp:claude-code)"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "取り込んだ値で") {
		t.Errorf("the proposal's time is said as a sync's:\n%s", out)
	}
	if got := listScreenName(i18n.Ja, readmodel.ScreenLink); got != "PR をつなぐ" {
		t.Errorf("list name = %q", got)
	}
	if got := listScreenName(i18n.En, readmodel.ScreenLink); got != "connect PR" {
		t.Errorf("list name (en) = %q", got)
	}
}
