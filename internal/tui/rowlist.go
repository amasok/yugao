package tui

import (
	"image/color"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The lists whose items take 1 or 2 lines (#206): an item's first line is its title with
// its number and marks, its second (dim) what goes with it (the author, when, CI, counts, a
// branch). The item under the cursor is marked on all its lines by a bar on the left and a
// ground; a list too low for a few items of 2 lines draws them on 1 line. Of the other
// items every second one is on a ground a little apart from the panel's (#425), so that
// where one ends is seen without a blank line; with NO_COLOR there is none.

// Styles of the lists' items (#206).
var (
	// stRowBar is the bar on the left of the item under the cursor.
	// (Made from the theme's table as render.go's, theme.go.)
	stRowBar = lipgloss.NewStyle().Foreground(darkPalette.Mark).Bold(true)
	// stRowSel is the ground of the item under the cursor.
	stRowSel = lipgloss.NewStyle().Background(darkPalette.Select)
	// stRowSelHead is the ground of the item's first line under the cursor.
	stRowSelHead = stRowSel.Bold(true)
	// stSectionOn is the section shown, on a line of sections: a pill as the tab on show.
	stSectionOn = makeTheme(Colors{}).pillOn
)

// minTallItems is how many items of 2 lines a list must have room for to draw them so;
// with less room, an item takes 1 line.
const minTallItems = 4

// tallRows reports whether a list with room lines draws its items on 2 lines.
func tallRows(room int) bool { return room >= 2*minTallItems }

// itemLines are the lines of a list of items, each item 1 or more lines.
type itemLines struct {
	lines  []string
	starts []int // starts[i] is item i's first line

	// striped[i] is whether item i is drawn on the other ground (#425): every second item,
	// counted anew after a heading. next is what the next item is.
	striped []bool
	next    bool
}

// add is an item of lines (at least one).
func (t *itemLines) add(lines ...string) {
	if len(lines) == 0 {
		lines = []string{""}
	}
	t.starts = append(t.starts, len(t.lines))
	t.lines = append(t.lines, lines...)
	t.striped = append(t.striped, t.next)
	t.next = !t.next
}

// addHead is an item that is a heading (or a note) between the others: never on the other
// ground, and the items after it are counted anew.
func (t *itemLines) addHead(lines ...string) {
	t.next = false
	t.add(lines...)
	t.next = false
}

// span is item i's lines, [s, e).
func (t *itemLines) span(i int) (int, int) {
	if i < 0 || i >= len(t.starts) {
		return 0, 0
	}
	e := len(t.lines)
	if i+1 < len(t.starts) {
		e = t.starts[i+1]
	}
	return t.starts[i], e
}

// view is the room lines from *off (a line) showing item cur whole (its first lines when
// it is taller than room), cur's lines marked as the cursor's; *off is kept in range.
func (t *itemLines) view(off *int, cur, room, w int) []string {
	return t.viewMarked(off, cur, room, w, true)
}

// viewMarked is view, cur's lines marked only when mark is set (a list whose cursor is
// not shown keeps it in sight all the same).
func (t *itemLines) viewMarked(off *int, cur, room, w int, mark bool) []string {
	if len(t.starts) == 0 {
		*off = 0
		return nil
	}
	s, e := t.span(cur) // none marked when cur is not an item
	*off = scrollSpan(*off, s, e, room, len(t.lines))
	// The top line is an item's first: not the rest of one cut off above.
	for j := len(t.starts) - 1; j >= 0; j-- {
		if t.starts[j] <= *off {
			if t.starts[j] < *off && j+1 < len(t.starts) && t.starts[j+1] <= s {
				*off = t.starts[j+1]
			}
			break
		}
	}
	if !mark {
		s, e = 0, 0
	}
	return t.draw(*off, room, w, s, e)
}

// draw is the room lines from off, those of [s, e) marked as the cursor's and the others
// each on its item's ground.
func (t *itemLines) draw(off, room, w, s, e int) []string {
	end := min(off+room, len(t.lines))
	out := make([]string, 0, max(end-off, 0))
	item := 0
	for i := off; i < end; i++ {
		for item+1 < len(t.starts) && t.starts[item+1] <= i {
			item++
		}
		l := t.lines[i]
		switch {
		case i >= s && i < e:
			l = selLine(l, w, i == s)
		case t.striped[item]:
			l = th().onStripe(l, w)
		}
		out = append(out, l)
	}
	return out
}

// uniformView is view over n items of h lines each (draw gives item i's), drawing only
// the items in sight: a list of thousands (a big diff's files) is not drawn whole for a
// frame. cur's lines are marked when mark is set.
func uniformView(n, h int, off *int, cur, room, w int, mark bool, draw func(i int) []string) []string {
	if n <= 0 {
		*off = 0
		return nil
	}
	h = max(h, 1)
	room = max(room, 1)
	s, e := 0, 0 // as span: none when cur is not an item
	if cur >= 0 && cur < n {
		s, e = cur*h, cur*h+h
	}
	*off = scrollSpan(*off, s, e, room, n*h)
	// The top line is an item's first, as view keeps it.
	if r := *off % h; r != 0 && *off-r+h <= s {
		*off += h - r
	}
	first := *off / h
	t := itemLines{next: first%2 == 1} // (an item keeps its ground when the list is scrolled)
	for i := first; i < n && len(t.lines) < *off-first*h+room; i++ {
		t.add(draw(i)...)
	}
	local := *off - first*h
	out := t.viewMarked(&local, cur-first, room, w, mark)
	*off = first*h + local
	return out
}

// oneLineView is view over a list whose items take 1 line each.
func oneLineView(lines []string, off *int, cur, room, w int) []string {
	var t itemLines
	for _, l := range lines {
		t.add(l)
	}
	return t.view(off, cur, room, w)
}

// firstBodyLine is a text's first line that is not blank, on one line.
func firstBodyLine(s string) string {
	for l := range strings.SplitSeq(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			return oneLine(t)
		}
	}
	return ""
}

// metaLine is an item's second line: the parts that go with it, dim, after indent. What has
// a colour of its own in them (a name, #363) keeps it, not dim.
func metaLine(indent string, w int, parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p != "" {
			keep = append(keep, p)
		}
	}
	return redrawn(cut(indent+strings.Join(keep, " "+gl().Dot+" "), w), stDim, lipgloss.NewStyle())
}

// scrollSpan is the first line to show of n lines so that lines s..e-1 show in room
// lines (from s when they do not fit), starting from off; no room is left empty below
// the last line when the lines above could fill it.
func scrollSpan(off, s, e, room, n int) int {
	room = max(room, 1)
	if e > off+room {
		off = e - room
	}
	if s < off {
		off = s
	}
	return max(min(off, n-room), 0)
}

// selLine is line as a line of the item under the cursor, w cells: its first cell the
// bar, the rest on the cursor's ground (head: the item's first line). The line's own
// styles are taken off first: cutting the first byte of a styled line would leave the rest
// of its escape sequence as text. Of them only the theme's text colours are put back
// (inkRuns, #363).
func selLine(line string, w int, head bool) string {
	runs := inkRuns(line)
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.text)
	}
	plain := b.String()
	_, size := utf8.DecodeRuneInString(plain)
	st := stRowSel
	if head {
		st = stRowSelHead
	}
	runs[0].text = runs[0].text[size:]
	return stRowBar.Render(gl().Bar) + drawInks(fitRuns(runs, fit(plain[size:], max(w-1, 0))), st, st)
}

// inkRun is a piece of a line in one of the theme's text colours (nil: none).
type inkRun struct {
	ink  color.Color
	text string
}

// inkRuns is line as its text (ansi.Strip's, whatever line holds) in pieces by their
// colour, one at least. Only the text colours of the theme in use are told, those yugao
// puts on; every other sequence and attribute is dropped, so that what comes from outside
// never reaches the terminal through here.
func inkRuns(line string) []inkRun {
	plain := ansi.Strip(line)
	if !strings.Contains(line, "\x1b[") {
		return []inkRun{{text: plain}}
	}
	runs := make([]inkRun, 0, strings.Count(line, "\x1b[")+1)
	var ink color.Color
	add := func(s string) {
		if strings.Contains(s, "\x1b") {
			s = ansi.Strip(s)
		}
		if s == "" {
			return
		}
		if n := len(runs); n > 0 && runs[n-1].ink == ink {
			runs[n-1].text += s
			return
		}
		runs = append(runs, inkRun{ink, s})
	}
	from := 0
	for i := 0; i < len(line); i++ {
		if !strings.HasPrefix(line[i:], "\x1b[") {
			continue
		}
		// (a sequence of digits and semicolons that ends in m sets the text's attributes)
		end := i + 2
		for end < len(line) && (line[end] == ';' || '0' <= line[end] && line[end] <= '9') {
			end++
		}
		if end == len(line) || line[end] != 'm' {
			continue
		}
		add(line[from:i])
		ink, from, i = inkAfter(line[i+2:end], ink), end+1, end
	}
	add(line[from:])
	// The pieces are the line's text, or (a sequence inside another) it is drawn plain.
	rest := plain
	for _, r := range runs {
		s, ok := strings.CutPrefix(rest, r.text)
		if !ok {
			return []inkRun{{text: plain}}
		}
		rest = s
	}
	if rest != "" || len(runs) == 0 {
		return []inkRun{{text: plain}}
	}
	return runs
}

// inkAfter is the text colour after a sequence of the parameters params: a colour that is
// not the theme's is none.
func inkAfter(params string, ink color.Color) color.Color {
	// The two yugao writes most, without a split.
	if params == "" {
		return nil
	}
	if rgb, ok := strings.CutPrefix(params, "38;2;"); ok {
		if c := th().inks[rgb]; c != nil {
			return c
		}
	}
	ps := strings.Split(params, ";")
	for i := 0; i < len(ps); i++ {
		switch p := ps[i]; {
		case p == "", p == "0", p == "39":
			ink = nil
		case p == "38" || p == "48":
			n := 0 // how many parameters the colour takes
			var c color.Color
			switch {
			case i+4 < len(ps) && ps[i+1] == "2":
				n, c = 4, th().inks[strings.Join(ps[i+2:i+5], ";")]
			case i+2 < len(ps) && ps[i+1] == "5":
				n = 2
			default:
				return nil
			}
			if i += n; p == "38" {
				ink = c
			}
		case len(p) == 2 && (p[0] == '3' || p[0] == '9'):
			ink = nil // one of the terminal's own colours
		}
	}
	return ink
}

// fitRuns is fitted, the text of runs cut or padded by fit, in the colours of runs: what
// fit put after the text has none.
func fitRuns(runs []inkRun, fitted string) []inkRun {
	out := make([]inkRun, 0, len(runs)+1)
	for _, r := range runs {
		n, text := 0, oneLine(r.text)
		for n < len(text) {
			_, size := utf8.DecodeRuneInString(text[n:])
			if !strings.HasPrefix(fitted[n:], text[n:n+size]) {
				break
			}
			n += size
		}
		if n > 0 {
			out = append(out, inkRun{r.ink, fitted[:n]})
			fitted = fitted[n:]
		}
		if n < len(text) {
			break
		}
	}
	if fitted == "" {
		return out
	}
	if n := len(out); n > 0 && out[n-1].ink == nil {
		out[n-1].text += fitted
		return out
	}
	return append(out, inkRun{text: fitted})
}

// drawInks is runs drawn: a piece with a colour in it over inked, the others in base.
func drawInks(runs []inkRun, base, inked lipgloss.Style) string {
	var b strings.Builder
	for _, r := range runs {
		if r.ink == nil {
			b.WriteString(paint(base, r.text))
			continue
		}
		b.WriteString(paint(inked.Foreground(r.ink), r.text))
	}
	return b.String()
}

// redrawn is line in base, its pieces in the theme's colours kept in them over inked: a
// style around a line with colours in it would end at the first of them.
func redrawn(line string, base, inked lipgloss.Style) string {
	runs := inkRuns(line)
	if len(runs) == 1 && runs[0].ink == nil {
		return base.Render(line)
	}
	return drawInks(runs, base, inked)
}

// paint is s in st ("" stays "").
func paint(st lipgloss.Style, s string) string {
	if s == "" {
		return ""
	}
	return st.Render(s)
}

// paintTo is s with what comes before end in st (all of it when it has no end).
func paintTo(st lipgloss.Style, s, end string) string {
	head, _, _ := strings.Cut(s, end)
	return paint(st, head) + s[len(head):]
}

// inkMark is a mark of a legend and its style.
type inkMark struct {
	mark string
	st   lipgloss.Style
}

// dimLegend is s, a legend of yugao's own, dim but for marks: each the first after the one
// before it.
func dimLegend(s string, marks ...inkMark) string {
	var b strings.Builder
	for _, k := range marks {
		if pre, rest, ok := strings.Cut(s, k.mark); ok {
			b.WriteString(paint(stDim, pre) + k.st.Render(k.mark))
			s = rest
		}
	}
	return b.String() + paint(stDim, s)
}
