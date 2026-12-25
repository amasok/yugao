package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The marks of a layer's diff read behind the screen: an answer that came too late.

// An answer read before R, K or a reload is not put on what is on the screen after it,
// and the marks of that are read again.
func TestAttackDiffStackOldAnswer(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(m *Model){
		"range":  func(m *Model) { typ(m, "R") },
		"change": func(m *Model) { typ(m, "K") },
		"reload": func(m *Model) { navPump(m, m.refreshed(refreshedMsg{})) },
	} {
		m, _ := diffStackModel(t, 120, ovStackOpt{})
		cursorOnLine(t, m, 7, false)
		cmd := m.marksCmd()
		if cmd == nil {
			t.Fatalf("%s: no read", name)
		}
		msg := cmd()
		old := m.marksKey(m.diffFile())
		leave(m)
		navPumpMsg(m, msg)
		if m.dview.marks.got[old] != nil {
			t.Errorf("%s: the old answer was kept", name)
		}
		// Nor under what is on the screen now, which would keep it from being read.
		if key := m.marksKey(m.diffFile()); key != "" && m.dview.marks.got[key] != nil {
			t.Errorf("%s: the old answer was put on the screen after it", name)
		}
		pumpMarks(m)
		if m.dview.marks.busy != "" {
			t.Errorf("%s: still busy %q", name, m.dview.marks.busy)
		}
	}
}

// Leaving a file and coming back while its marks are read does not lose them.
func TestAttackDiffStackBackAndForth(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	first := m.marksCmd()
	typ(m, "n")
	second := m.marksCmd()
	typ(m, "N")
	third := m.marksCmd()
	for _, cmd := range []func(){
		func() { navPumpMsg(m, second()) },
		func() {
			if third != nil {
				navPumpMsg(m, third())
			}
		},
		func() { navPumpMsg(m, first()) },
	} {
		cmd()
	}
	pumpMarks(m)
	if s := screenOf(m); !strings.HasSuffix(stackLineWith(s, "sort.SliceStable"), "↑ #368") || m.dview.marks.busy != "" {
		t.Errorf("no marks after going back and forth (busy %q):\n%s", m.dview.marks.busy, s)
	}
}

// A read that failed leaves no marks, is not asked for again and again, and is read again
// after a reload.
func TestAttackDiffStackReadFails(t *testing.T) {
	t.Parallel()
	m, q := diffStackModel(t, 120, ovStackOpt{})
	cmd := m.marksCmd()
	if cmd == nil {
		t.Fatal("no read")
	}
	key := m.marksKey(m.diffFile())
	navPumpMsg(m, late.Of(keyTicket(key), marksRead{marks: readmodel.StackMarks{Lines: map[int]int{7: 3}}, err: errors.New("boom")}))
	if m.marksCmd() != nil {
		t.Error("a failed read is asked for again at once")
	}
	if s := screenOf(m); strings.Contains(s, "↑ #368") {
		t.Errorf("marks of a failed read:\n%s", s)
	}
	before := len(reads(q, stk366))
	navPump(m, m.refreshed(refreshedMsg{}))
	pumpMarks(m)
	if s := screenOf(m); len(reads(q, stk366)) <= before || !strings.Contains(s, "↑ #368") {
		t.Errorf("not read again after a reload:\n%s", s)
	}
}

// Layers without a pull request, with long branch names that carry line breaks, at narrow
// widths: every row stays in the screen and no name starts a row of its own.
func TestAttackDiffStackNarrowAndHostileNames(t *testing.T) {
	t.Parallel()
	long := termsafe.TextOf("feature/" + strings.Repeat("長い名前-", 12) + "\nINJECT\r\n\x1b]0;pwn\a\tend")
	for _, w := range []int{40, 60, 70, 80, 100} {
		for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
			for _, stale := range []bool{false, true} {
				m, q := diffStackModel(t, w, ovStackOpt{stale: stale})
				m.lang = lang
				for _, c := range q.changes {
					c.ov.Stack.Trunk = "main\nINJECT"
					for i := range c.ov.Stack.Layers {
						c.ov.Stack.Layers[i].Number = 0
						c.ov.Stack.Layers[i].Head = long
					}
				}
				check := func(at string) {
					t.Helper()
					s := screenOf(m)
					noLinePast(t, s, w)
					for _, l := range strings.Split(s, "\n") {
						if strings.HasPrefix(strings.Trim(l, " │┃"), "INJECT") {
							t.Errorf("%d %v %s: a name made a row: %q", w, lang, at, l)
						}
					}
					if strings.ContainsAny(m.status, "\n\r\t\x1b") {
						t.Errorf("%d %v %s: status %q", w, lang, at, m.status)
					}
				}
				pumpMarks(m)
				cursorOnLine(t, m, 7, false)
				check("layer")
				typ(m, "R")
				check("R")
				pumpMarks(m)
				cursorOnLine(t, m, 3, false)
				check("trunk")
				typ(m, "c")
				check("c")
				typ(m, "R", "J")
				pumpMarks(m)
				check("J")
			}
		}
	}
}

// R goes all → since the hand-off → since the sending → from the trunk → all; without a
// layer under, as before.
func TestAttackDiffStackRangeCycle(t *testing.T) {
	t.Parallel()
	step := func(m *Model) string {
		next := m.nextRange()
		m.dview.rng.mode = next
		return next
	}
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	m.ov.ReviewedOID, m.ov.SentOID = stackOID("d"), stackOID("e")
	for i, want := range []string{app.RangeSinceReview, app.RangeSent, app.RangeTrunk, app.RangeAll, app.RangeSinceReview} {
		if got := step(m); got != want {
			t.Fatalf("layer step %d: %q, want %q", i, got, want)
		}
	}
	m.ov.Stack = nil
	m.dview.rng.mode = ""
	for i, want := range []string{app.RangeSinceReview, app.RangeSent, app.RangeAll, app.RangeSinceReview} {
		if got := step(m); got != want {
			t.Fatalf("no stack step %d: %q, want %q", i, got, want)
		}
	}
}

// R pressed again and again before anything is read ends on a screen that agrees with
// itself.
func TestAttackDiffStackRangeHammered(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	var pending []func()
	for range 5 {
		cmd := keyCmd(m, "R")
		pending = append(pending, func() { navPump(m, cmd) })
	}
	for i := len(pending) - 1; i >= 0; i-- {
		pending[i]()
	}
	pumpMarks(m)
	s := screenOf(m)
	if m.dview.rng.mode != app.RangeTrunk || !strings.Contains(s, "main から全部") || !strings.Contains(s, `import "sort"`) {
		t.Errorf("after five R: range %q\n%s", m.dview.rng.mode, s)
	}
}

// From the trunk, V over lines of the layer under and of the open one puts no comment,
// and C (on the whole change) is as ever.
func TestAttackDiffStackTrunkRanges(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	typ(m, "R")
	pumpMarks(m)
	for _, c := range [][2]int{{3, 7}, {7, 3}, {1, 2}} {
		cursorOnLine(t, m, c[0], false)
		typ(m, "V")
		cursorOnLine(t, m, c[1], false)
		typ(m, "c")
		if m.input != nil {
			t.Fatalf("V %v: an input opened", c)
		}
		typ(m, "esc")
	}
}
