package tui

import (
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// caretMark marks, in a drawn screen, where the terminal's own cursor goes: the place
// typed at in the input on show (issue #207). An input method shows the text being
// converted at the terminal's cursor, so the cursor has to be in the input, not where the
// drawing ended. The mark is an escape sequence (an APC string) the widths count as
// nothing, so that it goes through cut, fit and the panes' layout where the input is
// drawn; screenView takes it out before the screen is written.
const caretMark = "\x1b_yugao-caret\x1b\\"

// caretBar and caretBlock are the cursors drawn at the end of a one-line input, the
// terminal's own cursor put on them.
func caretBar() string   { return caretMark + gl().ThinBar }
func caretBlock() string { return caretMark + gl().Block }

// newTextarea is a textarea for a comment or a note: the terminal's own cursor is shown
// where it types (taView), not one it draws.
func newTextarea() textarea.Model {
	ta := textarea.New()
	ta.SetVirtualCursor(false)
	ta.ShowLineNumbers = false
	ta.Prompt = gl().SepFocus + " "
	ta.MaxHeight = 0
	ta.MaxWidth = 0
	ta.CharLimit = 0
	return ta
}

// taView is ta drawn, with caretMark where it types when it is focused.
func taView(ta *textarea.Model) string {
	s := ta.View()
	c := ta.Cursor()
	if c == nil {
		return s
	}
	lines := strings.Split(s, "\n")
	if c.Y < 0 || c.Y >= len(lines) || c.X < 0 {
		return s
	}
	l := lines[c.Y]
	lines[c.Y] = ansi.Truncate(l, c.X, "") + caretMark + ansi.TruncateLeft(l, c.X, "")
	return strings.Join(lines, "\n")
}

// placeCaret takes the caretMarks out of the drawn screen s, and says where the first was
// (nil: no input on show, the cursor hidden).
func placeCaret(s string) (string, *tea.Cursor) {
	i := strings.Index(s, caretMark)
	if i < 0 {
		return s, nil
	}
	before := s[:i]
	row := strings.Count(before, "\n")
	col := ansi.StringWidth(before[strings.LastIndex(before, "\n")+1:])
	return strings.ReplaceAll(s, caretMark, ""), tea.NewCursor(col, row)
}

// screenView is the view of the drawn screen s: on the alternate screen, the terminal's
// cursor where caretMark is.
func screenView(s string) tea.View {
	if gl().ascii {
		// What came through without the set's glyphs (a text not cut to its width): put
		// in the ASCII set one cell for one, the screen being laid out already (#208).
		s = glyphCells.Replace(s)
	}
	s, c := placeCaret(s)
	v := tea.NewView(s)
	v.AltScreen = true
	v.Cursor = c
	return v
}
