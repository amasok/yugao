package tui

// The keys that move like vim's (openspec/changes/archive/2026-12-17-tui-redesign design.md 3.2), taken by
// Model.key before the screen's own: the keys of two letters (gg, gh, ]u, [u, ]r, [r), whose
// first letter waits a second for the second; :<line> on the diff; H and L of the
// history (nav.go). The input and a screen that grabs the keys (the list's filter) get them
// as letters: Model.key hands those keys over before.

import (
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
)

// motionWait is how long the first letter of a key of two waits for the second.
const motionWait = time.Second

// motionState is a key of two letters begun, or a line typed after :.
type motionState struct {
	prefix string    // the first letter ("": none)
	at     time.Time // when it was pressed
	seq    int       // numbers the first letters, so that an older one's end is dropped
	colon  bool      // a line is typed after : (the diff)
	digits string
	slash  bool // a word is typed after / (the diff's search, diff_search.go)
	word   string
}

// typing reports whether a line after : or / is being typed: every key is its own.
func (s motionState) typing() bool { return s.colon || s.slash }

// motionExpiredMsg ends the first letter seq once its second has waited enough.
type motionExpiredMsg struct{ seq int }

// motionHints are the keys a first letter begins, shown in the footer while it waits.
var motionHints = map[string]i18n.Text{"g": tHintG, "]": tHintBracket, "[": tHintBack, "ctrl+w": tHintCtrlW}

// diffMotionHints are motionHints on the diff and its list of files, where ]v and [v work.
var diffMotionHints = map[string]i18n.Text{"g": tHintG, "]": tHintBracketDiff, "[": tHintBackDiff, "ctrl+w": tHintCtrlW}

// colonMax is how many digits a line after : takes.
const colonMax = 7

// motionLine is the footer's line of a key being typed ("": none).
func (m *Model) motionLine() string {
	switch {
	case m.mo.colon:
		return ":" + m.mo.digits + tHintColon.In(m.lang)
	case m.mo.prefix != "":
		hints := motionHints
		if onTop[*diffView](m) || onTop[*filesView](m) {
			hints = diffMotionHints
		}
		hint := hints[m.mo.prefix]
		if m.mo.prefix == "g" && m.nudgeKeyHere() {
			hint = tHintGNudge
		}
		if m.mo.prefix == "ctrl+w" && m.dview.sides != nil {
			hint = tHintCtrlWSides
		}
		return m.mo.prefix + own("…  ") + hint.In(m.lang)
	}
	return ""
}

// motion takes the keys that move: took is false for a key it leaves to the screen.
func (m *Model) motion(k tea.KeyPressMsg) (cmd tea.Cmd, took bool) {
	s := k.String()
	if m.mo.colon {
		return m.colonKey(s), true
	}
	if m.mo.slash {
		return m.slashKey(k), true
	}
	if m.approvingOnTop() {
		// What was approved closes the screen: nothing moves the stack from under it.
		m.mo.prefix = ""
		return nil, false
	}
	if p := m.mo.prefix; p != "" {
		m.mo.prefix = ""
		if m.opt.Now().Sub(m.mo.at) <= motionWait {
			if cmd, ok := m.twoKeys(p + s); ok {
				return cmd, true
			}
		}
		// Waited too long, or no key of two (g then ?): the key is one of its own.
	}
	switch s {
	case "g", "]", "[":
		m.mo.prefix, m.mo.at = s, m.opt.Now()
		m.mo.seq++
		seq := m.mo.seq
		return tea.Tick(motionWait, func(time.Time) tea.Msg { return motionExpiredMsg{seq: seq} }), true
	case ":":
		if onTop[*diffView](m) {
			m.mo.colon, m.mo.digits = true, ""
			return nil, true
		}
	case "/":
		if onTop[*diffView](m) {
			m.mo.slash, m.mo.word = true, ""
			return nil, true
		}
	case "ctrl+w":
		// vim's moves between windows on the diff: ctrl+w h to the file tree, ctrl+w l
		// back (#205).
		if onTop[*diffView](m) {
			m.mo.prefix, m.mo.at = s, m.opt.Now()
			m.mo.seq++
			seq := m.mo.seq
			return tea.Tick(motionWait, func(time.Time) tea.Msg { return motionExpiredMsg{seq: seq} }), true
		}
	case "H":
		return m.navBack(), true
	case "L":
		return m.navForward(), true
	}
	return nil, false
}

// apply ends the first letter seq when it still waits.
func (msg motionExpiredMsg) apply(m *Model) tea.Cmd {
	if msg.seq == m.mo.seq {
		m.mo.prefix = ""
	}
	return nil
}

// twoKeys does a key of two letters: one the screen knows is handed to it (gg as home, the
// returns' ]u [u ]r [r as they are). ok is false for two letters that are no key: the
// second is then a key of its own.
func (m *Model) twoKeys(s string) (cmd tea.Cmd, ok bool) {
	switch s {
	case "gg":
		return m.screenKey("home"), true
	case "gh":
		m.syncNav()
		m.pushView(&historyView{cur: m.nav.pos})
		return nil, true
	case "gt", "gT":
		// The next and the previous tab of the review screen (tabs.go); nothing elsewhere.
		if _, ok := m.top().(*tabsView); ok {
			return m.screenKey(s), true
		}
		return nil, true
	case "gn":
		// The window to tell the agent (nudge_view.go). In it, n alone is a key of its own:
		// nothing is stopped by gn pressed once more.
		if m.nudgeKeyHere() {
			return m.openNudge(), true
		}
		if onTop[*nudgeWin](m) {
			return nil, true
		}
	case "]v", "[v":
		// The next file not seen (file_seen.go); elsewhere v is a key of its own.
		if onTop[*diffView](m) || onTop[*filesView](m) {
			return m.screenKey(s), true
		}
	case "]u", "[u", "]r", "[r", "]p", "[p":
		return m.screenKey(s), true
	case "ctrl+wh", "ctrl+wl":
		return m.screenKey("ctrl+w " + s[len("ctrl+w"):]), true
	}
	return nil, false
}

// colonKey types the line after : and goes to it on enter.
func (m *Model) colonKey(s string) tea.Cmd {
	switch {
	case s == "enter":
		m.mo.colon = false
		n, err := strconv.Atoi(m.mo.digits)
		if err != nil || n <= 0 {
			return nil
		}
		if d, ok := topAs[*diffView](m); ok {
			before, had := m.here()
			d.gotoLine(m, n)
			m.noteJump(before, had)
		}
	case s == "backspace":
		m.mo.colon = m.mo.digits != "" // (on nothing typed, it ends the typing)
		m.mo.digits = dropLast(m.mo.digits)
	case len(s) == 1 && s[0] >= '0' && s[0] <= '9':
		if len(m.mo.digits) < colonMax {
			m.mo.digits += s
		}
	default: // esc, or a key that is no digit
		m.mo.colon = false
	}
	return nil
}

// gotoLine puts the cursor on the head's line n of the file (the right side's number), or on
// the nearest line the diff shows.
func (d *diffView) gotoLine(m *Model, n int) {
	d.build(m)
	d.openAt(m, false, n)
	best, dist := -1, 0
	for i, r := range d.rows {
		if r.kind != rowLine || r.line.New <= 0 {
			continue
		}
		dd := r.line.New - n
		if dd < 0 {
			dd = -dd
		}
		if best < 0 || dd < dist {
			best, dist = i, dd
		}
	}
	if best < 0 {
		m.setStatus(tLineNone.In(m.lang))
		return
	}
	d.cursor, d.anchor = best, -1
	d.side = sideRight // (the number is the head's)
	if dist != 0 {
		m.setStatus(tLineNear.F(m.lang, n, d.rows[best].line.New))
	}
}
