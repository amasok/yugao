package tui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The review screen is one view with its tabs: 1 to 5 and gt/gT change the tab without
// growing the stack, a grey tab is not gone to, and the history records each tab (H back, L
// forward) (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 1 章, tasks.md 3.1・3.6).
func TestTabsSwitchAndHistory(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter")
	tabs, ok := m.top().(*tabsView)
	if !ok || tabs.cur != tabOverview || len(m.stack) != 2 {
		t.Fatalf("enter: top %T, %d views", m.top(), len(m.stack))
	}
	typ(m, "3")
	if tabs.cur != tabDiff || !onTop[*diffView](m) || len(m.stack) != 2 {
		t.Fatalf("3: tab %d top %v, %d views", tabs.cur, onTop[*diffView](m), len(m.stack))
	}
	// 5 is the agent tab (stage 9): the conversation.
	typ(m, "5")
	if tabs.cur != tabAgent || !onTop[*agentTab](m) || !strings.Contains(m.render(), tConvTitle.In(m.lang)) {
		t.Errorf("5: tab %d", tabs.cur)
	}
	typ(m, "3")
	// 4 opens openspec even when grey (no change found: it says so), then 3 goes back.
	typ(m, "4")
	if tabs.cur != tabSpec || !strings.Contains(m.render(), tSpecNone.In(m.lang)) {
		t.Errorf("4: tab %d", tabs.cur)
	}
	typ(m, "3")
	typ(m, "g", "t") // the next tab with content: agent (the grey openspec passed over)
	if tabs.cur != tabAgent {
		t.Fatalf("gt: tab %d", tabs.cur)
	}
	typ(m, "g", "t") // round: the overview
	if tabs.cur != tabOverview || !onTop[*overviewView](m) {
		t.Fatalf("gt: tab %d", tabs.cur)
	}
	typ(m, "g", "T", "g", "T")
	if tabs.cur != tabDiff {
		t.Fatalf("gT: tab %d", tabs.cur)
	}
	// Each tab is a place (gt and gT pass over the grey openspec).
	kinds := []navKind{navList, navOverview, navDiff, navAgent, navDiff, navSpec, navDiff, navAgent, navOverview, navAgent, navDiff}
	if len(m.nav.places) != len(kinds) {
		t.Fatalf("places %d, want %d", len(m.nav.places), len(kinds))
	}
	for i, k := range kinds {
		if m.nav.places[i].kind != k {
			t.Errorf("place %d: %v, want %v", i, m.nav.places[i].kind, k)
		}
	}
	typ(m, "H")
	tabs, ok = m.top().(*tabsView)
	if !ok || tabs.cur != tabAgent || len(m.stack) != 2 {
		t.Fatalf("H: top %T, %d views", m.top(), len(m.stack))
	}
	typ(m, "L")
	tabs, ok = m.top().(*tabsView)
	if !ok || tabs.cur != tabDiff || len(m.stack) != 2 {
		t.Fatalf("L: top %T, %d views", m.top(), len(m.stack))
	}
	// esc on the diff's tab leaves the review screen (design.md 3.1).
	typ(m, "esc")
	if !onTop[*listView](m) || m.changeID != "" {
		t.Errorf("esc: top %T change %q", m.top(), m.changeID)
	}
}

// d on the overview's tab is the diff's tab; the preview opened on it goes back to it.
func TestTabsDiffKeyAndPreviewOnTop(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "d")
	tabs := m.top().(*tabsView)
	if tabs.cur != tabDiff || len(m.stack) != 2 {
		t.Fatalf("d: tab %d, %d views", tabs.cur, len(m.stack))
	}
	if p, ok := m.here(); !ok || p.kind != navDiff {
		t.Errorf("here: %v %v", p.kind, ok)
	}
	// t is the comments' tab now (tasks.md 4.4): the stack does not grow.
	typ(m, "1", "t")
	if !onTop[*commentsTab](m) || len(m.stack) != 2 {
		t.Fatalf("t: top %T, %d views", m.top(), len(m.stack))
	}
	typ(m, "1")
	if !onTop[*overviewView](m) {
		t.Errorf("1 on the comments: top %T", m.top())
	}
}

// The headings' numbers: the comments' are the threads, the diff's its files; the tab on
// show is reversed, the grey ones dim; under a width of 100 the short headings.
func TestTabsHeadingNumbers(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile(), {Path: "b.go", Status: "added"}},
		lineThread("th_A", "RIGHT", 3, 3, false, readmodel.Comment{ID: "cm_1", AuthorKind: "agent", Author: "agent:mcp:x", Body: "a"}),
		lineThread("th_B", "RIGHT", 4, 4, false, readmodel.Comment{ID: "cm_2", AuthorKind: "agent", Author: "agent:mcp:x", Body: "b"}),
		readmodel.Thread{ID: "th_C", State: "open", Comments: []readmodel.Comment{{ID: "cm_3", AuthorKind: "user", Author: "user:tui", Body: "c"}}})
	tabs := m.newTabs(tabOverview)
	wide := tabs.bar(m, 120)
	plain := ansi.Strip(wide[0])
	for _, want := range []string{"1 概要", "2 コメント 3", "3 差分 2", "4 openspec", "5 agent", "1-5・gt/gT"} {
		if !strings.Contains(plain, want) {
			t.Errorf("wide heading lacks %q: %q", want, plain)
		}
	}
	if !strings.Contains(wide[0], th().pillOn.Render(" 1 概要 ")) || !strings.Contains(wide[0], th().pillOff.Render(" 4 openspec ")) {
		t.Errorf("the styles of the tabs: %q", wide[0])
	}
	narrow := ansi.Strip(tabs.bar(m, 80)[0])
	for _, want := range []string{"1概要", "2コメ3", "3差分2", "4spec", "5agent"} {
		if !strings.Contains(narrow, want) {
			t.Errorf("narrow heading lacks %q: %q", want, narrow)
		}
	}
	if strings.Contains(narrow, "│") || ansi.StringWidth(narrow) > 79 {
		t.Errorf("narrow heading %q", narrow)
	}
}

// A width under 100: the overview's right comes under its left, the file tree is hidden
// until t; from 100 the columns are side by side and the tree is always there.
func TestTabsNarrowWidth(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile(), {Path: "dir/b.go", Status: "added"}})
	m.ov.Title, m.ov.Body = "題です", "説明の本文"
	// The overview: the description's column and the rest.
	m.width = 80
	o := m.oview
	narrow := ansi.Strip(strings.Join(m.overviewLines(o, 80), "\n"))
	if !strings.Contains(narrow, "説明の本文") || strings.Contains(narrow, "│") {
		t.Errorf("narrow overview:\n%s", narrow)
	}
	if i, j := strings.Index(narrow, "説明の本文"), strings.Index(narrow, "ファイル (2) → 3"); i < 0 || j < i {
		t.Errorf("the right is not under the left:\n%s", narrow)
	}
	wide := ansi.Strip(strings.Join(m.overviewLines(o, 120), "\n"))
	if !strings.Contains(wide, "│") {
		t.Errorf("wide overview has no columns:\n%s", wide)
	}
	for _, l := range strings.Split(wide, "\n") {
		if ansi.StringWidth(l) > 120 {
			t.Errorf("a line past the width: %q", l)
		}
	}
	// The diff: no tree at 80 until t, t again hides it.
	m.width = 80
	if s := screenOf(m); strings.Contains(s, "ファイル (2)") {
		t.Fatalf("the tree at 80 before t:\n%s", s)
	}
	press(m, "t")
	s := screenOf(m)
	if !strings.Contains(s, "ファイル (2)") || !strings.Contains(s, "dir/") {
		t.Fatalf("t did not show the tree:\n%s", s)
	}
	for _, l := range strings.Split(s, "\n") {
		if ansi.StringWidth(l) > 80 {
			t.Errorf("a line past the width: %q", l)
		}
	}
	press(m, "t")
	if s := screenOf(m); strings.Contains(s, "ファイル (2)") {
		t.Fatalf("t twice left the tree:\n%s", s)
	}
	m.width = 120
	if s := screenOf(m); !strings.Contains(s, "ファイル (2)") {
		t.Fatalf("no tree at 120:\n%s", s)
	}
	press(m, "t")
	if m.status != tTreeWide.In(m.lang) {
		t.Errorf("t at 120: %q", m.status)
	}
}

// The overview's description is the PR's as the last sync copied it; before the first sync
// of a published change it says it is not read; before the PR it is the change's own.
func TestOverviewDescriptionFromThePR(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.ov.Title, m.ov.Body = "手元の題", "手元の説明"
	lines := func() string { return ansi.Strip(strings.Join(m.overviewLines(m.oview, 120), "\n")) }
	if s := lines(); !strings.Contains(s, "手元の題") || !strings.Contains(s, "手元の説明") || !strings.Contains(s, "説明 (下書き ・ PR を出すときの本文)") {
		t.Errorf("before the PR:\n%s", s)
	}
	m.ov.State = "published"
	if s := lines(); !strings.Contains(s, "まだ読んでいません") || strings.Contains(s, "手元の説明") {
		t.Errorf("not synced yet:\n%s", s)
	}
	m.ov.PR = &readmodel.PRState{Title: "PR の題", Body: "PR の本文"}
	if s := lines(); !strings.Contains(s, "PR の題") || !strings.Contains(s, "PR の本文") || strings.Contains(s, "手元の説明") || !strings.Contains(s, "PR の説明") {
		t.Errorf("synced:\n%s", s)
	}
}

// The raw Markdown's marks are grey, and the only escapes in its lines are yugao's SGR: an
// escape of the comment's own (ESC, OSC 8, a cursor move) does not reach the screen.
func TestRawStyleHasNoEscapeOfTheText(t *testing.T) {
	t.Parallel()
	evil := "# 見出し\n> 引用 \x1b[31m赤\x1b[0m\n- \x1b]8;;https://evil.example/\x07リンク\x1b]8;;\x07\n`code` | 表 |\x1b[2J\u009b31m"
	sgr := regexp.MustCompile("\x1b\\[[0-9;]*m")
	check := func(what string, lines []string) {
		t.Helper()
		s := strings.Join(lines, "\n")
		if rest := sgr.ReplaceAllString(s, ""); strings.ContainsAny(rest, "\x1b\u009b\x07") {
			t.Errorf("%s: an escape of the text's own: %q", what, rest)
		}
		// The text's own SGR (red) is not left either: yugao's grey is the only color.
		if strings.Contains(s, "\x1b[31m") {
			t.Errorf("%s: the text's own color is left: %q", what, s)
		}
		if !strings.Contains(s, stDim.Render("#")) || !strings.Contains(s, stDim.Render(">")) || !strings.Contains(s, stDim.Render("`")) {
			t.Errorf("%s: the marks are not grey: %q", what, s)
		}
		if plain := ansi.Strip(s); !strings.Contains(plain, "見出し") || !strings.Contains(plain, "リンク") {
			t.Errorf("%s: the words are gone: %q", what, plain)
		}
	}
	check("rawStyle", rawStyle(termsafe.TextOf(evil), "  ", 60))
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	// A comment's body as the store gives it back, and a string of the TUI's own.
	check("mdLines Text", mdLines(m, termsafe.TextOf(evil), "  ", 60, true))
	check("mdLines string", mdLines(m, evil, "  ", 60, true))
	// On the thread screen with m (the raw text of a comment with ESC).
	th := readmodel.Thread{ID: "th_e", State: "open", Comments: []readmodel.Comment{{ID: "cm_e", AuthorKind: "agent", Author: "agent:mcp:x", Body: termsafe.TextOf(evil)}}}
	m.ov.Threads = []readmodel.Thread{th}
	m.pushView(&threadView{thread: "th_e"})
	press(m, "m")
	if !m.raw {
		t.Fatal("m did not switch to raw")
	}
	out := m.render()
	if rest := sgr.ReplaceAllString(out, ""); strings.ContainsAny(rest, "\x1b\u009b\x07") {
		t.Errorf("the thread screen: an escape of the text's own: %q", rest)
	}
}

// The lines of the comments in the diff: a draft ┃ and 未送信, a sent one │, the agent's
// draft ◆; the thread's first row names who started it and its marks.
func TestDiffCommentShapesAndHead(t *testing.T) {
	t.Parallel()
	sent := lineThread("th_SENT", "RIGHT", 3, 3, false, readmodel.Comment{ID: "cm_1", AuthorKind: "agent", Author: "agent:mcp:x", Body: "送った"})
	sent.Role, sent.Status = "agent", []string{"new", "unreplied"}
	draft := lineThread("th_DRFT", "RIGHT", 4, 4, false, readmodel.Comment{ID: "cm_2", AuthorKind: "user", Author: "user:tui", Draft: true, Body: "まだ"})
	draft.Role = "you"
	prop := lineThread("th_PROP", "RIGHT", 5, 5, false)
	prop.ReplyDraft = &readmodel.ReplyDraft{ID: "rd_1", Body: "案です", WrittenBy: "agent:mcp:x", AuthorKind: "agent", State: "draft", Proposal: "waiting"}
	// The agent's draft the user accepted is a draft like the user's, no longer a proposal.
	took := lineThread("th_TOOK", "RIGHT", 1, 1, false)
	took.ReplyDraft = &readmodel.ReplyDraft{ID: "rd_2", Body: "受けた案", WrittenBy: "agent:mcp:x", AuthorKind: "agent", State: "draft", Proposal: "accepted", Picked: true}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, sent, draft, prop, took)
	m.width = 120
	rowsOf := func(id string) []row {
		var out []row
		for _, r := range m.dview.rows {
			if r.inThread() && r.thread == id {
				out = append(out, r)
			}
		}
		return out
	}
	m.dview.build(m)
	for _, c := range []struct {
		id    string
		shape lineShape
		bar   string
		words []string
	}{
		// The heading (review-layout design-diff.md 2.1): id, line, who started it, marks and
		// state, count; the frames under it from the author column.
		{"th_SENT", shapeSent, "", []string{"th_SENT ・ 3 行目 ・ agent ・ ●! 未対応 ・ 1 件", "agent:mcp:x", "送った"}},
		{"th_DRFT", shapeDraft, "", []string{"✎ あなた (下書き)", "まだ"}},
		{"th_PROP", shapeProposal, "┏", []string{"未送信", "案です"}},
		{"th_TOOK", shapeDraft, "╭", []string{"受けた案"}},
	} {
		rows := rowsOf(c.id)
		if len(rows) == 0 {
			t.Fatalf("%s: no rows", c.id)
		}
		all := ""
		for _, r := range rows {
			if r.kind == rowThread && r.shape != c.shape {
				t.Errorf("%s: row %q shape %d", c.id, r.text, r.shape)
			}
			all += ansi.Strip(r.text) + "\n"
		}
		for _, w := range append(c.words, c.bar) {
			if !strings.Contains(all, w) {
				t.Errorf("%s lacks %q:\n%s", c.id, w, all)
			}
		}
	}
	// Only a proposal waiting has a heavy frame.
	for _, id := range []string{"th_SENT", "th_DRFT", "th_TOOK"} {
		for _, r := range rowsOf(id) {
			if strings.Contains(ansi.Strip(r.text), "┏") {
				t.Errorf("%s has a heavy frame: %q", id, r.text)
			}
		}
	}
	// The tree marks the file's threads: a draft, a proposal.
	if tree := ansi.Strip(strings.Join(m.treeLines(30, 10), "\n")); !strings.Contains(tree, "✎2") || !strings.Contains(tree, "◆1") {
		t.Errorf("tree:\n%s", tree)
	}
}

// The tabs hand on what the screen asks of the tab's view: the input's lines under it
// (the diff's rows, none on the overview), and the Markdown drawn only on the overview's tab.
func TestTabsInterfaces(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	tabs := m.newTabs(tabOverview)
	if tabs.under(m, 100, 10) != nil || !tabs.showsMD(m) {
		t.Errorf("overview's tab: under %v md %v", tabs.under(m, 100, 10), tabs.showsMD(m))
	}
	tabs.cur = tabDiff
	if len(tabs.under(m, 100, 10)) == 0 || tabs.showsMD(m) {
		t.Errorf("diff's tab: under %d md %v", len(tabs.under(m, 100, 10)), tabs.showsMD(m))
	}
	m.stack = []view{m.stack[0], tabs}
	if !m.atOverview() {
		t.Error("atOverview on the diff's tab")
	}
	m.dview.anchor = 0
	if m.atOverview() {
		t.Error("atOverview with a range begun")
	}
}
