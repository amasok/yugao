package tui

import tea "charm.land/bubbletea/v2"

// What the TUI is doing, told to a caller of its socket (Issue #309, openspec/changes/archive/2026-12-24-tui-quit
// design.md 3.1・3.2 章): whether closing it now would lose something. It looks at more than
// typing() does (which only decides whether to go to a place given), and changes nothing of
// it.

// The words of the activity (tuiopen's Activity words: tui imports nothing of it).
const (
	activityIdle    = "idle"
	activityWriting = "writing"
	activityBusy    = "busy"
)

// activity is what the TUI is doing: writing before busy, idle when closing it loses
// nothing.
func (c *CrossModel) activity() string {
	switch {
	case c.writing():
		return activityWriting
	case c.underway():
		return activityBusy
	}
	return activityIdle
}

// writing reports whether something the user has not finished would be gone with the TUI:
// typed, asked, chosen, or on its way to be asked. The screen of the repository started in
// is looked at behind the dashboard too: it is left as it was, and what was chosen on its
// screen to send (sendKept), or an input opened by a key right after the one that left it, is
// there when the user goes back.
func (c *CrossModel) writing() bool {
	return c.unfinished() || c.late != nil || c.inner != nil && c.inner.unsaved() || c.here != nil && c.here.unsaved()
}

// unsaved is writing of the screen gone into: also a group's screen (what was chosen for
// its items), the screen to send left for the diff (H brings it back), and a question or a
// confirmation screen waiting till the typing ends.
func (m *Model) unsaved() bool {
	return m.stopped(stopsQuit) || m.approvalOpen(true) || m.sendKept != nil || m.late != nil || m.lateScr != nil
}

// underway reports whether something runs that ends halfway with the TUI: a sending, a sync,
// a write, a cleanup or a move, on the screen gone into, on the one of the repository started
// in (behind the dashboard too), on the preview's, or of the view itself; or a confirmation
// screen asked for from outside that has not opened yet.
func (c *CrossModel) underway() bool {
	switch {
	case c.onTheWay(), c.writes > 0, c.syncBusy, c.leftBusy, c.moving, c.approvalDue(),
		c.inner != nil && c.inner.outsideDue():
		return true
	}
	for _, m := range []*Model{c.inner, c.here} {
		if m != nil && (m.running() || m.moveOut) { // (moveOut: moveDue leaves it)
			return true
		}
	}
	return c.peek.m != nil && c.peek.m.running()
}

// running is working, and also a reading again that writes (refreshThen).
func (m *Model) running() bool { return m.working() || m.refreshing > 0 }

// crossTrackedMsg is the message of a write of the view that track counted.
type crossTrackedMsg struct{ msg tea.Msg }

// track counts cmd, a write of the view itself, as running till its message comes back:
// Model.track of the view. The message is counted off before its gen is looked at, so that
// one coming back on another time of the view (dropped) is too. cmd must not be nil, and
// goes to the program as the view's own (not wrapped as a screen's).
func (c *CrossModel) track(cmd tea.Cmd) tea.Cmd {
	c.writes++
	return func() tea.Msg { return crossTrackedMsg{cmd()} }
}

// noteActivity gives the socket what the TUI is doing, after each message (busy once the
// view is closed: the next one may be on its way, ErrMove).
func (c *CrossModel) noteActivity() {
	r := c.opt.Remote
	if r == nil {
		return
	}
	if c.closed {
		r.setActivity(activityBusy)
		return
	}
	r.setActivity(c.activity())
	r.mu.Lock()
	r.autoMig = c.autoRunning()
	r.mu.Unlock()
}

// activityNow is Activity, and whether the view migrates the stores on opening.
func (r *Remote) activityNow() (a string, autoMig bool) {
	a = r.Activity()
	r.mu.Lock()
	defer r.mu.Unlock()
	return a, r.autoMig
}

// Activity is what the TUI was doing after the last message its view handled (tuiopen's
// status): busy before the first, and while the TUI goes to another place. It does not wait
// for the view.
func (r *Remote) Activity() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activity == "" {
		return activityBusy
	}
	return r.activity
}

// setActivity is written by the view.
func (r *Remote) setActivity(a string) {
	r.mu.Lock()
	r.activity = a
	r.mu.Unlock()
}
