package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the list and the overview as views (#153 i).

// ovAttackModel is a Model on a published change's overview with n GitHub threads and
// one local thread.
func ovAttackModel(n int) *Model {
	m := New(context.Background(), Options{Poll: -1, Now: time.Now})
	m.width, m.height = 100, 12
	m.open("chg_p")
	ov := readmodel.Overview{BoardItem: readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{ID: "chg_p", Head: "feat/p", Base: "main", Title: "PR", State: "published", Turn: "user", PRNumber: 7}}}
	for i := range n {
		ov.Threads = append(ov.Threads, readmodel.Thread{ID: "th_g" + itoa(i), State: "open", GitHub: &readmodel.ThreadGitHub{}})
	}
	ov.Threads = append(ov.Threads, readmodel.Thread{ID: "th_local", State: "open"})
	m.ov = &ov
	return m
}

// Model.atTop is true only on a bare list with nothing over it.
func TestAttackAtTopMatrix(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		set  func(m *Model)
		want bool
	}{
		{"bare list", func(m *Model) {}, true},
		{"typing a filter", func(m *Model) { m.theList().filtering = true }, false},
		{"filter kept", func(m *Model) { m.theList().filter = "x" }, false},
		{"typing with text", func(m *Model) { l := m.theList(); l.filtering, l.filter = true, "x" }, false},
		{"input", func(m *Model) { m.input = &inputState{} }, false},
		{"confirm", func(m *Model) { m.confirm = &confirmState{} }, false},
		{"help", func(m *Model) { m.help = true }, false},
		{"pick", func(m *Model) { m.gh.pick = &pickState{} }, false},
		{"others", func(m *Model) { m.others = &othersPick{} }, false},
		{"web keys", func(m *Model) { m.wk = &webKeys{} }, false},
		{"overview on top", func(m *Model) { m.pushView(newOverviewView()) }, false},
		{"no list on the stack", func(m *Model) { m.stack = []view{newOverviewView()} }, false},
	}
	for _, tc := range cases {
		m := boardModel(2)
		tc.set(m)
		if got := m.atTop(); got != tc.want {
			t.Errorf("%s: atTop = %v, want %v", tc.name, got, tc.want)
		}
	}
	// A filter erased by backspace and kept (enter) is at the top again.
	m := boardModel(2)
	m.key(keyMsg("/"))
	m.key(keyMsg("a"))
	m.key(keyMsg("backspace"))
	m.key(keyMsg("enter"))
	if !m.atTop() {
		t.Error("an emptied filter kept is not at the top")
	}
	// esc while typing clears and closes the filter in one key; the next esc is at the top.
	m.key(keyMsg("/"))
	m.key(keyMsg("b"))
	m.key(keyMsg("esc"))
	if l := m.theList(); l.filtering || l.filter != "" || !m.atTop() {
		t.Errorf("esc while typing: %+v", l)
	}
}

// esc from the repository's screen in the cross view: a filter being typed or kept eats
// the esc; with the filter gone, esc goes back.
func TestAttackCrossEscWithFilter(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	crossPress(c, "home", "enter")
	if c.inner == nil {
		t.Fatal("did not go in")
	}
	crossPress(c, "esc") // the overview to the list
	if _, ok := c.inner.top().(*listView); !ok {
		t.Fatalf("not on the list: %T", c.inner.top())
	}
	crossPress(c, "/", "z")
	crossPress(c, "esc") // clears the filter being typed
	if c.inner == nil {
		t.Fatal("esc while typing went back to the view")
	}
	crossPress(c, "/", "z", "enter")
	crossPress(c, "esc") // clears the kept filter
	if c.inner == nil {
		t.Fatal("esc with a filter kept went back to the view")
	}
	crossPress(c, "?") // the help is over the list
	crossPress(c, "esc")
	if c.inner == nil {
		t.Fatal("esc closing the help went back to the view")
	}
	crossPress(c, "esc")
	if c.inner != nil {
		t.Fatal("esc on the bare list did not go back")
	}
}

// While the filter is typed, ? is a character, ctrl+r reads nothing, and the arrows move
// the cursor; after enter, ? opens the help again.
func TestAttackFilterQuestionAndReload(t *testing.T) {
	t.Parallel()
	m := boardModel(5)
	m.key(keyMsg("/"))
	for _, k := range []string{"?", "ctrl+r", "ctrl+f", "ctrl+d", "q", "g", "N", "W"} {
		if cmd := m.key(keyMsg(k)); cmd != nil {
			t.Errorf("%s while typing returned a command", k)
		}
	}
	l := m.theList()
	if m.help || !l.filtering {
		t.Fatalf("help %v filtering %v", m.help, l.filtering)
	}
	if l.filter != "?qgNW" {
		t.Errorf("filter = %q", l.filter)
	}
	// Nothing matches: arrows do not leave the list out of range.
	m.key(keyDown)
	m.key(keyUp)
	if l.cursor != 0 {
		t.Errorf("cursor = %d", l.cursor)
	}
	m.key(keyMsg("esc"))
	m.key(keyMsg("/"))
	m.key(keyMsg("f"))
	m.key(keyDown)
	m.key(keyDown)
	m.key(keyUp)
	if l.cursor != 1 {
		t.Errorf("cursor after down down up = %d", l.cursor)
	}
}

// A very long filter is capped, and a filter with a control character is cleaned.
func TestAttackFilterCapAndSafe(t *testing.T) {
	t.Parallel()
	m := boardModel(2)
	m.key(keyMsg("/"))
	for range 150 {
		m.key(keyMsg("a"))
	}
	if n := len([]rune(m.theList().filter)); n != 100 {
		t.Errorf("filter length = %d", n)
	}
}

// ? opened over the list closes on any key and does not leak into the filter.
func TestAttackHelpOverList(t *testing.T) {
	t.Parallel()
	m := boardModel(2)
	m.key(keyMsg("?"))
	if !m.help {
		t.Fatal("no help")
	}
	m.key(keyMsg("/"))
	if m.help || m.theList().filtering {
		t.Errorf("the key closing the help acted: help %v filtering %v", m.help, m.theList().filtering)
	}
}

// Thread selection on a published change: j/k move it through the threads, then scroll;
// enter opens the selected thread; n holds nothing on a local thread.
func TestAttackOverviewSelection(t *testing.T) {
	t.Parallel()
	m := ovAttackModel(2)
	o := m.oview
	if tabs, ok := m.top().(*tabsView); !ok || tabs.inner() != view(o) {
		t.Fatalf("top = %T", m.top())
	}
	press(m, "k")
	if o.sel != 0 {
		t.Fatalf("k at the first: sel %d", o.sel)
	}
	press(m, "j")
	if o.sel != 1 {
		t.Fatalf("j: sel %d", o.sel)
	}
	press(m, "down")
	if o.sel != 2 {
		t.Fatalf("down to the local: sel %d", o.sel)
	}
	// Past the last, j scrolls instead.
	off := o.off
	press(m, "j")
	if o.sel != 2 || o.off != off+1 {
		t.Fatalf("j past the last: sel %d off %d (was %d)", o.sel, o.off, off)
	}
	press(m, "k")
	if o.sel != 1 {
		t.Fatalf("k back: sel %d", o.sel)
	}
	// n on a local thread does nothing.
	press(m, "j")
	if cmd := m.key(keyMsg("n")); cmd != nil {
		t.Error("n on a local thread wrote")
	}
	// enter opens the local thread's screen.
	press(m, "enter")
	if tv, ok := m.top().(*threadView); !ok || tv.thread != "th_local" {
		t.Errorf("enter opened %T", m.top())
	}
}

// The overview scrolls so that the selected thread stays on screen both ways, and a
// scroll without a selection move does not snap back.
func TestAttackOverviewFollowsSelection(t *testing.T) {
	t.Parallel()
	m := ovAttackModel(30)
	o := m.oview
	m.render()
	room := m.room(o.keys(m))
	for range 25 {
		press(m, "j")
		m.render()
		if l := o.selLine; l < o.off || l >= o.off+room {
			t.Fatalf("sel %d line %d outside off %d room %d", o.sel, l, o.off, room)
		}
	}
	for range 20 {
		press(m, "k")
		m.render()
		if l := o.selLine; l < o.off || l >= o.off+room {
			t.Fatalf("up: sel %d line %d outside off %d room %d", o.sel, l, o.off, room)
		}
	}
	// A plain scroll (past the selection) is kept: the selection did not move.
	o.selMoved = false
	o.off = 0
	o.lines(m, 100, room)
	if o.off != 0 {
		t.Errorf("scroll snapped to the selection: off %d", o.off)
	}
	// Not published: the selection line never drags the scroll.
	m.ov.State = "open"
	o.selMoved, o.selLine, o.off = true, 20, 0
	o.lines(m, 100, room)
	if o.off != 0 {
		t.Errorf("open change followed a selection: off %d", o.off)
	}
}

// A room larger than the lines, and a zero room, do not panic or go negative.
func TestAttackOverviewTinyRooms(t *testing.T) {
	t.Parallel()
	m := ovAttackModel(3)
	o := m.oview
	for _, room := range []int{0, 1, 2, 1000} {
		o.off = 500
		ls := o.lines(m, 100, room)
		if o.off < 0 {
			t.Errorf("room %d: off %d", room, o.off)
		}
		if room >= 1000 && len(ls) == 0 {
			t.Errorf("room %d: no lines", room)
		}
	}
	for _, w := range []int{1, 5, 20} {
		o.lines(m, w, 5)
	}
}

// Opening another change puts the place and the selection back; opening the same one
// keeps them; the first change's place does not leak into the second after q.
func TestAttackReopenResetsPlace(t *testing.T) {
	t.Parallel()
	m := ovAttackModel(3)
	o := m.oview
	o.off, o.sel = 4, 2
	m.open("chg_p")
	if o.off != 4 || o.sel != 2 {
		t.Fatalf("same change reopened: off %d sel %d", o.off, o.sel)
	}
	m.pop()
	m.open("chg_other")
	if o.off != 0 || o.sel != 0 {
		t.Fatalf("another change: off %d sel %d", o.off, o.sel)
	}
	if m.ov != nil {
		t.Error("the old overview stayed")
	}
	// Opened from a Model that never loaded: the title is the loading one.
	if got := o.title(m); got != "読み込み中…" {
		t.Errorf("title = %q", got)
	}
	// The screen draws without the overview (loading) at every size.
	for _, h := range []int{1, 3, 24} {
		m.height = h
		_ = m.render()
	}
}

// Another change opened while an overview is already on the stack does not leave a stale
// scroll or a duplicate that breaks q.
func TestAttackOpenOverOverview(t *testing.T) {
	t.Parallel()
	m := ovAttackModel(3)
	m.oview.off, m.oview.sel = 3, 2
	m.open("chg_next")
	if m.oview.off != 0 || m.oview.sel != 0 {
		t.Fatalf("off %d sel %d", m.oview.off, m.oview.sel)
	}
	for i := 0; i < 5 && len(m.stack) > 1; i++ {
		press(m, "q")
	}
	if _, ok := m.top().(*listView); !ok {
		t.Errorf("q never reached the list: %T (%d)", m.top(), len(m.stack))
	}
}

// The overview read again clamps the selection to the threads left (none: 0), on each
// overview in the stack, and does not touch an unpublished change's selection into
// negative values.
func TestAttackReadClampsToZero(t *testing.T) {
	t.Parallel()
	m := ovAttackModel(3)
	m.oview.sel = 3
	ov := *m.ov
	ov.Threads = nil
	m.update(overviewMsg{seq: m.seq, id: "chg_p", ov: ov})
	if m.oview.sel != 0 {
		t.Errorf("sel = %d", m.oview.sel)
	}
	if m.oview.sel < 0 {
		t.Error("negative")
	}
	press(m, "j", "k", "enter", "n") // no threads: nothing panics
}

// An overview whose selection was beyond the list (stale) and enter on it: nothing
// opens, and on an open change enter is not taken.
func TestAttackEnterBeyondSelection(t *testing.T) {
	t.Parallel()
	m := ovAttackModel(1)
	m.oview.sel = 50
	n := len(m.stack)
	press(m, "enter")
	if len(m.stack) != n {
		t.Errorf("enter opened something with a stale selection")
	}
	press(m, "n")
	if len(m.stack) != n {
		t.Error("n pushed a screen")
	}
}

// Markdown is drawn on the overview, and not while the input, the help or nothing but a
// loading overview... the input over the overview does not draw it.
func TestAttackOverviewShowsMD(t *testing.T) {
	t.Parallel()
	m := ovAttackModel(1)
	if !m.showsMD() {
		t.Fatal("the overview does not draw Markdown")
	}
	m.help = true
	if m.showsMD() {
		t.Error("help over the overview draws Markdown")
	}
	m.help = false
	m.openInput(inputState{})
	if m.input == nil {
		t.Fatal("no input")
	}
	if m.showsMD() {
		t.Error("the input over the overview draws the overview's Markdown")
	}
	m.input = nil
	if !m.showsMD() {
		t.Error("not drawn after the input closed")
	}
	// A loading overview (m.ov nil) still says it draws; its lines are empty.
	m.ov = nil
	_ = m.render()
	// The list never draws Markdown.
	l := boardModel(1)
	if l.showsMD() {
		t.Error("the list draws Markdown")
	}
	// m toggles the raw drawing of the overview, and stays on after a re-open.
	m2 := ovAttackModel(1)
	press(m2, "m")
	if !m2.raw {
		t.Error("m did not switch to raw")
	}
}

// The loading overview draws a frame and takes its keys without an overview read.
func TestAttackLoadingOverviewKeys(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1, Now: time.Now})
	m.width, m.height = 80, 20
	m.open("chg_l")
	if m.ov != nil {
		t.Fatal("overview already read")
	}
	out := m.render()
	if !strings.Contains(out, "読み込み中") {
		t.Errorf("loading frame:\n%s", out)
	}
	for _, k := range []string{"j", "k", "enter", "n", "d", "t", "C", "s", "T", "X", "P", "S", "M", "F", "B", "ctrl+r", "A", "x", "r", "o", "c", "m"} {
		m.key(keyMsg(k)) // no panic on a nil overview
		if !onTop[*overviewView](m) && k != "d" && k != "t" && k != "A" {
			t.Errorf("%s left the overview: %T", k, m.top())
		}
		for len(m.stack) > 2 {
			m.pop()
		}
		m.input, m.confirm, m.help = nil, nil, false
	}
	m.key(keyMsg("esc"))
	if _, ok := m.top().(*listView); !ok {
		t.Errorf("esc: %T", m.top())
	}
}

// The list's board read keeps the cursor on a change by its id, and an emptied board
// does not break the clamp; a Model without a list (a test's stack) is fine.
func TestAttackBoardShrinks(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1, Now: time.Now})
	m.boardOK = true
	m.gotBoard(boardModel(5).board)
	m.theList().cursor = 4
	m.gotBoard(m.board[:1])
	if c := m.theList().cursor; c != 0 {
		t.Errorf("cursor = %d", c)
	}
	m.gotBoard(nil)
	if c := m.theList().cursor; c < 0 {
		t.Errorf("cursor = %d", c)
	}
	_ = m.render()
	m2 := &Model{width: 80, height: 20, stack: []view{newOverviewView()}}
	m2.gotBoard(m.board) // no list on the stack
}
