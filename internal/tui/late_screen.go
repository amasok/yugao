package tui

import (
	"reflect"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/tui/late"
)

// A confirmation screen opens once its read ended, not by the key just pressed (#299), so
// a key typed meanwhile must not reach it as its y. Where it was asked for goes with the
// read (asked): left since, it does not open; while the user types or answers something, it
// waits till that is done; a key pressed since, it takes no y for remoteWaitY. The questions
// (y/N) are late_ask.go's.

var tLateNotOpened = i18n.New("ほかの画面に移ったので、開くのをやめました", "not opened: you went to another screen")

// asked is where the user was when a screen was asked for, and what goes with it.
type asked struct {
	change  string
	stay    int // Model.stay
	top     view
	tab     tabKind      // the tab of top when it is the review screen
	pressed int          // Model.pressed then
	typed   bool         // a key was pressed since, before there was a screen to count it
	status  string       // what was said while it is read
	band    string       // asked for from outside (Model.remoteConfirm, taken)
	kind    reflect.Type // the screen asked for (askedFor)
	// due is the band of the screen to be asked for from outside here once the change's
	// overview is read (openAt).
	due string
	// home: the list of what to send asked for on a row of the dashboard, which esc goes
	// back to (openAt).
	home bool
}

// bandOf is the band of the screen asked for from outside at a (nil: none), when the one
// asked for at at is the same screen of the same place ("" otherwise).
func (at *asked) bandOf(a *asked) string {
	switch {
	case a == nil, at.kind == nil, a.kind != at.kind && !(opensOnS(a.kind) && opensOnS(at.kind)),
		a.change != at.change, a.stay != at.stay, a.top != at.top, a.tab != at.tab:
		return ""
	case a.band != "":
		return a.band
	}
	return a.due
}

// opensOnS reports whether t is a screen S opens: which of the two is not known where the
// change is not read yet.
func opensOnS(t reflect.Type) bool {
	return t == reflect.TypeFor[*sendView]() || t == reflect.TypeFor[*sendAllView]()
}

// askedFor is askedHere for a confirmation screen T.
func askedFor[T view](m *Model) *asked {
	at := m.askedHere()
	at.kind = reflect.TypeFor[T]()
	return at
}

// changeTicket is the change something was asked for on.
type changeTicket string

// changeSlot takes what was asked for on the change open.
func (m *Model) changeSlot() late.Slot[changeTicket] { return late.At(changeTicket(m.changeID)) }

// keyTicket is the key of what is read: all its answer depends on (gitKey, specKey...), or
// the thread it is of.
type keyTicket string

// keySlot takes what was read for key ("": nothing is).
func keySlot(key string) late.Slot[keyTicket] { return late.At(keyTicket(key)).If(key != "") }

// readEnded clears busy, the key being read, when r is the answer to that reading: to be
// called before r is taken, which it may not be.
func readEnded[T any](busy *string, r late.Reply[keyTicket, T]) {
	if _, ok := r.Take(keySlot(*busy)); ok {
		*busy = ""
	}
}

// prepAsk is what the reading of a confirmation screen was asked for with, known also when
// its answer is not taken.
type prepAsk struct {
	id   string // the change
	note string // what to say once it opened ("画面を開いたあとに内容が変わりました")
	// reread: asked for by a screen open then. Closed meanwhile, it does not open again.
	// Else at is where it was asked for (nil: here).
	reread bool
	at     *asked
}

func (a prepAsk) ticket() changeTicket { return changeTicket(a.id) }

// replaces reports whether the reading is for the screen there (there: its change has one)
// to be put in its place, not to be opened.
func (a prepAsk) replaces(there bool) bool { return a.reread || a.at == nil && there }

// prepSlot takes the reading asked for with a: to be opened, on its change (openLate then
// holds it against its place too); to replace a screen (again), wherever the user is, as
// long as that waits for it (the screen was looked for by the change of a: waits is what
// guards it, not the ticket).
func (m *Model) prepSlot(a prepAsk, again, waits bool) late.Slot[changeTicket] {
	if again {
		return late.At(a.ticket()).If(waits)
	}
	return m.changeSlot()
}

// prepRead is a confirmation screen read.
type prepRead[T any] struct {
	pv  T
	err error
}

// lateScreen is what opens the screen asked for at at, waiting.
type lateScreen struct {
	at   *asked
	open func(*asked) tea.Cmd
}

// askedHere is the place on show, for a read that opens a screen: that of askFrom while what
// was asked for there goes on (askedFrom).
func (m *Model) askedHere() *asked {
	at := asked{change: m.changeID, stay: m.stay, top: m.top(), pressed: m.pressed}
	if t, ok := at.top.(*tabsView); ok {
		at.tab = t.cur
	}
	if m.askFrom != nil {
		at = *m.askFrom
	}
	at.status, at.band = m.status, m.remoteConfirm
	m.remoteConfirm = ""
	if at.band != "" {
		m.outside = &at
	}
	return &at
}

// askedFrom runs f, which may ask for a screen, as asked for at at: the key was pressed
// before what f needed was read.
func (m *Model) askedFrom(at *asked, f func(*Model) tea.Cmd) tea.Cmd {
	m.askFrom = at
	defer func() { m.askFrom = nil }()
	return f(m)
}

// isHere reports whether the place at is on show.
func (m *Model) isHere(at *asked) bool {
	if m.changeID != at.change || m.stay != at.stay || m.top() != at.top {
		return false
	}
	t, ok := at.top.(*tabsView)
	return !ok || t.cur == at.tab
}

// covered reports whether the keys go to something over the screen on show, or to
// something typed in it.
func (m *Model) covered() bool { return m.stopped(stopsLate) }

// openLate opens a screen asked for at at (nil: here, now) with open: at once, or once
// nothing covers the place any more (the last one come wins). The place left, it does not.
func (m *Model) openLate(at *asked, open func(*asked) tea.Cmd) tea.Cmd {
	if at == nil {
		at = m.askedHere()
	}
	if m.covered() {
		if l := m.lateScr; l != nil && at.band == "" {
			at.band = at.bandOf(l.at) // it opens in place of the one asked for from outside
		}
		m.lateScr = &lateScreen{at: at, open: open}
		return nil
	}
	if !m.isHere(at) {
		m.notOpened(at)
		return nil
	}
	return open(at)
}

// lateScreenDue opens the screen waiting once nothing covers the place.
func (m *Model) lateScreenDue() tea.Cmd {
	l := m.lateScr
	if l == nil || m.covered() {
		return nil
	}
	m.lateScr = nil
	return m.openLate(l.at, l.open)
}

// notOpened says that the screen asked for at at did not open, when nothing else is said:
// not on the same screen, open already (its key pressed twice).
func (m *Model) notOpened(at *asked) {
	m.remoteConfirm = "" // (the screen asked for from outside is not the next one opened)
	if at != nil && at.kind == reflect.TypeOf(m.top()) {
		return
	}
	if m.status == "" || at != nil && m.status == at.status {
		m.setStatus(tLateNotOpened.In(m.lang))
	}
}

// opened follows the confirmation screen v, asked for at at, coming on top. While the same
// screen asked for from outside is on its way, v is that one: the user's own key asked for
// it too, and its reading came first.
func (m *Model) opened(at *asked, v view) {
	if at.band != "" {
		m.remoteConfirm = at.band
	} else if m.outsideDue() {
		m.remoteConfirm = at.bandOf(m.outside)
	}
	m.openedFromOutside(nil, v)
	if at.typed || at.pressed != m.pressed {
		m.holdY(v)
	}
}

// swap puts v, the confirmation screen old read again, in its place on the stack: under
// what was opened over it meanwhile, it stays there. same: it shows what old did; else a y
// meant for old must not approve it.
func (m *Model) swap(old, v view, same bool) {
	if i := slices.Index(m.stack, old); i >= 0 {
		m.stack[i] = v
	}
	m.openedFromOutside(old, v)
	if !same {
		m.holdY(v)
	}
}

// failedScreen is a confirmation screen to close, its reading again having failed with err.
type failedScreen struct {
	v   grabView
	err error
}

// dropFailed closes v, whose reading again failed with err, and says so: while a name is
// typed on it, once that ended (its letters are not the keys of the screen under it).
func (m *Model) dropFailed(v grabView, err error) {
	m.setErr(err)
	if v.grabbing() {
		m.failedScr = &failedScreen{v: v, err: err}
		return
	}
	m.drop(v)
}

// failedDue closes the screen dropFailed left, unless another reading took its place.
func (m *Model) failedDue() {
	f := m.failedScr
	if f == nil || slices.Contains(m.stack, view(f.v)) && f.v.grabbing() {
		return
	}
	m.failedScr = nil
	if slices.Contains(m.stack, view(f.v)) {
		m.drop(f.v)
		m.setErr(f.err)
	}
}

// holdY makes the confirmation screen v take no y (confirmHeld) for remoteWaitY, from when
// it is on show with nothing over it.
func (m *Model) holdY(v view) {
	for old := range m.waits {
		if !slices.Contains(m.stack, old) && old != viewOrNil(m.sendKept) && old != viewOrNil(m.toSendKept) {
			delete(m.waits, old)
		}
	}
	if m.waits == nil {
		m.waits = map[view]time.Time{}
	}
	m.waits[v] = time.Time{}
	m.holdDue()
}

// holdDue starts the wait of the screen on show when it has one not started.
func (m *Model) holdDue() {
	if len(m.waits) == 0 || m.covered() {
		return
	}
	if t, ok := m.waits[m.top()]; ok && t.IsZero() {
		m.waits[m.top()] = m.opt.Now().Add(remoteWaitY)
	}
}

// confirmOn is the topmost confirmation screen T of change id on the stack (the zero T:
// none).
func confirmOn[T interface {
	confirmScreen
	comparable
}](m *Model, id string) T {
	v, _ := m.confirmOfType(reflect.TypeFor[T](), id).(T)
	return v
}
