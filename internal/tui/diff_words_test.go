package tui

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// wordMarked are the lines of h with what changed in each put in ⟦⟧.
func wordMarked(h readmodel.DiffHunk, words [][]wordSpan) []string {
	out := make([]string, len(h.Lines))
	for i, l := range h.Lines {
		var b strings.Builder
		b.WriteString(map[string]string{"add": "+", "del": "-"}[l.Kind])
		if l.Kind == "context" {
			b.WriteString(" ")
		}
		at := 0
		if i < len(words) {
			for _, s := range words[i] {
				b.WriteString(string(l.Text[at:s.from]) + "⟦" + string(l.Text[s.from:s.to]) + "⟧")
				at = s.to
			}
		}
		out[i] = b.String() + string(l.Text[at:])
	}
	return out
}

var unmark = strings.NewReplacer("⟦", "", "⟧", "")

// uploadHunk is the hunk of the design comp (words, fold, find, c16), its words marked.
var uploadHunk = []string{
	" package upload",
	" ",
	"-// Send は 1 件ずつ送り、失敗したらすぐ止める。",
	"+// Send はまとめて送り、失敗したものだけを最後に返す。",
	" func (s *Sender) Send(ctx context.Context, items []Item) error {",
	"+\tvar failed []error",
	" \tfor _, it := range items {",
	"-\t\tif err := s.client.Put(ctx, it.Name, it.Body); err != nil {",
	"-\t\t\t⟦return⟧ fmt.Errorf(\"%s を送れません: %w\", it.Name, err)",
	"+\t\tif err := s.client.Put(ctx, it.Name, it.Body⟦, WithTimeout(limits.Timeout⟧)⟦, WithRetry(3))⟧; err != nil {",
	"+\t\t\t⟦failed = append(failed, ⟧fmt.Errorf(\"%s を送れません⟦ (%d 回目)⟧: %w\", it.Name, ⟦s.tries(it), ⟧err)⟦)⟧",
	" \t\t}",
	" \t}",
	"-\treturn nil",
	"+\treturn errors.Join(failed...)",
	" }",
	" ",
	" // limits は 1 回に送る大きさの上限。",
	"-var limits = Limits{Files: ⟦20⟧, Bytes: 8 << 20, Timeout: ⟦30⟧ * time.Second}",
	"+var limits = Limits{Files: ⟦50⟧, Bytes: 8 << 20, Timeout: ⟦10⟧ * time.Second}",
	" ",
	" func (s *Sender) Close() error { return s.client.Close() }",
}

func uploadFile() readmodel.DiffFile {
	lines := make([]string, len(uploadHunk))
	for i, l := range uploadHunk {
		lines[i] = unmark.Replace(l)
	}
	return spaceFile("internal/upload/upload.go", spaceHunkOf(1, 1, lines...))
}

func TestWordsOf(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"":                  "",
		"a_b1 := c.http(x)": "a_b1| |:|=| |c|.|http|(|x|)",
		"\t\tx  y":          "\t\t|x|  |y",
		"タイムアウト時間を設定できるユーザー":       "タイムアウト|時間|を|設定|できる|ユーザー",
		"ﾊﾟｰﾂ部品、次":                 "ﾊﾟｰﾂ|部品|、|次",
		"e\u0301te\u0301 か\u3099き": "e\u0301te\u0301| |か\u3099き",
		"한글привет":                 "한글привет",
		"👨\u200d👩\u200d👧👧🇯🇵🇯🇫":     "👨\u200d👩\u200d👧|👧|🇯🇵|🇯🇫",
		"..":             ".|.",
		"全角１２ABC\u3000x": "全角|１２ABC|\u3000|x",
	} {
		words, ok := wordsOf(context.Background(), text, 200)
		var got []string
		for _, w := range words {
			got = append(got, text[w.from:w.to])
		}
		if s := strings.Join(got, "|"); !ok || s != want {
			t.Errorf("%q: %q, want %q", text, s, want)
		}
	}
}

// What changed in the blocks: the design comp's own, and those that tell how the lines are put
// in pairs.
func TestChangedWords(t *testing.T) {
	t.Parallel()
	for name, want := range map[string][]string{
		"the comp": uploadHunk,
		"the comp's client": {
			"-func New(base string) *Client {",
			"-\treturn &Client{http: ⟦http.DefaultClient⟧, base: base}",
			"+func New(base string⟦, max int⟧) *Client {",
			"+\th := &http.Client{Timeout: 30 * time.Second}",
			"+\treturn &Client{http: ⟦h⟧, base: base⟦, max: max⟧}",
			" ",
			"-\tres, err := c.⟦http.Do⟧(req)",
			"+\tres, err := c.⟦retry⟧(⟦ctx, ⟧req)",
		},
		"a line put in above": {
			"-alpha one ⟦1⟧", "-beta two ⟦2⟧", "-gamma three ⟦3⟧",
			"+something else", "+alpha one ⟦7⟧", "+beta two ⟦8⟧", "+gamma three ⟦9⟧",
		},
		"not alike":               {"-\treturn err", "+\tfor i := 0; ; i++ {"},
		"by half":                 {"-aa ⟦bb⟧", "+aa ⟦cc⟧"},
		"by less than half":       {"-aa bb", "+aa ccc"},
		"spaces are not counted":  {"-a        b c", "+a        d e"},
		"the order is kept":       {"-first line aaaa 1", "-second line bbbbbb ⟦2⟧", "+second line bbbbbb ⟦3⟧", "+first line aaaa 4"},
		"the indent alone":        {"-  return err", "+\t\t\treturn err"},
		"the indent and a word":   {"-  return err", "+\t\t\treturn ⟦nil, ⟧err"},
		"spaces inside":           {"-max⟦  ⟧int", "+max⟦ ⟧int"},
		"added only":              {"+aa bb", "+aa cc", " x", "-aa bb"},
		"blank lines":             {"-", "-  ", "+", "+\t"},
		"Japanese":                {"-タイムアウトを設定⟦する⟧", "+タイムアウト⟦時間⟧を設定⟦できる⟧"},
		"an accent is the letter": {"-return ⟦cafe⟧", "+return ⟦cafe\u0301⟧"},
		"a flag is one":           {"-return 🇯🇵⟦🇯🇵⟧", "+return 🇯🇵⟦🇯🇫⟧"},
	} {
		lines := make([]string, len(want))
		for i, l := range want {
			lines[i] = unmark.Replace(l)
		}
		h := spaceHunkOf(1, 1, lines...)
		words := changedWords(context.Background(), []readmodel.DiffHunk{{}, h}, wordSteps)
		if len(words) != 2 || words[0] != nil {
			t.Fatalf("%s: %d hunks", name, len(words))
		}
		if got := wordMarked(h, words[1]); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s:\n%s\nwant\n%s", name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// What is too big is not compared, and the rest of the file is as it would be.
func TestChangedWordsBounded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	small := spaceHunkOf(1, 1, "-aa 1", "+aa 2")
	block := func(del, add int) readmodel.DiffHunk {
		var lines []string
		for i := range del {
			lines = append(lines, fmt.Sprintf("-same words here %d", i))
		}
		for i := range add {
			lines = append(lines, fmt.Sprintf("+same words here %d", 1000+i))
		}
		return spaceHunkOf(1, 1, lines...)
	}
	line := func(words int, last string) string { return strings.Repeat(".", words-1) + last }
	for name, tc := range map[string]struct {
		h    readmodel.DiffHunk
		want bool
	}{
		"40 lines":        {block(wordLines, wordLines), true},
		"41 removed":      {block(wordLines+1, 1), false},
		"41 added":        {block(1, wordLines+1), false},
		"200 words":       {spaceHunkOf(1, 1, "-"+line(wordsMost, "a"), "+"+line(wordsMost, "b")), true},
		"201 words":       {spaceHunkOf(1, 1, "-"+line(wordsMost+1, "a"), "+"+line(wordsMost, "b")), false},
		"201 words added": {spaceHunkOf(1, 1, "-"+line(wordsMost, "a"), "+"+line(wordsMost+1, "b")), false},
	} {
		got := changedWords(ctx, []readmodel.DiffHunk{tc.h, small}, wordSteps)
		if (got[0] != nil) != tc.want || got[1] == nil {
			t.Errorf("%s: compared %v, the next hunk %v", name, got[0] != nil, got[1] != nil)
		}
	}
	// Two lines of 3 words are 9 steps: with 18 the third hunk is not compared, nor one after.
	hunks := []readmodel.DiffHunk{small, small, small, small}
	for steps, want := range map[int]int{wordSteps: 4, 18: 2, 17: 1, 0: 0} {
		n := 0
		for i, h := range changedWords(ctx, hunks, steps) {
			if h != nil {
				n++
				if i >= want {
					t.Errorf("%d steps: hunk %d is compared", steps, i)
				}
			}
		}
		if n != want {
			t.Errorf("%d steps: %d hunks compared, want %d", steps, n, want)
		}
	}
	// 200 words of 20,000 letters, in every line of the biggest block: a word is read once,
	// not at each of its comparisons (which would be of hundreds of GB).
	var long []string
	for i := range 2 * wordLines {
		sign := "-"
		if i >= wordLines {
			sign = "+"
		}
		long = append(long, sign+strings.Repeat(strings.Repeat("x", 20000)+".", wordsMost/2))
	}
	changedWords(ctx, []readmodel.DiffHunk{spaceHunkOf(1, 1, long...)}, wordSteps)
	// Left: nothing is told.
	left, leave := context.WithCancel(ctx)
	leave()
	if got := changedWords(left, hunks, wordSteps); got != nil {
		t.Errorf("told after it was left: %v", got)
	}
	if _, ok := wordsOf(left, strings.Repeat("x", 1<<17), wordsMost); ok {
		t.Error("a long word is read to its end after it was left")
	}
}

// Whatever the lines are, the words are in order, inside the text, and begin and end where the
// terminal draws a letter; what is left of two lines of a pair is the same but for its spaces.
func TestChangedWordsOfAnything(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(1, 2))
	parts := []string{"a", "b1", "_", " ", "\t", ".", "(", "漢", "かな", "カー", "e\u0301", "\u0301", "👨\u200d👩", "🇯🇵", "\u200d", "한", "<U+202E>", "\u3000", "ｰ"}
	for range 3000 {
		var lines []string
		for i := range 2 + rng.IntN(6) {
			var b strings.Builder
			for range rng.IntN(12) {
				b.WriteString(parts[rng.IntN(len(parts))])
			}
			lines = append(lines, []string{"-", "+"}[i%2]+string(termsafe.VisibleText(b.String())))
		}
		h := spaceHunkOf(1, 1, lines...)
		words := changedWords(context.Background(), []readmodel.DiffHunk{h}, wordSteps)[0]
		for i, spans := range words {
			text := string(h.Lines[i].Text)
			starts := map[int]bool{len(text): true}
			for at := 0; at < len(text); {
				starts[at] = true
				_, _, n, _ := nextCell(text[at:], 0)
				at += n
			}
			last := -1
			for _, s := range spans {
				if s.from <= last || s.to <= s.from || !starts[s.from] || !starts[s.to] {
					t.Fatalf("%q: %v", text, spans)
				}
				last = s.to
			}
		}
	}
}

// A line with words that stand out has the very letters and cells of the one without, and only
// colours and lines under letters put in it, none inside a letter.
func TestWordRowKeepsTheText(t *testing.T) {
	t.Parallel()
	look := newCodeLook(darkPalette)
	for _, text := range []string{"x", "\tif x := \"か\u3099\"; x { // 全角 e\u0301x", "👨\u200d👩\u200d👧x🇯🇵 \"x\u0301", strings.Repeat("全x := 1 ", 40), "\u0301x"} {
		l := termsafe.VisibleText(text)
		words, _ := wordsOf(context.Background(), string(l), 1000)
		var odd []wordSpan
		for i, w := range words {
			if i%2 == 0 {
				odd = append(odd, w)
			}
		}
		var hits []searchHit
		for _, f := range findIn(string(l), "x", true, hitMax) {
			hits = append(hits, searchHit{from: f[0], to: f[1]})
		}
		for _, spans := range [][]wordSpan{odd, {{0, len(l)}}, {{0, 1}, {3, 9999}}, {{-1, 2}}} {
			for _, kind := range []string{"context", "add", "del"} {
				for _, w := range []int{1, 2, 9, 11, 12, 13, 14, 15, 25, 60, 120} {
					for bits := range 32 {
						r := row{kind: rowLine, line: readmodel.DiffLine{Kind: kind, Old: 3, New: 12345, Text: l}, numW: 5, ranged: bits&1 != 0, pointed: bits&2 != 0}
						if kind == "add" {
							r.line.Old = 0
						}
						if bits&4 != 0 {
							r.found, r.foundAt = hits, len(hits)-1
						}
						if bits&8 != 0 {
							r.mark = "↑ #368"
						}
						selected := bits&16 != 0
						was := renderRowIn(r, false, false, selected, w)
						deepWas := look.row(r, false, selected, w)
						r.words = spans
						got, deep := renderRowIn(r, false, false, selected, w), look.row(r, false, selected, w)
						for _, s := range []string{got, deep} {
							if ansi.Strip(s) != ansi.Strip(was) {
								t.Fatalf("%q %s at %d (%05b):\n got %q\nwant %q", text, kind, w, bits, ansi.Strip(s), ansi.Strip(was))
							}
							checkSGROnly(t, s)
						}
						// In a range, where an agent pointed, on a line that did not change: not at all.
						if (selected || r.pointed || kind == "context") && (got != was || deep != deepWas) {
							t.Fatalf("%q %s at %d (%05b): words stand out:\n%q\n%q", text, kind, w, bits, got, deep)
						}
					}
				}
			}
		}
	}
}

// The text is read on the grounds of the words.
func TestWordColoursContrast(t *testing.T) {
	t.Parallel()
	for _, light := range []bool{false, true} {
		p := makeTheme(Colors{Light: light, TrueColor: true}).pal
		for name, r := range map[string]float64{"added": contrast(p.Fg, p.AddWord), "removed": contrast(p.Fg, p.DelWord)} {
			if r < 4.5 {
				t.Errorf("light=%v %s: a contrast of %.2f", light, name, r)
			}
		}
	}
}

// drawnIn is the text of s drawn with the parameter sgr (of several pieces, each in []).
func drawnIn(s, sgr string) string {
	var out strings.Builder
	on, was := false, false
	for len(s) > 0 {
		if s[0] == 0x1b {
			end := strings.IndexByte(s, 'm')
			seq := s[2:end]
			if seq == "" || seq == "0" {
				on = false
			} else {
				on = on || strings.Contains(";"+seq+";", ";"+sgr+";")
			}
			s = s[end+1:]
			continue
		}
		if on != was {
			out.WriteString(map[bool]string{true: "[", false: "]"}[on])
			was = on
		}
		if on {
			out.WriteByte(s[0])
		}
		s = s[1:]
	}
	if was {
		out.WriteString("]")
	}
	return out.String()
}

const (
	addWordSGR = "48;2;44;106;74"
	delWordSGR = "48;2;122;51;71"
	underSGR   = "4"
)

// wordRows draws the lines of the diff on the screen, w cells wide.
func wordRows(m *Model, w int) map[string]string {
	m.dview.build(m)
	out := map[string]string{}
	for i, r := range m.dview.rows {
		if r.kind == rowLine {
			out[fmt.Sprintf("%s%d", r.line.Kind, max(r.line.New, r.line.Old))] = renderRow(m.dview.searchRow(m, i), false, false, w)
		}
	}
	return out
}

// The file on the screen is drawn at once and its words stand out when they are told, in a
// file of any language, by the terminal's colours; nothing moves. What comes for a file left
// is not shown, and a file's words are told once.
func TestWordsOnTheScreen(t *testing.T) {
	defer useColors(Colors{})
	for _, c := range []Colors{{}, {TrueColor: true}, {NoColor: true}, {TrueColor: true, NoColor: true}} {
		useColors(c)
		md, other := uploadFile(), spaceFile("z", spaceHunkOf(1, 1, "-zz 1", "+zz 2"))
		md.Path = "a.unknown"
		m := diffModel([]readmodel.DiffFile{md, other})
		before := m.render()
		first := m.wordCmd()
		if first == nil || m.wordCmd() != nil {
			t.Fatal("not told once")
		}
		asked := m.words.busy
		m.gotoFile(1)
		second := m.wordCmd() // (stops the first)
		late1 := first()
		if words, ok := late1.(wordsMsg).Take(late.At(asked)); !ok || words != nil {
			t.Errorf("the telling of a file left went on to its end: %v", words)
		}
		m.Update(late1)
		if m.words.busy.n == 0 || len(m.words.kept) != 0 {
			t.Error("the words of a file left are kept, or ended the telling of the one on show")
		}
		m.Update(second())
		m.gotoFile(0)
		if s := wordRows(m, 120)["add15"]; drawnIn(s, underSGR)+drawnIn(s, addWordSGR) != "" {
			t.Errorf("another file's words: %q", s)
		}
		m.Update(m.wordCmd()())
		if m.wordCmd() != nil {
			t.Error("told again")
		}
		if after := m.render(); after == before || ansi.Strip(after) != ansi.Strip(before) {
			t.Errorf("%+v: nothing stands out, or the screen moved", c)
		}
		rows := wordRows(m, 120)
		for at, want := range map[string]string{
			"del3": "", "add3": "", "del14": "[20][30]", "add15": "[50][10]", "del7": "[return]", "context1": "",
			"add8": "[failed = append(failed, ][ (%d 回目)][s.tries(it), ][)]",
		} {
			sgr, not := underSGR, addWordSGR
			if c.TrueColor && !c.NoColor {
				if sgr, not = addWordSGR, underSGR; strings.HasPrefix(at, "del") {
					sgr = delWordSGR
				}
			}
			if got := drawnIn(rows[at], sgr); got != want || drawnIn(rows[at], not) != "" {
				t.Errorf("%+v %s: %q stands out, want %q:\n%q", c, at, got, want, rows[at])
			}
		}
		// Cut at the screen's width: what is past it does not show, nor does the cut's mark.
		if got := drawnIn(wordRows(m, 80)["add7"], map[bool]string{true: addWordSGR, false: underSGR}[c.TrueColor && !c.NoColor]); !strings.HasPrefix(got, "[, With") || strings.Contains(got, "…") {
			t.Errorf("%+v: cut: %q", c, got)
		}
	}
}

// A search's matches go over the words; with NO_COLOR they alone have a line under them.
func TestWordsWhileSearching(t *testing.T) {
	defer useColors(Colors{})
	for _, tc := range []struct {
		c    Colors
		sgr  string
		want string
	}{
		{Colors{TrueColor: true}, addWordSGR, "[, With][(limits.]"},
		{Colors{}, underSGR, "[, With][(limits.Timeout]"}, // (the match gone to is reversed, the other underlined as the word)
		{Colors{NoColor: true}, underSGR, "[Timeout]"},
	} {
		useColors(tc.c)
		m := diffModel([]readmodel.DiffFile{uploadFile()})
		m.Update(m.wordCmd()())
		search(m, "Timeout")
		got := drawnIn(wordRows(m, 160)["add7"], tc.sgr)
		if !strings.HasPrefix(got, tc.want) || tc.c.NoColor && got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.c, got, tc.want)
		}
		press(m, "esc")
		if got := drawnIn(wordRows(m, 160)["add7"], tc.sgr); !strings.HasPrefix(got, "[, WithTimeout(limits.Timeout]") {
			t.Errorf("%+v: after the search: %q", tc.c, got)
		}
	}
}

// With the changes of spaces hidden (w), a line changed in spaces only has nothing that stands
// out, and the others have what they had, though they are at other places.
func TestWordsWithSpacesHidden(t *testing.T) {
	defer useColors(Colors{})
	for _, c := range []Colors{{}, {TrueColor: true}} {
		useColors(c)
		m := diffModel([]readmodel.DiffFile{spaceFile("a.go",
			spaceHunkOf(1, 1, " func f() {", "-max  int", "-return aa", "+max int", "+return bb", " }"))})
		m.Update(m.wordCmd()())
		del, add := underSGR, underSGR
		if c.TrueColor {
			del, add = delWordSGR, addWordSGR
		}
		if rows := wordRows(m, 60); drawnIn(rows["add2"], add) != "[ ]" || drawnIn(rows["add3"], add) != "[bb]" {
			t.Errorf("%+v: shown: %q", c, rows)
		}
		spacesHidden(m)
		rows := wordRows(m, 60)
		if s := rows["add2"]; !strings.Contains(ansi.Strip(s), "~") || drawnIn(s, add) != "" {
			t.Errorf("%+v: a line changed in spaces only: %q", c, s)
		}
		if drawnIn(rows["add3"], add) != "[bb]" || drawnIn(rows["del3"], del) != "[aa]" {
			t.Errorf("%+v: the others: %q", c, rows)
		}
	}
}

// In a range and where an agent pointed, the line's ground is the only one on the screen.
func TestWordsGiveWayToTheLines(t *testing.T) {
	defer useColors(Colors{})
	for _, c := range []Colors{{}, {TrueColor: true}} {
		useColors(c)
		draw := func(told bool) string {
			m := diffModel([]readmodel.DiffFile{spaceFile("a.go", spaceHunkOf(1, 1, " x", "-return aa", "+return bb", " y"))})
			m.conv.change, m.conv.msgs = m.changeID, []readmodel.Message{{AuthorKind: "agent", Path: "a.go", Line: 2}}
			if told {
				m.Update(m.wordCmd()())
			}
			for m.dview.rows[m.dview.cursor].line.Kind != "del" {
				press(m, "j")
			}
			press(m, "V")
			return m.render()
		}
		if got, want := draw(true), draw(false); got != want {
			t.Errorf("%+v: words stand out:\n%q\n%q", c, got, want)
		}
	}
}

// The last files told are kept; a big file folded, a binary one and what is behind another
// screen are not told.
func TestWordsKept(t *testing.T) {
	t.Parallel()
	var files []readmodel.DiffFile
	for i := range wordKeep + 2 {
		f := uploadFile()
		f.Path = termsafe.Text(fmt.Sprintf("f%d.go", i))
		files = append(files, f)
	}
	big := uploadFile()
	for i := range largeLines {
		big.Hunks[0].Lines = append(big.Hunks[0].Lines, readmodel.DiffLine{Kind: "add", New: 99 + i, Text: "x"})
	}
	files = append(files, big, readmodel.DiffFile{Path: "b", Binary: true})
	m := diffModel(files)
	// Any message on the diff's screen starts the telling (Model.Update).
	press(m, "j")
	if b := m.words.busy; b.n == 0 || b.key.file != 0 {
		t.Errorf("not asked for by Update: %+v", b)
	}
	m.words = wordState{}
	for i := range wordKeep + 2 {
		m.gotoFile(i)
		m.Update(m.wordCmd()())
	}
	if len(m.words.kept) != wordKeep || m.wordsKept(wordKey{m.spaceKey(), 1}) != nil || m.wordsKept(wordKey{m.spaceKey(), 2}) == nil {
		t.Errorf("%d files kept", len(m.words.kept))
	}
	m.gotoFile(len(files) - 1)
	if m.wordCmd() != nil {
		t.Error("a binary file is told")
	}
	m.gotoFile(len(files) - 2)
	if m.wordCmd() != nil {
		t.Error("a big file is told folded")
	}
	m.dview.openLarge(m)
	cmd := m.wordCmd()
	if cmd == nil {
		t.Fatal("a big file is not told opened")
	}
	// Left for another screen: stopped.
	m.pushView(m.oview)
	if m.wordCmd() != nil || m.words.busy.n != 0 {
		t.Error("told behind another screen")
	}
	n := len(m.words.kept)
	m.Update(cmd())
	if len(m.words.kept) != n {
		t.Error("what was stopped is kept")
	}
	// Another head is another diff.
	m.pop()
	m.Update(m.wordCmd()())
	m.diff.HeadOID = "h2"
	if m.wordCmd() == nil {
		t.Error("another head is not told")
	}
}

// BenchmarkChangedWords compares as much as a file may take.
func BenchmarkChangedWords(b *testing.B) {
	var lines []string
	for i := range 40 {
		sign := "-"
		if i >= 20 {
			sign = "+"
		}
		lines = append(lines, sign+strings.Repeat("a.", 99)+itoa(i))
	}
	h := spaceHunkOf(1, 1, lines...)
	hunks := []readmodel.DiffHunk{h, h, h}
	for b.Loop() {
		changedWords(context.Background(), hunks, wordSteps)
	}
}
