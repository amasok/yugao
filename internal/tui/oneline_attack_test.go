package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// fit and cut keep a title or a name on one line: a newline, a CR or a tab becomes a space,
// so that it cannot make a fake line, and the width is what is counted (#52).
func TestAttackFitCutOneLine(t *testing.T) {
	t.Parallel()
	in := "fix\n● PR #9\r\n\tok"
	for name, got := range map[string]string{"fit": fit(in, 40), "cut": cut(in, 40), "fit short": fit(in, 8), "cut short": cut(in, 8)} {
		if strings.ContainsAny(got, "\n\r\t") {
			t.Errorf("%s = %+q has a line break or a tab", name, got)
		}
	}
	if got := fit(in, 20); got != "fix ● PR #9  ok"+strings.Repeat(" ", 5) || ansi.StringWidth(got) != 20 {
		t.Errorf("fit = %+q (width %d)", got, ansi.StringWidth(got))
	}
	if got := cut(in, 40); got != "fix ● PR #9  ok" {
		t.Errorf("cut = %+q", got)
	}
	// spread too, when the two fit without cut.
	if got := spread(in, "r\nx", 40); strings.ContainsAny(got, "\n\r\t") || ansi.StringWidth(got) != 40 {
		t.Errorf("spread = %+q (width %d)", got, ansi.StringWidth(got))
	}
}
