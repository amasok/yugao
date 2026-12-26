package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/codelex"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// inked is s letter by letter, each with the escape sequences it is drawn in, without the
// room after the last one.
func inked(s string) []string {
	var out []string
	on := ""
	for s != "" {
		if strings.HasPrefix(s, "\x1b[") {
			end := strings.IndexByte(s, 'm') + 1
			if on += s[:end]; s[:end] == "\x1b[m" {
				on = ""
			}
			s = s[end:]
			continue
		}
		r := []rune(s)[0]
		out, s = append(out, on+string(r)), s[len(string(r)):]
	}
	for len(out) > 0 && strings.HasSuffix(out[len(out)-1], " ") {
		out = out[:len(out)-1]
	}
	return out
}

// codeOn is the code text as the first line of lines that has it draws it (nil: none has).
func codeOn(lines []string, text string) []string {
	for _, l := range lines {
		cells := inked(l)
		if at := strings.Index(ansi.Strip(l), text); at >= 0 {
			n := len([]rune(ansi.Strip(l)[:at]))
			return cells[n:min(n+len([]rune(text)), len(cells))]
		}
	}
	return nil
}

// readPieces draws the screen and reads the pieces it asks for, until it asks for no more.
func readPieces(t *testing.T, m *Model) (reads int) {
	t.Helper()
	for range 20 {
		m.render()
		cmd := m.codePieceCmd()
		if cmd == nil {
			return reads
		}
		reads++
		m.update(cmd())
	}
	t.Fatal("the pieces are read again and again")
	return 0
}

// pieceScreen is a screen that shows f's code, and the lines it draws in w cells.
type pieceScreen struct {
	m     *Model
	lines func(w int) []string
}

// pieceScreens are the screens of the code but the diff's tab. The colours in use are to be
// put before.
func pieceScreens(t *testing.T, f readmodel.DiffFile) map[string]pieceScreen {
	t.Helper()
	var origin []readmodel.OriginLine
	last := 0
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l.Kind != "del" {
				last = l.New
				origin = append(origin, readmodel.OriginLine{N: l.New, Text: l.Text, Target: len(origin) > 0, Changed: len(origin)%2 == 1})
			}
		}
	}
	code := readmodel.OriginCode{Lines: origin}
	open := func(ths ...readmodel.Thread) *Model {
		m := diffModel([]readmodel.DiffFile{f}, ths...)
		m.diff.BaseOID, m.diff.HeadOID = "b1", "h1"
		return m
	}
	out := map[string]pieceScreen{}

	response := func(since bool) *Model {
		th := lineThread("th_r", "RIGHT", 3, 3, false, userSays("c1", "x"))
		th.Touched, th.FixCommits = "t1", []readmodel.FixCommit{{OID: "f1"}}
		m := open(th)
		rv := m.newResponse("th_r")
		rv.since, rv.origin = since, &code
		rv.fix, rv.fixKey = &readmodel.Diff{Files: []readmodel.DiffFile{f}}, m.fixKey(th)
		rv.touched, rv.touchedKey = &readmodel.TouchedDiff{Diff: readmodel.Diff{Files: []readmodel.DiffFile{f}}}, m.touchedKeyOf(th)
		m.pushView(rv)
		return m
	}
	for name, since := range map[string]bool{"fix": true, "touched": false} {
		m := response(since)
		rv := m.top().(*responseView)
		out[name] = pieceScreen{m, func(w int) []string {
			_, body := rv.fixPane(m, *m.findThread("th_r"), w)
			return body
		}}
	}
	m := response(true)
	rv := m.top().(*responseView)
	out["review's origin"] = pieceScreen{m, func(w int) []string { return rv.originLines(m, f.Path, w) }}

	first := f.Hunks[0].Lines[0].New
	tm := open(lineThread("th_t", "RIGHT", first, last, false, userSays("c1", "x")))
	tm.pushView(&threadView{thread: "th_t"})
	out["thread"] = pieceScreen{tm, func(w int) []string { return tm.threadLines(*tm.findThread("th_t"), w) }}

	old, far := lineThread("th_OLD", "RIGHT", 3, 3, true, userSays("c1", "x")), lineThread("th_FAR", "RIGHT", 12345, 12345, false, userSays("c2", "y"))
	q := &fakeQuery{}
	q.setCode("origin/th_OLD", code)
	q.setCode("head/th_FAR", code)
	diff := func() *Model {
		dm := open(old, far)
		dm.opt.Query = q
		dm.dview.setOpen(dm, "th_OLD", true)
		readCodes(dm)
		return dm
	}
	rows := func(want func(r row) bool) pieceScreen {
		dm := diff()
		return pieceScreen{dm, func(w int) []string {
			dm.width = w
			readCodes(dm)
			dm.dview.build(dm)
			var out []string
			for i, r := range dm.dview.rows {
				if want(r) {
					out = append(out, renderRow(dm.dview.searchRow(dm, i), i%2 == 1, false, w))
				}
			}
			return out
		}}
	}
	out["diff's origin"] = rows(func(r row) bool { return r.kind == rowCard && r.block == "origin" })
	out["diff's head"] = rows(func(r row) bool { return r.kind == rowInfo && strings.Contains(r.block, ":code:") })
	am := diff()
	out["agent's origin"] = pieceScreen{am, func(w int) []string { return am.originLines(*am.findThread("th_OLD"), w) }}

	sm, _, fs, _ := sendFixture(t, 120, 40, i18n.Ja)
	fs.diff.Files = []readmodel.DiffFile{f}
	typ(sm, "S")
	v := sendTop(t, sm)
	v.goTo(sm, "push", "")
	typ(sm, "enter")
	if v.push.diff == nil {
		t.Fatalf("the push's diff is not read: %q", sm.status)
	}
	out["push"] = pieceScreen{sm, func(w int) []string {
		sm.width = w
		sm.render()
		return v.made.lines
	}}
	return out
}

// A line of code is drawn letter by letter as on the diff's tab, on every other screen that
// shows it; and it is read once.
func TestCodePiecesAsTheDiff(t *testing.T) {
	defer useColors(Colors{})
	f := commentFile()
	f.Hunks[0].Lines = f.Hunks[0].Lines[2:] // (from the hunk alone and from the whole file the same)
	f.Hunks[0].Lines = append(f.Hunks[0].Lines, readmodel.DiffLine{Kind: "context", Old: 7, New: 7, Text: "func Wait() string { return \"x\" }"})
	for _, light := range []bool{false, true} {
		useColors(Colors{TrueColor: true, Light: light})
		d, _ := deepModel(t, Colors{Light: light}, f)
		d.Update(d.codeCmd()())
		var tab []string
		for _, r := range d.dview.rows {
			tab = append(tab, renderRow(d.codeRowOf(r), false, false, 90))
		}
		for name, s := range pieceScreens(t, f) {
			if n := readPieces(t, s.m); n == 0 {
				t.Errorf("%s: nothing was read", name)
			}
			gen := s.m.code.pieces.gen
			lines := s.lines(90)
			texts := []string{"func Wait() string { return \"x\" }"}
			if name == "fix" || name == "touched" || name == "push" || name == "thread" {
				texts = append(texts, "+ const Max = 3")
			}
			if name == "fix" || name == "touched" {
				texts = append(texts, "- const Max = 0 // old")
			}
			if name == "push" {
				texts = []string{texts[0], "const Max = 3", "const Max = 0 // old"} // (its signs have no room after)
			}
			for _, text := range texts {
				want, got := codeOn(tab, text), codeOn(lines, text)
				if want == nil || !slices.Equal(got, want) {
					t.Errorf("%s light=%v %q:\n%q\n%q", name, light, text, got, want)
				}
			}
			if n := readPieces(t, s.m); n != 0 || s.m.code.pieces.gen != gen {
				t.Errorf("%s: read again %d times", name, n)
			}
		}
	}
}

// With the colours taken off, every screen has the lines it has with none, whatever the code
// and the width: nothing is added, left out or moved.
func TestCodePiecesKeepTheText(t *testing.T) {
	defer useColors(Colors{})
	plainOf := func(ls []string) []string {
		out := make([]string, len(ls))
		for i, l := range ls {
			out[i] = strings.TrimRight(ansi.Strip(l), " ")
		}
		return out
	}
	widths := []int{12, 20, 33, 60, 79, 121}
	for _, f := range []readmodel.DiffFile{oddFile(), commentFile()} {
		useColors(Colors{})
		plain := map[string][]string{}
		for name, s := range pieceScreens(t, f) {
			for _, w := range widths {
				plain[fmt.Sprint(name, w)] = plainOf(s.lines(w))
			}
		}
		useColors(Colors{TrueColor: true})
		for name, s := range pieceScreens(t, f) {
			for _, read := range []bool{false, true} {
				if read {
					readPieces(t, s.m)
				}
				for _, w := range widths {
					lines := s.lines(w)
					want, got := plain[fmt.Sprint(name, w)], plainOf(lines)
					if len(want) == 0 || !slices.Equal(got, want) {
						t.Errorf("%s w=%d read=%v:\n%s\n---\n%s", name, w, read, strings.Join(got, "\n"), strings.Join(want, "\n"))
					}
					for _, l := range lines {
						if strings.ContainsAny(ansi.Strip(l), "\x1b\r\n\u202e\u2066") {
							t.Errorf("%s: a control character is left in %q", name, l)
						}
					}
				}
			}
		}
	}
}

// Fewer than 24 bits of colour: the bytes are those of before the colours, once they were
// put on and taken off too, and nothing is asked for. The dashboard's preview has none ever.
func TestCodePiecesByTheTerminal(t *testing.T) {
	defer useColors(Colors{})
	for _, c := range []Colors{{}, {Light: true}, {NoColor: true}} {
		useColors(c)
		for name, s := range pieceScreens(t, oddFile()) {
			want, screen := s.lines(80), s.m.render()
			if len(want) == 0 || s.m.codePieceCmd() != nil || len(s.m.code.pieces.asks) != 0 {
				t.Errorf("%+v %s: no lines, or colours asked for", c, name)
			}
			if c.NoColor {
				continue
			}
			deep := c
			deep.TrueColor = true
			useColors(deep)
			s.m.peeking = true
			if n := readPieces(t, s.m); n != 0 {
				t.Errorf("%s: read for the preview", name)
			}
			s.m.peeking = false
			readPieces(t, s.m)
			if slices.Equal(s.lines(80), want) {
				t.Errorf("%+v %s: no colours with 24 bits", c, name)
			}
			useColors(c)
			if got := s.lines(80); !slices.Equal(got, want) {
				t.Errorf("%+v %s:\n%q\n%q", c, name, got, want)
			}
			if s.m.render() != screen {
				t.Errorf("%+v %s: the screen is another", c, name)
			}
		}
	}
}

// What is read for a screen left is not kept, and is asked for again when it is back.
func TestCodePiecesOfAScreenLeft(t *testing.T) {
	useColors(Colors{TrueColor: true})
	defer useColors(Colors{})
	for name, s := range pieceScreens(t, commentFile()) {
		m := s.m
		m.render()
		cmd := m.codePieceCmd()
		if cmd == nil || m.codePieceCmd() != nil {
			t.Fatalf("%s: not read, or twice at once", name)
		}
		m.pushView(&filesView{})
		if m.codePieceCmd() != nil {
			t.Errorf("%s: read for the files' list", name)
		}
		m.update(cmd())
		if len(m.code.pieces.kept) != 0 {
			t.Errorf("%s: kept for the screen left", name)
		}
		m.stack = m.stack[:len(m.stack)-1]
		if n := readPieces(t, m); n == 0 || len(m.code.pieces.kept) == 0 {
			t.Errorf("%s: not read once it is back", name)
		}
	}
}

// A piece that takes too long is shown without colours and not read again; the others of the
// screen take theirs.
func TestCodePiecesOutOfTime(t *testing.T) {
	useColors(Colors{TrueColor: true})
	defer useColors(Colors{})
	m := diffModel([]readmodel.DiffFile{commentFile()})
	slow, good := commentFile(), commentFile()
	slow.Hunks[0].Lines[1].Text = "slow"
	files := []readmodel.DiffFile{slow, good}
	x := newCodeLexer()
	timeout, started, let := make(chan time.Time), make(chan struct{}, 9), make(chan struct{})
	x.timer = func() (<-chan time.Time, func()) { return timeout, func() {} }
	x.lines = func(ctx context.Context, name, text string) ([][]codelex.Span, error) {
		if strings.Contains(text, "slow") {
			started <- struct{}{}
			<-let
		}
		return codelex.Lines(context.Background(), name, text)
	}
	defer close(let)
	m.opt.codeLexer = x
	code := m.codeFiles("k", files, 0, 0)
	draw := func() string {
		ls, _ := diffLines(files, 90, 0, 0, m.look(), code)
		return strings.Join(ls, "\n")
	}
	draw()
	out, cmd := make(chan tea.Msg, 1), m.codePieceCmd()
	go func() { out <- cmd() }()
	await.Recv(t, "the slow reading", started)
	timeout <- time.Time{}
	m.update(await.Recv(t, "its end", out))
	s := draw()
	if code(0) != nil || code(1) == nil || !strings.Contains(ansi.Strip(s), "- slow") || !strings.Contains(s, "196;167;255") {
		t.Errorf("the slow file has colours, or the other none:\n%s", s)
	}
	if m.codePieceCmd() != nil {
		t.Error("read again")
	}
}

// More code than is kept: what is over has no colours, it is not read for ever, and another
// screen's takes the place of what is no longer shown.
func TestCodePiecesBounded(t *testing.T) {
	useColors(Colors{TrueColor: true})
	defer useColors(Colors{})
	m := diffModel([]readmodel.DiffFile{commentFile()})
	x := patientLexer()
	x.lines = func(_ context.Context, _, text string) ([][]codelex.Span, error) {
		return make([][]codelex.Span, strings.Count(text, "\n")+1), nil
	}
	m.opt.codeLexer = x
	files := make([]readmodel.DiffFile, 12)
	for i := range files {
		files[i] = readmodel.DiffFile{Path: "a.go", Hunks: []readmodel.DiffHunk{{Lines: slices.Repeat([]readmodel.DiffLine{{Kind: "add", New: 1, Text: "x"}}, codePieceLines/8)}}}
	}
	read := func(key string) (reads, coloured int) {
		code := m.codeFiles(key, files, 0, 0)
		for ; reads < 20; reads++ {
			coloured = 0
			for i := range files {
				if code(i) != nil {
					coloured++
				}
			}
			cmd := m.codePieceCmd()
			if cmd == nil {
				return reads, coloured
			}
			m.update(cmd())
			if st := m.code.pieces; st.lines > codePieceLines {
				t.Fatalf("%d lines kept", st.lines)
			}
		}
		t.Fatal("read again and again")
		return 0, 0
	}
	for _, key := range []string{"a", "b"} {
		if reads, n := read(key); n != 8 || reads > 5 {
			t.Errorf("%s: %d files of 12 with colours, in %d readings", key, n, reads)
		}
	}
}

// Of a fix's diff cut to be shown, only what is shown is read: a file far over the bounds of
// what is kept has its colours all the same.
func TestCodePiecesOfACutDiff(t *testing.T) {
	useColors(Colors{TrueColor: true})
	defer useColors(Colors{})
	f := commentFile()
	f.Hunks[0].Lines = append(f.Hunks[0].Lines[2:], slices.Repeat([]readmodel.DiffLine{{Kind: "add", New: 7, Text: "var x = 1"}}, codePieceLines)...)
	for name, max := range map[string][2]int{"lines": {maxFixLines, 0}, "bytes": {0, maxSinceBytes}} {
		m := diffModel([]readmodel.DiffFile{commentFile()})
		files := []readmodel.DiffFile{commentFile(), f}
		code := m.codeFiles("k", files, max[0], max[1])
		code(1)
		m.update(m.codePieceCmd()())
		lines, more := diffLines(files, 90, max[0], max[1], m.look(), code)
		if !more || !strings.Contains(lines[len(lines)-1], "38;2;240;168;200m1") {
			t.Errorf("%s: the last line shown has no colours: %q", name, lines[len(lines)-1])
		}
		if n := m.code.pieces.lines; n > maxSinceBytes/8 {
			t.Errorf("%s: %d lines read", name, n)
		}
	}
}

// The list of what to send asks for the colours of the thread beside it in the update that
// shows it, not at the next one.
func TestCodePiecesAskedAtOnce(t *testing.T) {
	useColors(Colors{TrueColor: true})
	defer useColors(Colors{})
	m, _, _, _ := sendFixture(t, 160, 40, i18n.Ja)
	typ(m, "S")
	sendTop(t, m).goTo(m, "resolve:th_c", "")
	m.Update(nil)
	if st := m.code.pieces; st.busy.key == "" && len(st.kept) == 0 {
		t.Errorf("the thread beside the list is not read:\n%s", screenOf(m))
	}
}

// The whole way, from the repository: the code a thread was made on takes its colours on the
// response screen of the program.
func TestCodePiecesInTheProgram(t *testing.T) {
	useColors(Colors{TrueColor: true})
	t.Cleanup(func() { useColors(Colors{}) }) // (once the program has ended)
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	reviewedOnScreen(t, f, r)
	f.repo.Write("a.go", "1\n2\nreturn 33\nfour\n5\n")
	f.repo.Commit("fix: three")
	r.key("enter")
	r.waitFor("▌     3 three")
	r.waitUntil("the number of the line before in its colour", screenWait, func(string) bool {
		return strings.Contains(r.raw(), th().code.seq[onPanelGround][codelex.Number]+"1\x1b[m")
	})
}

// BenchmarkPushDrawn makes the lines of a push of 10,000 lines, with colours and without.
func BenchmarkPushDrawn(b *testing.B) {
	defer useColors(Colors{})
	f := readmodel.DiffFile{Path: "a.go", Status: "added", Hunks: []readmodel.DiffHunk{{NewStart: 1, NewLines: 10000}}}
	for i := range 10000 {
		l := fmt.Sprintf("\tif v := call(%d, \"全角 %d\"); v != nil { return v } // %d", i, i, i)
		f.Hunks[0].Lines = append(f.Hunks[0].Lines, readmodel.DiffLine{Kind: "add", New: i + 1, Text: termsafe.Text(l)})
	}
	d := &readmodel.Diff{Files: []readmodel.DiffFile{f}}
	for _, c := range []Colors{{}, {TrueColor: true}} {
		b.Run(fmt.Sprintf("truecolor=%v", c.TrueColor), func(b *testing.B) {
			useColors(c)
			spans := newCodeLexer().spansOf(context.Background(), &f, readmodel.FileText{})
			for b.Loop() {
				unreviewedLinesIn(i18n.Ja, "", d, "", 120, th().code, func(int) codeSpans { return spans })
			}
		})
	}
}
