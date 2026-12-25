package tui

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// TestOverviewStackShow prints the overview of a layer of a stack as it is drawn, at 120
// and at 80 cells, in Japanese and in English (go test -run TestOverviewStackShow -v): what
// the design's pictures are compared with. It checks only that no line is past the width.
func TestOverviewStackShow(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		w    int
		o    ovStackOpt
	}{{"wide", 120, ovStackOpt{}}, {"narrow stale", 80, ovStackOpt{stale: true}}, {"theirs", 120, ovStackOpt{theirs: true}},
		{"loose", 120, ovStackOpt{loose: true}}} {
		for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
			m := ovStackModel(t, c.w, c.o)
			m.height = 30
			m.lang = lang
			s := screenOf(m)
			noLinePast(t, s, c.w)
			t.Logf("%s, %d cells, %v:\n%s", c.name, c.w, lang, s)
		}
	}
}
