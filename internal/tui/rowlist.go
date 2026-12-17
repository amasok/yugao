package tui

import (
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The lists whose items take 1 or 2 lines (#206): an item's first line is its title with
// its number and marks, its second (dim) what goes with it (the author, when, CI, counts, a
// branch). The item under the cursor is marked on all its lines by a bar on the left and a
// ground; a list too low for a few items of 2 lines draws them on 1 line.

// Styles of the lists' items (#206).
var (
	// stRowBar is the bar on the left of the item under the cursor.
	stRowBar = lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Bold(true)
	// stRowSel is the ground of the item under the cursor.
	stRowSel = lipgloss.NewStyle().Background(lipgloss.Color("8"))
	// stRowSelHead is the ground of the item's first line under the cursor.
	stRowSelHead = stRowSel.Bold(true)
	// stSectionOn is the section shown, on a line of sections.
	stSectionOn = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("6")).Bold(true)
)

// minTallItems is how many items of 2 lines a list must have room for to draw them so;
// with less room, an item takes 1 line.
const minTallItems = 4

// tallRows reports whether a list with room lines draws its items on 2 lines.
func tallRows(room int) bool { return room >= 2*minTallItems }

// itemLines are the lines of a list of items, each item 1 or more lines.
type itemLines struct {
	lines  []string
	starts []int // starts[i] is item i's first line
}

// add is an item of lines (at least one).
func (t *itemLines) add(lines ...string) {
	if len(lines) == 0 {
		lines = []string{""}
	}
	t.starts = append(t.starts, len(t.lines))
	t.lines = append(t.lines, lines...)
}

// span is item i's lines, [s, e).
func (t *itemLines) span(i int) (int, int) {
	if i < 0 || i >= len(t.starts) {
		return 0, 0
	}
	e := len(t.lines)
	if i+1 < len(t.starts) {
		e = t.starts[i+1]
	}
	return t.starts[i], e
}

// view is the room lines from *off (a line) showing item cur whole (its first lines when
// it is taller than room), cur's lines marked as the cursor's; *off is kept in range.
func (t *itemLines) view(off *int, cur, room, w int) []string {
	s, e := t.span(cur)
	*off = scrollSpan(*off, s, e, room, len(t.lines))
	// The top line is an item's first: not the rest of one cut off above.
	for j := len(t.starts) - 1; j >= 0; j-- {
		if t.starts[j] <= *off {
			if t.starts[j] < *off && j+1 < len(t.starts) && t.starts[j+1] <= s {
				*off = t.starts[j+1]
			}
			break
		}
	}
	end := min(*off+room, len(t.lines))
	out := make([]string, 0, end-*off)
	for i := *off; i < end; i++ {
		l := t.lines[i]
		if i >= s && i < e {
			l = selLine(l, w, i == s)
		}
		out = append(out, l)
	}
	return out
}

// scrollSpan is the first line to show of n lines so that lines s..e-1 show in room
// lines (from s when they do not fit), starting from off; no room is left empty below
// the last line when the lines above could fill it.
func scrollSpan(off, s, e, room, n int) int {
	room = max(room, 1)
	if e > off+room {
		off = e - room
	}
	if s < off {
		off = s
	}
	return max(min(off, n-room), 0)
}

// selLine is line as a line of the item under the cursor, w cells: its first cell the
// bar, the rest on the cursor's ground (head: the item's first line). The line's own
// styles are taken off first: cutting the first byte of a styled line would leave the rest
// of its escape sequence as text.
func selLine(line string, w int, head bool) string {
	plain := ansi.Strip(line)
	_, size := utf8.DecodeRuneInString(plain)
	st := stRowSel
	if head {
		st = stRowSelHead
	}
	return stRowBar.Render("▌") + st.Render(fit(plain[size:], max(w-1, 0)))
}
