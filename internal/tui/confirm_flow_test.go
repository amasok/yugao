package tui

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// eachFlow runs f on every confirmation screen, open, given to the frame itself
// (confirm_flow.go): not through its key, which guards some of it too.
func eachFlow(t *testing.T, f func(t *testing.T, m *Model, p *guardPub, v confirmScreen)) {
	t.Helper()
	ran := 0
	for _, k := range lateKinds() {
		m, p := guardModel(t, k)
		v, ok := m.top().(confirmScreen)
		if !ok {
			continue // (the fast-forward's)
		}
		if _, kind := v.screenOf(); confirmKinds[kind].flow == nil {
			t.Fatalf("%s: the y of %q does not go through the frame", k.name, kind)
		}
		ran++
		t.Run(k.name, func(t *testing.T) { f(t, m, p, v) })
	}
	if ran == 0 {
		t.Fatal("no screen goes through the frame")
	}
}

// approves reports how many cmd, what y gave, approves.
func approves(p *guardPub, cmd tea.Cmd) int {
	was := p.n
	if cmd != nil {
		msgsOf(cmd)
	}
	return p.n - was
}

// The frame holds y by itself, whatever a screen's own keys forget.
func TestConfirmYesGuards(t *testing.T) {
	t.Parallel()
	for name, hold := range map[string]func(m *Model, v confirmScreen) (undo func()){
		"approving": func(_ *Model, v confirmScreen) func() {
			v.base().busy = true
			return func() { v.base().busy = false }
		},
		"held": func(m *Model, v confirmScreen) func() {
			m.holdY(v)
			return func() { delete(m.waits, v) }
		},
		"to be read again": func(_ *Model, v confirmScreen) func() {
			v.base().stale = true
			return func() { v.base().stale = false }
		},
		"read again": func(_ *Model, v confirmScreen) func() {
			v.base().reads = 1
			return func() { v.base().reads = 0 }
		},
		"not read again": func(_ *Model, v confirmScreen) func() {
			v.base().unread = true
			return func() { v.base().unread = false }
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			eachFlow(t, func(t *testing.T, m *Model, p *guardPub, v confirmScreen) {
				undo := hold(m, v)
				if n := approves(p, m.confirmYes(v)); n != 0 || m.inflight != 0 {
					t.Fatalf("approved %d, %d writes", n, m.inflight)
				}
				undo()
				if n := approves(p, m.confirmYes(v)); n != 1 || !v.base().busy {
					t.Errorf("then approved %d, busy %v", n, v.base().busy)
				}
			})
		})
	}
}

// A link that did not open is refused by its flow, not only by its key.
func TestConfirmYesLinkNotOpened(t *testing.T) {
	t.Parallel()
	m, p := guardModel(t, lateOf[*linkView]("B", func(m *Model) tea.Cmd { return m.prepareLink() }))
	lv := m.top().(*linkView)
	lv.reasons = []string{"why"}
	if n := approves(p, m.confirmYes(lv)); n != 0 || lv.busy || m.inflight != 0 {
		t.Errorf("approved %d, busy %v, %d writes", n, lv.busy, m.inflight)
	}
}

// Every kind with a screen has a flow with all the frame calls without asking, and of the
// screen of its kind: one with another's type would never find the screen approved.
func TestConfirmFlowsWhole(t *testing.T) {
	t.Parallel()
	for kind, v := range confirmScreens() {
		f := confirmKinds[kind].flow
		if f == nil {
			t.Errorf("%s: no flow", kind)
			continue
		}
		if f.view != reflect.TypeOf(v) {
			t.Errorf("%s: its flow is of %v, its screen a %T", kind, f.view, v)
		}
		if f.approve == nil || f.ended == nil {
			t.Errorf("%s: its flow lacks a function of the approval", kind)
		}
		if f.open == nil || f.failed == nil {
			t.Errorf("%s: its flow lacks a function of the reading", kind)
		}
	}
}
