package tui

// The words that changed inside the lines of the diff (openspec/changes/archive/2027-01-02-side-diff
// design-words.md): the lines removed and added next to each other that are alike are put in
// pairs, and the words one of a pair has and the other has not stand out when it is drawn.
// Which lines are removed and added is git's, and is never changed here.
//
// As the colours of the code (diff_color.go) they are told behind the screen and put on when a
// row is drawn, and nothing moves then. Unlike those they are for every file and every
// terminal. What the lines say is anyone's: how much is compared is bounded by counts, not by
// time, so that a diff is always drawn the same.

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

const (
	// wordKeep is how many files' words are kept.
	wordKeep = 8
	// wordLines is how many lines a block may have removed, and added, to be compared.
	wordLines = 40
	// wordsMost is how many words a line may have to be compared.
	wordsMost = 200
	// wordSteps is how many times two words are compared in a file: the blocks after that have
	// nothing to stand out.
	wordSteps = 20_000_000
)

// wordSpan is a run of bytes of a line's text, from from to before to.
type wordSpan struct{ from, to int }

// fileWords are the words that changed in a file's lines, by hunk and line (nil: none).
type fileWords [][][]wordSpan

// wordState are the words told of the diffs' files (Model.words).
type wordState struct {
	kept []wordKept // the one told last at the end
	busy wordTicket // the telling that runs (its n 0: none)
	n    int64      // counts the tellings
	stop context.CancelFunc
}

type wordKept struct {
	key   wordKey
	words fileWords
}

// wordKey is a file of a diff: what the diff is read for (Model.spaceKey) and the file's place
// in it. A path is not enough: two may be drawn the same (PathAltered).
type wordKey struct {
	diff string
	file int
}

// wordTicket is a telling: its file, and its number (a file left and come back to is told
// again).
type wordTicket struct {
	key wordKey
	n   int64
}

// wordsMsg are the words told of a file.
type wordsMsg struct {
	late.Reply[wordTicket, fileWords]
}

func (msg wordsMsg) apply(m *Model) tea.Cmd { m.gotWords(msg); return nil }

// wordCmd starts the telling of the words of the file on the diff's screen, when they are not
// kept, and stops the one of a file left.
func (m *Model) wordCmd() tea.Cmd {
	if m.dview == nil {
		return nil // (a test's model with no diff)
	}
	st, f := &m.words, m.diffFile()
	key := wordKey{diff: m.spaceKey(), file: m.dview.file}
	on := f != nil && onTop[*diffView](m)
	if st.busy.n != 0 {
		if on && st.busy.key == key {
			return nil
		}
		st.stop()
		st.busy = wordTicket{}
	}
	if !on || f.Binary || len(f.Hunks) == 0 || m.wordsKept(key) != nil {
		return nil
	}
	if lineCount(f) > largeLines && !m.dview.open[m.rowsKey(f)] {
		return nil // (its lines are not on the screen)
	}
	st.n++
	st.busy = wordTicket{key: key, n: st.n}
	ctx, stop := context.WithCancel(m.ctx)
	st.stop = stop
	busy, hunks := st.busy, f.Hunks
	return func() tea.Msg {
		return wordsMsg{late.Of(busy, changedWords(ctx, hunks, wordSteps))}
	}
}

// gotWords keeps the words told, unless another telling was started since.
func (m *Model) gotWords(msg wordsMsg) {
	st := &m.words
	words, ok := msg.Take(late.At(st.busy).If(st.busy.n != 0))
	if !ok {
		return
	}
	st.kept = append(st.kept, wordKept{key: st.busy.key, words: words})
	if n := len(st.kept) - wordKeep; n > 0 {
		st.kept = slices.Delete(st.kept, 0, n)
	}
	st.stop()
	st.busy = wordTicket{}
}

// wordsKept are the words kept of the file key (nil: none).
func (m *Model) wordsKept(key wordKey) *wordKept {
	for i := range m.words.kept {
		if m.words.kept[i].key == key {
			return &m.words.kept[i]
		}
	}
	return nil
}

// wordRowOf is r, a line of the diff on the screen, with the words of it that changed. With
// NO_COLOR a match of a search is underlined as they are: while one is on, it is alone.
func (m *Model) wordRowOf(r row) row {
	if th().noColor && m.dview.search.term != "" {
		return r
	}
	k := m.wordsKept(wordKey{diff: m.spaceKey(), file: m.dview.file})
	if k != nil && r.hunk >= 0 && r.hunk < len(k.words) && r.codeAt >= 0 && r.codeAt < len(k.words[r.hunk]) {
		r.words = k.words[r.hunk][r.codeAt]
	}
	return r
}

// wordsOn are the words of r that stand out on the ground g: on that of a line added or
// removed alone, so not in a range, where an agent pointed, or on a line changed in spaces
// only (groundOf).
func wordsOn(r row, g codeGround) []wordSpan {
	if g == onAddGround || g == onDelGround {
		return r.words
	}
	return nil
}

// wordsIn reports whether the cell at a byte of lead and text drawn (placeIn) is of words; it
// is asked in order.
func wordsIn(lead, text string, words []wordSpan) func(at int) bool {
	if len(words) == 0 {
		return func(int) bool { return false }
	}
	place := placeIn(lead, text)
	drawn := make([]wordSpan, 0, len(words))
	for _, s := range words {
		if s.from < 0 || s.to <= s.from || s.to > len(text) {
			break // (not of this text)
		}
		from := place(s.from)
		drawn = append(drawn, wordSpan{from, place(s.to)})
	}
	return func(at int) bool {
		for len(drawn) > 0 && drawn[0].to <= at {
			drawn = drawn[1:]
		}
		return len(drawn) > 0 && drawn[0].from <= at
	}
}

// underWords is a base of paintFoundAt that draws lead and text with style, words underlined
// too: for a terminal with no colours of grounds to tell them by.
func underWords(lead, text string, words []wordSpan, style lipgloss.Style) func(seg string, at, kept int) string {
	inWord, under := wordsIn(lead, text, words), style.Underline(true)
	return func(seg string, at, kept int) string {
		var out strings.Builder
		start, now := 0, false
		flush := func(end int) {
			if start == end {
				return
			}
			on := style
			if now {
				on = under
			}
			out.WriteString(on.Render(seg[start:end]))
			start = end
		}
		var state byte
		for i := 0; i < len(seg); {
			_, _, n, next := nextCell(seg[i:], state)
			state = next
			if in := at+i < kept && inWord(at+i); in != now {
				flush(i)
				now = in
			}
			i += n
		}
		flush(len(seg))
		return out.String()
	}
}

// changedWords are the words that changed in the lines of hunks, comparing steps words at
// most (nil when ctx ends first).
func changedWords(ctx context.Context, hunks []readmodel.DiffHunk, steps int) fileWords {
	out := make(fileWords, len(hunks))
	x := wordDiff{ctx: ctx, left: steps, ids: map[string]int{}}
	for hi, h := range hunks {
		for at := 0; at < len(h.Lines); {
			if h.Lines[at].Kind == "context" {
				at++
				continue
			}
			// A block: the lines removed and added next to each other.
			var del, add []int
			for ; at < len(h.Lines) && h.Lines[at].Kind != "context"; at++ {
				switch h.Lines[at].Kind {
				case "del":
					del = append(del, at)
				case "add":
					add = append(add, at)
				}
			}
			pairs, ok := x.wordPairs(h.Lines, del, add)
			if ctx.Err() != nil {
				return nil
			}
			if !ok {
				return out
			}
			for _, p := range pairs {
				if out[hi] == nil {
					out[hi] = make([][]wordSpan, len(h.Lines))
				}
				out[hi][p.del], out[hi][p.add] = p.was, p.now
			}
		}
	}
	return out
}

// wordDiff compares the lines of a file.
type wordDiff struct {
	ctx  context.Context
	left int            // how many times two words may still be compared
	ids  map[string]int // the words of the block, by number: a long one is read once
	most []int          // common's table, used again
}

// wordPair are the lines del and add put together, with what changed in each.
type wordPair struct {
	del, add int
	was, now []wordSpan
}

// wordPairs puts the lines del and add (numbers in lines) in pairs: those alike by half or
// more, in their order, so that the sum of how alike they are is the greatest. Not from the
// top down: one line added would put all those after it with the wrong one. ok is false when
// no more words may be compared.
func (x *wordDiff) wordPairs(lines []readmodel.DiffLine, del, add []int) (pairs []wordPair, ok bool) {
	if len(del) == 0 || len(add) == 0 || len(del) > wordLines || len(add) > wordLines {
		return nil, true
	}
	clear(x.ids)
	was, now := x.cut(lines, del), x.cut(lines, add)
	type match struct {
		like             int // 0: not alike enough
		keptWas, keptNow []bool
	}
	got := make([][]match, len(del))
	for i, a := range was {
		got[i] = make([]match, len(add))
		for j, b := range now {
			if x.ctx.Err() != nil {
				return nil, false
			}
			// (Not alike by half even with all of the shorter one in the other.)
			total := a.size + b.size
			if total == 0 || 4*min(a.size, b.size) < total {
				continue
			}
			if x.left -= len(a.words) * len(b.words); x.left < 0 {
				return nil, false
			}
			size, keptWas, keptNow := x.common(a.words, b.words)
			if 4*size >= total {
				got[i][j] = match{like: 2 * size * likeWhole / total, keptWas: keptWas, keptNow: keptNow}
			}
		}
	}
	best := make([][]int, len(del)+1) // the greatest sum from the lines i and j on
	for i := range best {
		best[i] = make([]int, len(add)+1)
	}
	for i := len(del) - 1; i >= 0; i-- {
		for j := len(add) - 1; j >= 0; j-- {
			best[i][j] = max(best[i+1][j], best[i][j+1])
			if l := got[i][j].like; l > 0 {
				best[i][j] = max(best[i][j], best[i+1][j+1]+l)
			}
		}
	}
	for i, j := 0, 0; i < len(del) && j < len(add); {
		switch g := got[i][j]; {
		case g.like > 0 && best[i][j] == best[i+1][j+1]+g.like:
			pairs = append(pairs, wordPair{del: del[i], add: add[j],
				was: changedIn(was[i].words, g.keptWas), now: changedIn(now[j].words, g.keptNow)})
			i, j = i+1, j+1
		case best[i+1][j] >= best[i][j+1]:
			i++
		default:
			j++
		}
	}
	return pairs, true
}

// likeWhole is how alike two lines of the same words are (wordPairs): a whole number, so that
// the sums are the same on every machine.
const likeWhole = 1 << 20

// lineWord is a word of a line: its bytes, its number (the same words have the same one) and
// how many characters it has (0: spaces, which make no line alike).
type lineWord struct {
	wordSpan
	id, size int
}

// cutLine is a line in words, with the characters of them all.
type cutLine struct {
	words []lineWord
	size  int
}

// cut is the lines at in words; one of more than wordsMost has none, and is like no other.
func (x *wordDiff) cut(lines []readmodel.DiffLine, at []int) []cutLine {
	out := make([]cutLine, len(at))
	for i, n := range at {
		text := string(lines[n].Text)
		words, ok := wordsOf(x.ctx, text, wordsMost)
		if !ok {
			continue
		}
		l := cutLine{words: make([]lineWord, 0, len(words))}
		for _, w := range words {
			s := text[w.from:w.to]
			id, ok := x.ids[s]
			if !ok {
				id = len(x.ids) + 1
				x.ids[s] = id
			}
			size := 0
			if kind, _ := kindAt(s); kind != spaceWord {
				size = utf8.RuneCountInString(s)
			}
			l.words, l.size = append(l.words, lineWord{w, id, size}), l.size+size
		}
		out[i] = l
	}
	return out
}

// common is the longest run of words a and b have in the same order, by their characters, and
// which words of each are in it.
func (x *wordDiff) common(a, b []lineWord) (size int, inA, inB []bool) {
	// Of two as long, the one with more words: its spaces are not told as changed. (200 words
	// at most: they never come to one character.)
	worth := func(w lineWord) int { return w.size*(wordsMost+1) + 1 }
	wide := len(b) + 1
	if n := (len(a) + 1) * wide; cap(x.most) < n {
		x.most = make([]int, n)
	} else {
		x.most = x.most[:n]
	}
	most := x.most // the greatest worth from the words i and j on, at i*wide+j
	clear(most[len(a)*wide:])
	for i := len(a) - 1; i >= 0; i-- {
		row, next := most[i*wide:(i+1)*wide], most[(i+1)*wide:(i+2)*wide]
		row[len(b)] = 0
		for j := len(b) - 1; j >= 0; j-- {
			v := max(next[j], row[j+1])
			if a[i].id == b[j].id {
				v = max(v, next[j+1]+worth(a[i]))
			}
			row[j] = v
		}
	}
	inA, inB = make([]bool, len(a)), make([]bool, len(b))
	for i, j := 0, 0; i < len(a) && j < len(b); {
		down, right := most[(i+1)*wide+j], most[i*wide+j+1]
		switch {
		case a[i].id == b[j].id && most[i*wide+j] == most[(i+1)*wide+j+1]+worth(a[i]):
			inA[i], inB[j] = true, true
			size += a[i].size
			i, j = i+1, j+1
		case down >= right:
			i++
		default:
			j++
		}
	}
	return size, inA, inB
}

// changedIn are the words not kept, those next to each other in one, with the spaces between
// two of them. The spaces a line begins with never are: where it begins tells them.
func changedIn(words []lineWord, kept []bool) []wordSpan {
	var out []wordSpan
	for i, w := range words {
		space := w.size == 0
		switch {
		case space && i == 0:
			continue
		case kept[i] && !(space && i+1 < len(words) && !kept[i-1] && !kept[i+1]):
			continue
		}
		if n := len(out); n > 0 && out[n-1].to == w.from {
			out[n-1].to = w.to
		} else {
			out = append(out, w.wordSpan)
		}
	}
	return out
}

// wordKind is what a word is made of.
type wordKind int

const (
	signWord  wordKind = iota // a sign: a word of its own
	spaceWord                 // spaces
	codeWord                  // the letters of Latin, digits and _
	hanWord
	hiraganaWord
	katakanaWord
	otherWord // other letters
)

func wordKindOf(r rune) wordKind {
	switch {
	case r == '_' || unicode.Is(unicode.Latin, r) || unicode.IsDigit(r):
		return codeWord
	case unicode.IsSpace(r):
		return spaceWord
	case r < utf8.RuneSelf:
		return signWord
	case unicode.Is(unicode.Han, r):
		return hanWord
	case unicode.Is(unicode.Hiragana, r):
		return hiraganaWord
	// (The marks of a long vowel and the half-width voiced ones are of no script.)
	case unicode.Is(unicode.Katakana, r), r == 'ー', r == 'ｰ', r == 'ﾞ', r == 'ﾟ':
		return katakanaWord
	case unicode.IsLetter(r):
		return otherWord
	}
	return signWord
}

// kindAt is the kind of the character s begins with, and its bytes.
func kindAt(s string) (wordKind, int) {
	r, n := utf8.DecodeRuneInString(s)
	return wordKindOf(r), n
}

// wordsOf is s in words, without a gap: each run of one kind, each sign alone. A letter with
// its accents is of the kind it begins as, so that no word ends inside what the terminal draws
// as one. ok is false when there are more than most, or ctx ended.
func wordsOf(ctx context.Context, s string, most int) (words []wordSpan, ok bool) {
	last := signWord
	var state byte
	for i, cells := 0, 0; i < len(s); cells++ {
		if cells&0xffff == 0xffff && ctx.Err() != nil {
			return nil, false
		}
		kind, n := kindAt(s[i:])
		if s[i] >= utf8.RuneSelf || i+1 < len(s) && s[i+1] >= utf8.RuneSelf {
			_, _, n, state = nextCell(s[i:], state)
		}
		if r, _ := utf8.DecodeRuneInString(s[i:]); len(words) > 0 && unicode.IsMark(r) {
			// (nextCell gives the accents of an ASCII letter apart from it.)
			words[len(words)-1].to, kind = i+n, last
		} else if len(words) > 0 && kind == last && kind != signWord {
			words[len(words)-1].to = i + n
		} else {
			if len(words) == most {
				return nil, false
			}
			words = append(words, wordSpan{i, i + n})
		}
		last, i = kind, i+n
	}
	return words, true
}
