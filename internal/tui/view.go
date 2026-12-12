package tui

// The screens as values (#153). A screen that has moved is a screenView: it holds its own
// state, draws its lines, handles its keys and says its help. The Model keeps the stack of
// views and the state the screens share (the change open, the terminal's size, the
// options and the ports).
//
// While the screens move one or two at a time, the others stay legacy: a screen enum on
// the stack, drawn and keyed by the switches of render, key, helpLines, showsMD and
// renderInput. The plan of the moves is docs/design/tui-views.md.

import tea "charm.land/bubbletea/v2"

// view is what the stack holds: a legacy screen or a screenView.
type view interface {
	// id is the screen's enum value, kept while the switches still compare screens
	// (m.cur() == scrDiff).
	id() screen
}

// screenView is a screen that draws and handles its keys itself.
type screenView interface {
	view
	// title is the heading (frame puts the crumb left of it).
	title() string
	// keys is the line of keys at the bottom.
	keys() string
	// lines are the body shown in room lines of w cells: a screen that scrolls keeps its
	// place and clamps it here.
	lines(w, room int) []string
	// key handles a key on m. The dialogs on top (the input, the confirmation, the help)
	// and the keys of every screen (? and ctrl+r) are handled before it.
	key(m *Model, s string) tea.Cmd
	// help is the screen's lines in the help (?), above the input's.
	help() []string
}

// legacy is a screen not moved yet: the switches draw it and handle its keys.
type legacy screen

func (s legacy) id() screen { return screen(s) }

// stackOf is a stack of legacy screens.
func stackOf(ss ...screen) []view {
	out := make([]view, len(ss))
	for i, s := range ss {
		out[i] = legacy(s)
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
	keys := v.keys()
	return m.frame(v.title(), v.lines(max(m.width, 20), m.room(keys)), keys)
}

// scrolled is lines from off, off clamped so that the last screenful stays full.
func scrolled(lines []string, off *int, room int) []string {
	*off = max(min(*off, len(lines)-room), 0)
	return lines[*off:]
}
