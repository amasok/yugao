package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// Attack tests of the back from the overview to the dashboard (openspec/changes/archive/2026-12-15-cross-repo-first
// design.md 4 章, 決めること 7).

// backModel is the dashboard with api registered.
func backModel(t *testing.T) *CrossModel {
	t.Helper()
	c := NewCross(context.Background(), CrossOptions{})
	c.width, c.height = 80, 24
	c.reg.ok = true
	c.reg.Repos = []app.RegisteredRepo{{Name: "api", GitHub: "acme/api"}}
	c.repos["api"] = readmodel.CrossRepo{Name: "api", Status: readmodel.CrossOK}
	return c
}

// goIn goes into the repository as a dashboard's row (named row) asked (the screen is made
// without a store).
func goIn(t *testing.T, c *CrossModel, row string, req enterReq) {
	t.Helper()
	_ = row
	req.name = "api"
	c.gen++
	c.entered(late.Of(c.ticket(), enteredRepo{req: req}))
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

// From any page but the dashboard (R's screen 1) the flag is never set, whatever the request.
func TestCrossBackFlagNotOffScreen2(t *testing.T) {
	t.Parallel()
	for _, p := range []crossPage{pageRepos} {
		c := backModel(t)
		c.page = p
		c.gen++
		c.entered(late.Of(c.ticket(), enteredRepo{req: enterReq{name: "api", change: "c1"}}))
		if c.inner == nil || c.inner.opt.BackFromOverview {
			t.Errorf("page %v: inner %v", p, c.inner)
		}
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
				if c.inner == nil || c.into.leaving {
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
					if c.inner == nil || c.into.leaving {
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
			if c.inner == nil || !c.into.leaving {
				t.Fatalf("syncing: inner %v leaving %v", c.inner, c.into.leaving)
			}
			// While waiting, other keys do nothing, esc included.
			pressK(c, "esc", "j")
			if c.inner == nil || !c.into.leaving {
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
	if !c.into.leaving {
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
