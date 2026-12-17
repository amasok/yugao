package tui

// The panels (#209): a part of a screen in a rounded frame, its title on the frame's top
// line, its lines one cell in from the sides on the panel's ground. The comments' boxes
// (commentbox.go) are framed the same way. Every width is counted by cellWidth (glyph.go),
// so the right side stays in line in the ASCII set too, whatever the lines hold.

import "strings"

// panelMin is the narrowest panel drawn: below it the lines go without a frame.
const panelMin = 6

// panelInner is how many cells a panel w cells wide has for its lines.
func panelInner(w int) int { return max(w-4, 0) }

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
	e, edge, head := gl().Round, t.border, t.title
	if focus {
		edge, head = t.borderFocus, t.titleFocus
	}
	inner := panelInner(w)
	out := make([]string, 0, h)
	top := edge.Render(e.TopLeft + strings.Repeat(e.Top, w-2) + e.TopRight)
	if title = cut(title, w-6); title != "" {
		title = " " + title + " "
		top = edge.Render(e.TopLeft+e.Top) + head.Render(title) +
			edge.Render(strings.Repeat(e.Top, max(w-3-cellWidth(title), 0))+e.TopRight)
	}
	out = append(out, top)
	left, right := edge.Render(e.Left), edge.Render(e.Right)
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(body) {
			l = body[i]
		}
		// (On one line: a tab or a line break would push the right side out.)
		out = append(out, left+t.onPanel(" "+padCells(oneLine(l), inner)+" ")+right)
	}
	return append(out, edge.Render(e.BottomLeft+strings.Repeat(e.Bottom, w-2)+e.BottomRight))
}

// besides is the lines of a and b side by side, line by line (a's as they are: of one
// width).
func besides(a, b []string) []string {
	out := make([]string, max(len(a), len(b)))
	for i := range out {
		if i < len(a) {
			out[i] = a[i]
		}
		if i < len(b) {
			out[i] += b[i]
		}
	}
	return out
}
