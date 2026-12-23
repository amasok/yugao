package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
)

// A question (y/N) that comes once work behind the screen ended, not by the key just
// pressed (#299). While the user types it waits till that is done or given up, and is
// dropped when the place it was for is no longer on show; on show, it takes no y for
// remoteWaitY (CrossModel.guardAsk, as one brought up from outside). A question the user's
// own key brings up at once works at once.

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
func (m *Model) lettersTaken() bool {
	if m.input != nil || m.wk != nil || m.help || m.mo.typing() || m.confirm != nil && !m.confirm.late {
		return true
	}
	g, ok := m.top().(grabView)
	return ok && g.grabbing()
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

// crossLate is lateAsk of the view itself: the page and the section it was on.
type crossLate struct {
	run  func() tea.Cmd
	key  string // the repository asked about
	page crossPage
	sec  readmodel.DashSection
}

// lettersTaken is Model.lettersTaken of the view itself.
func (c *CrossModel) lettersTaken() bool {
	switch {
	case c.question() != nil, c.remoteAsk != nil, c.wk != nil, c.help, c.place != nil, c.ghReg != nil, c.pick != nil,
		c.filtering, c.peekTyping():
		return true
	}
	return c.page == pageDash && c.dash != nil && (c.dash.typing || c.dash.pick != nil)
}

// askLate is Model.askLate of the view itself, for a question about the repository key. A
// second one about the repository whose late question is on show is dropped (enter pressed
// twice asks once).
func (c *CrossModel) askLate(key string, run func() tea.Cmd) tea.Cmd {
	if q := c.question(); q != nil && q == c.lateQ && key == c.lateKey {
		return nil
	}
	if c.lettersTaken() {
		c.late = &crossLate{run: run, key: key, page: c.page, sec: c.dashSec()}
		return nil
	}
	c.late, c.lateKey = nil, key
	return run()
}

// lateDue is Model.lateDue of the view itself (run drops what came before a repository was
// gone into).
func (c *CrossModel) lateDue() tea.Cmd {
	l := c.late
	switch {
	case l == nil:
		return nil
	case c.inner != nil, c.page != l.page, c.dashSec() != l.sec:
		c.late = nil
		return nil
	case c.lettersTaken():
		return nil
	}
	c.late = nil
	c.lateNow, c.lateKey = true, l.key
	return l.run()
}

func (c *CrossModel) dashSec() readmodel.DashSection {
	var none readmodel.DashSection
	if c.dash == nil {
		return none
	}
	return c.dash.sec
}

// guardAsk follows a message: a question it brought up (q0: the one on show before) takes
// no y for remoteWaitY, unless a key of the user's brought it up at once.
func (c *CrossModel) guardAsk(msg tea.Msg, q0 any) {
	q := c.question()
	if q == nil {
		c.lateQ = nil
		return
	}
	if q == q0 {
		return
	}
	_, key := msg.(tea.KeyPressMsg)
	cf, ok := q.(*confirmState)
	if key && !c.goneNow && !c.lateNow && !(ok && cf.late) {
		c.askAfter, c.lateQ = time.Time{}, nil
		return
	}
	c.askAfter, c.lateQ = c.opt.Now().Add(remoteWaitY), q
}
