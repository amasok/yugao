package tui

import (
	"strings"
	"testing"
)

// Back from the overview to screen 2 (openspec/changes/archive/2026-12-15-cross-repo-first design.md 4 章,
// 決めること 7): the tests of tasks.md 3b.3.

// screen2In is the real store's repository gone into from its change's row of the
// dashboard (section 3); the row's ID is given back.
func screen2In(t *testing.T) (*CrossModel, string) {
	t.Helper()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	crossPress(c, "esc", "3") // R's screen 1 to the dashboard, its section 3
	if len(c.dashRows()) == 0 {
		t.Fatalf("no row in section 3:\n%s", crossScreen(c))
	}
	row := dashCurID(c)
	crossPress(c, "enter")
	if c.inner == nil || !onTop[*overviewView](c.inner) {
		t.Fatalf("not on the overview: %q\n%s", c.status, crossScreen(c))
	}
	if !c.inner.opt.BackFromOverview {
		t.Fatal("BackFromOverview not set from the dashboard's row")
	}
	return c, row
}

// esc and q on the overview go straight back to the dashboard, the cursor on the row gone
// into; the repository's list is not shown on the way.
func TestCrossBackFromOverviewToScreen2(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"esc", "q"} {
		t.Run(k, func(t *testing.T) {
			t.Parallel()
			c, row := screen2In(t)
			crossPress(c, k)
			if c.inner != nil {
				t.Fatalf("%s did not go back: on %T\n%s", k, c.inner.top(), crossScreen(c))
			}
			if c.page != pageDash || c.dash.sec != 3 || dashCurID(c) != row {
				t.Errorf("page %v section %v row %q, want the dashboard's section 3 on %q", c.page, c.dash.sec, dashCurID(c), row)
			}
		})
	}
}

// The diff is a tab of the review screen: esc on it leaves the review screen, back to screen
// 2 (design.md 3.1); a range begun is ended first, and 1 goes back to the overview's tab.
func TestCrossBackFromDiffTab(t *testing.T) {
	t.Parallel()
	c, _ := screen2In(t)
	crossPress(c, "d")
	if c.inner == nil || !onTop[*diffView](c.inner) {
		t.Fatalf("d did not open the diff: %T", c.inner.top())
	}
	crossPress(c, "1")
	if c.inner == nil || !onTop[*overviewView](c.inner) {
		t.Fatalf("1 on the diff: inner %v", c.inner)
	}
	crossPress(c, "d")
	c.inner.dview.anchor = 0 // a range begun
	crossPress(c, "esc")
	if c.inner == nil || !onTop[*diffView](c.inner) || c.inner.dview.anchor >= 0 {
		t.Fatalf("esc with a range left the diff")
	}
	crossPress(c, "esc")
	if c.inner != nil {
		t.Error("esc on the diff's tab did not go back")
	}
}

// While something is sent, neither esc nor q goes back; while a write runs, esc waits.
func TestCrossBackFromOverviewWhileSending(t *testing.T) {
	t.Parallel()
	c, _ := screen2In(t)
	c.inner.sending = true
	for _, k := range []string{"esc", "q"} {
		crossPress(c, k)
		if c.inner == nil || c.into.leaving {
			t.Fatalf("%s went back while sending", k)
		}
	}
	if !strings.Contains(crossScreen(c), "送っています") {
		t.Errorf("no word about sending:\n%s", crossScreen(c))
	}
	c.inner.sending = false
	c.inner.inflight++
	crossPress(c, "esc")
	if c.inner == nil || !c.into.leaving {
		t.Fatalf("esc did not wait for the write: inner %v leaving %v", c.inner, c.into.leaving)
	}
	c.inner.inflight--
	c.forward(nil)
	if c.inner != nil {
		t.Error("did not go back once the write ended")
	}
}

// Over the overview, esc closes what is over it first (the help), not the screen.
func TestCrossBackFromOverviewUnderHelp(t *testing.T) {
	t.Parallel()
	c, _ := screen2In(t)
	crossPress(c, "?")
	if !c.inner.help {
		t.Fatal("? did not open the help")
	}
	crossPress(c, "esc")
	if c.inner == nil || c.inner.help || !onTop[*overviewView](c.inner) {
		t.Fatalf("esc under the help: inner %v", c.inner)
	}
}
