package tui

import (
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The TUI closed from outside (`yugao tui quit`, Issue #308, openspec/changes/archive/2026-12-24-tui-quit
// design.md 3.3・3.4 章): only while nothing would be lost. Whether it closes is decided,
// and the ending begun, in one Update of the view; a request not taken in time is withdrawn
// and closes nothing later.

// Why the TUI was not closed, with the activity's writing and busy (tuiopen's Quit words:
// tui imports nothing of it).
const (
	quitWhyInput = "recent_input"
	quitWhyMute  = "not_answering"
)

// quitMsg asks the view to close, till until. It is taken by the view or withdrawn by the
// one that asked, whichever is first (state); once taken it is answered on reply.
type quitMsg struct {
	until time.Time
	state *atomic.Int32
	reply chan quitReply // (holds one)
}

// The states of a quitMsg.
const (
	quitAsked int32 = iota
	quitTaken
	quitWithdrawn
)

type quitReply struct {
	closing bool
	why     string
}

// Quit asks the TUI to close, as q does, when nothing would be lost, and waits for the view
// till until: closing, or why it stays (tuiopen's Desk). The answer closing is given once
// the ending began, and to every request after it.
//
// What the view noted last is looked at first: while $EDITOR or ghq get has the terminal the
// view handles no message. It only ever keeps the TUI: closing is the view's to decide.
func (r *Remote) Quit(until time.Time) (closing bool, why string) {
	if r.isEnding() {
		return true, ""
	}
	if a, auto := r.activityNow(); a != activityIdle && !auto {
		return false, a
	}
	t := time.NewTimer(time.Until(until))
	defer t.Stop()
	q := quitMsg{until: until, state: new(atomic.Int32), reply: make(chan quitReply, 1)}
	select {
	case r.quits <- q: // (not kept in the channel: nothing of it is left when withdrawn)
	case <-r.ending:
		return true, ""
	case <-t.C:
		return r.unanswered()
	}
	select {
	case a := <-q.reply:
		return a.closing, a.why
	case <-r.ending:
		return true, ""
	case <-t.C:
	}
	if q.state.CompareAndSwap(quitAsked, quitWithdrawn) {
		return r.unanswered()
	}
	a := <-q.reply // (taken: answered in the same Update)
	return a.closing, a.why
}

// unanswered is the answer to a request the view did not take in time: closing when it
// decided to for another.
func (r *Remote) unanswered() (closing bool, why string) {
	if r.isEnding() {
		return true, ""
	}
	return false, quitWhyMute
}

// isEnding reports whether the view decided to close.
func (r *Remote) isEnding() bool {
	select {
	case <-r.ending:
		return true
	default:
		return false
	}
}

// quit decides a request to close (design.md 3.3). When the TUI stays, nothing of the view
// changes and the next request or place is waited for. When it closes, quitting drops
// every message after this one: a key that comes before the program ends starts nothing.
func (c *CrossModel) quit(q quitMsg) tea.Cmd {
	if !q.state.CompareAndSwap(quitAsked, quitTaken) {
		return c.remoteWait()
	}
	if c.autoRunning() {
		// As ctrl+c while the stores are migrated on opening (store-auto-migrate design.md
		// 3 章): the one being migrated is finished, then the TUI ends. Whatever else would
		// be lost keeps the TUI as ever (the screen of the repository started in works
		// behind the view): the migration alone, which stopped the view's own work, does not.
		switch {
		case !c.opt.Now().Before(q.until):
			q.reply <- quitReply{why: quitWhyMute}
			return c.remoteWait()
		case c.writing():
			q.reply <- quitReply{why: activityWriting}
			return c.remoteWait()
		case !c.autoAlone():
			q.reply <- quitReply{why: activityBusy}
			return c.remoteWait()
		}
		cmd := c.autoStop()
		if r := c.opt.Remote; r != nil {
			r.end()
		}
		q.reply <- quitReply{closing: true}
		return cmd
	}
	if why := c.staysFor(q, c.opt.Now()); why != "" {
		q.reply <- quitReply{why: why}
		return c.remoteWait()
	}
	c.quitting = true
	if r := c.opt.Remote; r != nil {
		r.end()
	}
	q.reply <- quitReply{closing: true}
	return tea.Quit
}

// staysFor is why q does not close the TUI at now ("": it closes).
func (c *CrossModel) staysFor(q quitMsg, now time.Time) string {
	switch a := c.activity(); {
	case !now.Before(q.until):
		return quitWhyMute
	case a != activityIdle:
		return a
	case justAt(c.used.any, now, remoteBusy):
		return quitWhyInput
	}
	return ""
}

// end notes that the view decided to close.
func (r *Remote) end() { r.endOnce.Do(func() { close(r.ending) }) }

// lastUsed is when the user last did something (zero: not yet), noted at each message
// (noteInput) and never cleared: what comes from outside right after it waits (remoteHeldFor,
// staysFor).
type lastUsed struct {
	key time.Time // a key was pressed
	any time.Time // a key, a paste, a click or the wheel (noteUse)
}

// justAt reports whether at is noted and less than d before now.
func justAt(at, now time.Time, d time.Duration) bool { return !at.IsZero() && now.Sub(at) < d }

// noteUse notes when the user last did something: a key, a paste, a click or the wheel (not
// the terminal's focus).
func (c *CrossModel) noteUse(msg tea.Msg) {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteStartMsg, tea.PasteMsg, tea.PasteEndMsg, tea.MouseClickMsg, tea.MouseWheelMsg:
		c.used.any = c.opt.Now()
	}
}
