package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The screen to register repositories with no candidate (none found, or none the filter
// keeps): j, ↓, G, end and the page keys keep the cursor at the first row, not at -1, so the
// candidates shown later start at their first row.
func TestPickEmptyKeepsCursorAtZero(t *testing.T) {
	t.Parallel()
	end := tea.KeyPressMsg{Code: tea.KeyEnd}
	for _, keys := range [][]tea.KeyPressMsg{{keyMsg("j")}, {keyDown}, {keyMsg("G")}, {end}, {keyMsg("ctrl+f")},
		{keyMsg("G"), keyMsg("j"), keyMsg("k")}, {keyMsg("/"), keyDown}} {
		c := newPickModel()
		for _, k := range keys {
			c.pickKey(k)
		}
		if c.pick.cursor != 0 {
			t.Errorf("%v on no candidate: cursor %d", keys, c.pick.cursor)
		}
	}

	c := newPickModel("api", "web")
	c.pick.filter = "zzz"
	c.pickKey(keyMsg("G"))
	c.pickKey(keyMsg("j"))
	if c.pick.cursor != 0 {
		t.Fatalf("G j on no row kept: cursor %d", c.pick.cursor)
	}
	c.pick.filter = ""
	c.pickKey(keyMsg(" "))
	if len(c.pick.chosen) != 1 {
		t.Errorf("space after the filter went chose %v", c.pick.chosen)
	}
}
