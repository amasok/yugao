package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/mdrender"
	"github.com/amasok/yugao/internal/readmodel"
)

// A block longer than a screen (a long code block): ctrl+f and ctrl+d still go to the
// next block instead of staying on it (review of #107).
func TestPreviewPagesPastALongBlock(t *testing.T) {
	t.Parallel()
	src := "a\n\n```\n" + strings.Repeat("x\n", 200) + "```\n\nb\n"
	doc, err := mdrender.NewDoc([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"ctrl+f", "ctrl+d"} {
		m := diffModel([]readmodel.DiffFile{{Path: "a.md", Status: "modified"}})
		m.height = 14 // a screen much shorter than the block
		m.pview = &previewView{path: "a.md", doc: doc}
		m.pushView(m.pview)
		screenOf(m)
		m.key(keyMsg("j")) // onto the code block
		screenOf(m)
		code := m.pview.block
		m.key(keyMsg(key))
		screenOf(m)
		if m.pview.block == code {
			t.Errorf("%s stayed on the long block %d", key, code)
		}
	}
}

// #107: ctrl+f / ctrl+b move a screen down / up (ctrl+d / ctrl+u half of one) on the
// scrolling screens and the lists of rows; the lists stop at the ends; inputs keep them.

func TestPageStep(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		key  string
		room int
		want int
	}{
		{"ctrl+f", 10, 10}, {"ctrl+b", 10, -10}, {"ctrl+d", 10, 5}, {"ctrl+u", 10, -5},
		{"ctrl+d", 1, 1}, {"ctrl+u", 1, -1}, {"ctrl+f", 0, 1}, {"j", 10, 0},
	} {
		if got := pageStep(tc.room, tc.key); got != tc.want {
			t.Errorf("pageStep(%d, %q) = %d, want %d", tc.room, tc.key, got, tc.want)
		}
	}
}

func TestListPagesAndStopsAtTheEnds(t *testing.T) {
	t.Parallel()
	m := boardModel(50)
	room := m.theList().room(m)
	if room < 2 || room >= 50 {
		t.Fatalf("room = %d", room)
	}
	m.key(keyMsg("ctrl+f"))
	if m.theList().cursor != room {
		t.Fatalf("ctrl+f: cursor %d, want %d", m.theList().cursor, room)
	}
	if rows := m.theList().rows(m); m.theList().sel != rows[room].item.ID {
		t.Fatalf("sel = %q, want %q", m.theList().sel, rows[room].item.ID)
	}
	m.key(keyMsg("ctrl+u"))
	if m.theList().cursor != room-room/2 {
		t.Fatalf("ctrl+u: cursor %d, want %d", m.theList().cursor, room-room/2)
	}
	m.key(keyMsg("ctrl+d"))
	if m.theList().cursor != room {
		t.Fatalf("ctrl+d: cursor %d, want %d", m.theList().cursor, room)
	}
	for range 10 {
		m.key(keyMsg("ctrl+f"))
	}
	if m.theList().cursor != 49 {
		t.Fatalf("ctrl+f at the end: cursor %d, want 49", m.theList().cursor)
	}
	m.key(keyMsg("ctrl+b"))
	if m.theList().cursor != 49-room {
		t.Fatalf("ctrl+b: cursor %d, want %d", m.theList().cursor, 49-room)
	}
	for range 10 {
		m.key(keyMsg("ctrl+b"))
	}
	if m.theList().cursor != 0 {
		t.Fatalf("ctrl+b at the top: cursor %d, want 0", m.theList().cursor)
	}
	// The cursor shows after paging (render scrolls to it).
	m.opt.Now = time.Now
	m.key(keyMsg("ctrl+f"))
	m.key(keyMsg("ctrl+f"))
	if s := m.renderView(m.theList()); !strings.Contains(s, "▶") {
		t.Fatalf("cursor not shown after paging:\n%s", s)
	}
}

func TestListPagingKeysDoNothingWhileFiltering(t *testing.T) {
	t.Parallel()
	m := boardModel(50)
	m.key(keyMsg("/"))
	m.key(keyMsg("ctrl+f"))
	m.key(keyMsg("ctrl+d"))
	if !m.theList().filtering || m.theList().filter != "" || m.theList().cursor != 0 {
		t.Fatalf("filtering %v filter %q cursor %d", m.theList().filtering, m.theList().filter, m.theList().cursor)
	}
}

func TestPickPagesAndStopsAtTheEnds(t *testing.T) {
	t.Parallel()
	var names []string
	for i := range 60 {
		names = append(names, "r"+itoa(100+i))
	}
	c := newPickModel(names...)
	p := c.pick
	room := c.pickRoom()
	if room < 2 || room >= 60 {
		t.Fatalf("room = %d", room)
	}
	c.pickKey(keyMsg("ctrl+f"))
	if p.cursor != room {
		t.Fatalf("ctrl+f: cursor %d, want %d", p.cursor, room)
	}
	c.pickKey(keyMsg("ctrl+u"))
	if p.cursor != room-room/2 {
		t.Fatalf("ctrl+u: cursor %d, want %d", p.cursor, room-room/2)
	}
	for range 10 {
		c.pickKey(keyMsg("ctrl+f"))
	}
	if p.cursor != 59 {
		t.Fatalf("ctrl+f at the end: cursor %d", p.cursor)
	}
	for range 10 {
		c.pickKey(keyMsg("ctrl+b"))
	}
	if p.cursor != 0 {
		t.Fatalf("ctrl+b at the top: cursor %d", p.cursor)
	}
	// While typing the filter, they neither move nor type.
	c.pickKey(keyMsg("/"))
	c.pickKey(keyMsg("ctrl+f"))
	if p.cursor != 0 || p.filter != "" || !p.filtering {
		t.Fatalf("while filtering: cursor %d filter %q filtering %v", p.cursor, p.filter, p.filtering)
	}
}

func TestAskAnswerPages(t *testing.T) {
	t.Parallel()
	v := &askView{}
	m := &Model{width: 100, height: 30, stack: append(stackOf(scrList), v)}
	m.aq.phase = askAnswered
	room := m.room(v.keys(m))
	v.key(m, "ctrl+f")
	if v.off != room {
		t.Fatalf("ctrl+f: off %d, want %d", v.off, room)
	}
	v.key(m, "ctrl+f")
	v.key(m, "ctrl+b")
	if v.off != room {
		t.Fatalf("ctrl+b: off %d, want %d", v.off, room)
	}
	v.key(m, "ctrl+b")
	v.key(m, "ctrl+b")
	if v.off != 0 {
		t.Fatalf("ctrl+b at the top: off %d", v.off)
	}
}

func TestCrossPagesToTheEnds(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	r := startCross(t, cf.options())
	r.waitFor("まだ登録したリポジトリがありません")
	r.key("a")
	r.waitFor("web")
	r.key("ctrl+f", " ", "ctrl+b", " ") // the registering screen pages too: web, then repo
	r.waitFor("選んだもの 2")
	r.key("enter")
	r.waitFor("データなし")
	r.key("home", "ctrl+f")
	// The last row is the others' heading: the headings are rows too (cross-organize
	// design.md 3 章).
	r.waitUntil("the last row", screenWait, func(s string) bool { return strings.Contains(s, "▶▾ ほかの人の PR") })
	r.key("ctrl+b")
	r.waitUntil("the first row", 2*time.Second, func(s string) bool { return !strings.Contains(s, "▶ web") && strings.Contains(s, "▶") })
}
