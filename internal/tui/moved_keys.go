package tui

import (
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// The keys of before that opened a line or an input to type in (openspec/changes/archive/2026-12-23-review-parity
// design.md 2 章: + on the screen to publish, Q on the response screen, c on the comments'
// tab) open none now: the words typed after them would be keys, y and a among them.

// movedWait is how long the keys rest after such a key, and after each one typed on.
const movedWait = time.Second

// movedKey is the last such key pressed: what it says, the key of now, and till when the
// others are not taken.
type movedKey struct {
	says  string
	now   string
	until time.Time
}

// keyMoved says says, for a key that opened something to type in before; now does it now.
func (m *Model) keyMoved(says i18n.Text, now string) {
	m.moved = movedKey{says: says.In(m.lang), now: now, until: m.opt.Now().Add(movedWait)}
	m.setStatus(m.moved.says)
}

// typingOn reports whether the words typed after a moved key may still be coming.
func (m *Model) typingOn() bool {
	return m.moved.now != "" && m.opt.Now().Before(m.moved.until)
}

// movedHeld reports whether key s is one typed on after a moved key: it is not taken. The
// key of now is, and esc (it closed the input) only ends the wait.
func (m *Model) movedHeld(s string) bool {
	if !m.typingOn() || s == m.moved.now {
		m.moved = movedKey{}
		return false
	}
	if s == "esc" {
		m.moved = movedKey{}
		m.status = ""
		return true
	}
	m.moved.until = m.opt.Now().Add(movedWait)
	m.setStatus(m.moved.says)
	return true
}
