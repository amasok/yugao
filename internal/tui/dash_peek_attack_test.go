package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// peekCountQ counts the overview readings of the preview's screen.
type peekCountQ struct {
	*fakeQuery
	ov atomic.Int32
}

func (q *peekCountQ) Overview(ctx context.Context, v actor.Actor, ref string) (readmodel.Overview, error) {
	q.ov.Add(1)
	return q.fakeQuery.Overview(ctx, v, ref)
}

type peekRig struct {
	c      *CrossModel
	wr     *convWrites
	q      *peekCountQ
	ch     *fakeChange
	opens  *atomic.Int32
	closes *atomic.Int32
}

// peekRigOn is the dashboard with the cursor on #52, whose store opens with the fakes;
// edit changes the change before it is read.
func peekRigOn(t *testing.T, w, h int, edit func(ch *fakeChange)) *peekRig {
	t.Helper()
	fq, ch := fakeFixture()
	ch.ov.ID = theirID
	ch.ov.Threads = []readmodel.Thread{fakeLineThread("th_1", "a.go", "RIGHT", 3, 3, fakeComment("cm_1", actor.Actor("user:tui"), "三行目が気になる"))}
	ch.msgs = []readmodel.Message{{ID: "msg_1", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say", Body: "a.go を見ました", Path: "a.go", Line: 3}}
	ch.drafts = []readmodel.DraftItem{{Thread: "th_wait", Kind: "line", Path: "a.go", Line: 3, Body: "止める側に倒す",
		WrittenBy: "agent:mcp:claude", AuthorKind: "agent", Proposal: "waiting"}}
	if edit != nil {
		edit(ch)
	}
	q := &peekCountQ{fakeQuery: fq}
	rig := &peekRig{wr: &convWrites{}, q: q, ch: ch, opens: &atomic.Int32{}, closes: &atomic.Int32{}}
	c := dashModel(t, w, h)
	c.opt.Peek = func(_ context.Context, name string) (Options, func() error, error) {
		rig.opens.Add(1)
		if name != "api" {
			return Options{}, nil, errors.New("not api: " + name)
		}
		return Options{Review: rig.wr, Query: q}, func() error { rig.closes.Add(1); return nil }, nil
	}
	for _, r := range c.dashRows() {
		if r.Number == 52 {
			c.dash.sel[c.dash.sec] = r.ID()
		}
	}
	rig.c = c
	return rig
}

// peekMsgs runs cmd (not delivering anything) and gives back the preview's own ticks.
func peekTicks(cmd tea.Cmd, depth int) []peekTickMsg {
	if cmd == nil || depth > 20 {
		return nil
	}
	var msg tea.Msg
	func() {
		defer func() { _ = recover() }()
		msg = cmd()
	}()
	switch m := msg.(type) {
	case peekTickMsg:
		return []peekTickMsg{m}
	case tea.BatchMsg:
		var out []peekTickMsg
		for _, x := range m {
			out = append(out, peekTicks(x, depth+1)...)
		}
		return out
	}
	return nil
}

// press1 presses k and gives the ticks the key made.
func (r *peekRig) press1(k string) []peekTickMsg {
	_, cmd := r.c.Update(keyMsg(k))
	return peekTicks(cmd, 0)
}

// deliver gives the tick to the view and runs what it brings back.
func (r *peekRig) deliver(tk peekTickMsg) {
	_, cmd := r.c.Update(tk)
	peekPump(r.c, cmd, 0)
}

// Moving the cursor off the row and back before the reading's tick fires (the tick finds
// the cursor elsewhere and reads nothing) must not leave the preview "reading…" forever:
// once the cursor rests on the row again it is read.
func TestPeekAttackReturnToRowAfterTickWasSpent(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, nil)
	r.c.dash.tab = tabComments
	r.press1("k") // #318, not imported: not previewed
	ticks := r.press1("j")
	if len(ticks) != 1 {
		t.Fatalf("no tick on #52: %v", ticks)
	}
	r.press1("k")       // away again before the tick fires
	r.deliver(ticks[0]) // the tick finds the cursor on #318
	if n := r.opens.Load(); n != 0 {
		t.Fatalf("read a row the cursor is not on: %d opens", n)
	}
	more := r.press1("j") // back on #52, to rest
	for _, tk := range more {
		r.deliver(tk)
	}
	if n := r.opens.Load(); n != 1 {
		t.Errorf("the cursor rests on #52 again but it was never read (opens %d):\n%s", n, crossScreen(r.c))
	}
	if s := crossScreen(r.c); strings.Contains(s, "読み込み中") {
		t.Errorf("still reading…:\n%s", s)
	}
}

// Rows passed quickly are not read: only the row the cursor rests on is (a stale tick
// reads nothing).
func TestPeekAttackFastCursorReadsTheLastRowOnly(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, nil)
	r.c.dash.tab = tabComments
	var ticks []peekTickMsg
	ticks = append(ticks, r.press1("k")...)
	ticks = append(ticks, r.press1("j")...) // #52
	ticks = append(ticks, r.press1("2")...) // mine published
	ticks = append(ticks, r.press1("l")...) // local work
	if len(ticks) < 2 {
		t.Fatalf("too few ticks %v", ticks)
	}
	for _, tk := range ticks[:len(ticks)-1] {
		r.deliver(tk)
	}
	if n := r.opens.Load(); n != 0 || r.q.ov.Load() != 0 {
		t.Fatalf("stale ticks read: opens %d, overviews %d", n, r.q.ov.Load())
	}
	r.deliver(ticks[len(ticks)-1])
	if n := r.q.ov.Load(); n != 1 {
		t.Errorf("overview readings = %d, want 1 (the last row only)", n)
	}
	if n := r.opens.Load(); n != 1 {
		t.Errorf("opens = %d, want 1", n)
	}
}

// Messages of a preview screen gone (an older generation) are dropped.
func TestPeekAttackStaleGenerationDropped(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, nil)
	r.c.dash.tab = tabAgent
	peekPress(r.c, "k", "j")
	pm := r.c.peek.m
	if pm == nil || !pm.convHere() {
		t.Fatalf("not read: %v", pm)
	}
	before := len(pm.conv.msgs)
	old := r.c.peek.ticket() - 1
	cmd := r.c.gotPeek(late.Of(old, tea.Msg(readFor(pm.convKey(), convRead{msgs: readmodel.Messages{Messages: nil}, drafts: readmodel.Drafts{}}))))
	if cmd != nil || len(pm.conv.msgs) != before {
		t.Errorf("old generation applied: cmd %v, msgs %d (was %d)", cmd != nil, len(pm.conv.msgs), before)
	}
	// A message for a screen closed (none open) is dropped, too.
	r.c.peekCloseNow()
	if r.c.gotPeek(late.Of(r.c.peek.ticket(), tea.Msg(convMsg{}))) != nil {
		t.Errorf("a message for no screen made a command")
	}
}

// A store opened after the preview moved on is closed, not kept; so is a second opening.
func TestPeekAttackLateOpenedStoreClosed(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, nil)
	r.c.dash.tab = tabComments
	var closed atomic.Int32
	cl := func() error { closed.Add(1); return nil }
	cmd := r.c.peekOpened(late.Of(r.c.peek.ticket()-1, peekedRepo{key: "api", opt: Options{}, close: cl}))
	if cmd == nil {
		t.Fatal("a store opened late is not closed")
	}
	cmd()
	if closed.Load() != 1 || r.c.peek.m != nil {
		t.Errorf("late store: closed %d, screen %v", closed.Load(), r.c.peek.m != nil)
	}
	// With a screen open, a second opening of the same generation is closed.
	peekPress(r.c, "k", "j")
	if r.c.peek.m == nil {
		t.Fatal("not open")
	}
	cmd = r.c.peekOpened(late.Of(r.c.peek.ticket(), peekedRepo{key: "api", close: cl}))
	if cmd == nil {
		t.Fatal("a second store is kept")
	}
	cmd()
	if closed.Load() != 2 {
		t.Errorf("second store not closed: %d", closed.Load())
	}
}

// enter (going into the repository) closes the preview's store once, and so does the
// view's Close; the store is never closed twice.
func TestPeekAttackEnterClosesPreviewStoreOnce(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, nil)
	r.c.opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		return Options{}, nil, errors.New("not here")
	}
	r.c.dash.tab = tabComments
	peekPress(r.c, "k", "j")
	if r.opens.Load() != 1 || r.c.peek.m == nil {
		t.Fatalf("not open: opens %d", r.opens.Load())
	}
	peekPress(r.c, "enter")
	if n := r.closes.Load(); n != 1 {
		t.Errorf("after enter: closes = %d, want 1", n)
	}
	if r.c.peek.m != nil {
		t.Errorf("the preview's screen stays after enter")
	}
	r.c.Close()
	r.c.Close()
	if n := r.closes.Load(); n != 1 {
		t.Errorf("after Close: closes = %d, want 1", n)
	}
}

// Close with the preview open closes its store, once.
func TestPeekAttackCloseClosesPreviewStore(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, nil)
	r.c.dash.tab = tabComments
	peekPress(r.c, "k", "j")
	if r.opens.Load() != 1 {
		t.Fatalf("opens %d", r.opens.Load())
	}
	r.c.Close()
	r.c.Close()
	if n := r.closes.Load(); n != 1 {
		t.Errorf("closes = %d, want 1", n)
	}
}

// The agent tab's keys answer proposals only on the agent tab, only once it is read, and
// only a waiting one.
func TestPeekAttackAgentKeysOnlyWhereTheyBelong(t *testing.T) {
	t.Parallel()
	// Not read yet: nothing is written, whatever the key.
	r := peekRigOn(t, 120, 40, nil)
	r.c.dash.tab = tabAgent
	for _, k := range []string{"a", "x", "e"} {
		r.c.Update(keyMsg(k))
	}
	if got := r.wr.got(); got != "" || r.c.peekTyping() {
		t.Errorf("keys before the reading: wrote %q, typing %v", got, r.c.peekTyping())
	}
	// Another tab: a, x, e are not the agent's.
	for _, tab := range []tabKind{tabComments, tabDiff, tabSpec} {
		r := peekRigOn(t, 120, 40, nil)
		r.c.dash.tab = tab
		peekPress(r.c, "k", "j")
		peekPress(r.c, "a", "x", "e")
		if got := r.wr.got(); got != "" || r.c.peekTyping() {
			t.Errorf("tab %v: wrote %q, typing %v", tab, got, r.c.peekTyping())
		}
	}
	// Nothing waiting (only an accepted one): a, e, x do nothing.
	r = peekRigOn(t, 120, 40, func(ch *fakeChange) { ch.drafts[0].Proposal = "accepted" })
	r.c.dash.tab = tabAgent
	peekPress(r.c, "k", "j")
	peekPress(r.c, "a", "x", "e")
	if got := r.wr.got(); got != "" || r.c.peekTyping() {
		t.Errorf("accepted proposal: wrote %q, typing %v", got, r.c.peekTyping())
	}
}

// x throws the proposal away as the user; e and esc leave the dashboard as it was, and the
// keys typed in the input (q, ctrl+c aside) do not leave the dashboard.
func TestPeekAttackDiscardAndEditInput(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, nil)
	r.c.dash.tab = tabAgent
	peekPress(r.c, "k", "j")
	peekPress(r.c, "x")
	if got := r.wr.got(); got != "discard user:tui th_wait" {
		t.Fatalf("x: %q", got)
	}
	peekPress(r.c, "e")
	if !r.c.peekTyping() {
		t.Fatalf("e: no input")
	}
	rpress(r.c, "q", "j", "k", "2") // (not pumped: the input's blink timers are slow)
	if !r.c.peekTyping() || r.c.page != pageDash || r.c.inner != nil {
		t.Errorf("typing left the input: typing %v page %v", r.c.peekTyping(), r.c.page)
	}
	if got := r.wr.got(); strings.Contains(got, "accept") {
		t.Errorf("typing accepted: %q", got)
	}
	rpress(r.c, "esc", "y") // changed: esc asks, y gives up
	if r.c.peekTyping() {
		t.Errorf("esc did not close the input")
	}
	if s := crossScreen(r.c); !strings.Contains(s, "1 レビュー待ち") {
		t.Errorf("not back on the dashboard:\n%s", s)
	}
}

// x on an accepted plan asks on the dashboard's own line: y throws it away, any other key
// leaves it, and no question stays behind for the y typed in an input opened later.
func TestPeekAttackPlanAsk(t *testing.T) {
	t.Parallel()
	open := func(t *testing.T) *peekRig {
		r := peekRigOn(t, 120, 40, func(ch *fakeChange) {
			plan := readmodel.DraftItem{Thread: "th_1", Kind: "plan", Path: "a.go", Line: 3, Body: "受け入れた案",
				WrittenBy: "agent:mcp:claude", AuthorKind: "agent", Proposal: "accepted", Version: 2}
			ch.ov.Threads[0].Plan = planOf("accepted", 2, "受け入れた案")
			ch.drafts = append(ch.drafts, plan)
		})
		r.c.dash.tab = tabAgent
		peekPress(r.c, "k", "j")
		pm := r.c.peek.m
		if pm == nil {
			t.Fatal("no preview")
		}
		pm.stack[len(pm.stack)-1].(*tabsView).agent.sel = "th_1"
		peekPress(r.c, "x")
		if got := r.wr.got(); got != "" || pm.confirm != nil || r.c.confirm == nil {
			t.Fatalf("x: wrote %q, the preview asks %v, the dashboard asks %v (%q)", got, pm.confirm != nil, r.c.confirm != nil, r.c.status)
		}
		if s := crossScreen(r.c); !strings.Contains(s, "受け入れた対応案を捨てます") {
			t.Fatalf("the question is not drawn:\n%s", s)
		}
		return r
	}
	t.Run("y", func(t *testing.T) {
		t.Parallel()
		r := open(t)
		peekPress(r.c, "y")
		if got := r.wr.got(); got != "discard-accepted-plan user:tui th_1 v2" {
			t.Errorf("y: %q", got)
		}
	})
	t.Run("another key, then y in an input", func(t *testing.T) {
		t.Parallel()
		r := open(t)
		peekPress(r.c, "n")
		r.c.peek.m.stack[len(r.c.peek.m.stack)-1].(*tabsView).agent.sel = "th_wait"
		peekPress(r.c, "e")
		if !r.c.peekTyping() {
			t.Fatalf("e: no input (%q)", r.c.status)
		}
		rpress(r.c, "y")
		if got := r.wr.got(); got != "" || !r.c.peekTyping() {
			t.Errorf("y in the input: wrote %q, typing %v", got, r.c.peekTyping())
		}
	})
	t.Run("the preview closed under it", func(t *testing.T) {
		t.Parallel()
		r := open(t)
		r.c.peekCloseNow()
		peekPress(r.c, "y")
		if got := r.wr.got(); got != "" {
			t.Errorf("y: %q", got)
		}
	})
}

// gt and gT go round through the agent tab (it is not skipped).
func TestPeekAttackGtVisitsAgentTab(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, nil)
	seen := map[tabKind]bool{}
	for range 10 {
		peekPress(r.c, "g", "t")
		seen[r.c.dash.tab] = true
	}
	if !seen[tabAgent] {
		t.Errorf("gt never reached the agent tab: %v", seen)
	}
	seen = map[tabKind]bool{}
	for range 10 {
		peekPress(r.c, "g", "T")
		seen[r.c.dash.tab] = true
	}
	if !seen[tabAgent] {
		t.Errorf("gT never reached the agent tab: %v", seen)
	}
}

// ]p and [p on the agent tab with two proposals pick the next and the previous, and the
// picked one is what a answers.
func TestPeekAttackPickProposal(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, func(ch *fakeChange) {
		ch.drafts = append(ch.drafts, readmodel.DraftItem{Thread: "th_two", Kind: "line", Path: "a.go", Line: 4, Body: "二つ目の提案",
			WrittenBy: "agent:mcp:claude", AuthorKind: "agent", Proposal: "waiting"})
	})
	r.c.dash.tab = tabAgent
	peekPress(r.c, "k", "j")
	peekPress(r.c, "]", "p")
	crossScreen(r.c) // (a accepts what was drawn whole)
	peekPress(r.c, "a")
	if got := r.wr.got(); got != "accept user:tui th_two" {
		t.Errorf("]p then a: %q", got)
	}
	peekPress(r.c, "[", "p")
	crossScreen(r.c)
	peekPress(r.c, "a")
	if got := r.wr.got(); !strings.HasSuffix(got, "accept user:tui th_wait") {
		t.Errorf("[p then a: %q", got)
	}
}

// Everything shown stays inside the screen: long texts, wide characters, many files, at
// each size and on each tab; the preview's text has no control characters of the data's.
func TestPeekAttackFitsAndIsSafe(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("とても長い文 very long text ", 30)
	evil := "\x1b[2J\x1b]0;pwn\a\r\x00危険\u009b31m"
	for _, sz := range [][2]int{{100, 30}, {120, 24}, {160, 44}, {61, 30}, {100, 10}} {
		w, h := sz[0], sz[1]
		for _, tab := range []tabKind{tabComments, tabDiff, tabSpec, tabAgent} {
			t.Run(fmt.Sprintf("%dx%d/%v", w, h, tab), func(t *testing.T) {
				t.Parallel()
				r := peekRigOn(t, w, h, func(ch *fakeChange) {
					var files []readmodel.DiffFile
					for i := 0; i < 40; i++ {
						f := sampleFile()
						f.Path = termsafe.TextOf(fmt.Sprintf("dir/%d/%s.go", i, long))
						f.Hunks[0].Lines[4].Text = termsafe.TextOf(long + evil)
						files = append(files, f)
					}
					ch.diff.Files = files
					ch.msgs = nil
					for i := 0; i < 50; i++ {
						ch.msgs = append(ch.msgs, readmodel.Message{ID: fmt.Sprintf("m%d", i), Author: termsafe.TextOf("agent:mcp:" + evil), AuthorKind: "agent", Kind: "say",
							Body: termsafe.TextOf(long + evil), Path: ch.diff.Files[0].Path, Line: 3})
					}
					ch.drafts[0].Body = termsafe.TextOf(long + evil)
					ch.ov.Threads = []readmodel.Thread{fakeLineThread("th_1", "a.go", "RIGHT", 3, 3, fakeComment("cm_1", actor.Actor("user:tui"), long+evil))}
				})
				r.c.dash.tab = tab
				peekPress(r.c, "k", "j")
				dashFits(t, r.c, w, h, "preview")
				raw := r.c.View().Content
				for _, bad := range []string{"\x1b[2J", "\x1b]", "pwn\a", "\x00", "\r", "\u009b"} {
					if strings.Contains(raw, bad) {
						t.Errorf("screen holds %q", bad)
					}
				}
			})
		}
	}
}

// The reason a store was not opened is shown for the row's repository only, and is cleaned
// of control characters.
func TestPeekAttackRefusalReasonIsSafe(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, nil)
	r.c.opt.Peek = func(context.Context, string) (Options, func() error, error) {
		return Options{}, nil, errors.New("bad \x1b]0;pwn\a store \x1b[2J")
	}
	r.c.dash.tab = tabComments
	peekPress(r.c, "k", "j")
	raw := r.c.View().Content
	if !strings.Contains(ansiStrip(raw), "bad") {
		t.Fatalf("no reason:\n%s", ansiStrip(raw))
	}
	for _, bad := range []string{"\x1b]", "pwn\a", "\x1b[2J"} {
		if strings.Contains(raw, bad) {
			t.Errorf("reason holds %q", bad)
		}
	}
	// Another tab (the overview) does not show it.
	r.c.dash.tab = tabOverview
	if s := crossScreen(r.c); strings.Contains(s, "bad") {
		t.Errorf("the reason is on the overview:\n%s", s)
	}
}

// The preview is not drawn from a store for a row not imported, and the counts remain.
func TestPeekAttackNotImportedRowOpensNothing(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, nil)
	r.c.dash.tab = tabComments
	peekPress(r.c, "k") // #318 of web, not imported
	if n := r.opens.Load(); n != 0 {
		t.Errorf("opened for an unimported row: %d", n)
	}
	if s := crossScreen(r.c); !strings.Contains(s, "enter") {
		t.Errorf("no hint to import:\n%s", s)
	}
}

// A narrow screen (80) hides the preview whatever the tab: no store is opened by keys on it.
func TestPeekAttackNarrowAgentKeysDoNothing(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 80, 30, nil)
	r.c.dash.tab = tabAgent
	peekPress(r.c, "k", "j", "a", "x", "e")
	if r.wr.got() != "" || r.c.peekTyping() || r.opens.Load() != 0 {
		t.Errorf("narrow: wrote %q, typing %v, opens %d", r.wr.got(), r.c.peekTyping(), r.opens.Load())
	}
}

// The review screen's diff: a line an agent's message or waiting proposal pointed at has a
// purple ground, a removed line, a user's message, another file's and a range's do not.
func TestPeekAttackAgentLineGround(t *testing.T) {
	t.Parallel()
	mk := func(msgs []readmodel.Message, drafts []readmodel.DraftItem) *Model {
		m := diffModel([]readmodel.DiffFile{sampleFile()})
		m.conv = convState{key: m.convKey(), change: m.changeID, msgs: msgs, drafts: drafts}
		return m
	}
	purple := func(m *Model, text string) bool {
		for _, l := range strings.Split(m.render(), "\n") {
			// The theme's ground of a line an agent pointed at (#209: #3A2A4A on a dark
			// background).
			if strings.Contains(ansiStrip(l), text) && strings.Contains(l, "48;2;58;42;74") {
				return true
			}
		}
		return false
	}
	agent := func(path string, line int) readmodel.Message {
		return readmodel.Message{ID: "m", Author: "agent:x", AuthorKind: "agent", Kind: "say", Body: "x", Path: termsafe.TextOf(path), Line: line}
	}
	m := mk([]readmodel.Message{agent("a.go", 3)}, nil)
	if !purple(m, "three") {
		t.Errorf("the pointed line has no purple ground:\n%q", m.render())
	}
	if purple(m, "four") {
		t.Errorf("another line is purple")
	}
	m = mk(nil, []readmodel.DraftItem{{Thread: "t", Path: "a.go", Line: 4, Body: "p", Proposal: "waiting", AuthorKind: "agent"}})
	if !purple(m, "four") {
		t.Errorf("a waiting proposal's line is not purple")
	}
	m = mk(nil, []readmodel.DraftItem{{Thread: "t", Path: "a.go", Line: 4, Body: "p", Proposal: "accepted", AuthorKind: "agent"}})
	if purple(m, "four") {
		t.Errorf("an accepted proposal's line is purple")
	}
	m = mk([]readmodel.Message{{ID: "u", Author: "user:tui", AuthorKind: "user", Kind: "say", Body: "x", Path: "a.go", Line: 3}}, nil)
	if purple(m, "three") {
		t.Errorf("a user's message made a purple line")
	}
	m = mk([]readmodel.Message{agent("b.go", 3)}, nil)
	if purple(m, "three") {
		t.Errorf("another file's message made a purple line")
	}
	m = mk([]readmodel.Message{agent("a.go", 4)}, nil)
	if purple(m, "3") && !purple(m, "four") {
		t.Errorf("wrong line")
	}
	// A message pointing at a removed line's number (3 of the base's side): the removed line is not purple.
	m = mk([]readmodel.Message{agent("a.go", 3)}, nil)
	for _, l := range strings.Split(m.render(), "\n") {
		if s := ansiStrip(l); strings.Contains(s, "- 3") || strings.HasSuffix(strings.TrimSpace(s), "-3") {
			if strings.Contains(l, "\x1b[45m") {
				t.Errorf("a removed line is purple: %q", l)
			}
		}
	}
	// Messages of another change are not shown (not read for this one).
	m = mk([]readmodel.Message{agent("a.go", 3)}, nil)
	m.conv.change = "chg_other"
	if purple(m, "three") {
		t.Errorf("another change's conversation made a purple line")
	}
}

// The conversation beside the diff: the words on no thread, each once, in the order said,
// whichever file they point at.
func TestPeekAttackSidePaneOrder(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.width, m.height = 160, 40
	msg := func(id, path, body string) readmodel.Message {
		return readmodel.Message{ID: id, Author: "agent:x", AuthorKind: "agent", Kind: "say", Body: termsafe.TextOf(body), Path: termsafe.TextOf(path)}
	}
	m.conv = convState{key: m.convKey(), change: m.changeID, msgs: []readmodel.Message{
		msg("1", "b.go", "OTHERFIRST"), msg("2", "a.go", "HEREONE"), msg("3", "", "NOPATH"), msg("4", "a.go", "HERETWO"),
	}}
	m.stack[len(m.stack)-1] = m.newTabs(tabDiff)
	m.convPane = true
	s := screenOf(m)
	for _, w := range []string{"OTHERFIRST", "HEREONE", "NOPATH", "HERETWO"} {
		if strings.Count(s, w) != 1 {
			t.Fatalf("%s shown %d times:\n%s", w, strings.Count(s, w), s)
		}
	}
	i1, i2, i3, i4 := strings.Index(s, "HEREONE"), strings.Index(s, "HERETWO"), strings.Index(s, "OTHERFIRST"), strings.Index(s, "NOPATH")
	// The side pane is a column: compare by lines.
	lineOf := func(w string) int { return strings.Count(s[:strings.Index(s, w)], "\n") }
	// The words on no thread are the change's whole talk, in the order said
	// (openspec/changes/archive/2026-12-22-review-layout design-agent.md 5 章).
	if !(lineOf("OTHERFIRST") < lineOf("HEREONE") && lineOf("HEREONE") < lineOf("NOPATH") && lineOf("NOPATH") < lineOf("HERETWO")) {
		t.Errorf("order: here %d %d, others %d %d:\n%s", i1, i2, i3, i4, s)
	}
	// Narrow (under the diff): the same order.
	m.width = 100
	s = screenOf(m)
	for _, w := range []string{"OTHERFIRST", "HEREONE", "NOPATH", "HERETWO"} {
		if strings.Count(s, w) != 1 {
			t.Errorf("narrow: %s shown %d times:\n%s", w, strings.Count(s, w), s)
		}
	}
	// Only the others': none of the file's.
	m.conv.msgs = []readmodel.Message{msg("1", "b.go", "OTHERFIRST")}
	if s := screenOf(m); strings.Count(s, "OTHERFIRST") != 1 {
		t.Errorf("no messages of the file: others lost:\n%s", s)
	}
	// Only the file's.
	m.conv.msgs = []readmodel.Message{msg("2", "a.go", "HEREONE")}
	if s := screenOf(m); strings.Count(s, "HEREONE") != 1 {
		t.Errorf("only the file's: lost:\n%s", s)
	}
}
