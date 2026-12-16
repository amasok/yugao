package tui

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

const theirID = "chg_their0000000000000000001"

// peekPump runs cmd and gives the view the preview's messages it brings back (the
// view's own readings are not run: no app.Cross here).
func peekPump(c *CrossModel, cmd tea.Cmd, depth int) {
	if cmd == nil || depth > 40 {
		return
	}
	var msg tea.Msg
	func() {
		defer func() { _ = recover() }()
		msg = cmd()
	}()
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, x := range b {
			peekPump(c, x, depth+1)
		}
		return
	}
	if v := reflect.ValueOf(msg); msg != nil && v.Kind() == reflect.Slice && v.Type().Elem() == cmdType {
		for i := range v.Len() {
			peekPump(c, v.Index(i).Interface().(tea.Cmd), depth+1)
		}
		return
	}
	switch msg.(type) {
	case peekTickMsg, peekOpenedMsg, prevMsg:
		_, next := c.Update(msg)
		peekPump(c, next, depth+1)
	}
}

func peekPress(c *CrossModel, keys ...string) {
	for _, k := range keys {
		_, cmd := c.Update(keyMsg(k))
		peekPump(c, cmd, 0)
	}
}

// peekDash is the dashboard (dashModel) with the cursor on #52, whose change in api's
// store the preview opens with the fake: a thread on a.go, the conversation and a
// proposal waiting. opens counts the openings.
func peekDash(t *testing.T, w, h int) (*CrossModel, *convWrites, *atomic.Int32) {
	t.Helper()
	q, ch := fakeFixture()
	ch.ov.ID = theirID
	ch.ov.Threads = []readmodel.Thread{fakeLineThread("th_1", "a.go", "RIGHT", 3, 3, fakeComment("cm_1", actor.Actor("user:tui"), "三行目が気になる"))}
	ch.msgs = []readmodel.Message{{ID: "msg_1", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say", Body: "a.go を見ました", Path: "a.go", Line: 3}}
	ch.drafts = []readmodel.DraftItem{{Thread: "th_wait", Kind: "line", Path: "a.go", Line: 3, Body: "止める側に倒す",
		WrittenBy: "agent:mcp:claude", AuthorKind: "agent", Proposal: "waiting"}}
	wr := &convWrites{}
	opens := &atomic.Int32{}
	c := dashModel(t, w, h)
	c.opt.Peek = func(_ context.Context, name string) (Options, func() error, error) {
		opens.Add(1)
		if name != "api" {
			return Options{}, nil, errors.New("not api: " + name)
		}
		return Options{Review: wr, Query: q}, func() error { return nil }, nil
	}
	rows := c.dashRows()
	for _, r := range rows {
		if r.Number == 52 {
			c.dash.sel[c.dash.sec] = r.ID()
		}
	}
	return c, wr, opens
}

// Each tab of the preview is drawn as the review screen's, of the change read once the
// cursor rested on the row; the repository is opened once for all its tabs.
func TestDashPeekTabsShowTheChange(t *testing.T) {
	t.Parallel()
	c, _, opens := peekDash(t, 120, 40)
	peekPress(c, "g", "t")
	if s := crossScreen(c); !strings.Contains(s, "a.go:3") || !strings.Contains(s, "全部 1") {
		t.Errorf("comments tab:\n%s", s)
	}
	peekPress(c, "g", "t")
	s := crossScreen(c)
	for _, want := range []string{"a.go", "+2 −2", "@@ -1,5 +1,5 @@", "three"} {
		if !strings.Contains(s, want) {
			t.Errorf("diff tab: no %q:\n%s", want, s)
		}
	}
	peekPress(c, "g", "t", "g", "t")
	s = crossScreen(c)
	for _, want := range []string{"止める側に倒す", "a.go を見ました", "a 受け入れる"} {
		if !strings.Contains(s, want) {
			t.Errorf("agent tab: no %q:\n%s", want, s)
		}
	}
	if n := opens.Load(); n != 1 {
		t.Errorf("opened %d times, want 1", n)
	}
}

// a on the agent tab accepts the proposal as the user, by the review screen's use case,
// as it was read; e opens its input over the dashboard.
func TestDashPeekAgentAccepts(t *testing.T) {
	t.Parallel()
	c, wr, _ := peekDash(t, 120, 40)
	c.dash.tab = tabAgent
	peekPress(c, "k", "j") // the cursor rests on #52 again
	peekPress(c, "a")
	if got := wr.got(); got != "accept user:tui th_wait" {
		t.Fatalf("a: %q", got)
	}
	if c.page != pageDash || c.inner != nil {
		t.Fatalf("a left the dashboard")
	}
	peekPress(c, "e")
	if !c.peekTyping() || !strings.Contains(crossScreen(c), "止める側に倒す") {
		t.Fatalf("e: no input:\n%s", crossScreen(c))
	}
}

// At a width of 80 the preview is hidden, and nothing is opened.
func TestDashPeekHiddenAt80(t *testing.T) {
	t.Parallel()
	c, _, opens := peekDash(t, 80, 30)
	c.dash.tab = tabComments
	peekPress(c, "k", "j")
	if n := opens.Load(); n != 0 || c.dashPreviewOn() {
		t.Errorf("width 80: opened %d, preview %v", n, c.dashPreviewOn())
	}
}

// A repository whose store is of another version is not opened: the preview shows the
// counts read; a store the opening refuses shows why.
func TestDashPeekOtherVersionAndRefused(t *testing.T) {
	t.Parallel()
	c, _, opens := peekDash(t, 120, 40)
	cr := c.repos["api"]
	cr.Status = readmodel.CrossNewer
	c.repos["api"] = cr
	c.dash.tab = tabComments
	peekPress(c, "k", "j")
	if n := opens.Load(); n != 0 {
		t.Errorf("another version: opened %d times", n)
	}
	if s := crossScreen(c); !strings.Contains(s, "● 新しい返事 2") {
		t.Errorf("another version: no counts:\n%s", s)
	}

	c2, _, _ := peekDash(t, 120, 40)
	c2.opt.Peek = func(context.Context, string) (Options, func() error, error) {
		return Options{}, nil, errors.New("store の版が違います")
	}
	c2.dash.tab = tabComments
	peekPress(c2, "k", "j")
	if s := crossScreen(c2); !strings.Contains(s, "store の版が違います") {
		t.Errorf("refused: no reason:\n%s", s)
	}
}
