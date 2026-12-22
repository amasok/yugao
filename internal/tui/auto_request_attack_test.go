package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
)

// A watching agent's name is its client's to choose (#257): with controls and a long name in
// it, at every width and in both languages, the dashboard keeps its lines in the screen and
// writes none of them.
func TestDashAutoRequestAttackNameAndWidths(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{40, 50, 60, 79, 80, 99, 100, 120} {
			for _, on := range []bool{true, false} {
				c := autoModel(t, w, 34, &on)
				c.lang = l
				ws := c.watches
				ws[0].Writer = "agent:mcp:\x1b]52;c;aGk=\x07\u202eevil\r\n" + strings.Repeat("長い名前", 30)
				c.watches = []app.Watch{ws[0]}
				for _, key := range []string{"2", "4"} {
					rpress(c, key)
					s := crossScreen(c)
					for _, bad := range []string{"\x1b]52", "\x07", "\u202e", "\r"} {
						if strings.Contains(s, bad) {
							t.Errorf("%v w=%d on=%v: %q on the screen", l, w, on, bad)
						}
					}
					for _, line := range strings.Split(s, "\n") {
						if got := cellWidth(ansi.Strip(line)); got > w {
							t.Errorf("%v w=%d on=%v key %s: line %d wide: %q", l, w, on, key, got, line)
						}
					}
				}
			}
		}
	}
}
