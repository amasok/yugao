package tui

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// A key of the dashboard pressed while the view reads: the change is gone into once the
// reading ends, with what the key asked for on top as when nothing was read (openWant).

// waitModel is moveModel, the cursor on the row of the change that opens, with web's store
// being read.
func waitModel(t *testing.T) *CrossModel {
	t.Helper()
	c, _ := moveModel(t)
	c.dash.sel[readmodel.DashApprovals] = approvalID(t, c, readChange)
	c.peeking["web"] = true
	return c
}

// webRead ends the reading of web's store, started before the way in.
func webRead(c *CrossModel) {
	_, cmd := c.Update(peekOf{name: "web", repo: okRepo("web")}.at(c.ticket() - 1))
	pumpCross(c, cmd)
}

// noWant fails when something asked of the change opened next is left.
func noWant(t *testing.T, c *CrossModel) {
	t.Helper()
	if !reflect.ValueOf(c.want).IsZero() {
		t.Errorf("left for the next change: then %v, ask %v, home %v, band %q, tab %v",
			c.want.then != nil, c.want.ask, c.want.home, c.want.band, c.want.tab)
	}
}

func TestDashWaitsThenOpensWhatWasAsked(t *testing.T) {
	t.Parallel()
	key := func(k string) func(*CrossModel) tea.Cmd {
		return func(c *CrossModel) tea.Cmd { _, cmd := c.Update(keyMsg(k)); return cmd }
	}
	row := func(c *CrossModel) readmodel.DashRow { return c.dashRows()[c.dash.cursor(c.dashRows())] }
	for name, tc := range map[string]struct {
		ask  func(*CrossModel) tea.Cmd
		done func(m *Model) bool
	}{
		"S":     {key("S"), func(m *Model) bool { return onTop[*sendView](m) }},
		"enter": {key("enter"), func(m *Model) bool { return onTop[*sendView](m) }},
		"@":     {key("@"), func(m *Model) bool { return onTop[*askView](m) }},
		// (the base is no longer moved once the change is read: b says so)
		"b": {func(c *CrossModel) tea.Cmd {
			for i := range c.repos["api"].Rows {
				c.repos["api"].Rows[i].BaseMoved = &readmodel.BaseMoved{From: "main", To: "next"}
			}
			return key("b")(c)
		}, func(m *Model) bool { return m.status == tBaseNothing.In(m.lang) }},
		"e on a fix": {func(c *CrossModel) tea.Cmd { return c.dashFixKey(row(c), "e") }, func(m *Model) bool {
			v, ok := topAs[*askView](m)
			return ok && v.want == review.RequestFix
		}},
		"enter on a result": {func(c *CrossModel) tea.Cmd {
			r := row(c)
			r.Kind, r.Result = readmodel.DashResult, &readmodel.DashResultItem{ID: "th_gone", Thread: "th_gone"}
			return c.dashEnter(r)
		}, func(m *Model) bool { return m.status == tDashResNoThread.In(m.lang) }},
		"a on a proposal": {func(c *CrossModel) tea.Cmd {
			return c.dashOpenProposal(row(c), readmodel.DraftItem{Thread: "th_p", Kind: "thread_reply"})
		}, func(m *Model) bool { return m.propPick["th_p"] == "reply" }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := waitModel(t)
			pumpCross(c, tc.ask(c))
			if c.inner != nil || c.way.wait == nil {
				t.Fatalf("not waiting: inner %v, status %q", c.inner != nil, c.status)
			}
			webRead(c)
			if c.inner == nil {
				t.Fatalf("not gone in: %q", c.status)
			}
			if !tc.done(c.inner) {
				t.Errorf("what was asked for did not come: top %T, status %q\n%s", c.inner.top(), c.inner.status, crossScreen(c))
			}
			noWant(t, c)
		})
	}
}

// Asked for from outside while changes are linked: the list opens under its band, and what
// the line below said before is not said to be of it.
func TestDashWaitsForOutside(t *testing.T) {
	t.Parallel()
	c, _ := moveModel(t)
	c.linkBusy = true
	c.setStatus("前の知らせ")
	got, cmd := approve(c, moveTarget, "cli")
	pumpCross(c, cmd)
	if got.state != remoteOpened || c.inner != nil || c.way.wait == nil {
		t.Fatalf("%+v, inner %v, waiting %v, status %q", got, c.inner != nil, c.way.wait != nil, c.status)
	}
	if c.status != "前の知らせ" {
		t.Errorf("waiting: %q", c.status)
	}
	_, cmd = c.Update(late.Of(c.ticket()-1, crossLinked{}))
	pumpCross(c, cmd)
	if c.inner == nil || !onTop[*sendView](c.inner) || !strings.Contains(crossScreen(c), " 外から開きました: "+moveTarget+" ") {
		t.Fatalf("no list with its band:\n%s", crossScreen(c))
	}
	noWant(t, c)
}

// Not gone into after waiting, whatever the reason: nothing is left for the change opened next.
func TestDashWaitsNotGoneInto(t *testing.T) {
	t.Parallel()
	for name, enter := range map[string]func(context.Context, string, bool, int) (Options, func() error, error){
		"no way in": nil,
		"failed": func(context.Context, string, bool, int) (Options, func() error, error) {
			return Options{}, nil, errors.New("why not")
		},
	} {
		c := waitModel(t)
		c.opt.Enter = enter
		pressCross(c, "S")
		if c.way.wait == nil || c.want.then == nil {
			t.Fatalf("%s: waiting %v, then %v", name, c.way.wait != nil, c.want.then != nil)
		}
		webRead(c)
		if c.inner != nil || c.way.on() || c.status == "" {
			t.Errorf("%s: inner %v, on the way %v, status %q", name, c.inner != nil, c.way.on(), c.status)
		}
		noWant(t, c)
	}
}

// @ on a change of a bare repository whose worktrees could not be read: the change opened
// from outside next does not get the screen of asking.
func TestDashAskedLeavesNothingForOutside(t *testing.T) {
	t.Parallel()
	c, _ := moveModel(t)
	web := okRepo("web")
	web.Bare = true
	c.repos["web"] = web
	c.opt.Worktrees = func(context.Context, string) (readmodel.RepoWorktrees, error) {
		return readmodel.RepoWorktrees{}, errors.New("why not")
	}
	pumpCross(c, c.dashAsk(readmodel.DashRow{Section: readmodel.DashReview, Kind: readmodel.DashTheirs, Key: "web", ChangeID: mark17,
		Number: 17, Theirs: &readmodel.TheirsRow{Number: 17, ChangeID: mark17}}))
	if c.inner != nil || !c.isErr {
		t.Fatalf("inner %v, status %q", c.inner != nil, c.status)
	}
	_, cmd := c.Update(remoteMsg{target: moveTarget, from: "cli", at: c.opt.Now(), reply: make(chan remoteReply, 1)})
	pumpCross(c, cmd)
	if c.inner == nil || onTop[*askView](c.inner) {
		t.Errorf("inner %v:\n%s", c.inner != nil, crossScreen(c))
	}
}
