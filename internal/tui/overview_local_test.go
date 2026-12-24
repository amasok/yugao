package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A change before its pull request in the review screen (openspec/changes/local-canvas
// design-review.md 1〜3 章).

var canvasNow = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

// localWord is a word said on thread th, ago before canvasNow.
func localWord(id, th, author string, ago time.Duration, body string) readmodel.Message {
	kind := "user"
	if strings.HasPrefix(author, "agent:") {
		kind = "agent"
	}
	return readmodel.Message{ID: id, Author: termsafe.TextOf(author), AuthorKind: kind, Kind: "say", Body: termsafe.TextOf(body),
		Thread: th, CreatedAt: canvasNow.Add(-ago)}
}

// canvasModel is the design's change: two plans waiting, a thread awaiting the agent, one
// open with an answer not read, two resolved, and a draft; one commit fixes the first.
func canvasModel(t *testing.T, w, h int) *Model {
	t.Helper()
	const mcp = "agent:mcp:claude-code"
	old := func(d time.Duration) time.Time { return canvasNow.Add(-d) }
	thread := func(id, state, path string, line int, body string) readmodel.Thread {
		c := fakeComment(id+"_c", me, body)
		c.Draft, c.At = false, old(2*time.Hour)
		c.CreatedAt = c.At.Format(time.RFC3339)
		th := fakeLineThread(id, path, "RIGHT", line, line, c)
		th.Talk, th.Stage, th.Role = &readmodel.ThreadTalk{State: state}, state, "you"
		if state == "resolved" {
			th.State = state
		}
		return th
	}
	plan := func(st string, v int, ago time.Duration, body string) *readmodel.Plan {
		p := planOf(st, v, body)
		p.WrittenBy, p.At = mcp, old(ago)
		if p.AcceptedAt != nil {
			at := old(ago / 2)
			p.AcceptedAt = &at
		}
		return p
	}
	first := thread("th_9F2A", "plan_waiting", "sort.go", 7, "期限のないタスクが先頭に来る。")
	first.Plan = plan("waiting", 1, 10*time.Minute, "IsZero を先に比べ、期限のないものを最後に。")
	first.Talk.Says = 4
	first.FixCommits = []readmodel.FixCommit{{OID: strings.Repeat("9", 40), Subject: "sort: put tasks with no due date last"}}
	second := thread("th_2222", "plan_waiting", "sort_test.go", 30, "境界のテストも足して")
	second.Plan = plan("waiting", 2, 5*time.Minute, "ゼロの日付の表を足します")
	wait := thread("th_3333", "awaiting_agent", "main.go", 12, "ここは早く返せる?")
	wait.Talk.Says = 1
	open := thread("th_4444", "open", "sort.go", 41, "安定ソートですか")
	open.Talk.Says, open.Unread = 1, 1
	fixed := thread("th_5555", "resolved", "util.go", 3, "名前が短い")
	fixed.Plan = plan("accepted", 1, time.Hour, "直します")
	fixed.Plan.Fixes = []readmodel.FixCommit{{OID: strings.Repeat("5", 40)}}
	kept := thread("th_6666", "resolved", "main.go", 4, "これは要る?")
	kept.Talk.Says = 1

	c := newFakeChange("chg_canvas00001", "feat/due-date", "期限のないタスクを最後に並べる",
		"byDue で期限のないタスク (Due がゼロ) が先頭に来ていたので、最後に並べる。\n\n- 比べる前に IsZero を見る\n- 同じ日付の並びは変えない",
		[]readmodel.Commit{
			{OID: strings.Repeat("1", 40), Subject: "add Due to Task", At: old(2 * time.Hour)},
			{OID: strings.Repeat("5", 40), Subject: "sort: use SliceStable", At: old(time.Hour)},
			{OID: strings.Repeat("9", 40), Subject: "sort: put tasks with no due date last", At: old(4 * time.Minute)},
		},
		[]readmodel.DiffFile{{Path: "sort.go", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 6, OldLines: 3, NewStart: 6, NewLines: 4,
			Lines: []readmodel.DiffLine{{Kind: "context", Old: 6, New: 6, Text: "func byDue(tasks []Task) {"},
				{Kind: "del", Old: 7, Text: "\tsort.Slice(tasks, less)"}, {Kind: "add", New: 7, Text: "\tsort.SliceStable(tasks, less)"},
				{Kind: "add", New: 8, Text: "\t// 期限のないものは最後"}, {Kind: "context", Old: 8, New: 9, Text: "}"}}}}},
			{Path: "main.go", Status: "modified"}}, nil)
	c.ov.Threads = []readmodel.Thread{first, second, wait, open, fixed, kept}
	c.ov.HeadOID, c.ov.Round = strings.Repeat("9", 40), 2
	c.ov.CreatedBy, c.ov.CreatedByKind = "user:cli", "user"
	c.msgs = []readmodel.Message{
		localWord("m1", "th_9F2A", mcp, 90*time.Minute, "見ました"),
		localWord("m2", "th_9F2A", "user:tui", 80*time.Minute, "どう直す?"),
		localWord("m3", "th_9F2A", mcp, 70*time.Minute, "案を出します"),
		localWord("m4", "th_9F2A", "user:tui", 30*time.Second, "テストは table driven にできる?"),
		localWord("m5", "th_3333", "user:tui", 3*time.Minute, "急ぎです"),
		localWord("m6", "th_4444", mcp, 3*time.Minute, "安定です"),
		{ID: "m7", Author: mcp, AuthorKind: "agent", Kind: "discarded", ProposalKind: "plan", ProposalVersion: 1, Body: "消します",
			Thread: "th_6666", CreatedAt: old(time.Hour)},
	}
	c.drafts = []readmodel.DraftItem{
		{Thread: first.ID, Kind: kindPlan, Path: "sort.go", Line: 7, AuthorKind: "agent", Proposal: "waiting", Version: 1},
		{Thread: second.ID, Kind: kindPlan, Path: "sort_test.go", Line: 30, AuthorKind: "agent", Proposal: "waiting", Version: 2},
		{Thread: fixed.ID, Kind: kindPlan, Path: "util.go", Line: 3, AuthorKind: "agent", Proposal: "accepted", Version: 1},
	}
	m := New(t.Context(), Options{Poll: -1, SyncPoll: -1, Review: noWrites{}, Query: &fakeQuery{changes: []*fakeChange{c}},
		Now: func() time.Time { return canvasNow }})
	m.width, m.height = w, h
	m.changeID = c.ov.ID
	ov := c.ov
	ov.Threads = append([]readmodel.Thread{}, ov.Threads...)
	ov.Drafts, ov.Unread = 1, 1
	ov.UnreadAt = readmodel.DashPlace{Kind: review.PlaceLine, Path: "sort.go", Line: 41}
	since := old(3 * time.Minute)
	ov.LocalAwaiting = &since
	m.ov, m.commits, m.ovGen = &ov, c.commits, 1
	d := c.diff
	m.diff = &d
	for _, f := range d.Files {
		add, del := fileStats(f)
		m.stats = append(m.stats, [2]int{add, del})
	}
	m.pushView(m.newTabs(tabOverview))
	navPump(m, m.loadConv())
	watchAt(m, readmodel.ChangeWatchers{Watchers: []readmodel.Watcher{{Writer: mcp, State: readmodel.WatchStateWatching, Since: old(12 * time.Second)}}})
	return m
}

func canvasOverview(m *Model, w int) string {
	return ansi.Strip(strings.Join(m.overviewLines(m.oview, w), "\n"))
}

// The design's overview at 120 and at 80: how the review goes is said whole, in the
// design's order.
func TestLocalOverview(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 40)
	out := screenOf(m)
	t.Logf("\n%s", out)
	for _, want := range []string{"head 9999999 ・ ✎ 下書き 1 ・ あなたの番 (ラウンド 2)", "PR の前 ・ feat/due-date → main ・ +2 −1",
		"説明 (下書き) ・ c で書く", "コミット (3)", "4 分前", "→ th_9F2A 期限のないタスク", "レビューの状況",
		"ローカル  ✎ 下書き 1 ・ ◆ 案 2 ・ … 返事待ち 1 ・ 未解決 1 ・", "✓ 解決 2", "agent     見張り中 claude-code ・ 12 秒前",
		"未読 1 (sort.go:41) ・ 返事待ち 3 分", "sort_test.go:30"} {
		if !strings.Contains(out, want) {
			t.Errorf("120: no %q", want)
		}
	}
	order := func(s string, parts ...string) {
		t.Helper()
		last := -1
		for _, p := range parts {
			i := strings.Index(s, p)
			if i <= last {
				t.Errorf("%q is at %d, after %d", p, i, last)
			}
			last = i
		}
	}
	order(canvasOverview(m, 120), "9999999  sort", "5555555  sort", "1111111  add", "レビューの状況", "ファイル (2)", "スレッド (")
	m.width = 80
	out = canvasOverview(m, 80)
	t.Logf("\n%s", screenOf(m))
	order(out, "期限のないタスクを最後に並べる", "レビューの状況", "説明 (下書き", "コミット (3)", "ファイル (2)", "スレッド (")
	for _, l := range strings.Split(out, "\n") {
		if cellWidth(l) > 80 {
			t.Errorf("80: %d cells: %q", cellWidth(l), l)
		}
	}
	// A long file name loses its beginning in the threads' list, never its line.
	m.ov.Threads[3].Anchor.Path = "a_very_long_name_of_a_file_in_the_change_test.go"
	if m.ov.Threads[3].Anchor.Current != nil {
		m.ov.Threads[3].Anchor.Current.Path = m.ov.Threads[3].Anchor.Path
	}
	if out := canvasOverview(m, 80); !strings.Contains(out, "change_test.go:41 ") {
		t.Errorf("a long name:\n%s", out)
	}
	// With its pull request the overview is the other one, its commits below.
	m.ov.State, m.ov.PRNumber = "published", 7
	if out := canvasOverview(m, 120); strings.Contains(out, "レビューの状況") || strings.Contains(out, "PR の前") {
		t.Errorf("published:\n%s", out)
	}
}

// Whose turn it is stays in the heading; the commit goes first, then the drafts.
func TestLocalTitleNarrows(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 40)
	head := "feat/due-date → main"
	full := cellWidth(head) + 1 + cellWidth("head 9999999 ・ ✎ 下書き 1 ・ あなたの番 (ラウンド 2)")
	for _, tc := range []struct {
		w          int
		oid, draft bool
	}{{full, true, true}, {full - 1, false, true}, {50, false, false}, {30, false, false}} {
		s := ansi.Strip(m.localTitle(head, tc.w))
		if strings.Contains(s, "head 9999999") != tc.oid || strings.Contains(s, "下書き 1") != tc.draft ||
			!strings.HasSuffix(s, "あなたの番 (ラウンド 2)") || cellWidth(s) > tc.w {
			t.Errorf("%d: %q", tc.w, s)
		}
	}
	// The crumb's room is not taken: frame cuts nothing.
	m.opt.Crumb = "ローカルの変更の長い名前のフォルダ ›"
	for w := 70; w <= 130; w++ {
		m.width = w
		if l := strings.Split(screenOf(m), "\n")[0]; !strings.Contains(l, "あなたの番 (ラウンド 2)") {
			t.Errorf("%d: %q", w, l)
		}
	}
	m.ov.Turn, m.ov.HandedOffAt = "agent", canvasNow.Add(-4*time.Minute)
	if s := m.localTitle(head, 120); !strings.Contains(s, "agent の番 (4 分前に渡した ・ ラウンド 2)") {
		t.Errorf("the agent's turn: %q", s)
	}
}

// What there is none of is not said, and nothing at all says how to begin; long lines break
// between the parts.
func TestReviewStatusLines(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 40)
	at := func(w int) string { return ansi.Strip(strings.Join(m.reviewStatusLines(w, canvasNow), "\n")) }
	narrow := at(45)
	for _, part := range []string{"✎ 下書き 1", "◆ 案 2", "… 返事待ち 1", "未解決 1", "✓ 解決 2", "未読 1", "返事待ち 3 分"} {
		if !strings.Contains(narrow, part) {
			t.Errorf("45: no %q:\n%s", part, narrow)
		}
	}
	// A long path loses its beginning, never its line.
	m.ov.UnreadAt = readmodel.DashPlace{Kind: review.PlaceLine, Path: "internal/very/long/path/to/the/sort.go", Line: 41}
	if s := at(50); !strings.Contains(s, "sort.go:41)") {
		t.Errorf("a long path:\n%s", s)
	}
	m.ov.UnreadAt = readmodel.DashPlace{Kind: review.PlaceWhole}
	if s := at(60); !strings.Contains(s, "未読 1 (変更全体)") {
		t.Errorf("the whole change:\n%s", s)
	}
	// A thread the agent started and the user has not opened is one more, as on the dashboard.
	m.ov.Threads[2].Unseen, m.ov.Threads[2].Role = true, "agent"
	if s := at(60); !strings.Contains(s, "未読 2 ") {
		t.Errorf("a thread not opened:\n%s", s)
	}
	m.ov.Unread = 0
	if s := at(60); !strings.Contains(s, "未読 1 (main.go:12)") {
		t.Errorf("only a thread not opened:\n%s", s)
	}
	m.ov.Threads, m.ov.Drafts, m.ov.LocalAwaiting = nil, 0, nil
	s := at(60)
	if !strings.Contains(s, "まだありません ・ 差分の行で c") || strings.Contains(s, " 0") || strings.Contains(s, "未読") || strings.Contains(s, "返事待ち") {
		t.Errorf("nothing yet:\n%s", s)
	}
}

// The commits: the newest first, the older ones counted, a time not known or ahead of now
// not shown.
func TestCommitLines(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 40)
	m.commits = nil
	for i := range 12 {
		m.commits = append(m.commits, readmodel.Commit{OID: strings.Repeat(string(rune('a'+i)), 40), Subject: "s", At: canvasNow.Add(time.Duration(i-12) * time.Hour)})
	}
	m.commits[11].At = canvasNow.Add(time.Hour)
	m.commits[10].At = time.Time{}
	out := ansi.Strip(strings.Join(m.commitLines(60, true), "\n"))
	ls := strings.Split(out, "\n")
	if len(ls) != 10 || !strings.HasPrefix(ls[1], "   lllllll  s") || !strings.Contains(ls[9], "ほか 4 件") {
		t.Fatalf("lines:\n%s", out)
	}
	if strings.Contains(ls[1], "前") || strings.Contains(ls[2], "前") || !strings.Contains(ls[3], "3 時間前") {
		t.Errorf("times:\n%s", out)
	}
	// Below a published change a fix commit has its thread after it, the time between.
	m = canvasModel(t, 120, 40)
	if s := ansi.Strip(m.commitLines(120, false)[1]); !strings.Contains(s, "4 分前    → th_9F2A 期限の") {
		t.Errorf("wide: %q", s)
	}
}

// threadFlowIDs are the elements of th's flow.
func threadFlowIDs(m *Model, th readmodel.Thread) string {
	var out []string
	for _, it := range threadFlow(m, th) {
		out = append(out, it.id)
	}
	return strings.Join(out, " ")
}

// The plan is where its version of now was written; the reply draft is last.
func TestPlanInTheFlow(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 40)
	th := m.ov.Threads[0]
	at := func(ago time.Duration) { th.Plan.At = canvasNow.Add(-ago) }
	for _, tc := range []struct {
		name string
		set  func()
		want string
	}{
		{"a word after it", func() {}, "c:th_9F2A_c m:m1 m:m2 m:m3 plan m:m4"},
		{"accepted: it does not move", func() {
			now := canvasNow
			th.Plan.State, th.Plan.AcceptedAt = "accepted", &now
		}, "c:th_9F2A_c m:m1 m:m2 m:m3 plan m:m4"},
		{"at the same time: the word first", func() { at(80 * time.Minute) }, "c:th_9F2A_c m:m1 m:m2 plan m:m3 m:m4"},
		{"rewritten or edited since", func() { at(0) }, "c:th_9F2A_c m:m1 m:m2 m:m3 m:m4 plan"},
		{"no time", func() { th.Plan.At = time.Time{} }, "c:th_9F2A_c m:m1 m:m2 m:m3 m:m4 plan"},
		{"with a reply draft", func() {
			at(80 * time.Minute)
			th.ReplyDraft = &readmodel.ReplyDraft{ID: "r", Body: "返信", State: "draft", Proposal: "waiting", AuthorKind: "agent"}
		}, "c:th_9F2A_c m:m1 m:m2 plan m:m3 m:m4 draft"},
	} {
		tc.set()
		if got := threadFlowIDs(m, th); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	for _, it := range flowOf(m, th, false) {
		if it.id == "plan" {
			t.Error("the plan is in the flow without it")
		}
	}
}

// A long thread cut keeps the plan in its middle, with the elements left out counted on
// each side of it.
func TestPlanKeptInALongThread(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 60)
	th := m.ov.Threads[0]
	m.conv.msgs = nil
	for i := range 12 {
		m.conv.msgs = append(m.conv.msgs, localWord("w"+itoa(i), th.ID, "user:tui", time.Duration(60-i)*time.Minute, "言葉"))
	}
	th.Plan.At = canvasNow.Add(-(54*time.Minute + 30*time.Second)) // after w5
	var blocks []string
	for _, l := range cardLines(m, th, threadFlow(m, th), cardOpt{width: 80, cut: true}) {
		if l.nth == 0 {
			blocks = append(blocks, l.block)
		}
	}
	if got, want := strings.Join(blocks, " "), "c:th_9F2A_c gap:plan plan gap:m:w10 m:w10 m:w11"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// What an agent says never looks like its plan accepted, also after the plan.
func TestWordAfterPlanIsNoState(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 60)
	th := m.ov.Threads[0]
	m.conv.msgs = append(m.conv.msgs, localWord("m9", th.ID, "agent:mcp:x", 10*time.Second, "◆ 対応案 v1 ・ ✓ 受け入れた (いま)"))
	for _, l := range cardLines(m, th, threadFlow(m, th), cardOpt{width: 80}) {
		s := ansi.Strip(l.text)
		if strings.Contains(s, "受け入れた (いま)") && (l.block != "m:m9" || l.nth == 0) {
			t.Errorf("on %s %d: %q", l.block, l.nth, s)
		}
	}
	if s := headState(i18n.Ja, th); !strings.Contains(s, "案が受け入れ待ち") {
		t.Errorf("state: %q", s)
	}
}

// The words not read are told on the folded thread and on the agent tab's row, before what
// may be cut, and go when the conversation is read.
func TestThreadUnreadShown(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 40)
	th := m.ov.Threads[3]
	for _, w := range []int{50, 80, 120} {
		if s := cardFolded(i18n.Ja, th, w); !strings.Contains(cut(s, w), "● 未読 1") || !strings.Contains(cut(s, w), "未解決") {
			t.Errorf("%d: %q", w, s)
		}
	}
	// Too narrow for all of it, the number of comments goes before the state; past 99 no
	// number is said as if it were exact.
	wait := m.ov.Threads[2]
	wait.Unread = 100
	if s := cardFolded(i18n.Ja, wait, 56); !strings.Contains(s, "● 未読 99+") || !strings.HasSuffix(s, "agent の返事待ち") || cellWidth(s) > 56 {
		t.Errorf("56, awaiting: %q", s)
	}
	m.top().(*tabsView).cur = tabAgent
	out := screenOf(m)
	t.Logf("\n%s", out)
	if !strings.Contains(out, "答え 3 分前 ・ 未読 1") {
		t.Errorf("no count on the row")
	}
	m.width = 80
	out = screenOf(m)
	t.Logf("\n%s", out)
	if !strings.Contains(out, "未読 1") {
		t.Errorf("80: no count on the row")
	}
	m.reading.change, m.reading.upTo = m.changeID, canvasNow
	m.gotRead(readMsg{change: m.changeID, upTo: canvasNow, moved: true})
	if n := m.ov.Threads[3].Unread; n != 0 {
		t.Errorf("read, still %d", n)
	}
}

// The agent tab before the pull request: its order, how the resolved threads ended, one
// line of who watches and what is not read when it fits; its number is of the plans to
// accept, as the overview's.
func TestAgentTabOfTheCanvas(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 40)
	if got := strings.Join(entryIDs(m), " "); got != "plan:th_9F2A plan:th_2222 await:th_3333 open:th_4444 res:th_5555 res:th_6666 whole:-" {
		t.Errorf("rows: %s", got)
	}
	if n := m.tabCounts()[tabAgent]; n != 2 || n != m.localProposals() {
		t.Errorf("the tab counts %d, the overview %d", n, m.localProposals())
	}
	m.top().(*tabsView).cur = tabAgent
	out := screenOf(m)
	for _, want := range []string{"見張り中: agent:mcp:claude-code (12 秒前から) ・ 未読 1 ・ 返事待ち 3 分", "対応案 v1", "対応案 v2",
		"対応案を受け入れて直した", "直さないことにした"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "th_9F2A ・ ") && strings.Contains(l, "あなた ・") {
			t.Errorf("a local thread's heading has a role: %q", l)
		}
	}
	m.width = 70
	if out := screenOf(m); strings.Contains(out, "から) ・ 未読") || !strings.Contains(out, "未読 1 ・ 返事待ち 3 分") {
		t.Errorf("70:\n%s", out)
	}
	// A plan thrown away and another fix linked, or a plan put since: not that.
	th := &m.ov.Threads[5]
	th.FixCommits = []readmodel.FixCommit{{OID: strings.Repeat("7", 40)}}
	if s := m.resolvedWord(th, nil, m.conv.msgs[6:]); s != "解決" {
		t.Errorf("with a fix: %q", s)
	}
}

// Who watches is in the diff's heading only with much room, and whole.
func TestDiffTitleWatch(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 140, 40)
	m.top().(*tabsView).cur = tabDiff
	if s := m.dview.title(m); !strings.Contains(s, "見張り中 claude-code ・ 12 秒前  sort.go (1/2)") {
		t.Errorf("140: %q", s)
	}
	for w := 70; w < 140; w++ {
		m.width = w
		s := m.dview.title(m)
		if strings.Contains(s, "見張り中") && !strings.Contains(s, "見張り中 claude-code ・ 12 秒前  sort.go (1/2)") || !strings.Contains(s, "sort.go (1/2)") {
			t.Errorf("%d: %q", w, s)
		}
	}
	m.width, m.height = 120, 50
	m.dview.clamp(m)
	t.Logf("\n%s", screenOf(m))
	m.width = 80
	t.Logf("\n%s", screenOf(m))
}
