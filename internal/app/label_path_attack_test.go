package app

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// A path with a newline, a tab or a direction control is shown with marks on the
// confirmation screen's rows, not as a fake line nor silently changed (#52).
func TestAttackLabelPaths(t *testing.T) {
	t.Parallel()
	const evil = "a.go\nb\t‮.go"
	const shown = "a.go⟨U+000A⟩b⟨U+0009⟩⟨U+202E⟩.go"
	th := review.Thread{Anchor: &anchor.Anchor{Path: evil, Side: anchor.Right, Line: 3}}
	if got := threadLabel(th, "octo\x1b[2J"); got != shown+":3 (octo[2J)" {
		t.Errorf("threadLabel = %+q", got)
	}
	// A range is shown whole (#42).
	th = review.Thread{Anchor: &anchor.Anchor{Path: "calc/calc.go", Side: anchor.Right, StartLine: 27, Line: 29}}
	if got := threadLabel(th, ""); got != "calc/calc.go:27-29" {
		t.Errorf("threadLabel (range) = %+q", got)
	}
	th.Anchor.Side, th.Anchor.StartLine = anchor.Left, 29
	if got := threadLabel(th, ""); got != "calc/calc.go:29 (LEFT)" {
		t.Errorf("threadLabel (LEFT) = %+q", got)
	}
	th = review.Thread{}
	th.GH.Path = evil
	if got := threadLabel(th, ""); got != shown {
		t.Errorf("threadLabel (GitHub path) = %+q", got)
	}
	if got := linePlace(evil, "RIGHT", 1, 2); got != shown+":1-2 (RIGHT)" || strings.Contains(got, "\n") {
		t.Errorf("linePlace = %+q", got)
	}
}
