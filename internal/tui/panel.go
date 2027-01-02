package tui

// The panels (#209): a part of a screen in a rounded frame, its title on the frame's top
// line, its lines on the panel's ground (panelInner says how far in). The comments' boxes
// (commentbox.go) are framed the same way (frameLines). Every width is counted by cellWidth
// (glyph.go), so the right side stays in line in the ASCII set too, whatever the lines hold.

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// panelMin is the narrowest panel drawn: below it the lines go without a frame.
const panelMin = 6

// panelInner is how many cells a panel w cells wide has for its lines: all but its two
// sides and a cell of room before the right one. A panel's lines go right after its left
// side: the screens' lines bring their own cell of room on the left (a space, or the bar of
// the item under the cursor), so that the room is one cell on both sides (#209).
func panelInner(w int) int { return max(w-3, 0) }

// boxInner is how many cells a comment's box w cells wide has for its lines: the Markdown,
// which brings no room of its own, one cell in from both sides.
func boxInner(w int) int { return max(w-4, 0) }

// panel is body in a rounded frame of w cells and h lines (the frame's two included; h
// below 3: as many as body needs), title on the top line ("" none). focus draws the frame
// in the accent: the part the keys are on. Each line of body is cut or padded to
// panelInner(w) cells; those past the room are left out. Below panelMin cells the lines
// are drawn without a frame, cut to w.
func panel(title string, body []string, w, h int, focus bool) []string {
	if h < 3 {
		h = len(body) + 2
	}
	if w < panelMin {
		out := make([]string, 0, h)
		for i := 0; i < h; i++ {
			l := ""
			if i < len(body) {
				l = body[i]
			}
			out = append(out, padCells(l, max(w, 0)))
		}
		return out
	}
	t := th()
	edge, head := t.border, t.title
	if focus {
		edge, head = t.borderFocus, t.titleFocus
	}
	return frameLines(gl().Round, edge, head, title, body, w, h, false)
}

// frameLines is body in a frame of edges e, w cells (w >= panelMin) and h lines (the
// frame's two included), drawn in edge, title ("" none) on the top line in head. The lines
// are on the panel's ground, each cut or padded to panelInner(w) cells (boxInner(w) when
// box: a cell of room left of them too) and put on one line; those past the room are left
// out.
func frameLines(e Edge, edge, head lipgloss.Style, title string, body []string, w, h int, box bool) []string {
	rows := make([]string, min(len(body), max(h-2, 0)))
	for i := range rows {
		rows[i] = panelRow(body[i], w, box)
	}
	return frameRows(e, edge, head, title, rows, w, h, box)
}

// panelRow is line as a line inside a frame of w cells (box: a comment's box), without
// the frame's sides: on the panel's ground, cut or padded to its room, on one line (a tab
// or a line break would push the right side out).
func panelRow(line string, w int, box bool) string {
	inner, lead := panelInner(w), ""
	if box {
		inner, lead = boxInner(w), " "
	}
	return th().onPanel(lead + padCells(oneLine(line), inner) + " ")
}

// frameRows is frameLines with the lines made by panelRow already (a comment's box keeps
// them from frame to frame).
func frameRows(e Edge, edge, head lipgloss.Style, title string, rows []string, w, h int, box bool) []string {
	out := make([]string, 0, h)
	top := edge.Render(e.TopLeft + strings.Repeat(e.Top, w-2) + e.TopRight)
	if title = cut(title, w-6); title != "" {
		title = " " + title + " "
		top = edge.Render(e.TopLeft+e.Top) + redrawn(title, head, head) +
			edge.Render(strings.Repeat(e.Top, max(w-3-cellWidth(title), 0))+e.TopRight)
	}
	out = append(out, top)
	left, right := edge.Render(e.Left), edge.Render(e.Right)
	empty := ""
	for i := 0; i < h-2; i++ {
		r := empty
		if i < len(rows) {
			r = rows[i]
		} else if r == "" {
			empty = panelRow("", w, box)
			r = empty
		}
		out = append(out, left+r+right)
	}
	return append(out, edge.Render(e.BottomLeft+strings.Repeat(e.Bottom, w-2)+e.BottomRight))
}

// panelLeast is the narrowest and the lowest a part of a screen is put in a panel
// (inPanel): below them its lines are drawn as they are, the room kept for them.
const (
	panelLeastW = 24
	panelLeastH = 4
)

// inPanel is the lines draw gives for the room inside a panel of w cells and room lines,
// in the panel (title on its top line, focus: the part the keys are on). A part too narrow
// or too low for a frame (panelLeastW, panelLeastH) is drawn without one, in w and room.
func inPanel(title string, w, room int, focus bool, draw func(w, room int) []string) []string {
	if w < panelLeastW || room < panelLeastH {
		return draw(w, room)
	}
	return panel(title, draw(panelInner(w), room-2), w, room, focus)
}

// panelRoom is how many lines inPanel gives draw in a part of w cells and room lines.
func panelRoom(w, room int) int {
	if w < panelLeastW || room < panelLeastH {
		return room
	}
	return room - 2
}

// besides is the lines of a, w cells wide, and b side by side, line by line. a's are no wider
// however the terminal counts (fitWidest): a name with 👍🏽 there would push b's, what is read
// before a key acts on it too, off the screen.
func besides(a []string, w int, b []string) []string {
	out := make([]string, max(len(a), len(b)))
	for i := range out {
		if i < len(a) {
			out[i] = fitPanelLine(a[i], w)
		}
		if i < len(b) {
			out[i] += b[i]
		}
	}
	return out
}

// fitPanelLine is fitWidest of a line of a panel, whose right side stays: the spaces before it
// go first.
func fitPanelLine(l string, w int) string {
	edge := gl().Round.Right
	i := strings.LastIndex(l, edge)
	if i < 0 || ansi.Strip(l[i:]) != edge {
		return fitWidest(l, w)
	}
	return fitWidest(l[:i], w-cellWidth(edge)) + l[i:]
}
