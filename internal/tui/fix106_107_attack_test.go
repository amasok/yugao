package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on #106 / #107: ctrl+f / ctrl+b on every scrolling screen, the cross-repo view's
// pageMove across the lines that are not rows, the registering screen's space while
// filtering on rows that cannot be chosen, and the inputs keeping their keys.

func manyThreadBody(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "line %03d of the comment\n", i)
	}
	return b.String()
}

func TestAttackDiffCtrlFBStopsAtTheEnds(t *testing.T) {
	t.Parallel()
	m := bigDiffModel(300, "x", 1, 0)
	d := m.dview
	room := m.room(m.diffKeysForTest())
	if room < 2 {
		t.Fatalf("room = %d", room)
	}
	press(m, "g", "g")
	if d.cursor != 0 {
		t.Fatalf("g: cursor %d", d.cursor)
	}
	press(m, "ctrl+b")
	if d.cursor != 0 {
		t.Fatalf("ctrl+b at the top: cursor %d", d.cursor)
	}
	press(m, "ctrl+f")
	if d.cursor != room {
		t.Fatalf("ctrl+f: cursor %d, want %d", d.cursor, room)
	}
	press(m, "ctrl+b")
	if d.cursor != 0 {
		t.Fatalf("ctrl+b: cursor %d, want 0", d.cursor)
	}
	for range 400 {
		press(m, "ctrl+f")
		_ = m.render()
	}
	last := len(d.rows) - 1
	if d.cursor != last {
		t.Fatalf("ctrl+f at the end: cursor %d, want %d", d.cursor, last)
	}
	press(m, "ctrl+b")
	if d.cursor != last-room {
		t.Fatalf("ctrl+b from the end: cursor %d, want %d", d.cursor, last-room)
	}
}

// diffKeysForTest is the keys line the diff screen's room is counted with.
func (m *Model) diffKeysForTest() string { return m.dview.keys(m) }

func TestAttackResponseCtrlFBPagesAndStops(t *testing.T) {
	t.Parallel()
	th := lineThread("th_LONG0000001", "RIGHT", 3, 4, false,
		readmodel.Comment{ID: "cm_1", AuthorKind: "user", Author: "user:tui", Body: termsafe.Text(manyThreadBody(120))})
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	rv := &responseView{thread: th.ID}
	m.pushView(rv)
	_ = m.render()
	room := m.room(m.respKeys(m.findThread(th.ID)))
	lines := rv.respLines(m, *m.findThread(th.ID), max(m.width, 20))
	max0 := len(lines) - room
	if max0 < 2*room {
		t.Skipf("not enough lines (%d) for room %d", len(lines), room)
	}
	press(m, "ctrl+b")
	_ = m.render()
	if rv.off != 0 {
		t.Fatalf("ctrl+b at the top: off %d", rv.off)
	}
	press(m, "ctrl+f")
	_ = m.render()
	if rv.off != room {
		t.Fatalf("ctrl+f: off %d, want %d", rv.off, room)
	}
	for range 50 {
		press(m, "ctrl+f")
		_ = m.render()
	}
	if rv.off != max0 {
		t.Fatalf("ctrl+f at the end: off %d, want %d", rv.off, max0)
	}
	// One ctrl+b from the end goes back a full screen at once (no slack stored past the end).
	press(m, "ctrl+b")
	_ = m.render()
	if rv.off != max0-room {
		t.Fatalf("ctrl+b from the end: off %d, want %d", rv.off, max0-room)
	}
	// Even without drawing between the keys, going past the end does not strand ctrl+b.
	for range 50 {
		press(m, "ctrl+f")
	}
	press(m, "ctrl+b")
	_ = m.render()
	if rv.off > max0 {
		t.Fatalf("off %d past the end %d", rv.off, max0)
	}
}

// The publish confirmation screen pages with ctrl+f / ctrl+b and stops at both ends.
func TestAttackPublishCtrlFBPagesAndStops(t *testing.T) {
	t.Parallel()
	var names []string
	for i := range 60 {
		names = append(names, fmt.Sprintf("someone%02d", i))
	}
	f := newRevFixture(t, names...)
	r := start(t, f.options())
	openPublish(r)
	r.waitFor("someone00")
	r.key("ctrl+b")
	time.Sleep(100 * time.Millisecond)
	if s := r.screen(); !strings.Contains(s, "someone00") {
		t.Fatalf("ctrl+b at the top scrolled:\n%s", s)
	}
	r.key("ctrl+f")
	r.waitUntil("a page down", 2*time.Second, func(s string) bool { return !strings.Contains(s, "someone00") && strings.Contains(s, "someone") })
	for range 20 {
		r.key("ctrl+f")
	}
	r.waitFor("a.go の 3 行と 4 行を変える")
	r.key("ctrl+b")
	r.waitUntil("a page up from the end", 2*time.Second, func(s string) bool { return !strings.Contains(s, "a.go の 3 行と 4 行を変える") })
	for range 20 {
		r.key("ctrl+b")
	}
	r.waitFor("someone00")
}

// The send screen: ctrl+f / ctrl+b scroll it, and what shows keeps the cursor's row (the
// screen follows the cursor, so a page is as far as the cursor's row lets it).
func TestAttackSendCtrlFBScrolls(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.Update(winSize(100, 20))
	pv := readmodel.RespondPreview{Repo: "o/r", Number: 1, Viewer: "me", Head: "feat/x", LocalOID: "aaaaaaaaaaaa", GitHubOID: "aaaaaaaaaaaa"}
	for i := range 60 {
		pv.Reviewers = append(pv.Reviewers, readmodel.RespondReviewer{Login: fmt.Sprintf("rev%02d", i), Selected: false})
	}
	ss := respSend(pv)
	m.pushView(ss)
	_ = m.render()
	room := m.room(ss.keys(m))
	// Walk the cursor to the last row, then page up and down.
	press(m, "G")
	for range 70 {
		press(m, "j")
		_ = m.render()
	}
	_ = m.render()
	bottom := ss.off
	if bottom == 0 {
		t.Fatalf("the screen did not scroll to the last row (room %d)", room)
	}
	// ctrl+b / ctrl+f scroll the whole text on the right (sendall.go), not the list: the
	// list keeps the cursor's row.
	ss.sel = 0
	ss.resp.Replies = []readmodel.RespondItem{{ThreadID: "t1", Label: "a.go:1", Kind: "reply", CanSend: true,
		Body: strings.Repeat("line\n", 200)}}
	_ = m.render()
	press(m, "ctrl+f")
	_ = m.render()
	if ss.toff == 0 || ss.sel != 0 {
		t.Fatalf("ctrl+f: text off %d, row %d", ss.toff, ss.sel)
	}
	down := ss.toff
	press(m, "ctrl+b")
	_ = m.render()
	if ss.toff >= down {
		t.Fatalf("ctrl+b did not scroll the text up: %d (was %d)", ss.toff, down)
	}
}

func TestAttackAskCtrlFBStopsAtTheEnds(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.Update(winSize(100, 30))
	v := &askView{}
	m.pushView(v)
	m.aq.phase = askAnswered
	m.aq.answer.Text = manyThreadBody(200)
	_ = m.render()
	room := m.room(v.keys(m))
	for range 100 {
		v.key(m, "ctrl+f")
		_ = m.render()
	}
	end := v.off
	if end <= room {
		t.Fatalf("end %d, room %d", end, room)
	}
	v.key(m, "ctrl+f")
	_ = m.render()
	if v.off != end {
		t.Fatalf("ctrl+f past the end moved: %d -> %d", end, v.off)
	}
	v.key(m, "ctrl+b")
	_ = m.render()
	if v.off != end-room {
		t.Fatalf("ctrl+b: off %d, want %d", v.off, end-room)
	}
}

func TestAttackPreviewCtrlFBStopsAtTheEnds(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for i := range 300 {
		fmt.Fprintf(&b, "paragraph %d\n\n", i)
	}
	m := fakePreview(t, "base\n", b.String())
	p := m.pview
	last := len(p.doc.Blocks) - 1
	if last < 100 {
		t.Fatalf("blocks = %d", last+1)
	}
	press(m, "ctrl+b")
	if p.block != 0 {
		t.Fatalf("ctrl+b at the top: block %d", p.block)
	}
	press(m, "ctrl+f")
	_ = m.render()
	one := p.block
	if one < 2 {
		t.Fatalf("ctrl+f moved to block %d", one)
	}
	press(m, "ctrl+f")
	_ = m.render()
	if p.block <= one {
		t.Fatalf("second ctrl+f did not move: %d -> %d", one, p.block)
	}
	press(m, "ctrl+b")
	_ = m.render()
	if p.block != one {
		t.Fatalf("ctrl+b did not come back: block %d, want %d", p.block, one)
	}
	for range 100 {
		press(m, "ctrl+f")
		_ = m.render()
	}
	if p.block != last {
		t.Fatalf("ctrl+f at the end: block %d, want %d", p.block, last)
	}
	press(m, "ctrl+f")
	if p.block != last {
		t.Fatalf("ctrl+f past the end: block %d", p.block)
	}
	press(m, "ctrl+b")
	if p.block >= last {
		t.Fatalf("ctrl+b from the end stayed at %d", p.block)
	}
	for range 100 {
		press(m, "ctrl+b")
		_ = m.render()
	}
	if p.block != 0 {
		t.Fatalf("ctrl+b at the top: block %d", p.block)
	}
}

func TestAttackPreviewPagingOnEmptyAndTinyScreens(t *testing.T) {
	t.Parallel()
	for _, head := range []string{"", "\n\n\n", "x"} {
		for _, sz := range [][2]int{{0, 0}, {1, 1}, {20, 6}, {120, 40}} {
			m := fakePreview(t, "base\n", head)
			m.Update(winSize(sz[0], sz[1]))
			press(m, "ctrl+f", "ctrl+b", "ctrl+f", "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u")
			_ = m.render()
		}
	}
}

// The comment's input keeps ctrl+f / ctrl+b / ctrl+d: the screen under it does not move.
func TestAttackInputKeepsPagingKeys(t *testing.T) {
	t.Parallel()
	m := fullModel()
	m.Update(winSize(100, 20))
	cursorTo(m, "1")
	press(m, "c")
	if m.input == nil {
		t.Fatalf("no input: %q", m.status)
	}
	press(m, "a", "b", "c")
	d := m.dview
	cur, off := d.cursor, d.off
	val := m.input.ta.Value()
	for _, k := range []string{"ctrl+f", "ctrl+b"} {
		press(m, k)
		if m.input == nil {
			t.Fatalf("%s closed the input", k)
		}
		if d.cursor != cur || d.off != off {
			t.Fatalf("%s moved the diff under the input: cursor %d->%d off %d->%d", k, cur, d.cursor, off, d.off)
		}
		if got := m.input.ta.Value(); got != val {
			t.Fatalf("%s changed the text: %q -> %q", k, val, got)
		}
	}
	press(m, "ctrl+d", "ctrl+d")
	if m.input == nil || d.cursor != cur || d.off != off {
		t.Fatalf("ctrl+d: input %v cursor %d->%d", m.input != nil, cur, d.cursor)
	}
	_ = m.render()
}

// While typing the / filter of the list and the cross view, the paging keys neither move
// nor type, and ↑/↓ on an empty list do not break the cursor.
func TestAttackListFilterEmptyArrows(t *testing.T) {
	t.Parallel()
	m := boardModel(5)
	m.opt.Now = time.Now
	m.key(keyMsg("/"))
	for _, r := range "zzzz" {
		m.key(keyMsg(string(r)))
	}
	m.key(keyDown)
	m.key(keyUp)
	m.key(keyDown)
	m.key(keyMsg("ctrl+f"))
	m.key(keyMsg("ctrl+b"))
	if m.theList().cursor < 0 {
		t.Fatalf("cursor = %d", m.theList().cursor)
	}
	_ = m.renderView(m.theList())
	m.key(keyMsg("backspace"))
	m.key(keyMsg("backspace"))
	m.key(keyMsg("backspace"))
	m.key(keyMsg("backspace"))
	m.key(keyMsg("enter"))
	if m.theList().cursor < 0 || m.theList().cursor > 4 {
		t.Fatalf("cursor = %d after clearing", m.theList().cursor)
	}
	_ = m.renderView(m.theList())
}

func TestAttackPageMoveEmpty(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u"} {
		if got := pageMove(0, 0, 10, key); got != 0 {
			t.Errorf("pageMove(0, 0, 10, %q) = %d", key, got)
		}
		if got := pageMove(0, 1, 10, key); got != 0 {
			t.Errorf("pageMove(0, 1, 10, %q) = %d", key, got)
		}
	}
	// A cursor already past the rows (the rows shrank) comes back inside them.
	for _, key := range []string{"ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u"} {
		if got := pageMove(50, 5, 10, key); got < 0 || got > 4 {
			t.Errorf("pageMove(50, 5, 10, %q) = %d", key, got)
		}
	}
}

func TestAttackPickSpaceWhileFilteringOnRowsThatCannotBeChosen(t *testing.T) {
	t.Parallel()
	c := &CrossModel{width: 120, height: 30, pick: &regPickState{
		list: []app.Candidate{
			{Name: "api", GitHub: "o/api", Registered: true},
			{Name: "web", GitHub: "o/web"},
		},
		chosen: map[string]bool{},
	}}
	p := c.pick
	c.pickKey(keyMsg("/"))
	// A registered row cannot be chosen, whatever the cursor does.
	c.pickKey(keyMsg(" "))
	if len(p.chosen) != 0 {
		t.Fatalf("a registered row was chosen: %v", p.chosen)
	}
	// 0 rows: space, arrows and paging keys do nothing and do not panic.
	for _, r := range "nomatch" {
		c.pickKey(keyMsg(string(r)))
	}
	for _, k := range []string{" ", "ctrl+f", "ctrl+b"} {
		c.pickKey(keyMsg(k))
	}
	c.pickKey(keyDown)
	c.pickKey(keyUp)
	c.pickKey(keyDown)
	c.pickKey(keyMsg(" "))
	if len(p.chosen) != 0 || p.cursor < 0 {
		t.Fatalf("chosen %v cursor %d on no rows", p.chosen, p.cursor)
	}
	_ = c.renderPick()
	// Clearing the filter brings the rows back with the cursor on a row.
	for range "nomatch" {
		c.pickKey(keyMsg("backspace"))
	}
	if p.cursor != 0 {
		t.Fatalf("cursor %d after clearing the filter", p.cursor)
	}
	c.pickKey(keyDown)
	c.pickKey(keyMsg(" "))
	if !p.chosen["web"] || len(p.chosen) != 1 {
		t.Fatalf("chosen = %v, want web", p.chosen)
	}
	// enter, then the screen keeps what was chosen; space off the filter still works.
	c.pickKey(keyMsg("enter"))
	c.pickKey(keyMsg(" "))
	_ = c.renderPick()
}

func TestAttackPickPagesOnRegisteredAndEmpty(t *testing.T) {
	t.Parallel()
	c := newPickModel()
	for _, k := range []string{"ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", " ", "j", "k"} {
		c.pickKey(keyMsg(k))
	}
	_ = c.renderPick()
	if c.pick.cursor < -1 {
		t.Fatalf("cursor %d", c.pick.cursor)
	}
	// Tiny terminals.
	var names []string
	for i := range 30 {
		names = append(names, fmt.Sprintf("r%02d", i))
	}
	for _, sz := range [][2]int{{0, 0}, {1, 1}, {20, 6}} {
		c := newPickModel(names...)
		c.width, c.height = sz[0], sz[1]
		c.pickKey(keyMsg("/"))
		for _, k := range []string{"ctrl+f", "ctrl+b", " ", "down", "up"} {
			c.pickKey(keyMsg(k))
		}
		c.pickKey(keyMsg("esc"))
		for _, k := range []string{"ctrl+f", "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u"} {
			c.pickKey(keyMsg(k))
		}
		_ = c.renderPick()
	}
}

// crossLayoutModel is a view of nChange changes (over a few repositories), then nQuiet
// repositories without changes (under a rule), then the others' PRs heading: lines that
// are rows are mixed with lines that are not.
func crossLayoutModel(nChange, nQuiet int) *CrossModel {
	c := newCrossAll(context.Background(), CrossOptions{Now: func() time.Time { return time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC) }})
	c.width, c.height = 120, 20
	c.regOK = true
	now := c.opt.Now()
	for i := range 3 {
		name := fmt.Sprintf("busy%d", i)
		cr := readmodel.CrossRepo{Name: name, Status: readmodel.CrossOK, ReadAt: now}
		for j := range nChange {
			if j%3 != i {
				continue
			}
			cr.Rows = append(cr.Rows, readmodel.CrossRow{Repo: name, ChangeID: fmt.Sprintf("c%d_%d", i, j), Head: termsafe.Text(fmt.Sprintf("feat/%d", j)), Base: "main",
				Title: "t", Turn: "user", State: "open", Updated: now.Add(-time.Duration(j) * time.Minute)})
		}
		c.reg.Repos = append(c.reg.Repos, app.RegisteredRepo{Name: name})
		c.repos[name] = cr
	}
	for i := range nQuiet {
		name := fmt.Sprintf("quiet%02d", i)
		c.reg.Repos = append(c.reg.Repos, app.RegisteredRepo{Name: name})
		c.repos[name] = readmodel.CrossRepo{Name: name, Status: readmodel.CrossOK, ReadAt: now}
	}
	// The headings are rows (cross-organize design.md 1.2): a section of notes only, between
	// the rows, keeps lines that are not rows in the middle.
	c.reg.Worktrees = ".worktrees"
	c.planned = &readmodel.StatusPlanned{State: readmodel.PlannedOK, Notes: []readmodel.PlannedNote{{Repo: "busy0", Text: "note"}}}
	return c
}

func TestAttackCrossPageMoveAcrossHeadings(t *testing.T) {
	t.Parallel()
	c := crossLayoutModel(25, 30)
	w := max(c.width, 20)
	items, lines := c.layout(w)
	if len(items) < 50 {
		t.Fatalf("items = %d", len(items))
	}
	lineOf := make([]int, len(items))
	nonRows := 0
	for i, l := range lines {
		if l.item >= 0 {
			lineOf[l.item] = i
		} else {
			nonRows++
		}
	}
	if nonRows < 2 {
		t.Fatalf("expected headings between the rows, got %d non-row lines", nonRows)
	}
	for _, key := range []string{"ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u"} {
		step := pageStep(c.room(c.viewKeys()), key)
		for cur := range items {
			c.cursor = cur
			got := c.pageMove(key)
			if got < 0 || got >= len(items) {
				t.Fatalf("%s from %d: got %d (items %d)", key, cur, got, len(items))
			}
			sel := lineOf[cur]
			want := cur
			if step > 0 {
				best := -1
				for i := range items {
					if lineOf[i] > sel && lineOf[i] <= sel+step {
						best = i
					}
				}
				switch {
				case best >= 0:
					want = best
				case cur+1 < len(items):
					want = cur + 1
				}
			} else {
				best := -1
				for i := len(items) - 1; i >= 0; i-- {
					if lineOf[i] < sel && lineOf[i] >= sel+step {
						best = i
					}
				}
				switch {
				case best >= 0:
					want = best
				case cur > 0:
					want = cur - 1
				}
			}
			if got != want {
				t.Fatalf("%s from row %d (line %d, step %d): got %d, want %d", key, cur, sel, step, got, want)
			}
			if (step > 0 && got < cur) || (step < 0 && got > cur) {
				t.Fatalf("%s from %d went the wrong way: %d", key, cur, got)
			}
		}
	}
}

func TestAttackCrossPagingKeysReachBothEnds(t *testing.T) {
	t.Parallel()
	c := crossLayoutModel(25, 30)
	items, _ := c.layout(max(c.width, 20))
	c.cursor = 0
	for range 200 {
		c.key(keyMsg("ctrl+f"))
		_ = c.View()
	}
	if c.cursor != len(items)-1 {
		t.Fatalf("ctrl+f: cursor %d, want %d", c.cursor, len(items)-1)
	}
	if want := items[c.cursor].key(); c.selKey != want {
		t.Fatalf("selKey = %q, want %q", c.selKey, want)
	}
	for range 200 {
		c.key(keyMsg("ctrl+b"))
		_ = c.View()
	}
	if c.cursor != 0 {
		t.Fatalf("ctrl+b: cursor %d, want 0", c.cursor)
	}
	// Half pages make progress too (a room of 1 or 2 lines still moves a row).
	for _, h := range []int{6, 7, 8} {
		c := crossLayoutModel(25, 30)
		c.height = h
		c.cursor = 0
		for range 300 {
			c.key(keyMsg("ctrl+d"))
		}
		if c.cursor != len(items)-1 {
			t.Fatalf("height %d: ctrl+d reached %d, want %d", h, c.cursor, len(items)-1)
		}
	}
}

func TestAttackCrossPagingEmptyAndFiltered(t *testing.T) {
	t.Parallel()
	// Not read yet, and no repository: nothing to move, nothing breaks.
	c := newCrossAll(context.Background(), CrossOptions{})
	for _, k := range []string{"ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u"} {
		c.key(keyMsg(k))
		_ = c.View()
		if c.cursor != 0 {
			t.Fatalf("%s on nothing: cursor %d", k, c.cursor)
		}
	}
	c.regOK = true
	for _, k := range []string{"ctrl+f", "ctrl+b"} {
		c.key(keyMsg(k))
		_ = c.View()
		if c.cursor != 0 {
			t.Fatalf("%s on an empty registry: cursor %d", k, c.cursor)
		}
	}
	// Typing the filter: the paging keys neither move nor type; ↑/↓ on no match are safe.
	c = crossLayoutModel(25, 30)
	c.key(keyMsg("/"))
	for _, r := range "nomatchatall" {
		c.key(keyMsg(string(r)))
	}
	for _, k := range []string{"ctrl+f", "ctrl+b", "ctrl+d"} {
		c.key(keyMsg(k))
	}
	c.key(keyDown)
	c.key(keyUp)
	c.key(keyDown)
	if c.filter != "nomatchatall" || !c.filtering || c.cursor < 0 {
		t.Fatalf("filter %q filtering %v cursor %d", c.filter, c.filtering, c.cursor)
	}
	_ = c.View()
	c.key(keyMsg("esc"))
	if c.cursor < 0 {
		t.Fatalf("cursor %d after esc", c.cursor)
	}
	_ = c.View()
}
