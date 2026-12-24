package webui

import (
	"strings"
	"testing"
)

// A draft an agent suggests withdrawing (#318) is marked where it is picked and in what is
// sent, in both languages.
func TestSuggestedMark(t *testing.T) {
	t.Parallel()
	js, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(js)
	for want, n := range map[string]int{"if (sd.withdraw_suggested)": 2, `withdraw_suggested: "取り下げの提案あり"`: 1,
		`withdraw_suggested: "withdrawal suggested"`: 1} {
		if got := strings.Count(src, want); got != n {
			t.Errorf("%d of %s, want %d", got, want, n)
		}
	}
}

// The page shows what a screen signs (design.md 6.2: no content unseen is signed): each
// operation's name and writer, whether it is sent and resolves, where it pushes, and the
// merge's state (design-web.md 1.1). It reads these keys of the screen's JSON.
func TestPageShowsWhatIsSigned(t *testing.T) {
	t.Parallel()
	js, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(js)
	for _, key := range []string{"sd.label", "sd.label_external", "sd.author", "sd.author_kind", "sd.external", "sd.selected",
		"sd.can_send", "sd.why", "sd.resolve", "sd.text.hidden", "sd.draft", "sd.reviewers", "sd.event", "sd.method",
		"p.push_url", "p.commits", "p.push_runs", "g.merge_state", "g.mergeable", "g.checks_state", "g.unshown", "s.warnings",
		// A rewrite (edit_pr, openspec/changes/archive/2026-12-15-pr-edit design-ui.md 2 章).
		"sd.edit", "e.set_title", "e.set_body", "before.title", "after.title", "g.body_diff", "after.body", "after.body_external",
		"before.title_external", "e.inherited_markers", "g.pr_node_id", "g.read_at", `edit_pr: "題と本文の書き換え"`, "TUI の E で行います"} {
		if !strings.Contains(src, key) {
			t.Errorf("the page does not show %s", key)
		}
	}
	// The name of an operation is drawn as a value: dl draws nothing for an empty one.
	if strings.Contains(src, `dl(d, sd.label + who, ""`) {
		t.Error("the operation's name is drawn with an empty value")
	}
	// A cancelled Touch ID or confirmation tells the server, so that pressing again at once
	// is not refused (issue #83).
	if strings.Count(src, "giveUp(") < 4 || !strings.Contains(src, `"/api/approve/cancel"`) {
		t.Error("the page does not tell the server of a cancel")
	}
	// A section whose status was found when it was opened (held, the 20 full, no name yet)
	// can be pressed again from the page and from /c/… (openspec/changes/archive/2026-12-15-web-anywhere
	// design.md 2.1): the server checks everything again.
	for _, want := range []string{`const retryable = new Set(["held", "limit", "no_meta", "unreadable"])`,
		`sec.status !== "ok" && retryable.has(sec.status)`, `sec.status !== "ok" && !retryable.has(sec.status)`} {
		if !strings.Contains(src, want) {
			t.Errorf("a section opened in vain cannot be opened again: no %s", want)
		}
	}
	if strings.Contains(src, "innerHTML") || strings.Contains(src, "eval(") || strings.Contains(src, "new Function") {
		t.Error("the page draws or runs text it reads")
	}
}
