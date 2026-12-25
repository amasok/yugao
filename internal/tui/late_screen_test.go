package tui

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The confirmation screens that open once their read ended (#299, late_screen.go): only
// where they were asked for, never over something typed, and no y typed before they were
// seen approves anything.

// lateApprovals counts what the confirmation screens approve; err is what reading gives.
type lateApprovals struct {
	Publisher
	noAutoLink
	n     int
	err   error
	local int // what the next reading of P shows
	fail  error
}

func (p *lateApprovals) Prepare(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.PublishPreview, error) {
	pv := pubPV(id)
	pv.Local = p.local
	return pv, p.err
}
func (p *lateApprovals) Approve(context.Context, actor.Actor, app.ApproveInput) ([]outbox.Op, error) {
	p.n++
	return nil, p.fail
}
func (p *lateApprovals) PrepareRespond(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.RespondPreview, error) {
	pv := respPV(id)
	pv.Replies[0].Body += termsafe.Text(fmt.Sprint(p.local))
	return pv, p.err
}
func (p *lateApprovals) SendList(_ context.Context, _ actor.Actor, id string) (readmodel.SendList, error) {
	return repliesList(id, respPV(id)), p.err
}
func (p *lateApprovals) ApproveAll(context.Context, actor.Actor, app.SendSelection) ([]outbox.Op, error) {
	p.n++
	return nil, p.fail
}
func (p *lateApprovals) SendProgress(context.Context, actor.Actor, string) (readmodel.SendProgress, error) {
	return readmodel.SendProgress{}, nil
}
func (p *lateApprovals) ApproveRespond(context.Context, actor.Actor, readmodel.RespondPreview) ([]outbox.Op, error) {
	p.n++
	return nil, p.fail
}
func (p *lateApprovals) PrepareReview(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.ReviewPreview, error) {
	pv := reviewPV()
	pv.ChangeID = id
	pv.Lines[0].Body += termsafe.Text(fmt.Sprint(p.local))
	return pv, p.err
}
func (p *lateApprovals) ApproveReview(context.Context, actor.Actor, readmodel.ReviewPreview) ([]outbox.Op, error) {
	p.n++
	return nil, p.fail
}
func (p *lateApprovals) PrepareMerge(_ context.Context, _ actor.Actor, id string) (readmodel.MergePreview, error) {
	return mergePreview(id), p.err
}
func (p *lateApprovals) ApproveMerge(context.Context, actor.Actor, readmodel.MergePreview) ([]outbox.Op, error) {
	p.n++
	return nil, p.fail
}
func (p *lateApprovals) PrepareEdit(_ context.Context, _ actor.Actor, id string) (readmodel.EditPreview, error) {
	pv := editPV()
	pv.ChangeID, pv.AfterTitle = id, termsafe.TextOf(fmt.Sprint("t", p.local))
	return pv, p.err
}
func (p *lateApprovals) ApproveEdit(context.Context, actor.Actor, readmodel.EditPreview) ([]outbox.Op, error) {
	p.n++
	return nil, p.fail
}
func (p *lateApprovals) PrepareLink(_ context.Context, _ actor.Actor, id string) (readmodel.LinkPreview, error) {
	return readmodel.LinkPreview{ChangeID: id, Repo: "octo/hello", Number: 7}, p.err
}
func (p *lateApprovals) ApproveLink(context.Context, actor.Actor, readmodel.LinkPreview) (readmodel.SyncResult, error) {
	p.n++
	return readmodel.SyncResult{}, p.fail
}
func (p *lateApprovals) PrepareFastForward(_ context.Context, _ actor.Actor, id string) (readmodel.FFPreview, error) {
	return ffPreview(id), p.err
}
func (p *lateApprovals) RunFastForward(context.Context, actor.Actor, readmodel.FFPreview) (readmodel.FFResult, error) {
	p.n++
	return readmodel.FFResult{Done: true}, p.fail
}

// lateKind is a confirmation screen: how it is asked for, whether it is the one on show, and
// whether it is on the stack at all.
type lateKind struct {
	name string
	ask  func(*Model) tea.Cmd
	top  func(*Model) bool
	on   func(*Model) bool
}

func lateOf[T view](name string, ask func(*Model) tea.Cmd) lateKind {
	return lateKind{name, ask, func(m *Model) bool { return onTop[T](m) }, func(m *Model) bool {
		for _, v := range m.stack {
			if _, ok := v.(T); ok {
				return true
			}
		}
		return false
	}}
}

func lateKinds() []lateKind {
	return []lateKind{
		lateOf[*pubView]("P", func(m *Model) tea.Cmd { return m.prepare(false, nil, "") }),
		lateOf[*sendAllView]("S mine", func(m *Model) tea.Cmd { return m.prepareRespond(false, "") }),
		lateOf[*sendAllView]("S theirs", func(m *Model) tea.Cmd { return m.prepareReview(false, "") }),
		lateOf[*mergeView]("M", func(m *Model) tea.Cmd { return m.prepareMerge() }),
		lateOf[*editView]("E", func(m *Model) tea.Cmd { return m.prepareEdit("") }),
		lateOf[*linkView]("B", func(m *Model) tea.Cmd { return m.prepareLink() }),
		lateOf[*ffView]("F", func(m *Model) tea.Cmd { cmd, _ := m.ffOverviewKey("F"); return cmd }),
	}
}

// lateModel is a model on its overview, its approvals and its clock.
func lateModel(t *testing.T) (*Model, *lateApprovals, *groupClock) {
	t.Helper()
	p, clk := &lateApprovals{}, &groupClock{now: canvasNow}
	m, _ := viewModel(t, func(o *Options) {
		o.Publish, o.Sync, o.FastForward, o.Now = p, p, p, clk.Now
	})
	m.ov.State = "published"
	return m, p, clk
}

// yes presses y and runs what it began, not what follows it.
func yes(m *Model) {
	_, cmd := m.Update(keyMsg("y"))
	if cmd != nil {
		msgsOf(cmd)
	}
}

func eachLate(t *testing.T, f func(t *testing.T, k lateKind)) {
	t.Helper()
	for _, k := range lateKinds() {
		t.Run(k.name, func(t *testing.T) { t.Parallel(); f(t, k) })
	}
}

// Nothing pressed meanwhile: it opens, and y works at once.
func TestLateScreenOpensAtOnce(t *testing.T) {
	t.Parallel()
	eachLate(t, func(t *testing.T, k lateKind) {
		m, p, _ := lateModel(t)
		hand(m, msgsOf(k.ask(m)))
		if !k.top(m) {
			t.Fatalf("not opened: %T %q", m.top(), m.status)
		}
		if yes(m); p.n != 1 {
			t.Errorf("y approved %d (%q)", p.n, m.status)
		}
	})
}

// Another key pressed meanwhile: it opens, and takes no y for a second.
func TestLateScreenAfterAnotherKey(t *testing.T) {
	t.Parallel()
	eachLate(t, func(t *testing.T, k lateKind) {
		m, p, clk := lateModel(t)
		got := msgsOf(k.ask(m))
		press(m, "j")
		hand(m, got)
		if !k.top(m) {
			t.Fatalf("not opened: %T %q", m.top(), m.status)
		}
		if yes(m); p.n != 0 {
			t.Fatal("a y pressed as it came up approved it")
		}
		if clk.add(remoteWaitY - time.Millisecond); m.status != tConfirmWait.In(m.lang) {
			t.Errorf("not said why: %q", m.status)
		}
		if yes(m); p.n != 0 {
			t.Fatal("y before the second passed approved it")
		}
		clk.add(time.Millisecond)
		if yes(m); p.n != 1 {
			t.Errorf("y after the second approved %d (%q)", p.n, m.status)
		}
	})
}

// The place left meanwhile: it does not open, and that is said.
func TestLateScreenLeft(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(*Model){
		"another screen": func(m *Model) { m.openBody("") },
		"back":           func(m *Model) { m.pop() },
		"another change": func(m *Model) { m.changeID = "chg_other" },
		"another tab": func(m *Model) {
			m.stack[len(m.stack)-1] = m.newTabs(tabOverview)
		},
		"left and back": func(m *Model) { m.stay++ },
	} {
		t.Run(name, func(t *testing.T) {
			eachLate(t, func(t *testing.T, k lateKind) {
				m, p, _ := lateModel(t)
				if name == "another tab" {
					leave(m)
				}
				got := msgsOf(k.ask(m))
				if name == "another tab" {
					m.top().(*tabsView).cur = tabDiff
				} else {
					leave(m)
				}
				hand(m, got)
				if k.on(m) {
					t.Error("opened over another place")
				}
				if yes(m); p.n != 0 {
					t.Error("y approved it")
				}
			})
		})
	}
}

// Something typed or asked over the place: the keys go there, and it opens once that ended,
// taking no y for a second; the place left meanwhile, it does not.
func TestLateScreenWaitsForTyping(t *testing.T) {
	t.Parallel()
	for name, over := range map[string]struct{ begin, end func(*Model) }{
		"input": {func(m *Model) { press(m, "C") }, func(m *Model) { m.input = nil; m.Update(tickMsg{}) }},
		"help":  {func(m *Model) { m.help = true }, func(m *Model) { press(m, "esc") }},
		"question": {func(m *Model) { m.ask("?", func() tea.Cmd { return nil }) },
			func(m *Model) { press(m, "n") }},
	} {
		t.Run(name, func(t *testing.T) {
			eachLate(t, func(t *testing.T, k lateKind) {
				for _, left := range []bool{false, true} {
					m, p, clk := lateModel(t)
					got := msgsOf(k.ask(m))
					over.begin(m)
					hand(m, got)
					if k.on(m) {
						t.Fatal("opened over it")
					}
					if name == "input" {
						if yes(m); p.n != 0 || m.input == nil || m.input.ta.Value() != "y" {
							t.Fatal("y did not go to the input")
						}
					}
					if left {
						m.stay++
					}
					over.end(m)
					if left {
						if k.on(m) {
							t.Error("opened though the place was left")
						}
						continue
					}
					if !k.top(m) {
						t.Fatalf("not opened once it ended: %T %q", m.top(), m.status)
					}
					if name == "input" {
						continue // (closed here by no key; the second is by the y typed)
					}
					if yes(m); p.n != 0 {
						t.Fatal("y as it came up approved it")
					}
					clk.add(remoteWaitY)
					if yes(m); p.n != 1 {
						t.Errorf("y after the second approved %d", p.n)
					}
				}
			})
		})
	}
}

// The screen asked for twice: the second reading neither replaces the one open (its choices
// and its approval on the way) nor, failed, closes it. A failure is said at once.
func TestLateScreenTwiceAndFailed(t *testing.T) {
	t.Parallel()
	eachLate(t, func(t *testing.T, k lateKind) {
		for _, fail := range []bool{false, true} {
			m, p, _ := lateModel(t)
			first := msgsOf(k.ask(m))
			if fail {
				p.err = errors.New("offline")
			}
			second := msgsOf(k.ask(m))
			hand(m, first)
			v := m.top()
			hand(m, second)
			if m.top() != v || !k.top(m) {
				t.Errorf("fail %v: the screen open went: %T", fail, m.top())
			}
			if m.isErr != fail {
				t.Errorf("fail %v: said %q", fail, m.status)
			}
		}
		m, p, _ := lateModel(t)
		p.err = errors.New("offline")
		got := msgsOf(k.ask(m))
		press(m, "C")
		hand(m, got)
		if !m.isErr || k.on(m) {
			t.Errorf("the failure waited: %q", m.status)
		}
	})
}

// lateAgain are the screens read again while open.
func lateAgain() map[string]func(*Model) tea.Cmd {
	return map[string]func(*Model) tea.Cmd{
		"P":        func(m *Model) tea.Cmd { return m.prepare(false, m.keepPub(), "") },
		"S mine":   func(m *Model) tea.Cmd { return m.prepareRespond(false, "") },
		"S theirs": func(m *Model) tea.Cmd { return m.prepareReview(false, "") },
		"E":        func(m *Model) tea.Cmd { return m.prepareEdit("") },
	}
}

// Read again with something else to send, a y meant for what was on show does not approve
// it; with the same, y works at once.
func TestLateScreenReadAgain(t *testing.T) {
	t.Parallel()
	eachLate(t, func(t *testing.T, k lateKind) {
		again := lateAgain()[k.name]
		if again == nil {
			return
		}
		for _, changed := range []bool{true, false} {
			m, p, clk := lateModel(t)
			hand(m, msgsOf(k.ask(m)))
			if changed {
				p.local = 9
			}
			hand(m, msgsOf(again(m)))
			yes(m)
			if want := map[bool]int{true: 0, false: 1}[changed]; p.n != want {
				t.Fatalf("changed %v: y at once approved %d", changed, p.n)
			}
			if clk.add(remoteWaitY); changed {
				if yes(m); p.n != 1 {
					t.Errorf("y after the second approved %d (%q)", p.n, m.status)
				}
			}
		}
	})
}

// Read again under another screen or an input, it stays there; closed meanwhile, it does
// not come back.
func TestLateScreenReadAgainUnder(t *testing.T) {
	t.Parallel()
	eachLate(t, func(t *testing.T, k lateKind) {
		again := lateAgain()[k.name]
		if again == nil {
			return
		}
		m, p, clk := lateModel(t)
		hand(m, msgsOf(k.ask(m)))
		got := msgsOf(again(m))
		p.local = 9
		got2 := msgsOf(again(m))
		over := newRefsOver(m)
		hand(m, append(got, got2...))
		if m.top() != over || !k.on(m) {
			t.Fatalf("%T came over the screen opened", m.top())
		}
		if clk.add(time.Hour); p.n != 0 {
			t.Fatal("approved")
		}
		m.pop()
		if yes(m); p.n != 0 {
			t.Error("y as it was seen again approved what changed under the other screen")
		}
		clk.add(remoteWaitY)
		if yes(m); p.n != 1 {
			t.Errorf("y after the second approved %d (%q)", p.n, m.status)
		}

		m, p, _ = lateModel(t)
		hand(m, msgsOf(k.ask(m)))
		got = msgsOf(again(m))
		m.pop()
		hand(m, got)
		if yes(m); k.on(m) || p.n != 0 {
			t.Error("closed while read again, it came back")
		}
	})
}

// Read again while a reviewer's name is typed on it: the letters go on with the name, and
// what changed takes no y for a second once the name was given up.
func TestLateScreenReadAgainWhileNaming(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"P", "S mine"} {
		for _, changed := range []bool{true, false} {
			k := lateKinds()[map[string]int{"P": 0, "S mine": 1}[name]]
			m, p, clk := lateModel(t)
			hand(m, msgsOf(k.ask(m)))
			if name == "P" {
				press(m, "r")
			}
			press(m, "a", "k")
			if g, ok := m.top().(grabView); !ok || !g.grabbing() {
				t.Fatalf("%s: a is no input", name)
			}
			if changed {
				p.local = 9
			}
			hand(m, msgsOf(lateAgain()[name](m)))
			clk.add(time.Hour)
			yes(m)
			press(m, "-")
			g, ok := m.top().(grabView)
			if p.n != 0 || !ok || !g.grabbing() {
				t.Fatalf("%s, changed %v: the name typed went, approved %d", name, changed, p.n)
			}
			press(m, "esc")
			if name == "P" {
				press(m, "r")
			}
			if yes(m); (p.n == 0) != changed {
				t.Errorf("%s, changed %v: y after the name approved %d", name, changed, p.n)
			}
			clk.add(remoteWaitY)
			if name == "P" && changed {
				press(m, "r") // (held above)
			}
			if yes(m); p.n == 0 {
				t.Errorf("%s, changed %v: y never works (%q)", name, changed, m.status)
			}
		}
	}
}

// Its reading again failed while a name is typed: said at once, but the letters still go to
// the name, and the screen closes once that ended, approving nothing.
func TestLateScreenReadAgainFailsWhileNaming(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"P", "S mine"} {
		k := lateKinds()[map[string]int{"P": 0, "S mine": 1}[name]]
		m, p, _ := lateModel(t)
		hand(m, msgsOf(k.ask(m)))
		if name == "P" {
			press(m, "r")
		}
		press(m, "a", "k")
		p.err = errors.New("offline")
		hand(m, msgsOf(lateAgain()[name](m)))
		if !m.isErr || m.status != "offline" {
			t.Errorf("%s: not said: %q", name, m.status)
		}
		press(m, "X")
		if yes(m); !k.top(m) || m.confirm != nil || p.n != 0 {
			t.Fatalf("%s: the letters left the name: on %T, approved %d", name, m.top(), p.n)
		}
		press(m, "esc")
		if k.on(m) || !m.isErr || m.status != "offline" {
			t.Errorf("%s: not closed once the name ended: %q", name, m.status)
		}
		if yes(m); p.n != 0 {
			t.Errorf("%s: approved what could not be read again", name)
		}
	}
}

// Under the view's question whether to go to a place given, it waits as under a question.
func TestLateScreenWaitsForTheViewsQuestion(t *testing.T) {
	t.Parallel()
	m, _, _ := lateModel(t)
	got := msgsOf(m.prepare(false, nil, ""))
	m.outAsk = true
	hand(m, got)
	if pubOf(m) != nil {
		t.Fatal("opened under the question")
	}
	m.outAsk = false
	m.Update(tickMsg{})
	if pubOf(m) == nil {
		t.Error("not opened once it was answered")
	}
}

// newRefsOver opens another screen over the one on show.
func newRefsOver(m *Model) view {
	m.openBody("")
	return m.top()
}

// The group's screen: what the first y made is listed only with the group's screen on show,
// and the second y waits from when it is.
func TestLateScreenGroup(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"left", "help", "read again"} {
		m, _, pub, clk := groupModel(t, "")
		g := m.top().(*groupView)
		_, cmd := m.Update(keyMsg("y"))
		got := msgsOf(cmd)
		switch name {
		case "left":
			m.pushView(&linkView{})
			hand(m, got)
			m.pop()
			clk.add(time.Hour)
			if g.prepared != nil {
				t.Error("listed though left")
			}
		case "help":
			m.help = true
			hand(m, got)
			clk.add(time.Hour)
			press(m, "esc")
			if yes(m); len(pub.approved) != 0 {
				t.Error("the second y did not wait from when the list is seen")
			}
			clk.add(groupWaitY)
			if yes(m); len(pub.approved) != 1 {
				t.Errorf("approved %d (%q)", len(pub.approved), m.status)
			}
		case "read again":
			hand(m, got)
			clk.add(time.Hour)
			g.load(m)
			if yes(m); len(pub.approved) != 0 {
				t.Error("y approved while the group is read again")
			}
		}
	}
}

// S on the dashboard goes into the change, whose screen to send opens only if the user is
// still on it, and takes no y at once when a key was pressed on the way.
func TestLateScreenDashboardSend(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		before func(*CrossModel)
		opens  bool
		sent   int
	}{
		"nothing":        {func(*CrossModel) {}, true, 1},
		"another key":    {func(c *CrossModel) { c.Update(keyMsg("j")) }, true, 0},
		"another screen": {func(c *CrossModel) { c.inner.openBody("") }, false, 0},
	} {
		hv, _ := hereResults(t, 120, 30, "user")
		c, p := hv.c, &lateApprovals{}
		c.opt.Here.Options.Publish = p
		if c.here != nil {
			c.here.opt.Publish = p
		}
		_, cmd := c.Update(keyMsg("S"))
		if c.inner == nil {
			t.Fatalf("%s: S did not go in (%q)", name, c.status)
		}
		tc.before(c)
		runAll(c, cmd)
		if got := viewOf[*sendView](c.inner) != nil; got != tc.opens {
			t.Errorf("%s: opened %v (%q)", name, got, c.inner.status)
		}
		if _, cmd = c.Update(keyMsg("y")); cmd != nil {
			msgsOf(cmd)
		}
		if p.n != 0 {
			t.Errorf("%s: y approved in the first second", name)
		}
		if tc.sent > 0 {
			pastSecond(c.inner)
			if _, cmd = c.Update(keyMsg("y")); cmd != nil {
				msgsOf(cmd)
			}
		}
		if p.n != tc.sent {
			t.Errorf("%s: y approved %d (%q)", name, p.n, c.inner.status)
		}
	}
}
