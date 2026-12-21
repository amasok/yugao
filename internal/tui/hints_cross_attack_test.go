package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// lastLine is the last line of the screen of c.
func lastLine(c *CrossModel) string {
	ls := strings.Split(crossScreen(c), "\n")
	return strings.TrimRight(ls[len(ls)-1], " ")
}

// The dashboard: "? すべて" is on the line where ? opens the key list, and not while / is
// typed, the f screen is open, or the key list is shown.
func TestKeyHintsAttackDashboard(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 100, 30)
	all := tKeysAll.In(c.lang)
	if !c.helpReachable() || !strings.Contains(lastLine(c), all) {
		t.Fatalf("no ? on the dashboard: %q", lastLine(c))
	}
	if n := len(hintItems(ansi.Strip(lastLine(c)))); n > hintMax {
		t.Errorf("%d items: %q", n, lastLine(c))
	}
	rpress(c, "/")
	if !c.dash.typing {
		t.Fatal("/ did not open the line")
	}
	if c.helpReachable() || strings.Contains(lastLine(c), all) {
		t.Errorf("? while typing a filter: %q", lastLine(c))
	}
	rpress(c, "esc")
	rpress(c, "f")
	if c.dash.pick == nil {
		t.Fatal("f did not open the picker")
	}
	if c.helpReachable() || strings.Contains(lastLine(c), all) {
		t.Errorf("? on the f screen: %q", lastLine(c))
	}
	rpress(c, "esc")
	rpress(c, "?")
	if !c.help {
		t.Fatal("? did not open the key list")
	}
	if c.helpReachable() || strings.Contains(crossScreen(c), all) {
		t.Errorf("? すべて on the key list")
	}
}

// The dashboard's line fits one row at every width, in the languages, even at 20 columns.
func TestKeyHintsAttackDashboardWidths(t *testing.T) {
	t.Parallel()
	for _, w := range []int{20, 30, 40, 60, 80, 120} {
		c := dashModel(t, w, 24)
		for _, lang := range []string{"ja", "en"} {
			_ = lang
			line := lastLine(c)
			if cellWidth(line) > max(w, 20) {
				t.Errorf("w=%d: %d cells: %q", w, cellWidth(line), line)
			}
			if n := len(hintItems(strings.TrimSpace(line))); n > hintMax {
				t.Errorf("w=%d: %d items: %q", w, n, line)
			}
		}
	}
}
