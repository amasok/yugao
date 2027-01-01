package tui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/codelex"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// sideOf is s as the lines of a side.
func sideOf(s string) readmodel.SideText {
	out := readmodel.SideText{Read: true}
	for _, l := range strings.Split(s, "\n") {
		out.Lines = append(out.Lines, termsafe.VisibleText(l))
	}
	return out
}

// The hunk of commentFile starts in the middle of a comment, on both sides a different one.
const (
	commentBase = "package x\n/* a\nb\nc */\nvar a = 1\nconst Max = 0 // old\n"
	commentHead = "package x\n/* a\nb\nc\nreturn 1 */\nconst Max = 3\n"
)

func commentFile() readmodel.DiffFile {
	return readmodel.DiffFile{Path: "a.go", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 3, OldLines: 4, NewStart: 3, NewLines: 4,
		Lines: []readmodel.DiffLine{
			{Kind: "context", Old: 3, New: 3, Text: "b"},
			{Kind: "del", Old: 4, Text: "c */"},
			{Kind: "del", Old: 5, Text: "var a = 1"},
			{Kind: "del", Old: 6, Text: "const Max = 0 // old"},
			{Kind: "add", New: 4, Text: "c"},
			{Kind: "add", New: 5, Text: "return 1 */"},
			{Kind: "add", New: 6, Text: "const Max = 3"},
		}}}}
}

// codeWordsOf is each line's words with their kinds.
func codeWordsOf(f readmodel.DiffFile, spans codeSpans) []string {
	letters := map[codelex.Kind]string{codelex.Keyword: "k", codelex.String: "s", codelex.Number: "n", codelex.Comment: "c", codelex.Name: "f"}
	var out []string
	for i, h := range f.Hunks {
		for j, l := range h.Lines {
			var words []string
			for _, s := range spans[i][j] {
				words = append(words, letters[s.Kind]+":"+string(l.Text[s.From:s.To]))
			}
			out = append(out, strings.Join(words, "|"))
		}
	}
	return out
}

func TestCodeSpansOfTheTwoSides(t *testing.T) {
	t.Parallel()
	x, f, ctx := newCodeLexer(), commentFile(), context.Background()
	whole := []string{"c:b", "c:c */", "k:var|n:1", "k:const|n:0|c:// old", "c:c", "c:return 1 */", "k:const|n:3"}
	hunks := []string{"", "", "k:var|n:1", "k:const|n:0|c:// old", "", "k:return|n:1", "k:const|n:3"}
	long := sideOf(strings.Repeat("x", codelex.MaxLine+1) + "\n" + commentHead)
	for name, tc := range map[string]struct {
		text readmodel.FileText
		want []string
	}{
		"the whole file":  {readmodel.FileText{Base: sideOf(commentBase), Head: sideOf(commentHead)}, whole},
		"neither side":    {readmodel.FileText{}, hunks},
		"the head alone":  {readmodel.FileText{Head: sideOf(commentHead)}, append(append(append([]string{}, whole[0]), hunks[1:4]...), whole[4:]...)},
		"a line too long": {readmodel.FileText{Head: long}, hunks},
		// The file is not the diff's (it moved on): no line of another gives its colours.
		"other lines": {readmodel.FileText{Base: sideOf("1\n2\n3\n4\n5\n6"), Head: sideOf("package x")}, make([]string, 7)},
	} {
		if got := codeWordsOf(f, x.spansOf(ctx, &f, tc.text)); strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
	}
	// A line of more than MaxLine bytes takes the colours of its hunk only.
	two := commentFile()
	two.Hunks = append(two.Hunks, readmodel.DiffHunk{Lines: []readmodel.DiffLine{
		{Kind: "add", New: 50, Text: "return 1"}, {Kind: "add", New: 51, Text: termsafe.Text(strings.Repeat("x", codelex.MaxLine+1))}}})
	if got := codeWordsOf(two, x.spansOf(ctx, &two, readmodel.FileText{})); strings.Join(got, "\n") != strings.Join(append(hunks, "", ""), "\n") {
		t.Errorf("a hunk with a line too long: %q", got)
	}
	// Renamed from a file with no language: the lines removed have none.
	ren := commentFile()
	ren.OldPath, ren.Status = "a.txt", "renamed"
	if got := codeWordsOf(ren, x.spansOf(ctx, &ren, readmodel.FileText{})); got[2] != "" || got[6] != "k:const|n:3" {
		t.Errorf("renamed: %q", got)
	}
}

// contrast is the contrast of two colours (WCAG).
func contrast(x, y color.Color) float64 {
	lum := func(c color.Color) float64 {
		r, g, b, _ := c.RGBA()
		f := func(v uint32) float64 {
			x := float64(v) / 0xffff
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*f(r) + 0.7152*f(g) + 0.0722*f(b)
	}
	a, b := lum(x), lum(y)
	return (max(a, b) + 0.05) / (min(a, b) + 0.05)
}

// Every colour of letters is read on every ground a line may have.
func TestCodeColoursContrast(t *testing.T) {
	t.Parallel()
	for _, light := range []bool{false, true} {
		p := makeTheme(Colors{Light: light, TrueColor: true}).pal
		grounds := map[string]color.Color{"panel": p.Panel, "add": p.AddBg, "del": p.DelBg, "select": p.Select, "line": p.Line}
		for name, ground := range grounds {
			inks := map[string]color.Color{"fg": p.Fg, "keyword": p.Keyword, "string": p.String, "number": p.Number, "comment": p.Comment, "name": p.Name}
			if name != "del" {
				inks["add"] = p.Add
			}
			if name != "add" {
				inks["del"] = p.Del
			}
			if name == "panel" {
				inks["muted"] = p.Muted
			}
			for ink, c := range inks {
				if r := contrast(c, ground); r < 4.5 {
					t.Errorf("light=%v %s on %s: a contrast of %.2f", light, ink, name, r)
				}
			}
		}
	}
}

// A line in the colours of its code has the very letters and cells of the one without,
// whatever is in it, over the matches of a search, a range and a layer's mark; and nothing
// but colours in its escape sequences, none inside a letter.
func TestCodeRowKeepsTheText(t *testing.T) {
	t.Parallel()
	look, ctx := newCodeLook(darkPalette), context.Background()
	lines := []string{
		"", "x", "\tif x := \"か\u3099\"; x { // 全角 e\u0301x", "a\x1b[31mx\x1b]52;c;eA==\x07x /* \u202ex\u2066x", "/* x */ x := 'x' + `x`\r",
		"👨\u200d👩\u200d👧x🇯🇵 \"x\u0301", strings.Repeat("全x := 1 ", 40), "return\t\t1\t// x",
	}
	for _, text := range lines {
		l := termsafe.VisibleText(text)
		spans, err := codelex.Lines(ctx, "a.go", string(l))
		if err != nil {
			t.Fatal(err)
		}
		// (Every byte a span of its own, too: more than any lexer gives.)
		var each []codelex.Span
		for i := range len(l) {
			each = append(each, codelex.Span{From: i, To: i + 1, Kind: codelex.Kind(i%5 + 1)})
		}
		var hits []searchHit
		for _, f := range findIn(string(l), "x", true, hitMax) {
			hits = append(hits, searchHit{from: f[0], to: f[1]})
		}
		for _, sp := range [][]codelex.Span{nil, spans[0], each, {{From: 3, To: 9999, Kind: codelex.Name}}} {
			for _, kind := range []string{"context", "add", "del"} {
				for _, w := range []int{1, 2, 9, 11, 12, 13, 14, 15, 25, 60, 120} {
					for bits := range 32 {
						r := row{kind: rowLine, line: readmodel.DiffLine{Kind: kind, Old: 3, New: 12345, Text: l}, numW: 5, ranged: bits&1 != 0, pointed: bits&2 != 0}
						if bits&4 != 0 {
							r.found, r.foundAt = hits, len(hits)-1
						}
						if bits&8 != 0 {
							r.mark = "↑ #368"
						}
						selected := bits&16 != 0
						want := ansi.Strip(renderRowIn(r, bits&1 != 0, false, selected, w))
						r.spans = sp
						got := look.row(r, bits&1 != 0, selected, w)
						if ansi.Strip(got) != want {
							t.Fatalf("%q %s at %d (%05b):\n got %q\nwant %q", text, kind, w, bits, ansi.Strip(got), want)
						}
						checkSGROnly(t, got)
					}
				}
			}
		}
	}
}

// The grounds go by design.md 4 章, over the whole of the line, and the letters keep their
// colours on them.
func TestCodeRowGrounds(t *testing.T) {
	t.Parallel()
	const (
		keyword, number, comment = "38;2;196;167;255", "38;2;240;168;200", "38;2;162;157;181"
		add, muted               = "38;2;123;216;165", "38;2;141;136;160"
		addBg, delBg, sel, line  = "48;2;26;51;40", "48;2;64;34;44", "48;2;43;39;65", "48;2;58;42;74"
	)
	look := newCodeLook(darkPalette)
	base := row{kind: rowLine, numW: 4, line: readmodel.DiffLine{Kind: "add", New: 7, Text: "const Max = 3"},
		spans: []codelex.Span{{From: 0, To: 5, Kind: codelex.Keyword}, {From: 12, To: 13, Kind: codelex.Number}}}
	for name, tc := range map[string]struct {
		edit     func(*row)
		selected bool
		ground   string
		nums     string
	}{
		"added":            {func(*row) {}, false, addBg, add},
		"removed":          {func(r *row) { r.line.Kind = "del" }, false, delBg, "38;2;255;140;152"},
		"context":          {func(r *row) { r.line.Kind = "context" }, false, "", muted},
		"pointed at":       {func(r *row) { r.pointed = true }, false, line, add},
		"in the range":     {func(r *row) { r.pointed = true }, true, sel, add},
		"context, pointed": {func(r *row) { r.line.Kind, r.pointed = "context", true }, false, line, comment},
	} {
		r := base
		tc.edit(&r)
		got := look.row(r, false, tc.selected, 60)
		// Each piece of the line, by the colours it is drawn in.
		on := map[string]string{}
		for _, piece := range strings.Split(got, "\x1b[")[1:] {
			if sgr, text, ok := strings.Cut(piece, "m"); ok && sgr != "" {
				on[strings.TrimSpace(text)] = sgr
				if tc.ground != "" && !strings.Contains(sgr, tc.ground) {
					t.Errorf("%s: %q is off the ground: %s", name, text, sgr)
				}
			}
		}
		for text, ink := range map[string]string{"const": keyword, "3": number, "7": tc.nums} {
			if !strings.Contains(on[text], ink) {
				t.Errorf("%s: %q is drawn in %q, want %s", name, text, on[text], ink)
			}
		}
		// The cursor's column is on the ground too.
		for _, cursor := range []bool{false, true} {
			mark, _, _ := strings.Cut(look.row(r, cursor, tc.selected, 60), "\x1b[m")
			if tc.ground != "" && !strings.Contains(mark, tc.ground) {
				t.Errorf("%s: the mark's column has no ground (cursor %v): %q", name, cursor, mark)
			}
		}
	}
}

// slowLexer is a codeLexer whose code never ends (until let) and whose time the test ends.
func slowLexer(t *testing.T) (x *codeLexer, started chan string, timeout chan time.Time, let chan struct{}) {
	started, timeout, let = make(chan string, 9), make(chan time.Time), make(chan struct{})
	x = newCodeLexer()
	x.timer = func() (<-chan time.Time, func()) { return timeout, func() {} }
	x.lines = func(_ context.Context, _, text string) ([][]codelex.Span, error) {
		started <- text
		<-let // whatever its context says
		return nil, errors.New("stopped")
	}
	t.Cleanup(func() {
		select {
		case <-let:
		default:
			close(let)
		}
	})
	return x, started, timeout, let
}

// Code that does not stop is not waited for past its time, nor read again; the next file is
// read, until two of them run.
func TestCodeLexerOutOfTime(t *testing.T) {
	t.Parallel()
	x, started, timeout, let := slowLexer(t)
	ctx, f := context.Background(), commentFile()
	type result struct {
		spans codeSpans
		end   codeEnd
	}
	run := func(ctx context.Context, key string) chan result {
		out := make(chan result, 1)
		go func() {
			s, end := x.run(ctx, key, func(ctx context.Context) codeSpans { return x.spansOf(ctx, &f, readmodel.FileText{}) })
			out <- result{s, end}
		}()
		return out
	}
	a := run(ctx, "a")
	await.Recv(t, "a's reading", started)
	// b waits for its turn, and is given up when it is no longer wanted.
	left, leave := context.WithCancel(ctx)
	b := run(left, "b")
	leave()
	if r := await.Recv(t, "b given up", b); r.end != codeDropped || r.spans != nil {
		t.Errorf("b ended %v", r.end)
	}
	timeout <- time.Time{}
	if r := await.Recv(t, "a's end", a); r.end != codeLate || r.spans != nil {
		t.Errorf("a ended %v with %v", r.end, r.spans)
	}
	if x.takes("a") || !x.takes("b") {
		t.Error("a is to be read again, or b is not")
	}
	c := run(ctx, "c")
	await.Recv(t, "c's reading beside a's", started)
	timeout <- time.Time{}
	if r := await.Recv(t, "c's end", c); r.end != codeLate {
		t.Errorf("c ended %v", r.end)
	}
	// Two did not stop: nothing more is started.
	if x.takes("d") {
		t.Error("d is taken with two running")
	}
	if r := await.Recv(t, "d refused", run(ctx, "d")); r.end != codeFull {
		t.Errorf("d ended %v", r.end)
	}
	select {
	case s := <-started:
		t.Errorf("read beside two running: %q", s)
	default:
	}
	close(let)
	await.Until(t, "the two stopped", func() bool { return x.takes("d") })
	if x.takes("a") || x.takes("c") {
		t.Error("what took too long is read again")
	}
	if r := await.Recv(t, "d read", run(ctx, "d")); r.end != codeDone {
		t.Errorf("d ended %v once they stopped", r.end)
	}
}

// deepModel is a diffModel on a terminal of 24 bits of colour (the test is serial).
func deepModel(t *testing.T, c Colors, files ...readmodel.DiffFile) (*Model, *fakeQuery) {
	t.Helper()
	c.TrueColor = true
	useColors(c)
	t.Cleanup(func() { useColors(Colors{}) })
	m := diffModel(files)
	m.diff.BaseOID, m.diff.HeadOID = "b1", "h1"
	q := &fakeQuery{}
	m.opt.Query = q
	return m, q
}

// The file on the screen is drawn at once and takes its colours when they are read; what
// comes back for a file left is not shown, and a file's colours are read once.
func TestCodeColoursComeLater(t *testing.T) {
	b := commentFile()
	b.Path = "b.go"
	m, q := deepModel(t, Colors{}, commentFile(), b)
	var asked []string
	q.fileText = func(ctx context.Context, in app.DiffInput) (readmodel.FileText, error) {
		asked = append(asked, in.Path+" "+in.Change)
		return readmodel.FileText{BaseOID: "b1", HeadOID: "h1", Base: sideOf(commentBase), Head: sideOf(commentHead)}, ctx.Err()
	}
	// (A piece of its own, in the comment's colour, not cut into words.)
	const comment = "48;2;26;51;40;38;2;162;157;181mreturn 1 */\x1b[m"
	coloured := func() bool { return strings.Contains(m.render(), comment) }
	before := m.render()
	if coloured() || !strings.Contains(before, "48;2;26;51;40") {
		t.Errorf("before: coloured %v", coloured())
	}
	first := m.codeCmd()
	if first == nil || m.codeCmd() != nil {
		t.Fatal("not read once")
	}
	m.gotoFile(1)
	second := m.codeCmd() // (stops the first)
	if second == nil {
		t.Fatal("b.go is not read")
	}
	m.Update(first())
	if coloured() || m.code.busy.key == "" {
		t.Error("a.go's colours came on b.go, or ended its reading")
	}
	m.Update(second())
	if !coloured() {
		t.Errorf("not coloured:\n%q", m.render())
	}
	m.gotoFile(0)
	if coloured() {
		t.Error("b.go's colours on a.go")
	}
	third := m.codeCmd()
	m.Update(third())
	if ansi.Strip(m.render()) != ansi.Strip(before) {
		t.Errorf("the screen moved:\n%s\n%s", ansi.Strip(before), ansi.Strip(m.render()))
	}
	m.gotoFile(1)
	if m.codeCmd() != nil || !coloured() {
		t.Error("b.go is read again")
	}
	if got := strings.Join(asked, ","); got != "a.go chg_x,b.go chg_x,a.go chg_x" {
		t.Errorf("asked for %s", got)
	}
	// Another head: read again. Not on the diff's screen: not read.
	m.diff.HeadOID = "h2"
	m.pushView(m.oview)
	if m.codeCmd() != nil {
		t.Error("read behind another screen")
	}
	m.pop()
	m.Update(m.codeCmd()())
	// (The file read is of another head: the hunk alone tells.)
	if s := m.render(); coloured() || !strings.Contains(s, "196;167;255") {
		t.Error("the colours of another head")
	}
}

// With the changes of spaces hidden (w) each line has its own colours still, though its place
// among those shown is another, and a line changed in spaces only is as one that did not change.
func TestCodeColoursWithSpacesHidden(t *testing.T) {
	const keyword, addBg, muted = "38;2;196;167;255", "48;2;26;51;40", "38;2;141;136;160"
	m, _ := deepModel(t, Colors{}, spaceFile("a.go",
		spaceHunkOf(1, 1, " func f() int {", "-a := 1", "-return 2", "+if x {", "+\ta := 1", "+\treturn 2", "+}", " }")))
	m.Update(m.codeCmd()())
	spacesHidden(m)
	drawn := func(text string) string {
		m.dview.build(m)
		for _, r := range m.dview.rows {
			if r.kind == rowLine && strings.Contains(r.line.Text.String(), text) {
				return renderRow(m.codeRowOf(r), false, false, 60)
			}
		}
		t.Fatalf("no row of %q", text)
		return ""
	}
	if s := drawn("return 2"); !strings.Contains(s, keyword+"mreturn\x1b[m") || strings.Contains(s, addBg) || !strings.Contains(s, muted) || !strings.Contains(ansi.Strip(s), "~") {
		t.Errorf("a line changed in spaces only: %q", s)
	}
	if s := drawn("if x"); !strings.Contains(s, keyword+"mif\x1b[m") || !strings.Contains(s, addBg) {
		t.Errorf("a line added: %q", s)
	}
}

// Only the last files read are kept, and one that takes too long is shown and left.
func TestCodeColoursKept(t *testing.T) {
	var files []readmodel.DiffFile
	for i := range codeKeep + 2 {
		f := commentFile()
		f.Path = termsafe.Text(fmt.Sprintf("f%02d.go", i))
		files = append(files, f)
	}
	m, _ := deepModel(t, Colors{}, files...)
	for i := range files {
		m.gotoFile(i)
		m.Update(m.codeCmd()())
	}
	if len(m.code.kept) != codeKeep || m.codeKept(codeFileKey(m.diff, &m.diff.Files[1])) != nil {
		t.Errorf("%d files kept", len(m.code.kept))
	}
	x, started, timeout, _ := slowLexer(t)
	m.opt.codeLexer = x
	m.gotoFile(0)
	out, cmd := make(chan tea.Msg, 1), m.codeCmd()
	go func() { out <- cmd() }()
	await.Recv(t, "the reading", started)
	timeout <- time.Time{}
	m.Update(await.Recv(t, "its end", out))
	if s := m.render(); m.codeCmd() != nil || !strings.Contains(ansi.Strip(s), "return 1 */") || strings.Contains(s, "196;167;255") {
		t.Error("the file that took too long is read again, not shown or coloured")
	}
	m.code.kept = nil // (dropped for others since)
	if m.codeCmd() != nil {
		t.Error("read again once it is no longer kept")
	}
}

// A file with nothing to read has the grounds, and asks for nothing.
func TestCodeColoursOfNoLanguage(t *testing.T) {
	for name, edit := range map[string]func(*readmodel.DiffFile){
		"svelte":  func(f *readmodel.DiffFile) { f.Path = "a.svelte" },
		"md":      func(f *readmodel.DiffFile) { f.Path = "a.md" },
		"altered": func(f *readmodel.DiffFile) { f.PathAltered = true },
		"binary":  func(f *readmodel.DiffFile) { f.Binary = true },
	} {
		f := commentFile()
		edit(&f)
		m, _ := deepModel(t, Colors{}, f)
		if m.codeCmd() != nil {
			t.Errorf("%s: read", name)
		}
		if s := m.render(); name != "binary" && (!strings.Contains(s, "48;2;26;51;40") || strings.Contains(s, "196;167;255")) {
			t.Errorf("%s: no ground, or colours", name)
		}
	}
	// A big file folded is not read before it is opened.
	f := commentFile()
	for i := range largeLines {
		f.Hunks[0].Lines = append(f.Hunks[0].Lines, readmodel.DiffLine{Kind: "add", New: 7 + i, Text: "x"})
	}
	m, _ := deepModel(t, Colors{}, f)
	if m.codeCmd() != nil {
		t.Error("read folded")
	}
	m.dview.openLarge(m)
	if m.codeCmd() == nil {
		t.Error("not read opened")
	}
}

// Fewer than 24 bits of colour, or NO_COLOR: the screen is the one of before to the byte, on
// both grounds, and nothing is read. 24 bits, told at any time, have the code's colours.
func TestCodeColoursByTheTerminal(t *testing.T) {
	defer useColors(Colors{})
	for _, c := range []Colors{{}, {Light: true}, {NoColor: true}, {NoColor: true, Light: true}} {
		useColors(c)
		m := diffModel([]readmodel.DiffFile{commentFile()}, lineThread("t1", "RIGHT", 5, 6, false, userSays("c1", "x")))
		p := &glyphProbe{Model: m, width: 1}
		want, add, del := m.render(), th().pal.Add, th().pal.Del
		for _, prof := range []colorprofile.Profile{colorprofile.ANSI256, colorprofile.TrueColor, colorprofile.ANSI, colorprofile.TrueColor,
			colorprofile.ASCII, colorprofile.NoTTY} {
			p.Update(tea.ColorProfileMsg{Profile: prof})
			got := m.render()
			if deep := prof == colorprofile.TrueColor && !c.NoColor; deep {
				if got == want || m.code.busy.key == "" {
					t.Errorf("%+v %v: drawn as before", c, prof)
				}
				if c.Light && (th().pal.Add != lightAdd || th().pal.Del != lightDel) {
					t.Errorf("%+v %v: the light Add and Del", c, prof)
				}
				continue
			}
			if got != want || th().pal.Add != add || th().pal.Del != del || th().code != nil {
				t.Errorf("%+v %v: not drawn as before:\n%q\n%q", c, prof, got, want)
			}
		}
	}
}

// The matches of a search, the line an agent pointed at and the range of V, over the colours
// of the code on the screen: the text is the one drawn with none.
func TestCodeColoursOverTheScreen(t *testing.T) {
	defer useColors(Colors{})
	for _, w := range []int{60, 80, 120} {
		draw := func(c Colors) (string, string) {
			useColors(c)
			m := diffModel([]readmodel.DiffFile{commentFile()}, lineThread("t1", "RIGHT", 5, 6, false, userSays("c1", "x")))
			m.width = w
			m.conv.change, m.conv.msgs = m.changeID, []readmodel.Message{{AuthorKind: "agent", Path: "a.go", Line: 6}}
			if cmd := m.codeCmd(); cmd != nil {
				m.Update(cmd())
			}
			search(m, "old") // (not on the line pointed at: a line with a match is drawn another way)
			press(m, "V", "j")
			return m.render(), screenOf(m)
		}
		_, plain := draw(Colors{})
		for _, light := range []bool{false, true} {
			raw, got := draw(Colors{Light: light, TrueColor: true})
			if got != plain {
				t.Errorf("w=%d light=%v:\n%s\n%s", w, light, got, plain)
			}
			// (On the ground of the line pointed at, which is out of the range.)
			keyword := "48;2;58;42;74;38;2;196;167;255mconst"
			if light {
				keyword = "48;2;235;221;247;38;2;106;63;192mconst"
			}
			if !strings.Contains(raw, keyword) {
				t.Errorf("w=%d light=%v: no colours of the code on the line pointed at", w, light)
			}
		}
	}
}

// BenchmarkDiffDrawn draws the diff's screen of a file of 1,000 lines with its colours.
func BenchmarkDiffDrawn(b *testing.B) {
	defer useColors(Colors{})
	var src strings.Builder
	f := readmodel.DiffFile{Path: "a.go", Status: "added", Hunks: []readmodel.DiffHunk{{NewStart: 1, NewLines: 1000}}}
	for i := range 1000 {
		l := fmt.Sprintf("\tif v := call(%d, \"全角 %d\"); v != nil { return v } // %d", i, i, i)
		src.WriteString(l + "\n")
		f.Hunks[0].Lines = append(f.Hunks[0].Lines, readmodel.DiffLine{Kind: "add", New: i + 1, Text: termsafe.Text(l)})
	}
	for _, c := range []Colors{{}, {TrueColor: true}} {
		b.Run(fmt.Sprintf("truecolor=%v", c.TrueColor), func(b *testing.B) {
			useColors(c)
			m := diffModel([]readmodel.DiffFile{f})
			if cmd := m.codeCmd(); cmd != nil {
				m.Update(cmd())
			}
			for b.Loop() {
				m.render()
			}
		})
	}
}
