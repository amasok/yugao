package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
)

// typeKeys types s into m one rune at a time, "\n" as enter.
func typeIn(m *Model, s string) {
	for _, r := range s {
		if r == '\n' {
			m.Update(keyMsg("enter"))
			continue
		}
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// caretBefore is what the screen shows on the cursor's row to the left of the cursor
// (issue #207: the input method shows the text being converted there).
func caretBefore(t *testing.T, v tea.View) string {
	t.Helper()
	if v.Cursor == nil {
		t.Fatal("no cursor on a screen with an input")
	}
	if strings.Contains(v.Content, caretMark) {
		t.Fatalf("the mark is left in the screen: %q", v.Content)
	}
	lines := strings.Split(v.Content, "\n")
	y, x := v.Cursor.Y, v.Cursor.X
	if y < 0 || y >= len(lines) {
		t.Fatalf("cursor row %d of %d lines", y, len(lines))
	}
	return ansi.Strip(ansi.Truncate(lines[y], x, ""))
}

// The terminal's cursor is where the comment is typed: after wide characters, on the
// next line after enter, and on the last line once the textarea scrolls.
func TestCaretFollowsTheCommentInput(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	if v := m.View(); v.Cursor != nil {
		t.Fatalf("cursor %+v on a screen without an input", v.Cursor)
	}
	m.openWholeComment()
	if m.input == nil || m.input.ta.VirtualCursor() {
		t.Fatalf("input %v: the textarea draws its own cursor", m.input)
	}
	if got := caretBefore(t, m.View()); !strings.HasSuffix(got, "┃ ") {
		t.Errorf("empty input: left of the cursor %q", got)
	}
	typeIn(m, "あいう")
	if got := caretBefore(t, m.View()); !strings.HasSuffix(got, "┃ あいう") {
		t.Errorf("after wide characters: left of the cursor %q", got)
	}
	v := m.View()
	row := v.Cursor.Y
	typeIn(m, "\nb")
	v = m.View()
	if got := caretBefore(t, v); !strings.HasSuffix(got, "┃ b") || v.Cursor.Y != row+1 {
		t.Errorf("after enter: row %d (was %d), left of the cursor %q", v.Cursor.Y, row, got)
	}
	for i := range 30 {
		typeIn(m, "\n行"+itoa(i))
	}
	v = m.View()
	if got := caretBefore(t, v); !strings.HasSuffix(got, "┃ 行29") {
		t.Errorf("after scrolling: left of the cursor %q", got)
	}
	if v.Cursor.Y >= m.height {
		t.Errorf("cursor row %d off a screen of %d", v.Cursor.Y, m.height)
	}
	// ctrl+p shows the body drawn: no textarea, no cursor.
	m.Update(keyMsg("ctrl+p"))
	if v := m.View(); v.Cursor != nil {
		t.Errorf("cursor %+v while the preview is shown", v.Cursor)
	}
}

// A banner above the body moves the input down: the cursor goes with it.
func TestCaretCountsTheBanner(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.openWholeComment()
	typeIn(m, "x")
	before := m.View().Cursor.Y
	m.banner = "お知らせ"
	v := m.View()
	if got := caretBefore(t, v); !strings.HasSuffix(got, "┃ x") || v.Cursor.Y != before+1 {
		t.Errorf("row %d (was %d), left of the cursor %q", v.Cursor.Y, before, got)
	}
}

// The note of the agent's request: the cursor is in it only while it is the field.
func TestCaretInTheAskNote(t *testing.T) {
	t.Parallel()
	m, _, _ := askModel(t, false)
	keyCmd(m, "@")
	keyCmd(m, "r")
	if v := m.View(); v.Cursor != nil {
		t.Errorf("cursor %+v while the kind is the field", v.Cursor)
	}
	keyCmd(m, "tab")
	keyCmd(m, "tab")
	if m.top().(*askView).field != askNote {
		t.Fatalf("field = %v", m.top().(*askView).field)
	}
	for _, r := range "上限は" {
		keyCmd(m, string(r))
	}
	if got := caretBefore(t, m.View()); !strings.HasSuffix(got, "┃ 上限は") {
		t.Errorf("left of the cursor %q", got)
	}
}

// A one-line input drawn by hand (the list's filter) puts the cursor on its bar.
func TestCaretOnTheFilter(t *testing.T) {
	t.Parallel()
	m := boardModel(3)
	m.opt.Now = time.Now
	m.key(keyMsg("/"))
	typeIn(m, "日本")
	if got := caretBefore(t, m.View()); !strings.HasSuffix(got, " / 日本") {
		t.Errorf("left of the cursor %q", got)
	}
	m.key(keyMsg("esc"))
	if v := m.View(); v.Cursor != nil {
		t.Errorf("cursor %+v after the filter closed", v.Cursor)
	}
}

func TestPlaceCaret(t *testing.T) {
	t.Parallel()
	s, c := placeCaret("ab\n" + stHeader.Render("日本") + caretMark + "x" + caretMark)
	if c == nil || c.X != 4 || c.Y != 1 || strings.Contains(s, caretMark) || ansi.Strip(s) != "ab\n日本x" {
		t.Errorf("placeCaret = %q, %+v", s, c)
	}
	if s, c := placeCaret("ab"); c != nil || s != "ab" {
		t.Errorf("no mark: %q, %+v", s, c)
	}
}
