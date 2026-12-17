package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// The list and the overview as views (#153 i).

// The list alone: its title counts the turns, its lines put the filter above the rows, its
// keys and help are the list's.
func TestListViewLines(t *testing.T) {
	t.Parallel()
	m := boardModel(3)
	m.opt.Now = time.Now
	m.board[0].Repo = "octo/hello"
	m.board[2].Turn = "agent"
	var sv view = m.theList()
	if got := sv.title(m); !strings.Contains(got, "yugao ─ レビュー (octo/hello)") || !strings.Contains(got, "あなたの番 2 ・ エージェントの番 1") {
		t.Errorf("title = %q", got)
	}
	// Room for less than a few rows of 2 lines: a row a line (#206).
	ls := sv.lines(m, 100, 6)
	if len(ls) != 3 || !strings.Contains(ls[0], "▌") || !strings.Contains(ls[0], "feat/0") {
		t.Errorf("lines = %q", ls)
	}
	if got := sv.keys(m); !strings.HasPrefix(got, "enter 開く") || !strings.HasSuffix(got, "q 終わる") {
		t.Errorf("keys = %q", got)
	}
	help := strings.Join(helpLines(m, sv, "A 相談"), "\n")
	if !strings.Contains(help, " 一覧       enter 開く") || !strings.Contains(help, "W Web の承認の鍵") || strings.Contains(help, " 相談 ") {
		t.Errorf("help:\n%s", help)
	}

	l := &listView{filter: "1", filtering: true}
	ls = l.lines(m, 100, 6)
	if len(ls) != 2 || ls[0] != " / 1"+caretBar() || !strings.Contains(ls[1], "feat/1") {
		t.Errorf("filtered lines = %q", ls)
	}
	if got := l.keys(m); !strings.HasPrefix(got, "文字 絞り込む") {
		t.Errorf("keys while filtering = %q", got)
	}
	if l.atTop() {
		t.Error("a filter being typed is at the top")
	}
	l.filtering = false
	if l.atTop() {
		t.Error("a filter kept is at the top")
	}
	if ls := l.lines(m, 100, 10); ls[0] != " / 1" {
		t.Errorf("kept filter = %q", ls[0])
	}
	l.filter = ""
	if !l.atTop() {
		t.Error("no filter is not at the top")
	}

	empty := &Model{width: 100, height: 30, stack: []view{&listView{}}, opt: Options{Now: time.Now}}
	if ls := empty.theList().lines(empty, 100, 10); len(ls) != 1 || ls[0] != " 読み込み中…" {
		t.Errorf("before the board = %q", ls)
	}
	empty.boardOK = true
	if ls := empty.theList().lines(empty, 100, 10); len(ls) != 1 || !strings.Contains(ls[0], "レビューがありません") {
		t.Errorf("no change = %q", ls)
	}
}

// The filter takes the keys before ? and ctrl+r while it is typed, and leaves them once it
// is kept.
func TestListFilterGrabsKeys(t *testing.T) {
	t.Parallel()
	m := boardModel(3)
	m.opt.Now = time.Now
	m.status = "前の知らせ"
	m.key(keyMsg("/"))
	l := m.theList()
	if cmd, took := l.grab(m, keyMsg("x")); !took || cmd != nil || l.filter != "x" {
		t.Fatalf("grab while typing: took %v filter %q", took, l.filter)
	}
	m.key(keyMsg("?"))
	if m.help || l.filter != "x?" {
		t.Fatalf("? while typing: help %v filter %q", m.help, l.filter)
	}
	if cmd := m.key(keyMsg("ctrl+r")); cmd != nil || l.filter != "x?" {
		t.Fatalf("ctrl+r while typing: cmd %v filter %q", cmd != nil, l.filter)
	}
	m.key(keyMsg("enter"))
	if l.filtering || l.filter != "x?" {
		t.Fatalf("enter: filtering %v filter %q", l.filtering, l.filter)
	}
	if _, took := l.grab(m, keyMsg("?")); took {
		t.Fatal("grab with the filter kept")
	}
	m.key(keyMsg("?"))
	if !m.help || l.filter != "x?" {
		t.Fatalf("? with the filter kept: help %v filter %q", m.help, l.filter)
	}
	m.key(keyMsg("q"))
	if m.atTop() {
		t.Fatal("at the top with a filter kept")
	}
	m.key(keyMsg("esc"))
	if l.filter != "" || !m.atTop() {
		t.Fatalf("esc: filter %q atTop %v", l.filter, m.atTop())
	}
	// Not on the list: the overview is not at the top.
	m.pushView(newOverviewView())
	if m.atTop() {
		t.Fatal("at the top on the overview")
	}
}

// The overview alone: loading, then the change.
func TestOverviewViewLines(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1})
	m.width, m.height = 100, 40
	o := m.oview
	var sv view = o
	var mv mdView = o
	if got := sv.title(m); got != "読み込み中…" {
		t.Errorf("title while loading = %q", got)
	}
	if ls := sv.lines(m, 100, 10); ls != nil {
		t.Errorf("lines while loading = %q", ls)
	}
	if !mv.showsMD(m) {
		t.Error("the overview draws Markdown")
	}
	help := strings.Join(helpLines(m, o, "A 相談"), "\n")
	if !strings.Contains(help, " 概要       d 差分") || !strings.Contains(help, " ほかの人の PR  ctrl+r 取り込む") || !strings.Contains(help, " 相談       A 相談") {
		t.Errorf("help:\n%s", help)
	}
	m.ov = &readmodel.Overview{BoardItem: readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{ID: "chg_x", Head: "feat/x", Base: "main", Title: "直す", State: "open", Turn: "user", Repo: "octo/hello"}}}
	if got := sv.title(m); !strings.Contains(got, "feat/x → main (octo/hello)") || !strings.Contains(got, "番: あなた") {
		t.Errorf("title = %q", got)
	}
	if got := sv.keys(m); !strings.HasPrefix(got, "d 差分") || !strings.HasSuffix(got, "q 戻る") {
		t.Errorf("keys = %q", got)
	}
	if ls := sv.lines(m, 100, 10); len(ls) == 0 || !strings.Contains(ls[0], "直す") {
		t.Errorf("lines = %q", ls)
	}
	// The scroll stops so that the last screenful stays full.
	o.off = 1000
	ls := o.lines(m, 100, 3)
	if o.off < 0 || len(ls) != 3 {
		t.Errorf("scrolled past the end: off %d lines %q", o.off, ls)
	}
}

// Opening a change pushes its review screen on the Model's overview; another change clears
// it in place, the same change keeps where it was; q goes back to the list and clears the
// change.
func TestOverviewViewOpen(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1})
	o := m.oview
	m.open("chg_a")
	if tabs, ok := m.top().(*tabsView); !ok || tabs.inner() != view(o) || !onTop[*overviewView](m) {
		t.Fatalf("opened %v", m.top())
	}
	o.off, o.sel = 5, 2
	m.open("chg_a")
	if o.off != 5 || o.sel != 2 || m.oview != o {
		t.Fatalf("the same change: off %d sel %d", o.off, o.sel)
	}
	m.pop()
	m.pop()
	if _, ok := m.top().(*listView); !ok || m.changeID != "" {
		t.Fatalf("back: %v change %q", m.top(), m.changeID)
	}
	o.off, o.sel = 5, 2
	m.open("chg_b")
	if tabs, ok := m.top().(*tabsView); o.off != 0 || o.sel != 0 || m.oview != o || !ok || tabs.ov != o {
		t.Fatalf("another change: off %d sel %d", o.off, o.sel)
	}
	press(m, "q")
	if _, ok := m.top().(*listView); !ok {
		t.Fatalf("q: %v", m.top())
	}
}

// The overview read again keeps the selected thread among the threads, on every overview of
// the stack.
func TestOverviewReadClampsSelection(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1})
	m.open("chg_a")
	other := newOverviewView()
	m.pushView(other)
	m.oview.sel, other.sel = 7, 9
	ov := readmodel.Overview{BoardItem: readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{ID: "chg_a", State: "published", Turn: "user"}}}
	ov.Threads = []readmodel.Thread{{ID: "th_1", State: "open", GitHub: &readmodel.ThreadGitHub{}}, {ID: "th_2", State: "open"}}
	m.update(overviewMsg{seq: m.seq, id: "chg_a", ov: ov})
	n := len(m.selectable())
	if n == 0 || m.oview.sel != n-1 || other.sel != n-1 {
		t.Fatalf("sel %d / %d, want %d", m.oview.sel, other.sel, n-1)
	}
}

// onTop compares the screen on show by its type, whatever is under it.
func TestOnTopByType(t *testing.T) {
	t.Parallel()
	m := &Model{stack: []view{&listView{}, newOverviewView()}}
	if !onTop[*overviewView](m) || onTop[*listView](m) || onTop[*diffView](m) {
		t.Errorf("overview on top: overview %v list %v diff %v", onTop[*overviewView](m), onTop[*listView](m), onTop[*diffView](m))
	}
	m.pop()
	if !onTop[*listView](m) || onTop[*overviewView](m) {
		t.Errorf("after pop: %T", m.top())
	}
}

// The help shows the line of 相談 (A) on the overview, the diff, a thread and a response
// only: the screens that are agentViews.
func TestHelpAskLineByScreen(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		v    view
		asks bool
	}{
		{&listView{}, false}, {newOverviewView(), true}, {newDiffView(), true}, {&filesView{}, false},
		{&commentsTab{}, false}, {&threadView{}, true}, {&responseView{}, true}, {&previewView{}, false},
		{&pubView{}, false}, {&ffView{}, false}, {respSend(readmodel.RespondPreview{}), false}, {&mergeView{}, false},
		{reviewSend(readmodel.ReviewPreview{}), false}, {&agentTab{}, false},
	} {
		m := &Model{width: 100, height: 30, opt: Options{Now: time.Now}, stack: []view{&listView{}, tc.v}}
		help := strings.Join(helpLines(m, tc.v, "A 相談"), "\n")
		if got := strings.Contains(help, " 相談       A 相談: "); got != tc.asks {
			t.Errorf("%T: the line of 相談 %v, want %v", tc.v, got, tc.asks)
		}
	}
}
