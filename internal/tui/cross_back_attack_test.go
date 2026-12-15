package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attack tests of the back from the overview to screen 2 (openspec/changes/archive/2026-12-15-cross-repo-first
// design.md 4 章, 決めること 7).

// backModel is screen 2 of api (sectionsModel: 2 changes, the others' PRs of three asks).
func backModel(t *testing.T) *CrossModel {
	t.Helper()
	c := sectionsModel(CrossOptions{})
	c.toPage(pageRepo, "api")
	return c
}

// goIn goes into the repository as the row asked (the screen is made without a store).
func goIn(t *testing.T, c *CrossModel, row string, req enterReq) {
	t.Helper()
	toRow(t, c, row)
	req.name = "api"
	c.gen++
	c.entered(enteredMsg{gen: c.gen, req: req})
	if c.inner == nil {
		t.Fatalf("did not go in: %q", c.status)
	}
}

// withOverview puts an overview over the list of the screen gone into.
func withOverview(t *testing.T, c *CrossModel) {
	t.Helper()
	if len(c.inner.stack) == 1 {
		c.inner.pushView(newOverviewView())
	}
	if !c.inner.atOverview() {
		t.Fatalf("not at the overview: %d views", len(c.inner.stack))
	}
}

// pressK gives keys without running the commands they return (the screens have no store).
func pressK(c *CrossModel, keys ...string) {
	for _, k := range keys {
		c.Update(keyMsg(k))
	}
}

// Every row of screen 2 that opens an overview sets BackFromOverview; "every change", the
// "more" row and the summary's rows do not.
func TestCrossBackFlagByRow(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		row  string
		req  enterReq
		want bool
	}{
		{"change", "c\x00api\x00c1", enterReq{change: "c1"}, true},
		{"other PR (to start)", "o\x00api\x0052", enterReq{pr: 52, label: "#52", expect: "acme/api"}, true},
		{"other PR (open change)", "o\x00api\x0052", enterReq{change: "c9"}, true},
		{"planned", "c\x00api\x00c1", enterReq{plan: &readmodel.PlannedRow{}}, true},
		{"mine", "c\x00api\x00c1", enterReq{mine: 3, head: "h", base: "main", expect: "acme/api"}, true},
		{"mine via bare worktree", "c\x00api\x00c1", enterReq{mine: 3, wt: "/w/main"}, true},
		{"change via bare worktree", "c\x00api\x00c1", enterReq{change: "c1", wt: "/w/main", migrate: true, from: 1}, true},
		{"pr via fresh store", "o\x00api\x0052", enterReq{pr: 52, fresh: true, wt: "/w/main"}, true},
		{"every change", "c\x00api\x00c1", enterReq{}, false},
		{"more", "c\x00api\x00c1", enterReq{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := backModel(t)
			goIn(t, c, tc.row, tc.req)
			if got := c.inner.opt.BackFromOverview; got != tc.want {
				t.Errorf("BackFromOverview %v, want %v", got, tc.want)
			}
		})
	}
}

// From the summary or any page but screen 2 the flag is never set, whatever the request.
func TestCrossBackFlagNotOffScreen2(t *testing.T) {
	t.Parallel()
	for _, p := range []crossPage{pageAll, pageRepos} {
		c := sectionsModel(CrossOptions{})
		c.page = p
		c.gen++
		c.entered(enteredMsg{gen: c.gen, req: enterReq{name: "api", change: "c1"}})
		if c.inner == nil || c.inner.opt.BackFromOverview {
			t.Errorf("page %v: inner %v", p, c.inner)
		}
	}
}

// Nothing is entered over a repository already gone into (the flag is not set twice, and
// backPath is not made by the dropped message).
func TestCrossBackEnteredIgnoredLeavesBackPath(t *testing.T) {
	t.Parallel()
	c := backModel(t)
	goIn(t, c, "c\x00api\x00c1", enterReq{change: "c1"})
	want := slices.Clone(c.backPath)
	c.selKey = "o\x00api\x0052"
	c.entered(enteredMsg{gen: c.gen, req: enterReq{name: "api", pr: 52}})
	if !slices.Equal(c.backPath, want) {
		t.Errorf("backPath %v, want %v", c.backPath, want)
	}
}

// What is over the overview takes esc and q first: none of them goes back.
func TestCrossBackUnderOverlays(t *testing.T) {
	t.Parallel()
	overlays := map[string]func(m *Model){
		"confirm": func(m *Model) { m.confirm = &confirmState{text: "?", yes: func() tea.Cmd { return nil }} },
		"input":   func(m *Model) { m.input = &inputState{} },
		"wk":      func(m *Model) { m.wk = &webKeys{} },
		"pick":    func(m *Model) { m.gh.pick = &pickState{prs: []review.OpenPR{{}}} },
		"others":  func(m *Model) { m.others = &othersPick{} },
		"help":    func(m *Model) { m.help = true },
	}
	for name, set := range overlays {
		for _, k := range []string{"esc", "q"} {
			t.Run(name+"/"+k, func(t *testing.T) {
				t.Parallel()
				c := backModel(t)
				goIn(t, c, "c\x00api\x00c1", enterReq{change: "c1"})
				withOverview(t, c)
				set(c.inner)
				if c.inner.atOverview() {
					t.Fatal("atOverview with an overlay")
				}
				cmd := c.innerKey(keyMsg(k))
				if c.inner == nil || c.leaving {
					t.Fatalf("%s went back over %s", k, name)
				}
				if cmd != nil {
					if _, quit := cmd().(tea.QuitMsg); quit {
						t.Errorf("%s over %s quit the program", k, name)
					}
				}
			})
		}
	}
}

// The merge and fast-forward screens over the overview: esc and q do not go back to screen
// 2; while one is busy (sending) nothing goes back at all.
func TestCrossBackOverMergeAndFastForward(t *testing.T) {
	t.Parallel()
	views := map[string]func() view{
		"merge": func() view { return &mergeView{pv: mergePreview("c1")} },
		"ff":    func() view { return &ffView{pv: ffPreview("c1")} },
	}
	for name, mk := range views {
		for _, busy := range []bool{false, true} {
			for _, k := range []string{"esc", "q"} {
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					c := backModel(t)
					goIn(t, c, "c\x00api\x00c1", enterReq{change: "c1"})
					withOverview(t, c)
					v := mk()
					switch x := v.(type) {
					case *mergeView:
						x.busy = busy
					case *ffView:
						x.busy = busy
					}
					c.inner.pushView(v)
					if c.inner.atOverview() {
						t.Fatal("atOverview over the screen")
					}
					if busy && !c.inner.sendingNow() {
						t.Fatal("busy screen is not sending")
					}
					cmd := c.innerKey(keyMsg(k))
					if c.inner == nil || c.leaving {
						t.Fatalf("%s/%s busy=%v went back", name, k, busy)
					}
					if busy && len(c.inner.stack) != 3 {
						t.Errorf("%s busy: the screen closed (%d views)", name, len(c.inner.stack))
					}
					if cmd != nil {
						if _, quit := cmd().(tea.QuitMsg); quit {
							t.Errorf("%s/%s quit the program", name, k)
						}
					}
				})
			}
		}
	}
}

// The overview alone, sending: refused whichever key; syncing and inflight are waited for;
// both ended, it goes.
func TestCrossBackWaitsForSyncAndInflight(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"esc", "q"} {
		t.Run(k, func(t *testing.T) {
			t.Parallel()
			c := backModel(t)
			goIn(t, c, "c\x00api\x00c1", enterReq{change: "c1"})
			withOverview(t, c)
			c.inner.gh.syncing = map[string]bool{"c1": true}
			pressK(c, k)
			if c.inner == nil || !c.leaving {
				t.Fatalf("syncing: inner %v leaving %v", c.inner, c.leaving)
			}
			// While waiting, other keys do nothing, esc included.
			pressK(c, "esc", "j")
			if c.inner == nil || !c.leaving {
				t.Fatalf("a key during the wait: inner %v", c.inner)
			}
			c.inner.gh.syncing = nil
			c.inner.inflight = 1
			c.forward(nil)
			if c.inner == nil {
				t.Fatal("left with a write running")
			}
			c.inner.inflight = 0
			c.forward(nil)
			if c.inner != nil {
				t.Error("did not go back once everything ended")
			}
		})
	}
}

// While waiting, q quits (as it does on the list's wait); esc does nothing.
func TestCrossBackLeavingQ(t *testing.T) {
	t.Parallel()
	c := backModel(t)
	goIn(t, c, "c\x00api\x00c1", enterReq{change: "c1"})
	withOverview(t, c)
	c.inner.inflight = 1
	pressK(c, "q")
	if !c.leaving {
		t.Fatal("not waiting")
	}
	cmd := c.innerKey(keyMsg("q"))
	if cmd == nil {
		t.Fatal("q while leaving did nothing")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("q while leaving did not quit")
	}
	if cmd := c.innerKey(keyMsg("esc")); cmd != nil || c.inner == nil {
		t.Error("esc while leaving did something")
	}
}

// The list has not been seen from an entry whose overview never opened: the user goes on
// from the list, and an overview opened there goes back to the list (not past it).
func TestCrossBackOverviewOpenedFromListGoesToList(t *testing.T) {
	t.Parallel()
	c := backModel(t)
	// Another person's PR whose start failed (no Sync): the list is what is shown.
	goIn(t, c, "o\x00api\x0052", enterReq{pr: 52, label: "#52", expect: "acme/api"})
	if !onTop[*listView](c.inner) {
		t.Fatalf("not on the list: %T", c.inner.top())
	}
	// The user opens a change from the list: enter on it (the screens have no store here,
	// so the overview is put on by hand).
	pressK(c, "enter")
	withOverview(t, c)
	pressK(c, "esc")
	if c.inner == nil || !onTop[*listView](c.inner) {
		t.Fatalf("esc on an overview opened from the list skipped the list: inner %v", c.inner)
	}
}

// The user's cursor movement on screen 2 drops backPath, whatever the key.
func TestCrossBackPathDroppedByMoves(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"j", "down", "k", "up", "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "home", "G", "end"} {
		t.Run(k, func(t *testing.T) {
			t.Parallel()
			c := backModel(t)
			goIn(t, c, "o\x00api\x0052", enterReq{change: "c9"})
			if c.backPath == nil {
				t.Fatal("no backPath on entering")
			}
			c.leave()
			if c.backPath == nil {
				t.Fatal("backPath lost on leaving")
			}
			pressK(c, k)
			if c.backPath != nil {
				t.Errorf("%s left backPath %v", k, c.backPath)
			}
		})
	}
}

// Other ways the rows change drop it too: a filter, a page change.
func TestCrossBackPathDroppedByFilterAndPage(t *testing.T) {
	t.Parallel()
	c := backModel(t)
	goIn(t, c, "c\x00api\x00c1", enterReq{change: "c1"})
	c.leave()
	c.refilter()
	if c.backPath != nil {
		t.Errorf("refilter left %v", c.backPath)
	}
	goIn(t, c, "c\x00api\x00c1", enterReq{change: "c1"})
	c.leave()
	c.toPage(pageAll, "")
	c.toPage(pageRepo, "api")
	if c.backPath != nil {
		t.Errorf("a page change left %v", c.backPath)
	}
}

// Entering a repository from "every change" after a back clears the old backPath.
func TestCrossBackPathClearedByLaterEntry(t *testing.T) {
	t.Parallel()
	c := backModel(t)
	goIn(t, c, "c\x00api\x00c1", enterReq{change: "c1"})
	c.leave()
	if c.backPath == nil {
		t.Fatal("no backPath")
	}
	c.gen++
	c.entered(enteredMsg{gen: c.gen, req: enterReq{name: "api"}})
	if c.inner == nil || c.inner.opt.BackFromOverview || c.backPath != nil {
		t.Errorf("inner %v backPath %v", c.inner, c.backPath)
	}
}

// The row gone but its section still shows the other rows: the cursor is on the section's
// first row; the whole section gone: a row still there; the section folded: its heading.
func TestCrossBackCursorSections(t *testing.T) {
	t.Parallel()
	t.Run("section stays", func(t *testing.T) {
		t.Parallel()
		c := backModel(t)
		goIn(t, c, "c\x00api\x00c2", enterReq{change: "c2"})
		c.leave()
		c.repos["api"] = okRepo("api", xrow("api", "c1", "user"))
		c.clamp()
		if k := cursorKey(t, c); k != "c\x00api\x00c1" {
			t.Errorf("cursor %q", k)
		}
	})
	t.Run("all rows of the section gone", func(t *testing.T) {
		t.Parallel()
		c := backModel(t)
		goIn(t, c, "o\x00api\x0052", enterReq{change: "c9"})
		c.leave()
		c.others = &readmodel.Others{ReadAt: c.others.ReadAt}
		c.clamp()
		items, _ := c.layout(max(c.width, 20))
		if c.cursor < 0 || c.cursor >= len(items) {
			t.Fatalf("cursor %d of %d", c.cursor, len(items))
		}
		if c.selKey != items[c.cursor].key() {
			t.Errorf("selKey %q is not the cursor's row %q", c.selKey, items[c.cursor].key())
		}
	})
	t.Run("only the inner section gone", func(t *testing.T) {
		t.Parallel()
		c := backModel(t)
		goIn(t, c, "o\x00api\x0052", enterReq{change: "c9"})
		path := slices.Clone(c.backPath)
		if len(path) < 2 {
			t.Skipf("path %v is not nested", path)
		}
		c.leave()
		prs := c.others.PRs[:0:0]
		for _, p := range c.others.PRs {
			if p.Number != 52 {
				prs = append(prs, p)
			}
		}
		c.others = &readmodel.Others{ReadAt: c.others.ReadAt, PRs: prs}
		c.clamp()
		items, _ := c.layout(max(c.width, 20))
		it := items[c.cursor]
		if it.kind == itemSection || !slices.Contains(it.path, path[0]) {
			t.Errorf("cursor %q is not a row of %q", it.key(), path[0])
		}
	})
	t.Run("innermost section wins", func(t *testing.T) {
		t.Parallel()
		c := backModel(t)
		goIn(t, c, "o\x00api\x0077", enterReq{change: "c9"})
		path := slices.Clone(c.backPath)
		c.leave()
		prs := slices.Clone(c.others.PRs)
		prs = slices.DeleteFunc(prs, func(p readmodel.OtherPR) bool { return p.Number == 77 })
		prs = append(prs, readmodel.OtherPR{Repo: "api", Number: 78, Title: "Other", Author: "bob", Ask: "team", UpdatedAt: c.others.ReadAt})
		c.others = &readmodel.Others{ReadAt: c.others.ReadAt, PRs: prs}
		c.clamp()
		if k := cursorKey(t, c); !strings.HasPrefix(k, "o\x00api\x0078") {
			t.Errorf("cursor %q (path %v), want PR 78 (the section's first row), not another section's", k, path)
		}
	})
	t.Run("section folded", func(t *testing.T) {
		t.Parallel()
		c := backModel(t)
		goIn(t, c, "c\x00api\x00c2", enterReq{change: "c2"})
		inner := c.backPath[len(c.backPath)-1]
		c.leave()
		c.foldState()[inner] = true
		c.clamp()
		items, _ := c.layout(max(c.width, 20))
		it := items[c.cursor]
		if it.kind != itemSection || it.sec != inner {
			t.Errorf("cursor %q, want the heading of %q", it.key(), inner)
		}
	})
	t.Run("no path (row not on show)", func(t *testing.T) {
		t.Parallel()
		c := backModel(t)
		c.selKey = "c\x00api\x00nothing"
		c.picked = true
		c.gen++
		c.entered(enteredMsg{gen: c.gen, req: enterReq{name: "api", change: "c1"}})
		if c.backPath != nil {
			t.Errorf("backPath %v for a row not shown", c.backPath)
		}
		c.leave()
		c.clamp()
		items, _ := c.layout(max(c.width, 20))
		if c.cursor < 0 || c.cursor >= len(items) {
			t.Errorf("cursor %d of %d", c.cursor, len(items))
		}
	})
}

// sectionStart on odd input: no items, no path, a path of ids not shown.
func TestSectionStartEdges(t *testing.T) {
	t.Parallel()
	if i, ok := sectionStart(nil, []string{"x"}); ok || i != 0 {
		t.Errorf("no items: %d %v", i, ok)
	}
	items := []crossItem{{kind: itemSection, sec: "a"}, {kind: itemChange, path: []string{"a"}}}
	if _, ok := sectionStart(items, nil); ok {
		t.Error("no path found a section")
	}
	if _, ok := sectionStart(items, []string{"zz"}); ok {
		t.Error("an unknown section was found")
	}
	if i, ok := sectionStart(items, []string{"a"}); !ok || i != 1 {
		t.Errorf("a: %d %v, want the first row (1)", i, ok)
	}
	// Folded: only its heading.
	if i, ok := sectionStart(items[:1], []string{"a"}); !ok || i != 0 {
		t.Errorf("folded: %d %v", i, ok)
	}
	// Nested path: the innermost shown wins; an inner one gone falls to the outer.
	nested := []crossItem{{kind: itemSection, sec: "o"}, {kind: itemChange, path: []string{"o", "i"}}}
	if i, ok := sectionStart(nested, []string{"o", "i"}); !ok || i != 1 {
		t.Errorf("nested: %d %v", i, ok)
	}
	if i, ok := sectionStart(nested[:1], []string{"o", "i"}); !ok || i != 0 {
		t.Errorf("outer only: %d %v", i, ok)
	}
}
