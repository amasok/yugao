package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The stack on the review screen (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 1・3・4 章,
// tasks.md 4b): the line under the tabs, the overview's list of the layers, and J and K.

// ovStackOpt is what ovStackQuery's stack is like.
type ovStackOpt struct {
	loose  bool // joined by their bases only
	stale  bool // #366 is to be stacked again on #364
	notIn  bool // #364 is a pull request not taken in (no change here)
	theirs bool // another person's stack, #364 approved by you
}

// ovStackQuery is the design's stack in the fakes: #368 on #366 on #364 on main, #366
// (the first of the list) with two of GitHub's threads waiting.
func ovStackQuery(t *testing.T, o ovStackOpt) *fakeQuery {
	t.Helper()
	type layer struct {
		id, head, base, title, decision string
		n, pos                          int
	}
	layers := []layer{
		{stk366, "feat/due-sort", "feat/due-type", "期限のないタスクを最後に並べる", "CHANGES_REQUESTED", 366, 2},
		{stk368, "feat/due-list", "feat/due-sort", "一覧に期限の列を出す", "", 368, 3},
		{stk364, "feat/due-type", "main", "タスクに期限を足す", "APPROVED", 364, 1},
	}
	oids := map[int]string{364: stackOID("a"), 366: stackOID("b"), 368: stackOID("c")}
	under := map[int]string{366: stackOID("a"), 368: stackOID("b")}
	if o.stale {
		under[366] = stackOID("9")
	}
	var entries []readmodel.StackEntry
	q := &fakeQuery{}
	for _, l := range layers {
		e := readmodel.StackEntry{Title: l.title, Mine: !o.theirs, Decision: l.decision, PRState: review.PROpen, CI: "SUCCESS",
			HeadOID: oids[l.n], UnderOID: under[l.n],
			Node: review.StackNode{ChangeID: l.id, Number: l.n, Head: l.head, Base: l.base}}
		if !o.loose {
			e.Node.Stack = review.StackRef{Number: 900, Position: l.pos, Size: 3}
		}
		if l.n == 366 {
			e.Awaiting = 2
		}
		if o.theirs && l.n == 364 {
			e.ViewerApproved = true
		}
		if o.notIn && l.n == 364 {
			e.Node.ChangeID, e.Unread = "", true
			entries = append(entries, e)
			continue
		}
		entries = append(entries, e)
		c := newFakeChange(l.id, l.head, l.title, "説明", nil, []readmodel.DiffFile{sampleFile()}, map[string]string{"a.go": ""})
		c.ov.Base, c.ov.State, c.ov.PRNumber = termsafe.TextOf(l.base), string(review.StatePublished), l.n
		if o.theirs {
			c.ov.Role, c.ov.State = "theirs", string(review.StateOpen)
		}
		q.changes = append(q.changes, c)
	}
	stacks := readmodel.StacksOf(entries)
	for _, c := range q.changes {
		c.ov.Stack = stacks[c.ov.ID]
		if c.ov.Stack == nil {
			t.Fatalf("no stack of %s", c.ov.ID)
		}
	}
	return q
}

// ovStackModel is ovStackQuery's #366 open on its overview, w cells wide.
func ovStackModel(t *testing.T, w int, o ovStackOpt) *Model {
	t.Helper()
	m, _ := navModel(t, ovStackQuery(t, o))
	m.width = w
	navPump(m, m.restore(navPlace{kind: navOverview, change: stk366}))
	m.syncNav()
	if m.changeID != stk366 || m.ov == nil || !onTop[*overviewView](m) {
		t.Fatalf("not on #366's overview: %q top %T", m.changeID, m.top())
	}
	return m
}

// stackLineWith is the first line of s that has part, its ends trimmed ("" for none).
func stackLineWith(s, part string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, part) {
			return strings.Trim(l, " │")
		}
	}
	return ""
}

func noLinePast(t *testing.T, s string, w int) {
	t.Helper()
	for _, l := range strings.Split(s, "\n") {
		if ansi.StringWidth(l) > w {
			t.Errorf("a line past %d cells: %q", w, l)
		}
	}
}

// The design's picture of the overview (design-tui.md 3・4 章): the line of where the
// change is under the tabs, the layers at the top of the right column with the layer seen
// from marked, what to do next, and the threads' heading saying they are this layer's.
func TestOverviewStackWide(t *testing.T) {
	t.Parallel()
	m := ovStackModel(t, 120, ovStackOpt{})
	s := screenOf(m)
	noLinePast(t, s, 120)
	lines := strings.Split(s, "\n")
	tabs := -1
	for i, l := range lines {
		if strings.Contains(l, "1 概要") {
			tabs = i
			break
		}
	}
	if tabs < 0 || tabs+1 >= len(lines) {
		t.Fatalf("no tabs:\n%s", s)
	}
	pos := stackGap.ReplaceAllString(strings.TrimSpace(lines[tabs+1]), "$1   ")
	if want := "重なり 2/3 ・ ↓ 下 #364 ✓ 承認済み ・ ↑ 上 #368 レビュー待ち   J 下の段 ・ K 上の段"; pos != want {
		t.Errorf("the line under the tabs:\n got %q\nwant %q", pos, want)
	}
	for _, want := range []string{"この段だけ", "新 0 / 解決 0) ─ この段の分 ─"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	// The layers from the top down, the one seen from with its bar and word, then the trunk.
	var got []string
	for _, l := range lines {
		if i := strings.LastIndex(l, "│ "); i >= 0 && strings.Count(l, "│") == 3 { // (the right column of the two)
			got = append(got, strings.Join(strings.Fields(strings.Trim(l[i:], "│")), " "))
		}
	}
	wantRows(t, got,
		"─ 重なり 2/3 ・ GitHub の stack "+strings.Repeat("─", 37),
		"#368 一覧に期限の列を出す レビュー待ち CI ✓",
		"▌ #366 期限のないタスクを最後に並べる 変更の依頼 CI ✓ 今ここ",
		"#364 タスクに期限を足す ✓ 承認済み CI ✓",
		"main",
		"次 返事をしていない指摘が 2 件 (この段) ・ 下の 2 行")
	if i, j := strings.Index(s, "#364  タスクに期限を足す"), strings.Index(s, "ファイル (1)"); i < 0 || j < i {
		t.Errorf("the stack is not above the files:\n%s", s)
	}

	// In English, no line is wider than the screen and the same parts are there.
	m.lang = i18n.En
	en := screenOf(m)
	noLinePast(t, en, 120)
	for _, want := range []string{"stack 2/3 · ↓ below #364 ✓ approved · ↑ above #368 in review", "J layer below · K layer above",
		"you are here", "this layer only"} {
		if !strings.Contains(en, want) {
			t.Errorf("no %q:\n%s", want, en)
		}
	}
}

// At 80 cells (design-tui.md 3・10 章): the short line, and the list with the number, the
// title, the state and the mark only, the bar kept.
func TestOverviewStackNarrow(t *testing.T) {
	t.Parallel()
	m := ovStackModel(t, 80, ovStackOpt{stale: true})
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		m.lang = lang
		noLinePast(t, screenOf(m), 80)
	}
	m.lang = i18n.Ja
	s := screenOf(m)
	pos := stackGap.ReplaceAllString(stackLineWith(s, "重なり 2/3 ・ ⚠"), "$1   ")
	if want := "重なり 2/3 ・ ⚠ 下 #364 が変わった ・ ↑ #368   J/K"; pos != want {
		t.Errorf("the line under the tabs:\n got %q\nwant %q", pos, want)
	}
	here := strings.Join(strings.Fields(stackLineWith(s, "#366  ")), " ")
	if here != "▌ #366 期限のないタスクを最後に並べる 変更の依頼 ⚠" {
		t.Errorf("the layer seen from: %q", here)
	}
	if strings.Contains(s, "CI ✓") || strings.Contains(s, "今ここ") {
		t.Errorf("the checks or the word at 80:\n%s", s)
	}
	// The stack is above the description, which may be long: it shows without scrolling.
	if i, j := strings.Index(s, "重なり 2/3 ・ GitHub の stack"), strings.Index(s, tOvDescription.In(m.lang)); i < 0 || j < i {
		t.Errorf("the stack is not above the description:\n%s", s)
	}
	m.ov.PR = &readmodel.PRState{Title: m.ov.Title, Body: termsafe.TextOf(strings.Repeat("長い説明の段落です。\n\n", 60))}
	if long := screenOf(m); !strings.Contains(long, "長い説明の段落です") || !strings.Contains(long, "重なり 2/3 ・ GitHub の stack") || !strings.Contains(long, tStackNextRestackNum.F(m.lang, 364)) {
		t.Errorf("a long description hides the stack:\n%s", long)
	}
	// Joined by their bases only: the dotted mark by the place.
	loose := ovStackModel(t, 80, ovStackOpt{loose: true})
	if l := stackLineWith(screenOf(loose), "重なり 2/3 ┆"); !strings.HasPrefix(l, "重なり 2/3 ┆ ・ ↓ #364 ・ ↑ #368") {
		t.Errorf("the loose stack's line: %q", l)
	}
}

// A change in no stack has no line under the tabs: its screen is as it was.
func TestOverviewNoStackNoLine(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter")
	if s := screenOf(m); strings.Contains(s, "重なり") || strings.Contains(s, "この段") {
		t.Errorf("a stack's words on a change in none:\n%s", s)
	}
	if got, want := m.tabRoom(20), 20-tabsHead; got != want {
		t.Errorf("room under the tabs %d, want %d", got, want)
	}
	typ(m, "J")
	if m.status != tStackNoStack.In(m.lang) || m.changeID != q.changes[0].ov.ID {
		t.Errorf("J on a change in no stack: %q, change %q", m.status, m.changeID)
	}
}

// J and K go to the layer under and over on the same tab, the history records them (H
// back, L forward), and the ends say so.
func TestStackStepKeys(t *testing.T) {
	t.Parallel()
	m := ovStackModel(t, 120, ovStackOpt{})
	typ(m, "3") // the diff's tab
	typ(m, "J")
	tabs, ok := m.top().(*tabsView)
	if !ok || m.changeID != stk364 || tabs.cur != tabDiff || len(m.stack) != 2 {
		t.Fatalf("J: change %q top %T", m.changeID, m.top())
	}
	if l := stackLineWith(screenOf(m), "重なり 1/3"); !strings.Contains(l, "↓ main") || strings.Contains(l, "J 下の段") || !strings.Contains(l, "K 上の段") {
		t.Errorf("the bottom's line: %q", l)
	}
	typ(m, "J")
	if m.changeID != stk364 || m.status != tStackAtBottom.In(m.lang) {
		t.Errorf("J at the bottom: change %q status %q", m.changeID, m.status)
	}
	typ(m, "K", "K")
	tabs, _ = m.top().(*tabsView)
	if m.changeID != stk368 || tabs == nil || tabs.cur != tabDiff {
		t.Fatalf("K K: change %q", m.changeID)
	}
	if l := stackLineWith(screenOf(m), "重なり 3/3"); !strings.Contains(l, "いちばん上") || !strings.Contains(l, "J 下の段") || strings.Contains(l, "K 上の段") {
		t.Errorf("the top's line: %q", l)
	}
	typ(m, "K")
	if m.changeID != stk368 || m.status != tStackAtTop.In(m.lang) {
		t.Errorf("K at the top: change %q status %q", m.changeID, m.status)
	}
	// The history: #366's overview, its diff, #364's diff, #366's diff, #368's diff.
	want := []string{stk366, stk366, stk364, stk366, stk368}
	if len(m.nav.places) != len(want) {
		t.Fatalf("places %d, want %d: %+v", len(m.nav.places), len(want), m.nav.places)
	}
	for i, id := range want {
		if p := m.nav.places[i]; p.change != id || (i > 0 && p.kind != navDiff) {
			t.Errorf("place %d: %v of %q, want the diff of %q", i, p.kind, p.change, id)
		}
	}
	typ(m, "H")
	if tabs, _ = m.top().(*tabsView); m.changeID != stk366 || tabs == nil || tabs.cur != tabDiff {
		t.Errorf("H: change %q", m.changeID)
	}
	typ(m, "L")
	if tabs, _ = m.top().(*tabsView); m.changeID != stk368 || tabs == nil || tabs.cur != tabDiff {
		t.Errorf("L: change %q", m.changeID)
	}
	// Each of the five tabs stays on show.
	for key, tab := range map[string]tabKind{"1": tabOverview, "2": tabComments, "4": tabSpec, "5": tabAgent} {
		typ(m, key, "J")
		tabs, _ = m.top().(*tabsView)
		if m.changeID != stk366 || tabs == nil || tabs.cur != tab {
			t.Fatalf("%s J: change %q top %T", key, m.changeID, m.top())
		}
		typ(m, "K")
		if tabs, _ = m.top().(*tabsView); m.changeID != stk368 || tabs == nil || tabs.cur != tab {
			t.Fatalf("%s J K: change %q", key, m.changeID)
		}
	}
}

// While the change gone to is being read, J and K do not say it is no layer of a stack:
// they say it is being read, and move nothing.
func TestStackStepWhileReading(t *testing.T) {
	t.Parallel()
	m := ovStackModel(t, 120, ovStackOpt{})
	read := keyCmd(m, "K") // (its read not run yet)
	if m.changeID != stk368 || m.ov != nil {
		t.Fatalf("K: change %q, overview read %v", m.changeID, m.ov != nil)
	}
	keyCmd(m, "J")
	if m.changeID != stk368 || m.status != tStackReading.In(m.lang) {
		t.Errorf("J while reading: change %q status %q", m.changeID, m.status)
	}
	navPump(m, read)
	typ(m, "J")
	if m.changeID != stk366 {
		t.Errorf("J once read: change %q", m.changeID)
	}
}

// A layer merged is not gone to, and the line says the base GitHub changed and the trunk
// that moved.
func TestStackStepMergedAndMarks(t *testing.T) {
	t.Parallel()
	m := ovStackModel(t, 120, ovStackOpt{})
	set := func(fn func(x *readmodel.StackLayer)) {
		s := *m.ov.Stack
		s.Layers = append([]readmodel.StackLayer(nil), s.Layers...)
		for i := range s.Layers {
			fn(&s.Layers[i])
		}
		m.ov.Stack = &s
	}
	set(func(x *readmodel.StackLayer) {
		if x.Number == 364 {
			x.State = readmodel.StackMerged
		}
	})
	if cmd := keyCmd(m, "J"); cmd != nil || m.changeID != stk366 || m.status != tStackGoneNum.F(m.lang, 364) {
		t.Errorf("J to a merged layer: change %q status %q", m.changeID, m.status)
	}
	set(func(x *readmodel.StackLayer) { x.BaseMoved = x.Here })
	m.ov.BaseMoved = &readmodel.BaseMoved{From: "feat/due-type", To: "main"}
	if l := stackLineWith(screenOf(m), "重なり 2/3"); !strings.HasPrefix(l, "重なり 2/3 ・ ⚠ base が main に変わった ・ b") {
		t.Errorf("the base moved: %q", l)
	}
	set(func(x *readmodel.StackLayer) {
		x.BaseMoved = false
		if x.Here {
			x.Stale = review.StaleTrunkMoved
		}
	})
	if l := stackLineWith(screenOf(m), "重なり 2/3"); !strings.HasPrefix(l, "重なり 2/3 ・ "+tStackTrunkMoved.In(m.lang)+" ・ ↑ 上 #368") {
		t.Errorf("the trunk moved: %q", l)
	}
}

// A layer that is no change here (a pull request not taken in) is not gone to: one line
// says where it is opened, and nothing is read or started.
func TestStackStepNotTakenIn(t *testing.T) {
	t.Parallel()
	m := ovStackModel(t, 120, ovStackOpt{notIn: true})
	places := len(m.nav.places)
	cmd := keyCmd(m, "J")
	if cmd != nil {
		t.Errorf("J to a layer not taken in started something")
	}
	if want := "#364 はまだ開いていません ・ 一覧で enter"; m.status != want {
		t.Errorf("status %q, want %q", m.status, want)
	}
	if m.changeID != stk366 || !onTop[*overviewView](m) || len(m.nav.places) != places {
		t.Errorf("J moved: change %q top %T, places %d (were %d)", m.changeID, m.top(), len(m.nav.places), places)
	}
	// The line still names the layer, as you see it.
	if l := stackLineWith(screenOf(m), "重なり 2/3"); !strings.Contains(l, "↓ 下 #364 "+tStackNotTaken.In(m.lang)) {
		t.Errorf("the line: %q", l)
	}
	// A layer whose change is closed since (not in the list read) is not gone to either.
	m = ovStackModel(t, 120, ovStackOpt{})
	for i := range m.board {
		if m.board[i].ID == stk364 {
			m.board[i].State = "closed"
		}
	}
	typ(m, "J")
	if m.changeID != stk366 || m.status != tStackNotOpen.F(m.lang, 364) {
		t.Errorf("J to a closed change: change %q status %q", m.changeID, m.status)
	}
}

// Another person's stack: the layer you approved says so, in the overview's list and on
// the line under the tabs; GitHub's decision of everyone is not said (tasks 4b.5).
func TestOverviewStackYouApproved(t *testing.T) {
	t.Parallel()
	m := ovStackModel(t, 120, ovStackOpt{theirs: true})
	s := screenOf(m)
	if l := stackLineWith(s, "重なり 2/3 ・"); !strings.Contains(l, "↓ 下 #364 ✓ 承認した") {
		t.Errorf("the line: %q", l)
	}
	if l := stackLineWith(s, "#364  タスクに期限を足す"); !strings.Contains(l, "✓ 承認した") {
		t.Errorf("the layer you approved: %q", l)
	}
	if strings.Contains(s, "承認済み") || strings.Contains(s, "変更の依頼") {
		t.Errorf("GitHub's decision on another person's stack:\n%s", s)
	}
	if l := stackLineWith(s, "▌ #366"); !strings.Contains(l, "レビュー中") {
		t.Errorf("the layer seen from: %q", l)
	}
}

// The texts of GitHub on the line under the tabs are one line and cut: a branch's name
// with a control character or of any length does not break it.
func TestStackPosLineHostile(t *testing.T) {
	t.Parallel()
	m := ovStackModel(t, 120, ovStackOpt{})
	s := *m.ov.Stack
	s.Layers = append([]readmodel.StackLayer(nil), s.Layers...)
	for i := range s.Layers {
		s.Layers[i].Number = 0
		s.Layers[i].Head = termsafe.VisibleText("feat/\x1b[31m" + strings.Repeat("長い名前", 40) + "\nx")
	}
	s.Trunk = termsafe.VisibleText(strings.Repeat("m", 300))
	m.ov.Stack = &s
	for _, w := range []int{120, 80, 40} {
		l := m.stackPosLine(w)
		if strings.ContainsAny(ansi.Strip(l), "\n\x1b") || ansi.StringWidth(l) > w {
			t.Errorf("width %d: %q", w, l)
		}
	}
}
