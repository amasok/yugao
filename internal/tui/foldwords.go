package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Lines folded where a word ends, for yugao's own sentences and commands in a narrow column
// (#413). wrap folds at a space only (and at a hyphen): a Japanese sentence, which has few,
// is then folded right after its first Latin word, and a command inside a flag or a name.

// foldCell is a piece of a text (nextCell): what is written, its cells, and its first rune
// (0 for an escape sequence, which takes no cell).
type foldCell struct {
	s string
	w int
	r rune
}

// foldWords is text, one line that may hold styles, folded to lines of at most w cells:
// indent before each. It folds at a space, and in Japanese after 、。 and where a phrase begins
// (foldAt); inside a word only when the word alone is longer than a line.
func foldWords(text, indent string, w int) []string {
	return foldHang(text, indent, indent, w)
}

// foldCommand is the command c folded as foldWords does, the lines after the first put in
// by two more.
func foldCommand(c, indent string, w int) []string {
	return foldHang(c, indent, indent+"  ", w)
}

func foldHang(text, first, rest string, w int) []string {
	cells := foldCells(text)
	var out []string // (without their indents, put before them at the end)
	line, at, empty := "", cellWidth(first), true
	next := func() { out, line, at, empty = append(out, line), "", cellWidth(rest), true }
	for len(cells) > 0 {
		n := 1
		for n < len(cells) && !foldAt(cells, n) {
			n++
		}
		word := cells[:n]
		cells = cells[n:]
		width := foldWidth(word)
		if !empty && at+foldWidth(trimEnd(word)) > w {
			next()
		}
		if empty && len(out) > 0 { // no line folded to begins with a space
			for len(word) > 0 && word[0].r == ' ' {
				width -= word[0].w
				word = word[1:]
			}
		}
		for len(word) > 0 && at+foldWidth(trimEnd(word)) > w {
			k := foldInside(word, max(w-at, 2))
			line += foldText(word[:k])
			word = word[k:]
			next()
			width = foldWidth(word)
		}
		line, at = line+foldText(word), at+width
		empty = empty && width == 0
	}
	out = append(out, line)
	for i := range out {
		out[i] = strings.TrimRight(out[i], " ")
	}
	indent := first
	for i, s := range keepStyle(out) {
		out[i] = strings.TrimRight(indent+s, " ")
		indent = rest
	}
	return out
}

// keepStyle has each of lines, those one text with styles was folded to, drawn in the style
// it begins in: a line is drawn by itself, and the frame around it ends its styles. A style
// still on at the end of a line ends there and begins again on the next.
func keepStyle(lines []string) []string {
	on := ""
	for i, s := range lines {
		if on == "" && !strings.Contains(s, "\x1b[") {
			continue
		}
		before := on
		var state byte
		for rest := s; len(rest) > 0; {
			seq, w, n, st := nextCell(rest, state)
			state, rest = st, rest[n:]
			switch {
			case w > 0 || !strings.HasPrefix(seq, "\x1b[") || !strings.HasSuffix(seq, "m"):
			case seq == "\x1b[m" || seq == "\x1b[0m":
				on = ""
			default:
				on += seq
			}
		}
		if s = before + s; on != "" {
			s += "\x1b[m"
		}
		lines[i] = s
	}
	return lines
}

func foldCells(text string) []foldCell {
	var out []foldCell
	var state byte
	for len(text) > 0 {
		s, w, n, st := nextCell(text, state)
		c := foldCell{s: s, w: w}
		if w > 0 {
			c.r, _ = utf8.DecodeRuneInString(s)
		}
		out, state, text = append(out, c), st, text[n:]
	}
	return out
}

func foldText(cells []foldCell) string {
	var b strings.Builder
	for _, c := range cells {
		b.WriteString(c.s)
	}
	return b.String()
}

func foldWidth(cells []foldCell) int {
	n := 0
	for _, c := range cells {
		n += c.w
	}
	return n
}

// trimEnd is cells without the spaces (and the escape sequences among them) at their end.
func trimEnd(cells []foldCell) []foldCell {
	n := len(cells)
	for n > 0 && (cells[n-1].r == ' ' || cells[n-1].w == 0) {
		n--
	}
	return cells[:n]
}

// foldAt reports whether a line may be folded before cells[i]: after the spaces of the
// word before. A particle stays with the Latin word before it (push は), a counter with its
// number (5 件), a list's mark with its sentence (・ …).
func foldAt(cells []foldCell, i int) bool {
	r := cells[i].r
	if r == 0 || r == ' ' {
		return false // an escape sequence goes with the word before it
	}
	p := i - 1
	for p >= 0 && cells[p].r == 0 {
		p--
	}
	spaces := 0
	for p >= 0 && (cells[p].r == ' ' || cells[p].r == 0) {
		if cells[p].r == ' ' {
			spaces++
		}
		p--
	}
	if p < 0 {
		return false
	}
	before := cells[p].r
	switch {
	case r == '、' || r == '。' || r == '」' || r == '）' || r == ')':
		return false
	case spaces == 1 && (before == '・' || before == '·' || before == '⚠'):
		return false
	case spaces == 1 && before < utf8.RuneSelf && unicode.Is(unicode.Hiragana, r):
		return false
	case spaces == 1 && before >= '0' && before <= '9' && unicode.Is(unicode.Han, r):
		return false
	case spaces > 0:
		return true
	case before == '、' || before == '。':
		return true
	}
	return unicode.Is(unicode.Hiragana, before) && (unicode.Is(unicode.Han, r) || unicode.Is(unicode.Katakana, r) || r == '「')
}

// foldInside is how many of the cells of word, longer than a line, go on the line with w
// cells left: up to the last mark that joins names (= : / ,) when there is one, else as
// many as fit.
func foldInside(word []foldCell, w int) int {
	n, at := 0, 0
	for n < len(word) && at+word[n].w <= w {
		at += word[n].w
		n++
	}
	n = max(n, 1)
	for k := n; k > 1; k-- {
		if r := word[k-1].r; r != 0 && strings.ContainsRune("=:/,", r) {
			return k
		}
	}
	return n
}
