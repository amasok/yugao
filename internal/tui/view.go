package tui

// The screens as values (#153). A screen is a view: it holds its own state, draws its
// lines, handles its keys and says its help. The Model keeps the stack of views and the
// state the screens share (the change open, the terminal's size, the options and the
// ports). Which screen is on show is the view's type (onTop, viewOf). The form, and which
// screen is which of the interfaces below, is in docs/design/tui-views.md.

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
)

// view is a screen on the stack: it draws and handles its keys itself. Each method gets
// the Model for the state the screens share (the change open, the Markdown renderer, A's
// key).
type view interface {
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

// hidesView is an mdView that leaves the HTML comments out of the Markdown it draws, telling
// how many, and shortens the long URLs (Model.hides): only a screen that takes m (toggleRaw),
// which shows them, may say so.
type hidesView interface {
	mdView
	hidesMD(m *Model) bool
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

// rowsView is a screen of lines with threads between them (the diff, and the title and
// body's): what is written on a line or a thread of it is put under that row.
type rowsView interface {
	underView
	// list is its rows and its place in them.
	list() *rowList
	// build makes the rows again when what they show changed.
	build(m *Model)
	// underAt are the rows above and below the input, in room lines of w cells.
	underAt(m *Model, w, room int) (above, below []string)
}

// grabView is a screen that takes keys before the keys of every screen (? and ctrl+r) while
// it says so: the list while its filter is typed. took is false for a key it leaves to the
// rest.
type grabView interface {
	view
	grab(m *Model, k tea.KeyPressMsg) (cmd tea.Cmd, took bool)
	// grabbing reports whether it takes the keys now: something is being typed in it (a
	// place given through the socket is then only kept, remote.go).
	grabbing() bool
}

// agentView is a screen where A opens the talk with the agent (the agent's tab; beside the
// diff, its column): the overview, the diff, a thread and a response, alone or in the review
// screen's tabs. The help shows A's line (tHelpAsk) on it.
type agentView interface {
	view
	asksAgent()
}

// top is the view on show.
func (m *Model) top() view { return m.stack[len(m.stack)-1] }

// onTop reports whether the view on show is a T: the review screen's tabs (tabs.go) show
// the view of their tab, which is on show as well.
func onTop[T view](m *Model) bool {
	_, ok := topAs[T](m)
	return ok
}

// topAs is the view on show as a T (seen through the tabs, as onTop), ok false when it is
// not one.
func topAs[T view](m *Model) (T, bool) {
	return asView[T](m.top())
}

// asView is v as a T, or the view of v's tab as a T when v is the tabs.
func asView[T view](v view) (T, bool) {
	if t, ok := v.(T); ok {
		return t, true
	}
	if tabs, ok := v.(*tabsView); ok {
		t, ok := tabs.inner().(T)
		return t, ok
	}
	var zero T
	return zero, false
}

// pushView opens v on top.
func (m *Model) pushView(v view) { m.stack = append(m.stack, v) }

// viewOf is the topmost view of type T on the stack (the zero T: none).
func viewOf[T view](m *Model) T {
	for i := len(m.stack) - 1; i >= 0; i-- {
		if v, ok := asView[T](m.stack[i]); ok {
			return v
		}
	}
	var zero T
	return zero
}

// overBand reports whether v is drawn at the bottom of the screen it was opened on, which
// stays in sight over it.
func overBand(v view) bool {
	switch v.(type) {
	case *refsView, *nudgeWin:
		return true
	}
	return false
}

// renderView draws v in the frame: its lines in a panel (#209), but for the screens that
// frame their parts themselves (the review screen's tabs, the diff and its tree) and those
// whose comments are each in a box (the comments' list, a thread, a response to a review):
// a box is not put in a panel.
func (m *Model) renderView(v view) string {
	keys := v.keys(m)
	w, room := max(m.width, 20), m.frameRoom(keys)
	if overBand(v) && len(m.stack) > 1 {
		// The band of the references is at the bottom of the screen it was opened on, the
		// band's keys below (refs.go); gn's window is too (nudge_view.go).
		under := m.stack[len(m.stack)-2]
		band := v.lines(m, w, room)
		if len(band) >= room {
			return m.frame(under.title(m), band, keys)
		}
		return m.frame(under.title(m), append(m.bodyOf(under, w, room-len(band)), band...), keys)
	}
	title := m.withToSend(v, m.laneTitle(v, v.title(m)))
	body := m.bodyOf(v, w, room)
	if iv, ok := v.(*sendItemView); ok {
		keys = iv.keys(m) // (what space does goes by whether body has the end)
	}
	return m.frame(title, body, keys)
}

// tLaneHead is the lane beside the title of a screen that approves.
var tLaneHead = i18n.New("レーン %s", "lane %s")

// laneTitle is title of confirmation screen v with its change's lane (#221,
// approval-lane design-ui.md 1.5), when it has one; another screen's as it is.
func (m *Model) laneTitle(v view, title string) string {
	if m.ov == nil || m.ov.Lane == "" {
		return title
	}
	switch v := v.(type) {
	case confirmScreen, *sendItemView:
	case *sendView:
		if len(v.parts) > 1 {
			return title // (several changes, each of a lane of its own)
		}
	default:
		return title
	}
	return title + "   " + tLaneHead.F(m.lang, m.ov.Lane)
}

// bodyOf are v's lines in room lines of w cells: in a panel (#209), but for the screens
// that frame their parts themselves and those whose comments are each in a box.
func (m *Model) bodyOf(v view, w, room int) []string {
	switch v.(type) {
	case *tabsView, *diffView, *commentsTab, *threadView, *responseView, *bodyView, *sendView:
		lines := v.lines(m, w, room)
		return lines[:min(len(lines), room)]
	}
	return inPanel("", w, room, true, func(w, room int) []string { return v.lines(m, w, room) })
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
