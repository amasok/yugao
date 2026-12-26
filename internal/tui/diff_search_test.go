package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// linesFile is a file of one hunk whose lines are texts, all context, numbered from 1.
func linesFile(path string, texts ...string) readmodel.DiffFile {
	h := readmodel.DiffHunk{OldStart: 1, OldLines: len(texts), NewStart: 1, NewLines: len(texts)}
	for i, s := range texts {
		h.Lines = append(h.Lines, readmodel.DiffLine{Kind: "context", Old: i + 1, New: i + 1, Text: termsafe.VisibleText(s)})
	}
	return readmodel.DiffFile{Path: termsafe.PathText(path), Status: "modified", Hunks: []readmodel.DiffHunk{h}}
}

func searchModel() *Model {
	m := diffModel([]readmodel.DiffFile{
		linesFile("a.go", "one foo", "two", "Foo foo", "four"),
		linesFile("b.go", "none"),
		linesFile("c.go", "x", "the foo"),
	})
	m.width = 120
	return m
}

// search types word after / and presses enter.
func search(m *Model, word string) {
	press(m, "/")
	for _, r := range word {
		press(m, string(r))
	}
	press(m, "enter")
}

// at is the file and the line the cursor is on, and the match gone to.
func at(m *Model) string {
	d := m.dview
	n := 0
	if r := d.rows[d.cursor]; r.kind == rowLine {
		n = max(r.line.New, r.line.Old)
	}
	return fmt.Sprintf("%s:%d #%d", m.diffFile().Path, n, d.search.at+1)
}

func wantAt(t *testing.T, m *Model, want, what string) {
	t.Helper()
	if got := at(m); got != want {
		t.Errorf("%s: at %s, want %s", what, got, want)
	}
}

func TestSearchGoesOverTheFilesAndRound(t *testing.T) {
	t.Parallel()
	m := searchModel()
	search(m, "foo")
	wantAt(t, m, "a.go:1 #1", "enter")
	if s := screenOf(m); !strings.Contains(s, "/foo  1/4 件") || !strings.Contains(s, "n/N 一致") {
		t.Errorf("the footer:\n%s", s)
	}
	for _, step := range []struct{ key, want, says string }{
		{"n", "a.go:3 #2", ""}, {"n", "a.go:3 #3", ""}, {"n", "c.go:2 #4", ""},
		{"n", "a.go:1 #1", "先頭へ"}, {"N", "c.go:2 #4", "最後へ"}, {"N", "a.go:3 #3", ""},
	} {
		press(m, step.key)
		wantAt(t, m, step.want, step.key)
		if (step.says == "") != (m.status == "") || !strings.Contains(screenOf(m), step.says) {
			t.Errorf("%s: says %q, want %q", step.want, m.status, step.says)
		}
	}
	// From where the cursor went by itself.
	press(m, "k", "k", "n")
	wantAt(t, m, "a.go:1 #1", "n on another match's line")
	press(m, "j", "N")
	wantAt(t, m, "a.go:1 #1", "N from the line after")
	press(m, "esc")
	if m.dview.search.term != "" || !onTop[*diffView](m) {
		t.Fatal("esc did not end the search alone")
	}
	press(m, "n")
	if m.diffFile().Path != "b.go" {
		t.Errorf("n after esc: on %s", m.diffFile().Path)
	}
}

func TestSearchCaseAndLiteral(t *testing.T) {
	t.Parallel()
	d := &readmodel.Diff{Files: []readmodel.DiffFile{linesFile("find.go", "Foo foo FOO", "a.*b (x", "aab", "日本語の検索", "İx Kx kx", "\tq\tq")}}
	for word, want := range map[string]int{"foo": 3, "Foo": 1, ".*": 1, "(": 1, "本語": 1, "kx": 2, "find": 0, "\tq": 2, "aa": 1, "": 0} {
		if hits, _ := findHits(d, word); len(hits) != want {
			t.Errorf("%q: %d matches, want %d", word, len(hits), want)
		}
	}
	// The bytes are the line's own though small letters take others.
	if got, s := findIn("İİKx", "x", true, 9), "İİKx"; len(got) != 1 || s[got[0][0]:got[0][1]] != "x" {
		t.Errorf("past İ and K: %v", got)
	}
}

func TestSearchHitsHaveAMost(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{linesFile("a", strings.Repeat("a", hitMax+5), "a")})
	search(m, "a")
	if n := len(m.dview.search.hits); n != hitMax {
		t.Fatalf("%d matches kept", n)
	}
	if s := screenOf(m); !strings.Contains(s, fmt.Sprintf("1/%d+ 件", hitMax)) {
		t.Errorf("the footer:\n%s", s)
	}
}

func TestSearchNoMatchStays(t *testing.T) {
	t.Parallel()
	m := searchModel()
	press(m, "j", "j")
	places := len(m.nav.places)
	was := m.dview.cursor
	search(m, "zzz")
	press(m, "n", "N")
	if m.dview.cursor != was || m.dview.file != 0 || len(m.nav.places) != max(places, 1) {
		t.Errorf("moved: row %d, places %d", m.dview.cursor, len(m.nav.places))
	}
	if s := screenOf(m); !strings.Contains(s, "/zzz  一致なし") {
		t.Errorf("the footer:\n%s", s)
	}
}

// Every key is a letter of the word, those of the screens and of the tabs too.
func TestSearchTyping(t *testing.T) {
	t.Parallel()
	m := searchModel()
	press(m, "/")
	for _, r := range "q?H1:/gnj" {
		press(m, string(r))
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m.Update(tea.KeyPressMsg{Code: 'あ', Text: "検索"})
	m.Update(tea.PasteMsg{Content: "\npa\x1b[31mste\nsecond\n"})
	if want := "q?H1:/gnj 検索pa[31mste"; m.mo.word != want {
		t.Errorf("the word %q, want %q", m.mo.word, want)
	}
	if s := screenOf(m); !strings.Contains(s, "/q?H1:/gnj 検索") || strings.Contains(s, "? すべて") || !strings.Contains(s, "enter 探す") {
		t.Errorf("typing:\n%s", s)
	}
	press(m, "backspace", "esc")
	if m.mo.slash || m.dview.search.term != "" || !onTop[*diffView](m) {
		t.Error("esc did not only stop the typing")
	}
	// esc leaves the search that was on; backspace on nothing stops too.
	search(m, "foo")
	press(m, "/", "x", "esc")
	if m.dview.search.term != "foo" {
		t.Errorf("the search on is %q", m.dview.search.term)
	}
	press(m, "/", "backspace")
	if m.mo.slash {
		t.Error("backspace on nothing goes on typing")
	}
	m.Update(tea.PasteMsg{Content: "x"})
	if m.mo.word != "" {
		t.Error("a paste with no typing is kept")
	}
	press(m, "/")
	m.Update(tea.PasteMsg{Content: strings.Repeat("字", searchMax*2)})
	if n := len([]rune(m.mo.word)); n != searchMax {
		t.Errorf("a word of %d characters", n)
	}
	for _, l := range strings.Split(screenOf(m), "\n") {
		if cellWidth(l) > m.width {
			t.Errorf("a line of %d cells", cellWidth(l))
		}
	}
}

// A terminal pastes a line break as \r: the first line is the word.
func TestSearchPasteFirstLine(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"foo\rbar\r", "foo\r\nbar", "\r\nfoo\r\n", "foo\nbar"} {
		m := searchModel()
		press(m, "/")
		m.Update(tea.PasteMsg{Content: s})
		if m.mo.word != "foo" {
			t.Errorf("%q: the word %q", s, m.mo.word)
		}
	}
}

// That the matches went round is said however long the word is.
func TestSearchLongWordLeavesTheStatus(t *testing.T) {
	t.Parallel()
	word := strings.Repeat("a", 200)
	m := diffModel([]readmodel.DiffFile{linesFile("a.go", word)})
	search(m, word)
	press(m, "n")
	if s := screenOf(m); !strings.Contains(s, "1/1 件") || !strings.Contains(s, "先頭へ") {
		t.Errorf("the footer:\n%s", s)
	}
}

// On the diff opened from what to send, H and esc go back to it after any jump.
func TestSearchAndJumpsFromSending(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]string{{"G", "esc"}, {"G", "g", "g", "H"}, {"G", "{", "esc"}, {":", "1", "enter", "esc"},
		{"/", "e", "enter", "n", "esc", "esc"}} {
		m, _, _ := toSendOpened(t, 120, 40, i18n.Ja, nil)
		v := sendTop(t, m)
		v.goTo(m, "thread:th_b", "")
		typ(m, "enter", "enter")
		if m.dview.fromSend == nil {
			t.Fatalf("not on the diff: %T", m.top())
		}
		was := m.dview.cursor
		typ(m, keys[0])
		if keys[0] == "G" && m.dview.cursor == was {
			t.Fatal("G did not move")
		}
		typ(m, keys[1:]...)
		if toSendOf(m) != v {
			t.Errorf("%q: on %T", keys, m.top())
		}
	}
}

// esc ends the range, then the search, then does as before.
func TestSearchEscOrder(t *testing.T) {
	t.Parallel()
	m := searchModel()
	search(m, "foo")
	press(m, "V", "esc")
	if m.dview.anchor >= 0 || m.dview.search.term == "" {
		t.Fatal("the first esc is not the range's")
	}
	press(m, "esc")
	if m.dview.search.term != "" || !onTop[*diffView](m) {
		t.Fatal("the second esc is not the search's")
	}
	press(m, "esc")
	if onTop[*diffView](m) {
		t.Error("the third esc did not leave")
	}
	// On the fix commits' diff.
	m = searchModel()
	m.dview.rng.mode, m.dview.rng.diff = app.RangeThread, m.diff
	search(m, "foo")
	press(m, "esc")
	if m.dview.rng.mode != app.RangeThread || m.dview.search.term != "" {
		t.Fatal("esc left the range before the search")
	}
	press(m, "esc")
	if m.dview.rng.mode == app.RangeThread {
		t.Error("esc stays on the range")
	}
}

// Gone into from the dashboard's row, esc and q of the word typed, and esc of the search,
// are the diff's: none goes back to the dashboard. A place given waits while typing.
func TestSearchKeysNotTheDashboards(t *testing.T) {
	t.Parallel()
	c := backModel(t)
	goIn(t, c, "", enterReq{change: "c1"})
	in := searchModel()
	in.opt.BackFromOverview = true
	in.stack = []view{&listView{}, in.newTabs(tabDiff)}
	c.inner = in
	if !in.atOverview() {
		t.Fatal("not a place esc goes back from")
	}
	pressK(c, "/", "q")
	if c.inner != in || in.mo.word != "q" || !c.typing() {
		t.Fatalf("q typed: word %q", in.mo.word)
	}
	pressK(c, "esc")
	if c.inner != in || in.mo.slash {
		t.Fatal("esc of the typing went back")
	}
	pressK(c, ":", "esc")
	if c.inner != in || in.mo.colon {
		t.Fatal("esc of : went back")
	}
	pressK(c, "/", "f", "enter", "esc")
	if c.inner != in || in.dview.search.term != "" {
		t.Fatal("esc of the search went back")
	}
	pressK(c, "esc")
	if c.inner == in {
		t.Error("esc with no search stays")
	}
}

// The range on show is searched, and what a folded big file has is counted and opened.
func TestSearchBigFileAndRange(t *testing.T) {
	t.Parallel()
	big := make([]string, largeLines+1)
	for i := range big {
		big[i] = "line"
	}
	big[4000] = "needle"
	m := diffModel([]readmodel.DiffFile{linesFile("a.go", "x"), linesFile("big.go", big...)})
	search(m, "needle")
	wantAt(t, m, "big.go:4001 #1", "in the folded file")
	if s := screenOf(m); !strings.Contains(s, "needle") || !strings.Contains(s, "1/1 件") {
		t.Errorf("the line does not show:\n%s", s)
	}
	// From the folded file's row, both ways.
	for key, want := range map[string]string{"n": "big.go:4001 #1", "N": "big.go:4001 #1"} {
		m.dview.open = nil
		m.dview.build(m)
		onRow(t, m, func(r row) bool { return r.kind == rowLarge })
		press(m, key)
		wantAt(t, m, want, key+" on the folded row")
		if m.status != "" {
			t.Errorf("%s went round: %q", key, m.status)
		}
	}
	m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, &readmodel.Diff{Files: []readmodel.DiffFile{linesFile("a.go", "x", "needle needle")}}
	m.dview.clamp(m)
	if s := screenOf(m); !strings.Contains(s, "/needle  2 件") {
		t.Errorf("another range:\n%s", s)
	}
	m.dview.rng.diff = nil // being read
	screenOf(m)
	press(m, "n", "N")
}

// A diff read again is counted again: the match gone to stays while its line does, and
// nothing points past what is there.
func TestSearchDiffReadAgain(t *testing.T) {
	t.Parallel()
	m := searchModel()
	search(m, "foo")
	press(m, "n") // a.go:3 #2
	read := func(files ...readmodel.DiffFile) {
		m.diff = &readmodel.Diff{Files: files}
		m.ovGen++
		m.dview.clamp(m)
		screenOf(m)
	}
	read(linesFile("a.go", "foo foo", "two", "Foo foo"))
	if d := m.dview; d.search.at != 2 || len(d.search.hits) != 4 {
		t.Errorf("at %d of %d, want 2 of 4", d.search.at, len(d.search.hits))
	}
	read(linesFile("a.go", "foo"))
	if d := m.dview; d.search.at != -1 || len(d.search.hits) != 1 {
		t.Errorf("at %d of %d, want none of 1", d.search.at, len(d.search.hits))
	}
	press(m, "n")
	wantAt(t, m, "a.go:1 #1", "n")
	read()
	press(m, "n", "N")
	read(linesFile("a.go", "no"))
	press(m, "n", "N")
	if s := screenOf(m); !strings.Contains(s, "一致なし") {
		t.Errorf("no match left:\n%s", s)
	}
}

// The diff is looked through once, not at every key and drawing.
func TestSearchLooksOnce(t *testing.T) {
	t.Parallel()
	m := searchModel()
	search(m, "foo")
	first := &m.dview.search.hits[0]
	press(m, "n", "j", "n", "N")
	m.ovGen++ // (the threads read again)
	screenOf(m)
	if &m.dview.search.hits[0] != first {
		t.Error("looked for again")
	}
}

// A match is marked by whole characters, the text and its width as they are with no search,
// and nothing but styles is written.
func TestSearchMarksKeepTheText(t *testing.T) {
	t.Parallel()
	texts := []string{
		"plain x and x", "\tx\t\tx", "全角x全角", "か\u3099x e\u0301x", "x\u0301\u0302 x", "a\x1b[31mx\x1b]52;c;eA==\x07x", "\u202ex\u2066x",
		"👨\u200d👩\u200d👧x🇯🇵x", strings.Repeat("全x", 90), strings.Repeat("a", 300) + "x", "x\rx", "…x…", "x",
	}
	for _, word := range []string{"x", "か", "\u3099", "全", "\u0301", "全x全", "🇯", "👩", "\t", "…", "["} {
		for _, text := range texts {
			l := readmodel.DiffLine{Kind: "add", New: 3, Text: termsafe.VisibleText(text)}
			var hits []searchHit
			for _, f := range findIn(string(l.Text), word, true, hitMax) {
				hits = append(hits, searchHit{from: f[0], to: f[1]})
			}
			if len(hits) == 0 {
				continue
			}
			for _, w := range []int{1, 8, 12, 13, 14, 15, 40, 41, 100} {
				for _, ranged := range []bool{false, true} {
					plain := row{kind: rowLine, line: l, numW: 4, ranged: ranged}
					marked := plain
					marked.found, marked.foundAt = hits, len(hits)-1
					want, got := renderRowIn(plain, false, false, false, w), renderRowIn(marked, false, false, false, w)
					if ansi.Strip(got) != ansi.Strip(want) {
						t.Fatalf("%q in %q at %d:\n got %q\nwant %q", word, text, w, ansi.Strip(got), ansi.Strip(want))
					}
					checkSGROnly(t, got)
				}
			}
		}
	}
}

// checkSGROnly fails when s has an escape other than a style's, or a style between the parts
// of one character.
func checkSGROnly(t *testing.T, s string) {
	t.Helper()
	plain := ansi.Strip(s)
	starts := map[int]bool{len(plain): true}
	for i := 0; i < len(plain); {
		starts[i] = true
		_, _, n, _ := nextCell(plain[i:], 0)
		i += n
	}
	at := 0
	for len(s) > 0 {
		if s[0] != 0x1b {
			if s[0] < 0x20 || s[0] == 0x7f {
				t.Fatalf("a control character %q", s[0])
			}
			s, at = s[1:], at+1
			continue
		}
		end := strings.IndexByte(s, 'm')
		if end < 0 || !strings.HasPrefix(s, "\x1b[") || strings.Trim(s[2:end], "0123456789;:") != "" {
			t.Fatalf("an escape that is no style: %q", s)
		}
		if !starts[at] {
			t.Fatalf("a style inside a character at %d of %q", at, plain)
		}
		s = s[end+1:]
	}
}

// The match gone to is told apart without colours: its letters are reversed, the others
// under a line; past the cut, the cut's mark is.
func TestSearchMarkOfTheOneGoneTo(t *testing.T) {
	t.Parallel()
	base := func(s string) string { return s }
	hits := []searchHit{{from: 0, to: 1}, {from: 2, to: 3}}
	got := paintFound("+ ", "x x end", hits, 1, 20, base)
	if want := "+ " + stFound.Render("x") + " " + stFoundOn.Render("x") + " end" + strings.Repeat(" ", 11); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if !stFoundOn.GetReverse() || !stFound.GetUnderline() || stFound.GetReverse() {
		t.Error("the marks are told by colour alone")
	}
	got = paintFound("+ ", "abcdefghijx", []searchHit{{from: 10, to: 11}}, 0, 6, base)
	if want := "+ abc" + stFoundOn.Render(gl().Ellipsis); got != want {
		t.Errorf("past the cut: got %q\nwant %q", got, want)
	}
}

// The jumps in one file are places of the history; j, k and the pages are not, nor a jump
// that moved nothing.
func TestNavJumpsInAFile(t *testing.T) {
	t.Parallel()
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	mk := func() *Model {
		m := diffModel([]readmodel.DiffFile{linesFile("a.go", lines...)}, fakeLineThread("th_1", "a.go", "RIGHT", 100, 100, fakeComment("cm_1", me, "見て")))
		m.height = 20
		m.stack = []view{&listView{}, m.newTabs(tabDiff)}
		press(m, "j", "j", "j", "j", "j")
		return m
	}
	for name, keys := range map[string][]string{
		"G": {"G"}, "}": {"}"}, "gg": {"g", "g"}, "colon": {":", "4", "2", "enter"}, "search": {"/", "7", "7", "enter"},
	} {
		m := mk()
		screenOf(m)
		n, was := len(m.nav.places), m.dview.cursor
		press(m, keys...)
		screenOf(m)
		to, off := m.dview.cursor, m.dview.off
		if len(m.nav.places) != n+1 || to == was {
			t.Errorf("%s: places %d → %d, row %d → %d", name, n, len(m.nav.places), was, to)
			continue
		}
		press(m, "H")
		screenOf(m)
		if m.dview.cursor != was || m.dview.off != 0 {
			t.Errorf("%s, H: row %d off %d, want %d 0", name, m.dview.cursor, m.dview.off, was)
		}
		press(m, "L")
		screenOf(m)
		if m.dview.cursor != to || m.dview.off != off {
			t.Errorf("%s, L: row %d off %d, want %d %d", name, m.dview.cursor, m.dview.off, to, off)
		}
		press(m, "H", "G")
		if m.nav.pos != len(m.nav.places)-1 {
			t.Errorf("%s: a jump after H left the places ahead", name)
		}
	}
	m := mk()
	n := len(m.nav.places)
	press(m, "j", "k", "ctrl+d", "ctrl+f", "ctrl+b", "ctrl+u")
	if len(m.nav.places) != n {
		t.Errorf("j/k and the pages: places %d → %d", n, len(m.nav.places))
	}
	press(m, "G", "G", "G")
	if len(m.nav.places) != n+1 {
		t.Errorf("G G G: places %d → %d", n, len(m.nav.places))
	}
	for range navMax {
		press(m, "g", "g", "G")
	}
	if len(m.nav.places) != navMax {
		t.Errorf("%d places", len(m.nav.places))
	}
}

// A place's row is found by what it is: a thread folded above it moves it, and the scroll
// with it.
func TestNavRowFoundAgain(t *testing.T) {
	t.Parallel()
	lines := make([]string, 60)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	m := diffModel([]readmodel.DiffFile{linesFile("a.go", lines...)}, fakeLineThread("th_1", "a.go", "RIGHT", 2, 2, fakeComment("cm_1", me, "見て")))
	m.height = 20
	m.stack = []view{&listView{}, m.newTabs(tabDiff)}
	press(m, ":", "4", "0", "enter")
	screenOf(m)
	row, off := m.dview.cursor, m.dview.off
	press(m, ":", "2", "enter", "z", "H") // (z folds the thread under line 2)
	d := m.dview
	if r := d.rows[d.cursor]; r.kind != rowLine || r.line.New != 40 || d.cursor >= row || d.off-d.cursor != off-row {
		t.Errorf("row %d (line %d) off %d; it was row %d off %d", d.cursor, r.line.New, d.off, row, off)
	}
}

// gh's list tells the places of one file apart by their lines.
func TestHistoryNamesTheLines(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.width = 120
	onLine(t, m, "4") // a removed line
	press(m, ":", "5", "enter", ":", "2", "0", "enter", "g", "h")
	s := screenOf(m)
	for _, want := range []string{"差分 a.go:4 (LEFT)", "差分 a.go:5", "差分 a.go:20"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	m.top().(*historyView).cur = 0
	press(m, "enter")
	if r := m.dview.rows[m.dview.cursor]; r.line.Old != 4 {
		t.Errorf("enter: on %+v", r)
	}
	if len(m.nav.places) != 3 || m.nav.pos != 0 {
		t.Errorf("places %d pos %d", len(m.nav.places), m.nav.pos)
	}
}

// The keys' line of the search in both languages, on a line, a thread and typing.
func TestSearchHints(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		m := hintDiff(l, 120, 40, []readmodel.DiffFile{sampleFile()}, nil, hintThread("th_1", 0))
		press(m, "/")
		if got := hintKeys(m.dview.keys(m)); !slices.Equal(got[1:], []string{"enter", "esc"}) {
			t.Errorf("typing: %q", got)
		}
		press(m, "t", "h", "enter")
		if got := hintKeys(m.dview.keys(m)); !slices.Equal(got, []string{"n/N", "esc", "c", "V", "}/{", "R"}) {
			t.Errorf("on a line: %q", got)
		}
		press(m, "}")
		if got := hintKeys(m.dview.keys(m)); !slices.Equal(got[:3], []string{"n/N", "esc", "r"}) {
			t.Errorf("on a thread: %q", got)
		}
	}
}
