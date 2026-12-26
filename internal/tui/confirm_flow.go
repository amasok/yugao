package tui

import (
	"context"
	"reflect"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// The way of a confirmation screen, the same for every kind (openspec/changes/archive/2026-12-25-approval-flow
// design-tui.md 2.3): askConfirm reads it, gotConfirmRead opens it or puts it in place of
// the one read again, confirmYes approves it and gotConfirmDone ends it. What differs is in
// the kind's confirmFlow; nothing here asks which kind it is.

type (
	// confirmReadMsg is a confirmation screen read.
	confirmReadMsg struct {
		prepAsk
		kind string
		name string   // confirmBase.name
		keep *pubKeep // the choices to keep when the screen is read again
		late.Reply[changeTicket, confirmRead]
	}
	confirmRead struct {
		screen readmodel.Screen // nil with err
		err    error
		// cleanErr is why what a merge may clean up was not read: it goes on without.
		cleanErr error
	}
	// confirmDoneMsg is what came of an approval.
	confirmDoneMsg struct {
		id, kind string
		name     string               // confirmBase.name
		res      readmodel.SyncResult // of a link: the sync after it
		err      error
	}
)

// confirmFlow is what a kind does its own way. The functions given a screen get one of
// type view.
type confirmFlow struct {
	view    reflect.Type
	reading i18n.Text // said while it is read
	reloads bool      // the change is read again too, once the screen's reading ended
	// more reads what the screen shows besides (nil: nothing).
	more func(ctx context.Context, m *Model, got confirmRead) confirmRead
	// open makes the screen of what was read, and what to say with it; old is the screen it
	// takes the place of (nil: it is opened). An error makes no screen: failed.
	open func(m *Model, msg confirmReadMsg, got confirmRead, old confirmScreen) (v confirmScreen, note string, err error)
	// same reports whether v shows what old did, so that a y meant for old may approve it
	// (nil: never).
	same func(v, old confirmScreen) bool
	// failed says err, why there is no screen; old is as open's.
	failed func(m *Model, old confirmScreen, err error) tea.Cmd
	// refuse reports whether y does not approve v, having said why (nil: it does).
	refuse func(m *Model, v confirmScreen) bool
	// ask runs yes, after a question when v has one (nil: none).
	ask func(m *Model, v confirmScreen, yes func() tea.Cmd) tea.Cmd
	// approve is the approval of what v shows now, to be run later: it takes v's values
	// when it is made.
	approve func(m *Model, v confirmScreen) func(context.Context) (readmodel.SyncResult, error)
	tracked bool // the approval is a write waited for (m.track)
	// ended follows the end of an approval; v is its screen (nil: gone meanwhile, and what
	// was approved is sent all the same).
	ended func(m *Model, v confirmScreen, msg confirmDoneMsg) tea.Cmd
}

// confirmAsk is what a screen is read with.
type confirmAsk struct {
	again bool // approved once already, and held or failed
	keep  *pubKeep
	note  string        // said once it is there
	old   confirmScreen // the screen read again, to be put in its place (nil: opened)
	name  string        // confirmBase.name
	// prepare makes the screen in place of the kind's (one opened by more than its change).
	prepare func(ctx context.Context, m *Model, change string) (readmodel.Screen, error)
}

// askConfirm reads the confirmation screen of kind of the open change.
func (m *Model) askConfirm(kind string, q confirmAsk) tea.Cmd {
	if m.ov == nil {
		return nil
	}
	if q.old != nil {
		q.old.base().reads++
	}
	k, id := confirmKinds[kind], m.ov.ID
	m.setStatus(k.flow.reading.In(m.lang))
	at := m.askedHere()
	at.kind = k.flow.view
	ask := prepAsk{id: id, note: q.note, reread: q.old != nil, at: at}
	prepare := q.prepare
	if prepare == nil {
		prepare = func(ctx context.Context, m *Model, change string) (readmodel.Screen, error) {
			return k.prepare(ctx, m, change, q.again)
		}
	}
	return func() tea.Msg {
		var got confirmRead
		got.screen, got.err = prepare(m.ctx, m, id)
		if got.err == nil && k.flow.more != nil {
			got = k.flow.more(m.ctx, m, got)
		}
		return confirmReadMsg{prepAsk: ask, kind: kind, name: q.name, keep: q.keep, Reply: late.Of(ask.ticket(), got)}
	}
}

func (msg confirmReadMsg) apply(m *Model) tea.Cmd { return m.gotConfirmRead(msg) }

// gotConfirmRead opens the screen read, or puts it in place of the one it was read again
// for.
func (m *Model) gotConfirmRead(msg confirmReadMsg) tea.Cmd {
	f := confirmKinds[msg.kind].flow
	old := m.confirmOfType(f.view, msg.id)
	if old != nil && msg.reread && old.base().name != msg.name {
		old = nil // (another of the change's, opened since the one read again was closed)
	}
	reread := msg.replaces(old != nil)
	waits := old != nil && !old.base().stale && (!msg.reread || old.base().reads > 0)
	got, ok := msg.Take(m.prepSlot(msg.prepAsk, reread, waits))
	switch {
	case !ok && !reread:
		m.notOpened(msg.at)
		return nil
	case !ok:
		// Closed meanwhile, or under the title and body's screen (c), and read again once
		// back from it.
		if old != nil && msg.reread {
			old.base().reads = max(old.base().reads-1, 0)
		}
		return f.reload(m)
	case !reread:
		old = nil // (one under the group's screen, say: it is opened anew)
	}
	v, note, err := f.open(m, msg, got, old)
	if err != nil {
		return f.failed(m, old, err)
	}
	if reread {
		v.base().reads = max(old.base().reads-1, 0) // another read again still on its way (#43)
		m.swap(old, v, note == "" && f.same != nil && f.same(v, old))
		m.noteStatus(note)
		return f.reload(m)
	}
	return m.openLate(msg.at, func(at *asked) tea.Cmd {
		reopen(m, m.confirmOfType(f.view, msg.id), v)
		m.opened(at, v)
		m.noteStatus(note)
		return f.reload(m)
	})
}

func (f *confirmFlow) reload(m *Model) tea.Cmd {
	if !f.reloads {
		return nil
	}
	return m.reload()
}

// confirmYes is y on v, the confirmation screen on show: it approves what v shows, unless
// something holds it. The screens' own keys stop at busy and confirmHeld too, for more keys
// than y. A screen whose reading again confirmBase does not know of refuses y itself.
func (m *Model) confirmYes(v confirmScreen) tea.Cmd {
	change, kind := v.screenOf()
	f, b := confirmKinds[kind].flow, v.base()
	if b.busy || m.confirmHeld("y", "y") {
		return nil
	}
	if b.rereading() {
		m.setStatus(tReadingAgain.In(m.lang))
		return nil
	}
	if f.refuse != nil && f.refuse(m, v) {
		return nil
	}
	yes := func() tea.Cmd {
		approve := f.approve(m, v)
		b.busy = true
		m.setStatus(tApproving.In(m.lang))
		cmd := func() tea.Msg {
			res, err := approve(m.ctx)
			return confirmDoneMsg{id: change, kind: kind, name: b.name, res: res, err: err}
		}
		if f.tracked {
			return m.track(cmd)
		}
		return cmd
	}
	if f.ask != nil {
		return f.ask(m, v, yes)
	}
	return yes()
}

func (msg confirmDoneMsg) apply(m *Model) tea.Cmd { return m.gotConfirmDone(msg) }

// gotConfirmDone ends the approval of the change msg is of. The user may be on another by
// now: only the approval's own screen is touched, and its end is said without one too.
func (m *Model) gotConfirmDone(msg confirmDoneMsg) tea.Cmd {
	f := confirmKinds[msg.kind].flow
	v := m.confirmOfType(f.view, msg.id)
	if v != nil && v.base().name != msg.name {
		v = nil // (another of the change's: this one's is gone)
	}
	if v != nil {
		v.base().busy = false
	}
	return f.ended(m, v, msg)
}

// confirmOfType is the topmost confirmation screen of type t of change id on the stack
// (nil: none).
func (m *Model) confirmOfType(t reflect.Type, id string) confirmScreen {
	for _, v := range slices.Backward(m.stack) {
		c, ok := v.(confirmScreen)
		if !ok || reflect.TypeOf(v) != t {
			continue
		}
		if change, _ := c.screenOf(); change == id || change == "" && id == m.changeID {
			return c
		}
	}
	return nil
}
