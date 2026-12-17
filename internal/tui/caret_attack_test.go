package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// noMark fails when an escape or the mark is left in what the screen shows.
func noMark(t *testing.T, v tea.View) {
	t.Helper()
	// The letters of the mark may show as plain text (a title from GitHub, its escape taken
	// out by termsafe, is drawn in the list since #206); only the escape itself must not be.
	if strings.Contains(v.Content, "\x1b_") || strings.Contains(v.Content, caretMark) {
		t.Fatalf("the mark is left in the screen: %q", v.Content)
	}
}

// inside fails when the cursor is off the width x height screen.
func inside(t *testing.T, v tea.View, w, h int) {
	t.Helper()
	if v.Cursor == nil {
		return
	}
	if v.Cursor.Y < 0 || v.Cursor.Y >= h || v.Cursor.X < 0 || v.Cursor.X > w {
		t.Fatalf("cursor (%d,%d) off a screen of %dx%d", v.Cursor.X, v.Cursor.Y, w, h)
	}
}

func key(m *Model, ks ...string) {
	for _, k := range ks {
		m.Update(keyMsg(k))
	}
}

// Moving the cursor back into a line (left, home) puts the terminal's cursor there, not at
// the end of the text.
func TestCaretAttackMidLine(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.openWholeComment()
	typeIn(m, "あいうえお")
	key(m, "left", "left")
	if got := caretBefore(t, m.View()); !strings.HasSuffix(got, "┃ あいう") {
		t.Errorf("after left x2: %q", got)
	}
	key(m, "home")
	if got := caretBefore(t, m.View()); !strings.HasSuffix(got, "┃ ") {
		t.Errorf("after home: %q", got)
	}
	// a wide character at the cursor: the cursor is before it, not in the middle.
	key(m, "right")
	if got := caretBefore(t, m.View()); !strings.HasSuffix(got, "┃ あ") {
		t.Errorf("after right: %q", got)
	}
	// up from line 2 to line 1 keeps the row right.
	typeIn(m, "\nxyz")
	v := m.View()
	row := v.Cursor.Y
	key(m, "up")
	v = m.View()
	if v.Cursor == nil || v.Cursor.Y != row-1 {
		t.Errorf("after up: %+v, row was %d", v.Cursor, row)
	}
	noMark(t, v)
}

// A line that fills the width wraps; the cursor goes on the wrapped row, at the right
// column, whatever the text.
func TestCaretAttackWrapped(t *testing.T) {
	t.Parallel()
	for _, text := range []string{strings.Repeat("a", 300), strings.Repeat("あ", 150), strings.Repeat("ab あ", 80)} {
		m := diffModel([]readmodel.DiffFile{sampleFile()})
		m.openWholeComment()
		typeIn(m, text)
		v := m.View()
		noMark(t, v)
		inside(t, v, m.width, m.height)
		if v.Cursor == nil {
			t.Fatalf("no cursor for %q", text[:6])
		}
		got := caretBefore(t, v)
		if !strings.HasSuffix(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(got), "┃")), string([]rune(text)[len([]rune(text))-1:])) &&
			!strings.HasSuffix(strings.TrimSpace(got), "┃") {
			t.Errorf("wrapped %q...: left of the cursor %q", text[:6], got)
		}
		// Going home moves the cursor up a row to the wrapped line's start.
		row := v.Cursor.Y
		key(m, "up")
		if v2 := m.View(); v2.Cursor == nil || v2.Cursor.Y >= row {
			t.Errorf("up on a wrapped line: %+v from row %d", v2.Cursor, row)
		}
	}
}

// Small terminals: the body is cut to the room; the cursor is never off the screen, never
// shown on a row that is not the input's.
func TestCaretAttackSmallScreen(t *testing.T) {
	t.Parallel()
	for h := 6; h <= 14; h++ {
		for _, w := range []int{20, 30, 80} {
			m := diffModel([]readmodel.DiffFile{sampleFile()})
			m.width, m.height = w, h
			m.openWholeComment()
			for i := range 12 {
				typeIn(m, "行"+itoa(i)+"\n")
			}
			typeIn(m, "末尾")
			v := m.View()
			noMark(t, v)
			inside(t, v, w, h)
			if v.Cursor != nil {
				if got := ansi.Strip(strings.Split(v.Content, "\n")[v.Cursor.Y]); !strings.Contains(got, "┃") {
					t.Errorf("%dx%d: cursor row %d is %q, not an input row", w, h, v.Cursor.Y, got)
				}
			}
			if n := strings.Count(v.Content, "\n") + 1; n > h {
				t.Errorf("%dx%d: %d lines", w, h, n)
			}
		}
	}
}

// A comment under a diff line (c), a reply, the confirmation's e: each input kind puts the
// cursor in the textarea, below the rows of the diff above it.
func TestCaretAttackLineComment(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.dview.cursor = 1
	cmd := m.openLineComment()
	_ = cmd
	if m.input == nil {
		t.Skipf("no line comment opened: %q", m.status)
	}
	typeIn(m, "あ")
	v := m.View()
	if got := caretBefore(t, v); !strings.HasSuffix(got, "┃ あ") {
		t.Errorf("left of the cursor %q", got)
	}
	inside(t, v, m.width, m.height)
	// The diff rows stay above, and the cursor is below the input's header rule.
	lines := strings.Split(v.Content, "\n")
	if v.Cursor.Y < 3 || v.Cursor.Y >= len(lines) {
		t.Errorf("row %d", v.Cursor.Y)
	}
}

// Closing the input, the preview, and the help over the input: no cursor.
func TestCaretAttackNoCursorWhenHidden(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.openWholeComment()
	typeIn(m, "x")
	if m.View().Cursor == nil {
		t.Fatal("no cursor in the input")
	}
	m.help = true
	if v := m.View(); v.Cursor != nil {
		t.Errorf("cursor %+v over the help", v.Cursor)
	} else {
		noMark(t, v)
	}
	m.help = false
	key(m, "ctrl+p")
	if v := m.View(); v.Cursor != nil {
		t.Errorf("cursor %+v in the preview", v.Cursor)
	} else {
		noMark(t, v)
	}
	key(m, "ctrl+p")
	if m.View().Cursor == nil {
		t.Error("no cursor after the preview closed")
	}
	// esc with text asks "discard? (y/N)": the cursor stays in the textarea or is hidden, but
	// after y it is gone.
	key(m, "esc")
	noMark(t, m.View())
	key(m, "y")
	if m.input != nil {
		t.Fatal("input still open")
	}
	if v := m.View(); v.Cursor != nil {
		t.Errorf("cursor %+v after the input closed", v.Cursor)
	}
}

// Text from GitHub that holds the mark's own bytes never moves the cursor or stays in the
// screen.
func TestCaretAttackForgedMarkInText(t *testing.T) {
	t.Parallel()
	forged := "\x1b_yugao-caret\x1b\\"
	m := boardModel(3)
	m.opt.Now = time.Now
	m.board[0].Head = "feat/" + "\x1b_yugao-caret\x1b\\" + "evil"
	m.board[1].Title = termsafe.TextOf(forged + "title")
	v := m.View()
	noMark(t, v)
	if v.Cursor != nil {
		t.Errorf("a forged mark put the cursor at %+v", v.Cursor)
	}
	// A filter typed with the mark's bytes: the real mark decides.
	m.opt.Now = time.Now
	m.key(keyMsg("/"))
	for _, r := range "\x1b_yugao-caret\x1b\\" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	v = m.View()
	// The typed letters may show (without the escape); an APC start never reaches the screen.
	if strings.Contains(v.Content, "\x1b_") || v.Cursor == nil {
		t.Errorf("cursor %+v, content %q", v.Cursor, v.Content)
	}
}

// A long filter wider than the screen: the cursor is still shown (on the row, inside the
// screen) or hidden, never off the screen.
func TestCaretAttackLongFilter(t *testing.T) {
	t.Parallel()
	m := boardModel(3)
	m.opt.Now = time.Now
	m.key(keyMsg("/"))
	typeIn(m, strings.Repeat("日本語", 60))
	v := m.View()
	noMark(t, v)
	inside(t, v, m.width, m.height)
	if v.Cursor == nil {
		t.Errorf("the cursor is hidden while a long filter is typed (the input method falls back to the corner)")
	}
}

// Filter text exactly the width of the line.
func TestCaretAttackFilterEdge(t *testing.T) {
	t.Parallel()
	for n := 100; n <= 125; n++ {
		m := boardModel(3)
		m.opt.Now = time.Now
		m.key(keyMsg("/"))
		typeIn(m, strings.Repeat("a", n))
		v := m.View()
		noMark(t, v)
		inside(t, v, m.width, m.height)
		if v.Cursor == nil {
			t.Errorf("n=%d: no cursor on a %d-wide screen", n, m.width)
		}
	}
}

// The dashboard's / line and the f screen's search, and the crossing screens' inputs.
func TestCaretAttackDashFilters(t *testing.T) {
	t.Parallel()
	c := filterModel(t, CrossOptions{Now: func() time.Time { return reposNow }, Auto: -1, Poll: -1, PlannedPoll: -1})
	if v := c.View(); v.Cursor != nil {
		t.Fatalf("cursor %+v on the dashboard", v.Cursor)
	}
	typeDash(c, "/")
	typeDash(c, "api")
	v := c.View()
	noMark(t, v)
	if v.Cursor == nil {
		t.Fatal("no cursor while / is typed")
	}
	if got := ansi.Strip(ansi.Truncate(strings.Split(v.Content, "\n")[v.Cursor.Y], v.Cursor.X, "")); !strings.HasSuffix(got, "api") {
		t.Errorf("left of the cursor %q", got)
	}
	inside2(t, v, 140, 40)
	c.Update(keyMsg("esc"))
	if v := c.View(); v.Cursor != nil {
		t.Errorf("cursor %+v after / closed", v.Cursor)
	}
	// f opens the pick screen: the cursor is in the search of the column only while typing.
	c.Update(keyMsg("f"))
	if v := c.View(); v.Cursor != nil {
		noMark(t, v)
		t.Logf("cursor %+v on the f screen before /", v.Cursor)
	}
	c.Update(keyMsg("/"))
	typeDash(c, "web")
	v = c.View()
	noMark(t, v)
	inside2(t, v, 140, 40)
	if v.Cursor == nil {
		t.Fatal("no cursor in the f screen's search")
	}
	if got := ansi.Strip(ansi.Truncate(strings.Split(v.Content, "\n")[v.Cursor.Y], v.Cursor.X, "")); !strings.HasSuffix(got, "/ web") {
		t.Errorf("f screen: left of the cursor %q", got)
	}
}

func inside2(t *testing.T, v tea.View, w, h int) {
	t.Helper()
	if v.Cursor == nil {
		return
	}
	if v.Cursor.Y < 0 || v.Cursor.Y >= h || v.Cursor.X < 0 || v.Cursor.X > w {
		t.Fatalf("cursor (%d,%d) off a screen of %dx%d", v.Cursor.X, v.Cursor.Y, w, h)
	}
}

// placeCaret: the first mark wins, a mark in the first line, a mark after a wide char and
// a styled prefix.
func TestCaretAttackPlaceCaret(t *testing.T) {
	t.Parallel()
	s, c := placeCaret(caretMark + "abc")
	if c == nil || c.X != 0 || c.Y != 0 || s != "abc" {
		t.Errorf("mark first: %q %+v", s, c)
	}
	s, c = placeCaret("あ\x1b[31mい\x1b[0m" + caretMark)
	if c == nil || c.X != 4 || c.Y != 0 {
		t.Errorf("styled wide: %q %+v", s, c)
	}
	s, c = placeCaret("a" + caretMark + "\n" + caretMark + "b")
	if c == nil || c.X != 1 || c.Y != 0 || strings.Contains(s, "yugao") {
		t.Errorf("two marks: %q %+v", s, c)
	}
	s, c = placeCaret("")
	if c != nil || s != "" {
		t.Errorf("empty: %q %+v", s, c)
	}
}
