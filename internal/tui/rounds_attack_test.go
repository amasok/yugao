package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// The files unchanged since the last sending are only read: no key of the tree or of the
// diff goes to them.
func TestAttackUnchangedFilesAreNotOpened(t *testing.T) {
	t.Parallel()
	for _, none := range []bool{false, true} {
		m := sentRange(t, 120, 40)
		if none {
			m.dview.rng.diff.Files = nil
		}
		screenOf(m)
		n := len(m.shown().Files)
		for _, keys := range [][]string{{"h"}, {"G"}, {"j"}, {"j"}, {"enter"}, {"n"}, {"n"}, {"N"}, {"h"}, {"G"}, {"l"}, {"G"}, {"enter"}} {
			press(m, keys...)
			screenOf(m)
			if m.dview.file < 0 || m.dview.file > max(n-1, 0) || m.dview.treeCur < 0 || m.dview.treeCur > max(n-1, 0) {
				t.Fatalf("none=%v after %v: file %d, tree %d of %d", none, keys, m.dview.file, m.dview.treeCur, n)
			}
		}
	}
}

// A diff read for the range before does not show once R moved on while it was read.
func TestAttackRangeReadLateIsDropped(t *testing.T) {
	t.Parallel()
	m := answered(t, 120, 40)
	press(m, "3")
	m.ov.ReviewedOID = strings.Repeat("a", 40)
	m.cycleRange()
	late := m.rangeKey()
	m.cycleRange()
	if m.dview.rng.mode != app.RangeSent {
		t.Fatalf("mode %s", m.dview.rng.mode)
	}
	m.gotRange(readFor(late, rangeRead{diff: readmodel.Diff{Range: app.RangeSinceReview, Files: m.diff.Files}}))
	if m.dview.rng.diff != nil {
		t.Error("the late diff is shown as since the last sending")
	}
}

// The head sent goes away (the sending discarded in another process) while its range is
// shown: R goes back to the whole change.
func TestAttackSentHeadGoesAway(t *testing.T) {
	t.Parallel()
	m := sentRange(t, 120, 40)
	m.ov.SentOID, m.ov.ReviewedOID = "", ""
	screenOf(m)
	for range 2 {
		m.cycleRange()
		if m.inRange() {
			t.Errorf("mode %s", m.dview.rng.mode)
		}
	}
}
