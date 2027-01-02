package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// sideRowsOf reads rows as testdata/side_gutters.txt writes them: = on both sides, - and +
// changed, . only on the right and not changed, < and > a frame's line on the left and the
// right, each with its height after it (one digit or more, none: 1).
func sideRowsOf(t *testing.T, s string) []sideRow {
	t.Helper()
	var out []sideRow
	tall := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			tall = tall*10 + int(r-'0')
			out[len(out)-1].tall = [2]int{tall, tall}
			continue
		}
		tall = 0
		row, ok := map[rune]sideRow{
			'=': {on: onBoth}, '.': {on: onRight},
			'-': {on: onLeft, kind: sideChanged}, '+': {on: onRight, kind: sideChanged},
			'<': {on: onLeft, kind: sideCard}, '>': {on: onRight, kind: sideCard},
		}[r]
		if !ok {
			t.Fatalf("rows %q: %q", s, r)
		}
		out = append(out, row)
	}
	return out
}

// drawnGutter is the gutter as testdata/side_gutters.txt writes it: its lines, then the
// kinds of their blocks.
func drawnGutter(rows [][sideGutter]gutterCell, g *glyphSet) string {
	var b strings.Builder
	for _, row := range rows {
		lines, kinds := "", ""
		for _, c := range row {
			lines += c.line.glyph(g)
			kinds += string(" adc"[c.change])
		}
		fmt.Fprintf(&b, "|%s|%s|\n", lines, kinds)
	}
	return b.String()
}

// The gutters are those of the design's comps, drawn from the same rows.
func TestSideGutterComps(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/side_gutters.txt")
	if err != nil {
		t.Fatal(err)
	}
	screens := strings.Split(strings.TrimSpace(string(data)), "\n\n")[1:] // after the note
	if len(screens) < 14 {
		t.Fatalf("%d screens", len(screens))
	}
	for _, screen := range screens {
		var name, rows string
		var cursor, side, room, left, right, at int
		parts := strings.SplitN(screen, "\n", 5)
		if _, err := fmt.Sscanf(strings.Join(parts[:4], "\n"), "screen %s\nrows %s\ncursor %d side %d room %d\ntops %d %d at %d",
			&name, &rows, &cursor, &side, &room, &left, &right, &at); err != nil {
			t.Fatalf("%q: %v", parts[:4], err)
		}
		t.Run(name, func(t *testing.T) {
			s := makeSides(sideRowsOf(t, rows))
			l, r := s.tops(cursor, side, room)
			if l != left || r != right {
				t.Errorf("tops = %d %d, want %d %d", l, r, left, right)
			}
			if y := s.first[side][cursor] - [2]int{l, r}[side]; y != at {
				t.Errorf("the cursor is at %d, want %d", y, at)
			}
			set := glyphsCurrent
			if name == "ascii" {
				set = glyphsASCII
			}
			if got, want := drawnGutter(s.gutter(l, r, room, at), set), parts[4]+"\n"; got != want {
				t.Errorf("got\n%swant\n%s", got, want)
			}
		})
	}
}

// The shapes of design.md 5 章 one by one, the sides' tops and the cursor given.
func TestSideGutterShapes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, rows        string
		left, right, room int
		cursorY           int
		want              []string
	}{
		{"one line each", "=-+=", 0, 0, 3, 0, []string{"     ", "─────", "     "}},
		{"level", "=---++=", 0, 0, 4, 0, []string{"     ", "┬───┬", "│   ╰", "╯    "}},
		{"down", "==-+==", 0, -2, 6, 0, []string{"     ", "     ", "──╮  ", "  │  ", "  ╰──", "     "}},
		{"up", "==-+==", -2, 0, 6, 0, []string{"     ", "     ", "  ╭──", "  │  ", "──╯  ", "     "}},
		{"added, level with the place", "==++==", 0, 0, 5, 0, []string{"     ", "▁▁▁  ", "  ╰─┬", "    ╰", "     "}},
		{"added above the place", "==+===", -2, 0, 6, 0, []string{"     ", "     ", "  ╭──", "  │  ", "▔▔▔  ", "     "}},
		{"deleted, level with the place", "==--==", 0, 0, 5, 0, []string{"     ", "  ▁▁▁", "┬─╯  ", "╯    ", "     "}},
		{"deleted above the place", "==-===", 0, -2, 6, 0, []string{"     ", "     ", "──╮  ", "  │  ", "  ▔▔▔", "     "}},
		{"added at the head of the file", "++=", 0, 0, 3, 0, []string{"    ╭", "    ╰", "     "}},
		{"out of the top and the bottom", "=---+++=", 2, 2, 1, 0, []string{"├───┤"}},
		{"out of the top on one side", "=-+=", 2, 0, 3, 0, []string{"  │  ", "  ╰──", "     "}},
		{"level only out of the screen", "=-9+9=", 1, -5, 3, 0, []string{"╮    ", "│    ", "│    "}},
		{"a frame between the lines", "=+>+=", 0, 0, 4, 0, []string{"▁▁▁  ", "  ╰─┬", "    │", "    ╰"}},
		{"a frame after the last line", "=+>>=", 0, 0, 4, 0, []string{"▁▁▁  ", "  ╰──", "     ", "     "}},
		// Lines go in after the frame of the row before, on the side with none.
		{"a frame before the lines", "=<+=", 0, -1, 4, 0, []string{"     ", "▁▁▁  ", "  ╰──", "     "}},
		{"a line out of the hunks alone", "=.=", 0, 0, 3, 0, []string{"     ", "     ", "     "}},
		// One going up and one going down want the same row: the nearer to the cursor is drawn.
		{"up and down, the cursor above", "==+=++==", 0, 1, 7, 0, []string{"     ", "  ╭──", "▔▔▔  ", "    ╭", "    ╰", "     ", "     "}},
		{"up and down, the cursor below", "==+=++==", 0, 1, 7, 5, []string{"     ", "    ─", "▁▁▁  ", "  ╰─┬", "    ╰", "     ", "     "}},
		{"three down", "=-+=-+=-+=", 0, -3, 9, 0, []string{
			"     ", "───╮ ", "   │ ", "──╮│ ", "  │╰─", "─╮│  ", " │╰──", " │   ", " ╰───"}},
		{"no rail for the fourth, the farthest from the cursor", "=-+=-+=-+=-+=", 0, -7, 15, 0, []string{
			"     ", "───╮ ", "   │ ", "──╮│ ", "  ││ ", "─╮││ ", " │││ ", "─│││ ",
			" ││╰─", " ││  ", " │╰──", " │   ", " ╰───", "     ", "    ─"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := makeSides(sideRowsOf(t, tc.rows))
			var got []string
			for _, row := range s.gutter(tc.left, tc.right, tc.room, tc.cursorY) {
				line := ""
				for _, c := range row {
					line += c.line.glyph(glyphsCurrent)
				}
				got = append(got, line)
			}
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}
