package tui

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The place kept and what the user does with it (tui-open design-tui.md 3・5・6 章): the
// mark on the right of the line below, ctrl+o going to it, the y/N asked once what was
// being written closed, and the second a confirmation screen or a y/N brought up from
// outside waits before it takes a y.

// held is the place kept, dropped once remoteKeep passed.
func (g *givenPlace) held(now time.Time) *remoteArrived {
	if a := g.kept; a != nil && now.Sub(a.when) >= remoteKeep {
		g.kept = nil
	}
	return g.kept
}

// remoteMark is the mark of the place kept ("" none): "close the input first" while one
// of the inputs that take ctrl+o is open.
func (c *CrossModel) remoteMark() string {
	if c.given.kept == nil || c.given.held(c.opt.Now()) == nil {
		return ""
	}
	if c.inInput() {
		return tRemoteMarkInput.In(c.lang)
	}
	if a := c.given.kept; a.at.Approvals {
		// ↪ 承認待ち (<lane>) (approval-lane design-ui.md 2.1).
		return "↪ " + a.at.Typed
	}
	if c.given.kept.at.agentTab {
		// (agent): ctrl+o opens it on the agent tab (agent-watch design-status.md 12.3).
		return tRemoteMarkAgent.In(c.lang)
	}
	return tRemoteMark.In(c.lang)
}

// markFit is the mark in w cells: ↪ alone when it would take more than half of them.
func markFit(mark string, w int) string {
	if cellWidth(mark)+2 > w/2 {
		r, _, _ := strings.Cut(mark, " ")
		return r
	}
	return mark
}

// inInput reports whether one of the inputs [keys] works in is open (design-tui.md 6 章):
// the repository's screen's input (m.input), @'s screen (askView), the preview's input.
// ctrl+o is theirs there.
func (c *CrossModel) inInput() bool {
	if in := c.inner; in != nil {
		return in.inInput()
	}
	return c.peekTyping() && c.peek.m.inInput()
}

// inInput reports whether the screen's input or @'s screen takes the keys (a y/N on top
// of it is not the input).
func (m *Model) inInput() bool {
	if m.confirm != nil {
		return false
	}
	if m.input != nil {
		return true
	}
	_, ok := m.top().(*askView)
	return ok
}

// remotePrefix is text said of the place s given through the socket: "外から開きました: "
// before it, or "<agent> から: " for an agent's.
func (c *CrossModel) remotePrefix(s StartAt, text string) string {
	if s.by != "" {
		return tRemoteOpenedBy.F(c.lang, s.by, text)
	}
	return tRemoteOpened.F(c.lang, text)
}

// remoteBand is the band on top of the confirmation screen opened from outside: it names
// the place opened, so that a screen come in place of another is noticed
// (openspec/changes/archive/2026-12-23-open-approval-move design.md 3.2).
func (c *CrossModel) remoteBand(s StartAt) string {
	band := tRemoteOpened.F(c.lang, startTyped(s.Typed))
	if s.by != "" {
		return tRemoteOpenedBy.F(c.lang, s.by, band)
	}
	return band
}

// question is the y/N (or the choice) on show, nil none: what a move through the socket
// may bring up (design-tui.md 5 章の 7).
func (c *CrossModel) question() any {
	switch {
	case c.confirm != nil:
		return c.confirm
	case c.mig != nil:
		return c.mig
	case c.mineAsk != nil:
		return c.mineAsk
	case c.planAsk != nil:
		return c.planAsk
	case c.wtPick != nil:
		return c.wtPick
	case c.getAsk != nil:
		return c.getAsk
	case c.places != nil:
		return c.places
	}
	if in := c.inner; in != nil && in.confirm != nil {
		return in.confirm
	}
	return nil
}

// remoteAfter follows a message: the place kept is asked of once what was being written
// closed.
func (c *CrossModel) remoteAfter() {
	if c.given.kept == nil {
		return
	}
	now := c.opt.Now()
	a := c.given.held(now)
	if a == nil || !a.ask || c.given.ask != nil || c.typing() {
		return
	}
	a.ask = false
	text := tRemoteAsk
	if a.at.Approval {
		text = tRemoteAskApproval
	}
	c.given.ask = &remoteAskState{a: *a, text: text.F(c.lang, startTyped(a.at.Typed)), since: now}
}

// remoteKey takes the keys of a place given before the view and the screen gone into do
// (took false: theirs): the y/N's, a y too soon on a y/N brought up from outside, and
// ctrl+o out of the inputs.
func (c *CrossModel) remoteKey(k tea.KeyPressMsg) (tea.Cmd, bool) {
	s := k.String()
	c.confirmNote = ""
	if c.inner != nil {
		c.inner.confirmNote = ""
	}
	if c.given.ask == nil && c.asks.noYTill.IsZero() && s != "ctrl+o" {
		return nil, false
	}
	now := c.opt.Now()
	if q := c.given.ask; q != nil {
		if s == "ctrl+c" {
			return tea.Quit, true
		}
		if now.Sub(q.since) < remoteQuiet {
			return nil, true // (a key typed on after what closed it: not an answer)
		}
		c.given.ask = nil
		if s == "y" || s == "Y" {
			return c.goArrived(q.a, now), true
		}
		return nil, true // not gone; the key does nothing else, the mark stays
	}
	if (s == "y" || s == "Y") && now.Before(c.asks.noYTill) && c.question() != nil {
		c.say(tConfirmWait.In(c.lang))
		return nil, true
	}
	if s != "ctrl+o" || c.inInput() {
		return nil, false
	}
	a := c.given.held(now)
	switch {
	case a == nil:
		return nil, true
	case c.typing():
		c.say(tRemoteCloseFirst.In(c.lang))
		return nil, true
	}
	return c.goArrived(*a, now), true
}

// say puts text on the line below the screen on show (before a y/N's text when one is
// asked).
func (c *CrossModel) say(text string) {
	if in := c.inner; in != nil {
		in.status, in.isErr = text, false
		if in.confirm != nil {
			in.confirmNote = text
		}
		return
	}
	c.setStatus(text)
	if c.confirm != nil {
		c.confirmNote = text
	}
}

// goArrived goes to the place a kept, checking again what 1 の 1〜3 checked (the
// registration may have changed): when it may not, why is said and nothing moves. A place
// given after a (while a was asked of) stays kept.
func (c *CrossModel) goArrived(a remoteArrived, now time.Time) tea.Cmd {
	s := a.at
	why := ""
	switch {
	case s.Approvals:
		// Section 4 names no repository (approval-lane design-ui.md 2.1).
	case c.startedInside() && !strings.EqualFold(s.Scope, c.ownScope()):
		why = tRemoteOtherRepo.F(c.lang, startTyped(s.Scope))
	case c.reg.ok && c.startKey(s) == "":
		why = tStartNotReg.F(c.lang, startTyped(s.Scope))
	}
	newer := c.given.kept
	if newer != nil && newer.when.Equal(a.when) && newer.at == a.at {
		newer = nil
	}
	if why != "" {
		c.given.kept = newer
		text := c.remotePrefix(s, why)
		if in := c.inner; in != nil {
			in.status, in.isErr = text, true
		} else {
			c.status, c.isErr = text, true
		}
		return nil
	}
	cmd := c.remoteGo(s, now)
	c.given.kept = newer
	return cmd
}

// confirmHeld reports whether key s, one of keys (those that approve or change what is
// approved), is pressed on the confirmation screen on show before its second passed: one
// opened from outside (design-tui.md 5 章の 6), or not at the key just pressed or read again
// (late_screen.go's holdY). It is not taken, and why is said.
func (m *Model) confirmHeld(s string, keys ...string) bool {
	till, held := m.waits[m.top()]
	if !held || !slices.Contains(keys, s) || !till.IsZero() && !m.opt.Now().Before(till) {
		return false
	}
	m.setStatus(tConfirmWait.In(m.lang))
	return true
}

// openedFromOutside follows a confirmation screen v opened (old: the one it replaced, nil
// none): when it was asked for from outside, its keys wait remoteWaitY and its band says
// so; a screen read again in place of one so opened keeps both.
func (m *Model) openedFromOutside(old, v view) {
	if till, held := m.waits[old]; held && old != nil {
		delete(m.waits, old)
		m.waits[v] = till
	}
	if old != nil && m.remoteView != nil && old == m.remoteView {
		m.remoteView = v
	}
	if m.remoteConfirm == "" {
		return
	}
	m.remoteView, m.remoteBand = v, m.remoteConfirm
	m.holdY(v)
	m.remoteConfirm = ""
}

// viewOrNil is v as a view, nil for a nil pointer.
func viewOrNil[T interface {
	view
	comparable
}](v T) view {
	var none T
	if v == none {
		return nil
	}
	return v
}

// topBand is the band on top of the screen ("" none): the notice of a new review, or
// that the confirmation screen on show was opened from outside.
func (m *Model) topBand() string {
	if m.banner != "" {
		return m.banner
	}
	if m.remoteView != nil && m.top() == m.remoteView {
		return m.remoteBand
	}
	return ""
}
