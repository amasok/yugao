package tui

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
)

// eachFlow runs f on every confirmation screen, open, given to the frame itself
// (confirm_flow.go): not through its key, which guards some of it too. The screen to send's
// y goes through the frame as the others' does, though it is read its own way.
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

// So is a rewrite that did not open.
func TestConfirmYesEditNotOpened(t *testing.T) {
	t.Parallel()
	m, p := guardModel(t, lateOf[*editView]("E", func(m *Model) tea.Cmd { return m.prepareEdit("") }))
	ev := m.top().(*editView)
	ev.blocked = &app.EditBlockedError{Reasons: []string{"why"}}
	if n := approves(p, m.confirmYes(ev)); n != 0 || ev.busy {
		t.Errorf("approved %d, busy %v", n, ev.busy)
	}
}

// Every kind has a flow with all the frame calls without asking, and of the screen of its
// kind: one with another's type would never find the screen approved. What the reading
// calls is not asked of the screen to send's: it is read its own way (prepareReview,
// prepareRespond), never with askConfirm, so that half of its flow is empty, and wholly.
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
		if _, ownRead := v.(*sendAllView); ownRead {
			if f.open != nil || f.failed != nil || f.more != nil || f.same != nil || f.reloads || f.reading != (i18n.Text{}) {
				t.Errorf("%s: its flow has part of a reading nothing asks for", kind)
			}
			continue
		}
		if f.open == nil || f.failed == nil {
			t.Errorf("%s: its flow lacks a function of the reading", kind)
		}
	}
}

// The screen to send is never read through the frame, whose reading its flow has not:
// what opens and reads it again gives its own messages.
func TestSendIsReadItsOwnWay(t *testing.T) {
	t.Parallel()
	for _, k := range sendKinds(t) {
		for name, ask := range map[string]func(*Model) tea.Cmd{"opened": k.ask, "read again": lateAgain()[k.name]} {
			m, _, _ := lateModel(t)
			if name != "opened" {
				hand(m, msgsOf(k.ask(m)))
			}
			for _, msg := range msgsOf(ask(m)) {
				if _, framed := msg.(confirmReadMsg); framed {
					t.Errorf("%s %s: read through the frame", k.name, name)
				}
			}
		}
	}
}

// After the question of the drafts whose withdrawing is suggested, yes approves only what
// the screen may still send: one read again meanwhile (w) is refused once more.
func TestSendAskedRefusesAgain(t *testing.T) {
	t.Parallel()
	m, p, _ := sugSendModel(t, i18n.Ja, 120, 40, sugPV())
	mpress(m, "y")
	if m.confirm == nil {
		t.Fatal("not asked")
	}
	reviewSendOf(m).loading = true
	mpress(m, "y")
	if ss := reviewSendOf(m); len(p.got) != 0 || ss == nil || ss.busy {
		t.Fatalf("read again after the question, yes approved %d", len(p.got))
	}
	reviewSendOf(m).loading = false
	if mpress(m, "y", "y"); len(p.got) != 1 {
		t.Errorf("then approved %d", len(p.got))
	}
}
