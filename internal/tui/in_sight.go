package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// A proposal is accepted by the first a only when all of its text is on the screen. Each
// screen knows where it put the proposal's lines; whether they came through to the screen
// whole (none cut at its right, left out at its bottom) is asked here, of the screen itself,
// by all of them: a screen that lays its parts out another way is not to think of it. When
// they did not, a opens the proposal as it does one too long, and the next a accepts it.

// inSight reports whether lines, as they were made, are on the screen s of w cells and h
// lines (0: not known, all it has), one right under another. The styles and the spaces
// around them do not count: the cursor's mark takes a space.
func inSight(s string, w, h int, lines []string) bool {
	if len(lines) == 0 {
		return false // (nothing known of it)
	}
	screen := strings.Split(s, "\n")
	if h > 0 && len(screen) > h {
		screen = screen[:h]
	}
	for i, l := range screen {
		screen[i] = leftCells(ansi.Strip(l), w)
	}
	want := make([]string, len(lines))
	for i, l := range lines {
		want[i] = strings.TrimSpace(ansi.Strip(l))
	}
	for y := 0; y+len(want) <= len(screen); y++ {
		i := 0
		for i < len(want) && strings.Contains(screen[y+i], want[i]) {
			i++
		}
		if i == len(want) {
			return true
		}
	}
	return false
}

// leftCells is what of s, without styles, shows in w cells (0: not known, all of it) however
// the terminal counts.
func leftCells(s string, w int) string {
	if w <= 0 || len(s) <= w {
		return s
	}
	at := 0
	var state byte
	for i := 0; i < len(s); {
		cw, n, st := nextWidest(s[i:], state)
		if at += cw; at > w {
			return s[:i]
		}
		i, state = i+n, st
	}
	return s
}

// inSight is inSight on the screen as it is now.
func (m *Model) inSight(lines []string) bool { return inSight(m.render(), m.width, m.height, lines) }

// inSight is inSight on the dashboard as it is now.
func (c *CrossModel) inSight(lines []string) bool {
	return inSight(c.render(), c.width, c.height, lines)
}
