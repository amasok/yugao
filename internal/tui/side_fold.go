package tui

// The long lines of the diff side by side (openspec/changes/archive/2027-01-02-side-diff design-fold.md): a line
// wider than its side is folded over several cells of it (side_path.go), cut with … past
// two thirds of the screen. What is counted when the rows are made (lineFold) is what is drawn
// (foldedAt): both go by the same parts.

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/codelex"
)

// foldBack is how far back from a cell's end, in cells of the terminal, a word's end is
// looked for to fold a line at.
const foldBack = 12

// lineFold is a line in parts, each one a cell of its side.
type lineFold struct {
	src   int // the parts are of the first src bytes of the line's text
	parts []foldPart
	cut   bool // the last part is wider than its room: there is more of the line, not shown
	gap   int  // the cells of the line's mark (row.mark), left free on the cells without it
}

// foldPart is the bytes of the text, its tabs spread (spreadTabs), from up to to, put in by
// indent cells.
type foldPart struct{ from, to, indent int }

// foldLine is text in parts of width cells, most of them at most (nil: it takes one as it
// is). It reads no more of a long line than the parts take.
func foldLine(ctx context.Context, text string, width, most int) *lineFold {
	if len(text) <= width && strings.IndexByte(text, '\t') < 0 {
		return nil // (no character is wider than its bytes)
	}
	for n := 4 * (width + 1) * most; ; n *= 4 {
		src := text
		if n < len(text) {
			for n > 0 && !utf8.RuneStart(text[n]) {
				n--
			}
			src = text[:n]
		}
		full := spreadTabs(src)
		f, read := foldSpread(ctx, full, width, most)
		if len(src) < len(text) && read >= len(full) {
			continue // (what comes next may be of its last character)
		}
		if len(f.parts) == 1 && !f.cut && f.parts[0].to == len(full) {
			return nil
		}
		f.src = len(src)
		return f
	}
}

// spreadTabs is text as it is drawn: its tabs spread (expandTabs), on one line (oneLine).
func spreadTabs(text string) string { return oneLine(expandTabs(text)) }

// foldSpread folds s, whose tabs are spread. read is how much of it was looked at.
func foldSpread(ctx context.Context, s string, width, most int) (f *lineFold, read int) {
	// The cells after the first are 2 further in than the line, a third of the width at most.
	indent := min(len(s)-len(strings.TrimLeft(s, " "))+2, width/3)
	f = &lineFold{}
	for from := 0; ; {
		in := 0
		if len(f.parts) > 0 {
			in = indent
		}
		near, end, next := fitting(s[from:], width-in)
		near, end, next = from+near, from+end, from+next
		read = next
		switch {
		case end == len(s) || s[end:] == " ":
			f.parts = append(f.parts, foldPart{from, end, in})
			return f, len(s)
		case len(f.parts)+1 == most:
			// (With the first character too many, so that it is drawn cut.)
			f.parts, f.cut = append(f.parts, foldPart{from, next, in}), true
			return f, read
		}
		end = codeFoldAt(ctx, s, near, end, next)
		f.parts = append(f.parts, foldPart{from, end, in})
		if from = end; s[from] == ' ' && !drawnOnLast(s[from+1:]) {
			from++ // (a space where it is folded is not drawn)
		}
	}
}

// fitting is how many bytes of s fit in w cells, its first character at least, and where the
// one after them ends. near is where a character starts that is farther than foldBack before
// end (0: none does), so that the words' ends within it are all found from there.
func fitting(s string, w int) (near, end, next int) {
	var state byte
	for i, n := 0, 0; i < len(s); {
		cw, size := 1, 1
		if s[i] < ' ' || s[i] >= 0x7f || i+1 < len(s) && s[i+1] >= utf8.RuneSelf {
			cw, size, state = nextWidest(s[i:], state) // (as sideLines fits it)
		}
		if cw > 0 && n > 0 && n+cw > w {
			return near, i, i + size
		}
		if n < w-foldBack-1 { // (end is at w-1 at least)
			near = i
		}
		n, i = n+cw, i+size
	}
	return near, len(s), len(s)
}

// codeFoldAt is where s is folded, end being where the room of its part ends and next the end
// of the character there: at the last end of a word (wordsOf) near it, looked for from near on
// (fitting), or at end itself.
func codeFoldAt(ctx context.Context, s string, near, end, next int) int {
	words, _ := wordsOf(ctx, s[near:next], next-near)
	for _, w := range slices.Backward(words) {
		at := near + w.to
		if at > end {
			continue
		}
		if cellWidth(s[at:end]) > foldBack {
			break
		}
		if !drawnOnLast(s[at:]) {
			return at
		}
	}
	return end
}

// drawnOnLast reports whether s begins with what is drawn on the character before it.
func drawnOnLast(s string) bool {
	if s == "" || s[0] < utf8.RuneSelf {
		return false
	}
	_, w, _, _ := nextCell(s, 0)
	return w == 0
}

// markCells is how many cells at the right end of w the mark of a line takes, a space before
// it, beside numbers of nums cells (0: it has none, or there is no room for it).
func (r row) markCells(nums, w int) int {
	if mw := cellWidth(r.mark) + 1; r.mark != "" && w-mw > nums+8 {
		return mw
	}
	return 0
}

// foldWidth is how many cells the text of r has on a side col cells wide (0: r is not a line
// of code, and is never folded). A line with a mark is as narrow on the side without it, so
// that it takes as many cells there.
func (r row) foldWidth(col int) int {
	switch {
	case r.kind == rowLine:
		nums := max(r.numW, 4)
		return max(col-r.markCells(nums, col)-nums-4, 0) // (the cursor's mark, the range's, the sign's 2)
	case r.headLine() && r.line.New > 0:
		return max(col-1-cellWidth(sideLead(r.line.New, r.numW))-2, 0)
	}
	return 0
}

// foldRows are the folds of the rows that take more than a cell as it is, by their numbers,
// on sides col cells wide, most cells each at most.
func foldRows(ctx context.Context, rows []row, col, most int) map[int]*lineFold {
	out := map[int]*lineFold{}
	for i, r := range rows {
		if f := r.fold(ctx, col, most); f != nil {
			out[i] = f
		}
	}
	return out
}

// foldWas is foldRows of the pairs shown as one, as the side before shows them: their text
// may take more cells there, or fewer, than on the side after.
func foldWas(ctx context.Context, rows []row, col, most int) map[int]*lineFold {
	out := map[int]*lineFold{}
	for i, r := range rows {
		if r.was == nil {
			continue
		}
		if f := r.before().fold(ctx, col, most); f != nil {
			out[i] = f
		}
	}
	return out
}

// fold is r on a side col cells wide, most cells at most (nil: it takes one as it is).
func (r row) fold(ctx context.Context, col, most int) *lineFold {
	w := r.foldWidth(col)
	if w == 0 {
		return nil
	}
	f := foldLine(ctx, string(r.line.Text), w, most)
	if f != nil && r.kind == rowLine && r.markCells(max(r.numW, 4), col) > 0 {
		f.gap = cellWidth(r.mark)
	}
	return f
}

// foldOn is the fold of row i on the side half (nil: none).
func (d *rowList) foldOn(i int, half sideOn) *lineFold {
	if half == onLeft && d.rows[i].was != nil {
		return d.wasFolds[i]
	}
	return d.lineFolds[i]
}

// foldedAt is r, drawn on a side, as its cell n of the fold f: the text of that part alone, and
// what is known of it (its colours, its words that changed, the matches on it) moved there.
func (r row) foldedAt(f *lineFold, n int) row {
	p, src := f.parts[n], string(r.line.Text)[:f.src]
	r.folded, r.cont = true, n > 0
	r.piece = strings.Repeat(" ", p.indent) + spreadTabs(src)[p.from:p.to]
	if r.mark == "" || r.cont {
		r.mark = strings.Repeat(" ", f.gap)
	}
	// in gives where the bytes from up to to of the text are in the piece (ok false: not in
	// it; past: after it). It is asked in order.
	in := func() func(from, to int) (a, b int, ok, past bool) {
		place := placeIn("", src)
		return func(from, to int) (int, int, bool, bool) {
			if from >= f.src {
				return 0, 0, false, true
			}
			a := place(from)
			b := place(min(to, f.src))
			past := a >= p.to
			a, b = max(a, p.from), min(b, p.to)
			return a - p.from + p.indent, b - p.from + p.indent, a < b, past
		}
	}

	var spans []codelex.Span
	place := in()
	for _, s := range r.spans {
		if s.From < 0 || s.To <= s.From || s.To > len(r.line.Text) {
			break // (not of this text)
		}
		a, b, ok, past := place(s.From, s.To)
		if past {
			break
		}
		if ok {
			spans = append(spans, codelex.Span{From: a, To: b, Kind: s.Kind})
		}
	}
	r.spans = spans

	var words []wordSpan
	place = in()
	for _, s := range r.words {
		if s.from < 0 || s.to <= s.from || s.to > len(r.line.Text) {
			break // (not of this text)
		}
		a, b, ok, past := place(s.from, s.to)
		if past {
			break
		}
		if ok {
			words = append(words, wordSpan{a, b})
		}
	}
	r.words = words

	var found []searchHit
	place = in()
	gone, at := r.foundAt, -1
	for i, h := range r.found {
		a, b, ok, past := place(h.from, h.to)
		if past {
			if f.cut && n == len(f.parts)-1 && gone >= i && gone < len(r.found) {
				// The match gone to is past the cut: it is marked there (paintFoundAt).
				at = len(found)
				found = append(found, searchHit{from: len(r.piece), to: len(r.piece)})
			}
			break
		}
		if !ok {
			continue
		}
		if i == gone {
			at = len(found)
		}
		found = append(found, searchHit{from: a, to: b})
	}
	r.found, r.foundAt = found, at
	return r
}

// code is the text of r as it is drawn: the line's, or the part of it in this cell.
func (r row) code() string {
	if r.folded {
		return r.piece
	}
	return string(r.line.Text)
}
