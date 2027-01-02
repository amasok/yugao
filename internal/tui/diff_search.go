package tui

import (
	"cmp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The search of the diff (/, #299): a word typed on the footer's line (motionState.slash) is
// looked for, as it is, in the lines of every file of the range on show. While it is on,
// n and N go to the next and the previous match, over the files; esc ends it.

const (
	// searchMax is how many characters the word takes.
	searchMax = 1000
	// hitMax is how many matches are kept: a diff of 16 MiB may have one at each letter.
	hitMax = 100000
)

var (
	tSearchAt   = i18n.New("/%s  %s/%s 件", "/%s  match %s/%s")
	tSearchWas  = i18n.New("/%s  %s/%s 件 ・ 元の行の一致", "/%s  match %s/%s · in the old line")
	tSearchAll  = i18n.New("/%s  %s 件", "/%s  matches: %s")
	tSearchNone = i18n.New("/%s  一致なし", "/%s  no match")
	// The matches went round the diff's end.
	tSearchToFirst = i18n.New("最後まで来たので先頭へ", "past the end, to the first")
	tSearchToLast  = i18n.New("先頭まで来たので最後へ", "past the start, to the last")

	tSearchKeyType = i18n.New("文字 検索する語", "type the word")
	tSearchKeyGo   = i18n.New("enter 探す", "enter search")
	tSearchKeyNext = i18n.New("n/N 一致", "n/N match")
	tSearchKeyEnd  = i18n.New("esc 検索をやめる", "esc end search")
)

// searchHit is a match: the line (its file, hunk and number in the hunk's lines as shown,
// shownLines) and the bytes of its text. src is the line's number in the hunk's own lines;
// was, that the match is in the removed line of a pair, whose added one is the line shown
// (diff_space.go).
type searchHit struct {
	file, hunk, line, from, to int
	src                        int
	was                        bool
}

// diffSearch is the search of the diff that is on (term "": none).
type diffSearch struct {
	term string
	// hits are the matches in diff in its order (more: there are others past hitMax), found
	// once for the diff read and the spaces hidden (diffView.hits); at is the one gone to
	// (-1: none).
	diff   *readmodel.Diff
	spaces *readmodel.DiffSpaces
	hits   []searchHit
	more   bool
	at     int
	// before are all the matches in the removed line of a pair, by the number in hits of the
	// first one on the line shown: the side before marks them (searchRowOn). Match n of the
	// line, in either text, is the same one: n and N go to it once.
	before map[int][]searchHit
}

// findHits is where term is in the lines of d. With no capital in term, capitals and small
// letters are the same.
func findHits(d *readmodel.Diff, term string) (hits []searchHit, more bool) {
	hits, _, more = findShown(d, nil, term)
	return hits, more
}

// findShown is findHits with the pairs of sp (nil: none) shown as one line each: the matches
// of its added line, then those of the removed one past their number. before are all those of
// the removed one (diffSearch.before).
func findShown(d *readmodel.Diff, sp *readmodel.DiffSpaces, term string) (hits []searchHit, before map[int][]searchHit, more bool) {
	if term == "" {
		return nil, nil, false
	}
	fold := strings.IndexFunc(term, unicode.IsUpper) < 0
	if fold {
		term = strings.Map(unicode.ToLower, term)
	}
	for fi := range d.Files {
		if d.Files[fi].Binary {
			continue // (its lines are not shown)
		}
		for hi, h := range d.Files[fi].Hunks {
			for li, l := range shownLines(h, hunkSpaces(sp, fi, hi)) {
				first := len(hits)
				found := findIn(string(l.Text), term, fold, hitMax+1-len(hits))
				for _, at := range found {
					hits = append(hits, searchHit{file: fi, hunk: hi, line: li, from: at[0], to: at[1], src: l.at})
				}
				if l.del >= 0 && len(hits) <= hitMax {
					old := make([]searchHit, 0, len(found))
					for _, at := range findIn(string(h.Lines[l.del].Text), term, fold, len(found)+hitMax+1-len(hits)) {
						old = append(old, searchHit{file: fi, hunk: hi, line: li, from: at[0], to: at[1], src: l.at, was: true})
					}
					if len(old) > 0 {
						if before == nil {
							before = map[int][]searchHit{}
						}
						before[first] = old
					}
					hits = append(hits, old[min(len(found), len(old)):]...)
				}
				if len(hits) > hitMax {
					return hits[:hitMax], before, true
				}
			}
		}
	}
	return hits, before, false
}

// findIn is the bytes of s where term is, most of them at most. With fold, term is in small
// letters and s is read so: a letter may take other bytes there (İ, K), so that the places
// are counted back on s.
func findIn(s, term string, fold bool, most int) [][2]int {
	low := s
	if fold {
		low = strings.Map(unicode.ToLower, s)
	}
	var out [][2]int
	for at := 0; len(out) < most; {
		i := strings.Index(low[at:], term)
		if i < 0 {
			break
		}
		out = append(out, [2]int{at + i, at + i + len(term)})
		at += i + len(term)
	}
	if low == s || len(out) == 0 {
		return out
	}
	// back is the place in s of n in low; the places come in order.
	si, li := 0, 0
	back := func(n int) int {
		for li < n {
			r, w := utf8.DecodeRuneInString(s[si:])
			si += w
			li += utf8.RuneLen(unicode.ToLower(r))
		}
		return si
	}
	for i := range out {
		out[i] = [2]int{back(out[i][0]), back(out[i][1])}
	}
	return out
}

// hits are the matches in the diff on show, looked for again when another was read. The one
// gone to stays when its line is still there (the same numbers of the same file).
func (d *diffView) hits(m *Model) []searchHit {
	s, sd := &d.search, m.shown()
	if s.term == "" || sd == nil {
		return nil
	}
	sp := m.spaces()
	if s.diff == sd && s.spaces == sp {
		return s.hits
	}
	old, was := s.diff, searchHit{}
	had := old != nil && s.at >= 0 && s.at < len(s.hits)
	if had {
		was = s.hits[s.at]
	}
	s.hits, s.before, s.more = findShown(sd, sp, s.term)
	s.diff, s.spaces, s.at = sd, sp, -1
	if had {
		path, line := old.Files[was.file].Path, hitLine(old, was)
		for i, h := range s.hits {
			if l := hitLine(sd, h); sd.Files[h.file].Path == path && h.from == was.from && h.was == was.was &&
				l.Kind == line.Kind && l.Old == line.Old && l.New == line.New {
				s.at = i
				break
			}
		}
	}
	return s.hits
}

// hitLine is the line h is on in d.
func hitLine(d *readmodel.Diff, h searchHit) readmodel.DiffLine {
	return d.Files[h.file].Hunks[h.hunk].Lines[h.src]
}

// hitsOn are the places in hits of the matches on the line of at: from lo to before hi.
func hitsOn(hits []searchHit, at searchHit) (lo, hi int) {
	lo = sort.Search(len(hits), func(i int) bool { return cmpLine(hits[i], at) >= 0 })
	hi = sort.Search(len(hits), func(i int) bool { return cmpLine(hits[i], at) > 0 })
	return lo, hi
}

// lineAt is the line of row i as cmpLine orders it.
func (d *diffView) lineAt(i int) searchHit {
	return searchHit{file: d.file, hunk: d.rows[i].hunk, line: d.rows[i].lineAt}
}

// cmpLine orders the lines of a and b in the diff.
func cmpLine(a, b searchHit) int {
	return cmp.Or(cmp.Compare(a.file, b.file), cmp.Compare(a.hunk, b.hunk), cmp.Compare(a.line, b.line))
}

// searching reports whether the diff on show has a search on, which esc ends.
func (m *Model) searching() bool {
	d, ok := topAs[*diffView](m)
	return ok && d.search.term != ""
}

// startSearch looks for term from the cursor's line on.
func (d *diffView) startSearch(m *Model, term string) {
	d.search = diffSearch{term: term, at: -1}
	d.searchStep(m, 1)
}

// searchStep goes to the next (dir 1) or the previous (-1) match, round the diff's ends.
func (d *diffView) searchStep(m *Model, dir int) {
	hits := d.hits(m)
	if len(hits) == 0 {
		return // (the footer says so)
	}
	d.build(m)
	i := d.nextHit(hits, dir)
	switch {
	case i >= len(hits):
		i = 0
		m.setStatus(tSearchToFirst.In(m.lang))
	case i < 0:
		i = len(hits) - 1
		m.setStatus(tSearchToLast.In(m.lang))
	}
	d.toHit(m, i)
}

// nextHit is the match after (dir 1) or before (-1) the one gone to while the cursor is on
// its line, else from the cursor's own line; past the ends when there is none.
func (d *diffView) nextHit(hits []searchHit, dir int) int {
	if at := d.search.at; at >= 0 && d.cursor < len(d.rows) && d.rows[d.cursor].kind == rowLine &&
		cmpLine(hits[at], d.lineAt(d.cursor)) == 0 {
		return at + dir
	}
	// The line at the cursor, or the nearest that way: none is past the file, and a big file
	// folded is before all its lines going down, after them going up.
	from := searchHit{file: d.file + 1}
	if dir < 0 {
		from = searchHit{file: d.file, line: -1}
	}
	for i := d.cursor; i >= 0 && i < len(d.rows); i += dir {
		if k := d.rows[i].kind; k == rowLine {
			from = d.lineAt(i)
			break
		} else if k == rowLarge {
			from = searchHit{file: d.file}
			if dir < 0 {
				from = searchHit{file: d.file + 1, line: -1}
			}
			break
		}
	}
	if dir > 0 {
		return sort.Search(len(hits), func(i int) bool { return cmpLine(hits[i], from) >= 0 })
	}
	return sort.Search(len(hits), func(i int) bool { return cmpLine(hits[i], from) > 0 }) - 1
}

// toHit puts the cursor on match i, its file shown and opened when it is folded.
func (d *diffView) toHit(m *Model, i int) {
	h := d.search.hits[i]
	d.search.at = i
	d.treeFocus = false
	if d.file != h.file {
		m.gotoFile(h.file)
	}
	d.openLarge(m)
	d.build(m)
	for j, r := range d.rows {
		if r.kind == rowLine && r.hunk == h.hunk && r.lineAt == h.line {
			d.cursor, d.anchor = j, -1
			return
		}
	}
}

// searchRow is row i as it is drawn, with the matches on its line.
func (d *diffView) searchRow(m *Model, i int) row { return d.searchRowOn(m, i, onBoth) }

// searchRowOn is searchRow on the side half: of a pair shown as one, the side before has the
// removed line, with the matches in it.
func (d *diffView) searchRowOn(m *Model, i int, half sideOn) row {
	r := d.drawnRow(m, i)
	if r.kind != rowLine {
		return r
	}
	old := half == onLeft && r.was != nil
	if old {
		r = r.before()
	}
	r = m.wordRowOf(m.codeRowOf(r))
	hits := d.hits(m)
	lo, hi := hitsOn(hits, d.lineAt(i))
	if lo == hi {
		return r
	}
	r.foundAt = d.search.at - lo
	if old {
		r.found = d.search.before[lo]
		return r
	}
	for lo < hi && hits[hi-1].was {
		hi-- // (in the removed line of the pair, which is not on the screen)
	}
	r.found = hits[lo:hi]
	return r
}

// paintFound is lead and the text of a diff's line in w cells, as fit puts them, drawn by
// base with the matches hits marked, the one gone to (at) apart. A match is marked by whole
// characters as the terminal draws them (a letter with its accents), so that no style comes
// between their parts; one gone to past the cut is marked on the cut's mark.
func paintFound(lead, text string, hits []searchHit, at, w int, base func(string) string) string {
	return paintFoundAt(lead, text, hits, at, w, func(seg string, _, _ int) string { return base(seg) })
}

// placeIn is where byte n of text is in lead and text drawn, its tabs spread as expandTabs
// does; it is asked in order, so that the text is gone over once.
func placeIn(lead, text string) func(n int) int {
	pos, col, to := 0, 0, len(lead)
	return func(n int) int {
		for pos < n {
			r, size := utf8.DecodeRuneInString(text[pos:])
			pos += size
			if r == '\t' {
				size = 4 - col%4
				col += size - 1
			}
			col++
			to += size
		}
		return to
	}
}

// paintFoundAt is paintFound whose base is told where in the line its piece starts, and how
// much of the line drawn is lead's and text's own (after it are the … of a line cut, and the
// room left).
func paintFoundAt(lead, text string, hits []searchHit, at, w int, base func(seg string, at, kept int) string) string {
	full := oneLine(lead + expandTabs(text))
	s := fit(full, w)
	kept := commonPrefix(s, full)
	place := placeIn(lead, text)
	type span struct{ from, to, mark int }
	var spans []span
	for i, h := range hits {
		from := place(h.from)
		if from >= kept {
			break
		}
		mark := 1
		if i == at {
			mark = 2
		}
		spans = append(spans, span{from, place(h.to), mark})
	}
	if at >= len(spans) && at < len(hits) {
		spans = append(spans, span{kept, len(strings.TrimRight(s, " ")), 2})
	}
	var out strings.Builder
	start, now := 0, 0
	flush := func(end int) {
		if start == end {
			return
		}
		switch seg := s[start:end]; now {
		case 0:
			out.WriteString(base(seg, start, kept))
		case 1:
			out.WriteString(stFound.Render(seg))
		default:
			out.WriteString(stFoundOn.Render(seg))
		}
		start = end
	}
	var state byte
	for i := 0; i < len(s); {
		_, _, n, next := nextCell(s[i:], state)
		state = next
		for len(spans) > 0 && spans[0].to <= i {
			spans = spans[1:]
		}
		mark := 0
		for _, sp := range spans {
			if sp.from >= i+n {
				break
			}
			mark = max(mark, sp.mark)
		}
		if mark != now {
			flush(i)
			now = mark
		}
		i += n
	}
	flush(len(s))
	return out.String()
}

// searchLine is the footer's words of the search on, in w cells ("": none): the word is cut
// before the count.
func (m *Model) searchLine(w int) string {
	if len(m.stack) == 0 || !m.helpReachable() || !m.searching() {
		return ""
	}
	d := m.dview
	hits := d.hits(m)
	count := itoa(len(hits))
	if d.search.more {
		count += "+"
	}
	line := func(word string) string {
		switch {
		case m.shown() == nil:
			return "/" + word
		case len(hits) == 0:
			return tSearchNone.F(m.lang, word)
		case d.search.at < 0:
			return tSearchAll.F(m.lang, word, count)
		case hits[d.search.at].was:
			return tSearchWas.F(m.lang, word, itoa(d.search.at+1), count)
		}
		return tSearchAt.F(m.lang, word, itoa(d.search.at+1), count)
	}
	return line(cut(d.search.term, max(w-cellWidth(line("")), 1)))
}

// typedLine is the footer's line of the word typed after /, its end shown when it is long.
func (m *Model) typedLine(w int) string {
	return "/" + cutFront(oneLine(m.mo.word), max(w-2, 1)) + caretBar()
}

// slashKey types the word after /, and looks for it on enter. What a key types comes
// before its name: every letter is the word's.
func (m *Model) slashKey(k tea.KeyPressMsg) tea.Cmd {
	if k.Text != "" {
		m.slashText(k.Text)
		return nil
	}
	switch k.String() {
	case "enter":
		term := m.mo.word
		m.mo.slash, m.mo.word = false, ""
		if d, ok := topAs[*diffView](m); ok && term != "" {
			before, had := m.here()
			d.startSearch(m, term)
			m.noteJump(before, had)
		}
	case "esc":
		m.mo.slash, m.mo.word = false, ""
	case "backspace":
		m.mo.slash = m.mo.word != "" // (on nothing typed, it ends the typing)
		m.mo.word = dropLast(m.mo.word)
	}
	return nil
}

// slashText adds what was typed or pasted to the word: its first line (a line of the diff
// has no line break).
func (m *Model) slashText(s string) { searchInput.add(&m.mo.word, s) }
