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
	const evil = "a.go\nb\t‮.go"
	const shown = "a.go⟨U+000A⟩b⟨U+0009⟩⟨U+202E⟩.go"
	th := review.Thread{Anchor: &anchor.Anchor{Path: evil, Side: anchor.Right, Line: 3}}
	if got := threadLabel(th, "octo\x1b[2J"); got != shown+":3 (octo[2J)" {
		t.Errorf("threadLabel = %+q", got)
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
