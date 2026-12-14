package tui

// The screens as values (#153). A screen that has moved is a screenView: it holds its own
// state, draws its lines, handles its keys and says its help. The Model keeps the stack of
// views and the state the screens share (the change open, the terminal's size, the
// options and the ports).
//
// While the screens move one or two at a time, the others stay legacy: a screen enum on
// the stack, drawn and keyed by the switches of render, key, helpLines, showsMD and
// renderInput. Every screen has moved now; legacy is left for the tests' stacks until the
// enum goes. The plan of the moves is docs/design/tui-views.md.

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// view is what the stack holds: a legacy screen or a screenView.
type view interface {
	// id is the screen's enum value, kept while the switches still compare screens
	// (m.cur() == scrDiff).
	id() screen
}

// screenView is a screen that draws and handles its keys itself. Each method gets the
// Model for the state the screens share (the change open, the Markdown renderer, A's key).
type screenView interface {
	view
	// title is the heading (frame puts the crumb left of it).
	title(m *Model) string
	// keys is the line of keys at the bottom.
	keys(m *Model) string
	// lines are the body shown in room lines of w cells: a screen that scrolls keeps its
	// place and clamps it here.
	lines(m *Model, w, room int) []string
	// key handles a key on m. The dialogs on top (the input, the confirmation, the help)
	// and the keys of every screen (? and ctrl+r) are handled before it.
	key(m *Model, s string) tea.Cmd
	// help is the screen's lines in the help (?), above the input's.
	help(m *Model) []string
}

// mdView is a screen that draws Markdown (the drawings are asked for while it is on show,
// Model.showsMD). showsMD reports whether it draws some now.
type mdView interface {
	view
	showsMD(m *Model) bool
}

// draftView is a screen that shows GitHub drafts the input (e) writes: once the input saves
// one while the screen is on show, drafted gives the command that reads the screen again.
type draftView interface {
	view
	drafted(m *Model) tea.Cmd
}

// underView is a screen that stays in sight under the input (e, c) opened on it: under are
// its lines shown above the textarea, in room lines of w cells.
type underView interface {
	view
	under(m *Model, w, room int) []string
}

// grabView is a screen that takes keys before the keys of every screen (? and ctrl+r) while
// it says so: the list while its filter is typed. took is false for a key it leaves to the
// rest.
type grabView interface {
	view
	grab(m *Model, k tea.KeyPressMsg) (cmd tea.Cmd, took bool)
}

// legacy is a screen not moved yet: the switches draw it and handle its keys.
type legacy screen

func (s legacy) id() screen { return screen(s) }

// stackOf is a stack of screens: the list and the overview as new views of their own, the
// others legacy.
func stackOf(ss ...screen) []view {
	out := make([]view, len(ss))
	for i, s := range ss {
		switch s {
		case scrList:
			out[i] = &listView{}
		case scrOverview:
			out[i] = newOverviewView()
		default:
			out[i] = legacy(s)
		}
	}
	return out
}

// top is the view on show.
func (m *Model) top() view { return m.stack[len(m.stack)-1] }

// pushView opens v on top.
func (m *Model) pushView(v view) { m.stack = append(m.stack, v) }

// viewOf is the topmost view of type T on the stack (the zero T: none).
func viewOf[T view](m *Model) T {
	for i := len(m.stack) - 1; i >= 0; i-- {
		if v, ok := m.stack[i].(T); ok {
			return v
		}
	}
	var zero T
	return zero
}

// renderView draws v in the frame.
func (m *Model) renderView(v screenView) string {
	keys := v.keys(m)
	return m.frame(v.title(m), v.lines(m, max(m.width, 20), m.room(keys)), keys)
}

// drop closes v wherever it is on the stack: a screen whose work ended under another
// screen opened meanwhile does not stay to be used again.
func (m *Model) drop(v view) {
	if m.top() == v {
		m.pop()
		return
	}
	if i := slices.Index(m.stack, v); i > 0 {
		m.stack = slices.Delete(m.stack, i, i+1)
	}
}

// reopen puts v, a screen read again, in place of old (the zero T: none) on top: old in
// place when it is on show, else dropped from under the screens opened meanwhile, so that
// it does not stay there waiting for a read already in.
func reopen[T interface {
	view
	comparable
}](m *Model, old, v T) {
	var none T
	switch {
	case old != none && m.top() == view(old):
		m.stack[len(m.stack)-1] = v
	case old != none:
		m.drop(old)
		m.pushView(v)
	default:
		m.pushView(v)
	}
}

// scrolled is lines from off, off clamped so that the last screenful stays full.
func scrolled(lines []string, off *int, room int) []string {
	*off = max(min(*off, len(lines)-room), 0)
	return lines[*off:]
}
