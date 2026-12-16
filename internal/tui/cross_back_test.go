package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// Back from the overview to screen 2 (openspec/changes/archive/2026-12-15-cross-repo-first design.md 4 章,
// 決めること 7): the tests of tasks.md 3b.3.

// screen2In is the real store's repository on screen 2, gone into from its change's row.
func screen2In(t *testing.T) (*CrossModel, string) {
	t.Helper()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	c.toPage(pageRepo, cf.f.repo.Dir)
	toRow(t, c, "c\x00")
	row := c.selKey
	crossPress(c, "enter")
	if c.inner == nil || !onTop[*overviewView](c.inner) {
		t.Fatalf("not on the overview: %q\n%s", c.status, crossScreen(c))
	}
	if !c.inner.opt.BackFromOverview {
		t.Fatal("BackFromOverview not set from screen 2's row")
	}
	return c, row
}

// esc and q on the overview go straight back to screen 2, the cursor on the row gone into;
// the repository's list is not shown on the way.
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
			if c.page != pageRepo || cursorKey(t, c) != row {
				t.Errorf("page %v cursor %q, want screen 2 on %q", c.page, cursorKey(t, c), row)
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
		if c.inner == nil || c.leaving {
			t.Fatalf("%s went back while sending", k)
		}
	}
	if !strings.Contains(crossScreen(c), "送っています") {
		t.Errorf("no word about sending:\n%s", crossScreen(c))
	}
	c.inner.sending = false
	c.inner.inflight++
	crossPress(c, "esc")
	if c.inner == nil || !c.leaving {
		t.Fatalf("esc did not wait for the write: inner %v leaving %v", c.inner, c.leaving)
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

// Gone into from the summary, esc on the overview goes to the list as before.
func TestCrossBackFromSummaryKeepsList(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	crossPress(c, "home", "enter")
	if c.inner == nil || !onTop[*overviewView](c.inner) || c.inner.opt.BackFromOverview {
		t.Fatalf("from the summary: inner %v", c.inner)
	}
	crossPress(c, "esc")
	if c.inner == nil || !onTop[*listView](c.inner) {
		t.Fatalf("esc did not go to the list: inner %v", c.inner)
	}
	crossPress(c, "esc")
	if c.inner != nil || c.page != pageAll {
		t.Errorf("esc on the list: inner %v page %v", c.inner, c.page)
	}
}

// Gone into from "every change", the list opens; an overview opened from it goes back to
// the list, and the list's esc to screen 2.
func TestCrossBackFromAllChangesGoesByList(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	c.toPage(pageRepo, cf.f.repo.Dir)
	toRow(t, c, "A\x00")
	crossPress(c, "enter")
	if c.inner == nil || !onTop[*listView](c.inner) || c.inner.opt.BackFromOverview {
		t.Fatalf("every change: inner %v", c.inner)
	}
	crossPress(c, "home", "enter")
	if !onTop[*overviewView](c.inner) {
		t.Fatalf("enter on the list: %T", c.inner.top())
	}
	crossPress(c, "esc")
	if c.inner == nil || !onTop[*listView](c.inner) {
		t.Fatalf("esc on the overview did not go to the list: inner %v", c.inner)
	}
	crossPress(c, "esc")
	if c.inner != nil || c.page != pageRepo || cursorKey(t, c) != "A\x00"+cf.f.repo.Dir {
		t.Errorf("esc on the list: inner %v page %v cursor %q", c.inner, c.page, cursorKey(t, c))
	}
}

// Back on screen 2, the cursor is on the row gone into; once it is gone (closed, or
// started from a planned branch), on the first row of its section.
func TestCrossBackCursor(t *testing.T) {
	t.Parallel()
	read := map[string]readmodel.CrossRepo{"api": okRepo("api", xrow("api", "c1", "user"), xrow("api", "c2", "user"), xrow("api", "c3", "user"))}
	in := func(t *testing.T, row string) *CrossModel {
		c := screen2(t, reposOpts(), 100, 30, read)
		toRow(t, c, row)
		c.gen++
		c.entered(enteredMsg{gen: c.gen, req: enterReq{name: "api", change: strings.Split(row, "\x00")[2]}})
		if c.inner == nil || !c.inner.opt.BackFromOverview {
			t.Fatalf("not gone in from screen 2: %v", c.inner)
		}
		c.leave()
		c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("api", "web")}})
		return c
	}
	t.Run("kept", func(t *testing.T) {
		c := in(t, "c\x00api\x00c2")
		c.Update(peekMsg{gen: c.gen, name: "api", repo: read["api"]})
		if k := cursorKey(t, c); k != "c\x00api\x00c2" {
			t.Errorf("cursor %q", k)
		}
	})
	t.Run("gone", func(t *testing.T) {
		c := in(t, "c\x00api\x00c3")
		c.Update(peekMsg{gen: c.gen, name: "api", repo: okRepo("api", xrow("api", "c1", "user"), xrow("api", "c2", "user"))})
		if k := cursorKey(t, c); k != "c\x00api\x00c1" {
			t.Errorf("cursor %q, want the section's first row\n%s", k, crossScreen(c))
		}
	})
	t.Run("not picked", func(t *testing.T) {
		// Gone into from the first row without moving the cursor: a row read in above it
		// does not take the cursor.
		c := screen2(t, reposOpts(), 100, 30, read)
		if c.picked || cursorKey(t, c) != "c\x00api\x00c1" {
			t.Fatalf("picked %v cursor %q", c.picked, cursorKey(t, c))
		}
		c.gen++
		c.entered(enteredMsg{gen: c.gen, req: enterReq{name: "api", change: "c1"}})
		c.leave()
		first := xrow("api", "c0", "user")
		first.Updated = reposNow.Add(1)
		c.Update(peekMsg{gen: c.gen, name: "api", repo: okRepo("api", first, xrow("api", "c1", "user"), xrow("api", "c2", "user"), xrow("api", "c3", "user"))})
		if k := cursorKey(t, c); k != "c\x00api\x00c1" {
			t.Errorf("cursor %q\n%s", k, crossScreen(c))
		}
	})
}
