package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
)

// navClock is a clock the tests move by hand.
type navClock struct{ t time.Time }

func (c *navClock) now() time.Time { return c.t }

// navModel is a model on the list of q's changes (as Run starts), its reads run by navPump.
func navModel(t *testing.T, q *fakeQuery) (*Model, *navClock) {
	t.Helper()
	clock := &navClock{t: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)}
	m := New(context.Background(), Options{Poll: -1, Review: noWrites{}, Query: q, Now: clock.now})
	m.width, m.height = 100, 40
	items, err := q.Board(context.Background(), me)
	if err != nil {
		t.Fatal(err)
	}
	m.gotBoard(items)
	return m, clock
}

// navPump runs cmd and what its messages give back, as Bubble Tea would (not the timers of
// the keys of two letters: typ does not run them).
func navPump(m *Model, cmd tea.Cmd) {
	var run func(cmd tea.Cmd, depth int)
	run = func(cmd tea.Cmd, depth int) {
		if cmd == nil || depth > 20 {
			return
		}
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				run(c, depth+1)
			}
		default:
			_, next := m.update(msg)
			run(next, depth+1)
		}
	}
	run(cmd, 0)
}

// typ presses keys, running what they start but the wait of a first letter.
func typ(m *Model, keys ...string) {
	for _, k := range keys {
		cmd := keyCmd(m, k)
		if m.mo.prefix != "" {
			continue // the first letter's timer
		}
		navPump(m, cmd)
	}
}

func twoChanges() *fakeQuery {
	q, _ := fakeFixture()
	c2 := newFakeChange("chg_fake0000002", "feat/y", "二つ目", "", nil,
		[]readmodel.DiffFile{sampleFile()}, map[string]string{"a.go": ""})
	q.changes = append(q.changes, c2)
	return q
}

// H goes back (ctrl+o does not), L goes forward, and the place gone back to has its cursor.
func TestNavBackAndForward(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "d", "j", "j", "j")
	cur := m.dview.cursor
	if !onTop[*diffView](m) || cur < 2 {
		t.Fatalf("diff: top %T cursor %d", m.top(), cur)
	}
	typ(m, "H")
	if !onTop[*overviewView](m) {
		t.Fatalf("H: top %T", m.top())
	}
	// ctrl+o no longer goes back (tui-open: it goes to a place given).
	typ(m, "ctrl+o")
	if !onTop[*overviewView](m) {
		t.Fatalf("ctrl+o went back: top %T", m.top())
	}
	typ(m, "H")
	if !onTop[*listView](m) || m.changeID != "" {
		t.Fatalf("H: top %T change %q", m.top(), m.changeID)
	}
	typ(m, "H")
	if !strings.Contains(m.status, "これより前の場所はありません") {
		t.Errorf("H at the first: status %q", m.status)
	}
	typ(m, "L", "L")
	if !onTop[*diffView](m) || m.changeID != "chg_fake0000001" || m.dview.cursor != cur {
		t.Fatalf("L L: top %T change %q cursor %d", m.top(), m.changeID, m.dview.cursor)
	}
	typ(m, "L")
	if !strings.Contains(m.status, "これより先の場所はありません") {
		t.Errorf("L at the last: status %q", m.status)
	}
}

// j/k rewrite the place's cursor and record nothing; moving after going back drops the
// places ahead.
func TestNavMovesDropTheWayAhead(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "d", "j", "j", "k")
	if n := len(m.nav.places); n != 3 {
		t.Fatalf("places %d, want 3 (list, overview, diff)", n)
	}
	typ(m, "H", "t")
	if n, pos := len(m.nav.places), m.nav.pos; n != 3 || pos != 2 || m.nav.places[2].kind != navThreads {
		t.Fatalf("places %d pos %d last %v", n, pos, m.nav.places[n-1].kind)
	}
	typ(m, "L")
	if !onTop[*commentsTab](m) || !strings.Contains(m.status, "これより先") {
		t.Errorf("L after a new move: top %T status %q", m.top(), m.status)
	}
}

// A diff recorded before it was read (no file: F's range is read after the key) is the same
// place once it is read on a file, so H then goes back to the place before it; a diff on
// another file is still a new place.
func TestNavDiffReadAfterTheKey(t *testing.T) {
	t.Parallel()
	var n navStack
	thread := navPlace{kind: navThread, change: "chg_1", thread: "th_1"}
	n.visit(thread)
	n.visit(navPlace{kind: navDiff, change: "chg_1"})
	n.visit(navPlace{kind: navDiff, change: "chg_1", file: "a.go", cursor: 2})
	if len(n.places) != 2 || n.pos != 1 || n.places[1].file != "a.go" || n.places[1].cursor != 2 {
		t.Fatalf("places %+v pos %d, want the thread and the diff on a.go", n.places, n.pos)
	}
	n.visit(navPlace{kind: navDiff, change: "chg_1", file: "b.go"})
	if len(n.places) != 3 || n.pos != 2 {
		t.Fatalf("another file: places %+v pos %d", n.places, n.pos)
	}
	n.keep(navPlace{kind: navDiff, change: "chg_1", file: "b.go", cursor: 5})
	if n.places[2].cursor != 5 {
		t.Errorf("keep on the same file: %+v", n.places[2])
	}
	// A file is never forgotten: the diff on a.go then one not read yet are two places.
	n.visit(navPlace{kind: navDiff, change: "chg_1"})
	if len(n.places) != 4 {
		t.Errorf("a diff not read after one on a file: places %+v", n.places)
	}
}

// The history keeps the last 100 places.
func TestNavKeepsAHundred(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter")
	for i := 0; i < 80; i++ {
		typ(m, "d", "1") // the diff's tab and back to the overview's
	}
	if n := len(m.nav.places); n != navMax || m.nav.pos != navMax-1 {
		t.Fatalf("places %d pos %d", n, m.nav.pos)
	}
	if p := m.nav.places[navMax-1]; p.kind != navOverview {
		t.Errorf("the last place %v", p.kind)
	}
}

// A place of a change closed since is passed over by H, and gh's list says it cannot be
// opened and does not go to it.
func TestNavClosedChange(t *testing.T) {
	t.Parallel()
	q := twoChanges()
	m, _ := navModel(t, q)
	typ(m, "enter")
	first := m.changeID
	typ(m, "esc", "j", "enter") // the list, the second change
	second := m.changeID
	if first == "" || second == "" || first == second {
		t.Fatalf("open %q then %q", first, second)
	}
	q.write(first, func(c *fakeChange) { c.ov.State = "closed" })
	items, _ := q.Board(context.Background(), me)
	m.gotBoard(items)
	typ(m, "H")
	if !onTop[*listView](m) {
		t.Fatalf("H: top %T", m.top())
	}
	typ(m, "H")
	if !onTop[*listView](m) || !strings.Contains(m.status, "この変更はもう開けません") {
		t.Fatalf("H over the closed change: top %T change %q status %q", m.top(), m.changeID, m.status)
	}
	typ(m, "g", "h")
	h, ok := m.top().(*historyView)
	if !ok {
		t.Fatalf("gh: top %T", m.top())
	}
	if s := screenOf(m); !strings.Contains(s, "もう開けません") {
		t.Errorf("the closed place is not marked:\n%s", s)
	}
	h.cur = 1 // the first change's overview
	typ(m, "enter")
	if !onTop[*historyView](m) || m.changeID != "" || !strings.Contains(m.status, "この変更はもう開けません") {
		t.Errorf("enter on the closed place: top %T change %q status %q", m.top(), m.changeID, m.status)
	}
	h.cur = 3 // the second change's overview
	typ(m, "enter")
	if !onTop[*overviewView](m) || m.changeID != second {
		t.Errorf("enter on the open place: top %T change %q", m.top(), m.changeID)
	}
}

// The list gone back to has the filter and the row it had; the diff, its scroll.
func TestNavRestoresFilterAndScroll(t *testing.T) {
	t.Parallel()
	q := twoChanges()
	m, _ := navModel(t, q)
	typ(m, "/", "y", "enter", "enter") // the filter "y": the second change alone
	if m.changeID != "chg_fake0000002" {
		t.Fatalf("open %q", m.changeID)
	}
	m.height = 8 // a diff taller than the screen
	typ(m, "d", "G")
	screenOf(m) // (the scroll is put where the cursor shows when drawn)
	off := m.dview.off
	if off == 0 {
		t.Fatal("the diff did not scroll")
	}
	typ(m, "esc", "esc", "esc") // the overview, the list, the filter cleared
	if l := m.theList(); l.filter != "" || !onTop[*listView](m) {
		t.Fatalf("filter %q top %T", l.filter, m.top())
	}
	typ(m, "H", "H", "H", "H") // the diff, the diff before G, the overview, the list
	if l := m.theList(); l.filter != "y" || l.sel != "chg_fake0000002" || !onTop[*listView](m) {
		t.Fatalf("H×4: filter %q sel %q top %T", l.filter, l.sel, m.top())
	}
	typ(m, "L", "L", "L")
	if !onTop[*diffView](m) || m.dview.off != off {
		t.Errorf("L L L: top %T off %d, want %d", m.top(), m.dview.off, off)
	}
}

// Typing in the list's filter takes H, L, g as letters.
func TestNavLettersInTheFilter(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "esc", "/", "H", "g", "g", "L")
	l := m.theList()
	if l.filter != "HggL" || !onTop[*listView](m) || m.mo.prefix != "" {
		t.Fatalf("filter %q top %T prefix %q", l.filter, m.top(), m.mo.prefix)
	}
}

// The second letter of gg comes within a second; later, the g begins a key again.
func TestMotionGGWaitsASecond(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	clock := &navClock{t: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)}
	m.opt.Now = clock.now
	press(m, "G")
	end := m.dview.cursor
	press(m, "g")
	if !strings.Contains(screenOf(m), "gg 先頭") {
		t.Errorf("the hint of g is not shown:\n%s", screenOf(m))
	}
	clock.t = clock.t.Add(1500 * time.Millisecond)
	press(m, "g")
	if m.dview.cursor != end || m.mo.prefix != "g" {
		t.Fatalf("g after 1.5s: cursor %d (end %d) prefix %q", m.dview.cursor, end, m.mo.prefix)
	}
	clock.t = clock.t.Add(500 * time.Millisecond)
	press(m, "g")
	if m.dview.cursor == end || m.mo.prefix != "" {
		t.Fatalf("gg: cursor %d prefix %q", m.dview.cursor, m.mo.prefix)
	}
	// The timer's end takes the hint away.
	press(m, "g")
	m.update(motionExpiredMsg{seq: m.mo.seq})
	if m.mo.prefix != "" || strings.Contains(screenOf(m), "gg 先頭") {
		t.Errorf("the first letter stays after its end: %q", m.mo.prefix)
	}
}

// :<line> goes to the head's line, or the nearest the diff shows.
func TestMotionColonLine(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	press(m, ":", "2", "0", "enter")
	if r := m.dview.rows[m.dview.cursor]; r.kind != rowLine || r.line.New != 20 {
		t.Fatalf(":20 on %+v", r)
	}
	press(m, ":", "1", "1", "enter")
	if r := m.dview.rows[m.dview.cursor]; r.line.New != 5 || !strings.Contains(m.status, "近い 5 行") {
		t.Fatalf(":11 on %+v status %q", r, m.status)
	}
	press(m, ":", "3", "esc")
	if m.mo.colon || m.dview.rows[m.dview.cursor].line.New != 5 {
		t.Errorf("esc: colon %v line %d", m.mo.colon, m.dview.rows[m.dview.cursor].line.New)
	}
}

// The footer says where H and L go: the kind alone on 80 columns, with what it shows from
// 100.
func TestNavFooter(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "d")
	m.width = 80
	if s := screenOf(m); !strings.Contains(s, "H ← 概要") || strings.Contains(s, "L →") {
		t.Errorf("80 columns:\n%s", s)
	}
	typ(m, "H")
	m.width = 120
	if s := screenOf(m); !strings.Contains(s, "H ← 一覧") || !strings.Contains(s, "L → 差分 a.go") {
		t.Errorf("120 columns:\n%s", s)
	}
}
