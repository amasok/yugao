package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// A question (y/N) that comes once work behind the screen ended, not by the key just
// pressed (#299). While the user types it waits till that is done or given up, and is
// dropped when the place it was for is no longer on show; on show, it takes no y for
// remoteWaitY (CrossModel.guardAsk, as one brought up from outside; confirmState.after on
// the screen run without the view). A question the user's own key brings up at once works at
// once.

// lateAsk is what brings the question up, waiting, and where the screen was when it came.
type lateAsk struct {
	run    func() tea.Cmd
	change string
	top    view // the screen on show
	under  view // the one it goes back to when top is itself what is typed in (nil: it is not)
	status string
}

// lettersTaken reports whether the keys go to something typed or asked already, so that a
// question coming now would take a letter as its answer.
func (m *Model) lettersTaken() bool { return m.stopped(stopsLetters) }

// lateSpot is where the user was when the work behind a question was asked for: the change
// open, and the stay on the screen (one kept behind the view is left and gone into again).
type lateSpot struct {
	change string
	stay   int
}

func (m *Model) spot() lateSpot { return lateSpot{change: m.changeID, stay: m.stay} }

// askRead asks (askLate) about what was read, r, when it was asked for here: left since, it
// is dropped. err, why it was not read, is said at once wherever the user is.
func askRead[T any](m *Model, err error, r late.Reply[lateSpot, T], ask func(T) tea.Cmd) tea.Cmd {
	if err != nil {
		m.setErr(err)
		return nil
	}
	v, ok := r.Take(late.At(m.spot()))
	if !ok {
		return nil
	}
	return m.askLate(func() tea.Cmd { return ask(v) })
}

// askLate runs run, which may bring up a question: at once, or once the typing ended (the
// last one come wins, as on the screen).
func (m *Model) askLate(run func() tea.Cmd) tea.Cmd {
	if !m.lettersTaken() {
		m.late = nil
		return m.runLate(run)
	}
	l := &lateAsk{run: run, change: m.changeID, top: m.top(), status: m.status}
	if g, ok := l.top.(grabView); ok && g.grabbing() && len(m.stack) > 1 {
		l.under = m.stack[len(m.stack)-2]
	}
	m.late = l
	return nil
}

// lateDue brings up the question waiting once the typing ended. One for a change or a
// screen left meanwhile is dropped, and said so when nothing else is.
func (m *Model) lateDue() tea.Cmd {
	l := m.late
	if l == nil || m.lettersTaken() {
		return nil
	}
	m.late = nil
	if top := m.top(); m.changeID != l.change || top != l.top && (l.under == nil || top != l.under) {
		if m.status == "" || m.status == l.status {
			m.setStatus(tCancelled.In(m.lang))
		}
		return nil
	}
	return m.runLate(l.run)
}

// runLate runs run, marking what it asks as late.
func (m *Model) runLate(run func() tea.Cmd) tea.Cmd {
	m.lateNow = true
	defer func() { m.lateNow = false }()
	return run()
}

// crossAsks is what the view knows of the questions that no key of the user's brought up at
// once: work behind it did, or a place given from outside.
type crossAsks struct {
	// late is the question waiting: from askLate till the typing ends or its place is left
	// (lateDue), or another comes.
	late *crossLate
	// shown is the question on show that came late or from outside, and noYTill till when it
	// takes no y: from guardAsk till another question is on show (shown also till none is).
	shown   any
	noYTill time.Time
	// key is the repository the last question askLate or lateDue brought up is about (never
	// cleared: read with shown).
	key string
	// Of the message being handled, put down at the next (Update). goneNow: it went to a
	// place given (remoteGo); lateNow: it brought up what waited (lateDue, startDue).
	goneNow, lateNow bool
}

// crossLate is lateAsk of the view itself.
type crossLate struct {
	run func() tea.Cmd
	key string // the repository asked about
	at  crossSpot
}

// crossSpot is lateSpot of the view itself: its page, the dashboard's section, and gen
// (going into a repository is another).
type crossSpot struct {
	gen  int
	page crossPage
	sec  readmodel.DashSection
}

func (c *CrossModel) spot() *crossSpot {
	s := &crossSpot{gen: c.gen, page: c.page}
	if c.dash != nil {
		s.sec = c.dash.sec
	}
	return s
}

// lettersTaken is Model.lettersTaken of the view itself.
func (c *CrossModel) lettersTaken() bool {
	switch {
	case c.question() != nil, c.given.ask != nil, c.wk != nil, c.help, c.place != nil, c.ghReg != nil, c.pick != nil,
		c.filtering, c.peekTyping():
		return true
	}
	return c.page == pageDash && c.dash != nil && (c.dash.typing || c.dash.pick != nil)
}

// askLate is Model.askLate of the view itself, for a question about the repository key. A
// second one about the repository whose late question is on show is dropped (enter pressed
// twice asks once).
func (c *CrossModel) askLate(key string, at *crossSpot, run func() tea.Cmd) tea.Cmd {
	if c.inner != nil || at != nil && *at != *c.spot() {
		return nil
	}
	if q := c.question(); q != nil && q == c.asks.shown && key == c.asks.key {
		return nil
	}
	if c.lettersTaken() {
		c.asks.late = &crossLate{run: run, key: key, at: *c.spot()}
		return nil
	}
	c.asks.late, c.asks.key = nil, key
	return run()
}

// lateDue is Model.lateDue of the view itself (run drops what came before a repository was
// gone into).
func (c *CrossModel) lateDue() tea.Cmd {
	l := c.asks.late
	switch {
	case l == nil:
		return nil
	case c.inner != nil, *c.spot() != l.at:
		c.asks.late = nil
		return nil
	case c.lettersTaken():
		return nil
	}
	c.asks.late = nil
	c.asks.lateNow, c.asks.key = true, l.key
	return l.run()
}

// guardAsk follows a message: a question it brought up (q0: the one on show before) takes
// no y for remoteWaitY, unless a key of the user's brought it up at once.
func (c *CrossModel) guardAsk(msg tea.Msg, q0 any) {
	q := c.question()
	if q == nil {
		c.asks.shown = nil
		return
	}
	if q == q0 {
		return
	}
	_, key := msg.(tea.KeyPressMsg)
	cf, ok := q.(*confirmState)
	if key && !c.asks.goneNow && !c.asks.lateNow && !(ok && cf.late) {
		c.asks.noYTill, c.asks.shown = time.Time{}, nil
		return
	}
	c.asks.noYTill, c.asks.shown = c.opt.Now().Add(remoteWaitY), q
}
