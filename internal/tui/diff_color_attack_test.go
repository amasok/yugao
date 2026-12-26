package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// cellsOn counts the cells of the screen's line drawn on the ground of the escape sequence
// parameters bg.
func cellsOn(line, bg string) int {
	n, on := 0, false
	for line != "" {
		if rest, ok := strings.CutPrefix(line, "\x1b["); ok {
			sgr, after, _ := strings.Cut(rest, "m")
			switch {
			case strings.Contains(sgr, bg):
				on = true
			case sgr == "" || sgr == "0" || strings.HasPrefix(sgr, "48;") || strings.Contains(sgr, ";48;"):
				on = false
			}
			line = after
			continue
		}
		i := strings.Index(line, "\x1b[")
		if i < 0 {
			i = len(line)
		}
		if on {
			n += ansi.StringWidth(line[:i])
		}
		line = line[i:]
	}
	return n
}

// The line an agent pointed at keeps its ground over the same cells with the colours of the
// code as without them (design.md 4 章: the ground alone is changed).
func TestCodePointedGroundWidth(t *testing.T) {
	defer useColors(Colors{})
	const lineBg = "48;2;58;42;74"
	count := func(c Colors) int {
		useColors(c)
		m := diffModel([]readmodel.DiffFile{commentFile()})
		m.conv.change, m.conv.msgs = m.changeID, []readmodel.Message{{AuthorKind: "agent", Path: "a.go", Line: 6}}
		for _, l := range strings.Split(m.render(), "\n") {
			if strings.Contains(ansi.Strip(l), "const Max = 3") {
				return cellsOn(l, lineBg)
			}
		}
		t.Fatal("the line is not on the screen")
		return 0
	}
	plain, deep := count(Colors{}), count(Colors{TrueColor: true})
	if plain == 0 || deep != plain {
		t.Errorf("cells on the pointed line's ground: %d with the code's colours, %d without", deep, plain)
	}
}

func oddFile() readmodel.DiffFile {
	texts := []string{
		"\tif x := \"全角の文字列\"; x != \"\" { // e\u0301 か\u3099", "\t\t\t\treturn\t1\t", "/* 閉じないコメント", "x := `閉じない",
		"👨\u200d👩\u200d👧 🇯🇵 = 1", "a\u202eb := 'x\u2066'", strings.Repeat("長い全角 := 12345; ", 30), "", "}\r",
	}
	h := readmodel.DiffHunk{OldStart: 1, NewStart: 1, OldLines: len(texts), NewLines: len(texts)}
	kinds := []string{"context", "add", "del"}
	old, new := 1, 1
	for i, s := range texts {
		l := readmodel.DiffLine{Kind: kinds[i%3], Text: termsafe.VisibleText(s)}
		if l.Kind != "add" {
			l.Old, old = old, old+1
		}
		if l.Kind != "del" {
			l.New, new = new, new+1
		}
		h.Lines = append(h.Lines, l)
	}
	return readmodel.DiffFile{Path: "a.go", Status: "modified", Hunks: []readmodel.DiffHunk{h}}
}

// The screen with the code's colours taken off is the screen drawn with none, over widths,
// the cursor's place, a range, the matches of a search and a line an agent pointed at.
func TestCodeScreenKeepsTheText(t *testing.T) {
	defer useColors(Colors{})
	thread := lineThread("t1", "RIGHT", 2, 4, false, userSays("c1", "x"))
	for _, w := range []int{20, 40, 61, 79, 100, 137} {
		for _, find := range []string{"", "1", "全"} {
			draw := func(c Colors) []string {
				useColors(c)
				m := diffModel([]readmodel.DiffFile{oddFile()}, thread)
				m.width = w
				m.conv.change, m.conv.msgs = m.changeID, []readmodel.Message{{AuthorKind: "agent", Path: "a.go", Line: 3}}
				if cmd := m.codeCmd(); cmd != nil {
					m.Update(cmd())
				}
				if find != "" {
					search(m, find)
					press(m, "enter")
				}
				out := []string{screenOf(m)}
				for _, k := range []string{"j", "j", "V", "j", "j", "j", "esc", "j", "j", "j", "j", "j"} {
					press(m, k)
					out = append(out, screenOf(m))
				}
				return out
			}
			plain, deep := draw(Colors{}), draw(Colors{TrueColor: true})
			for i := range plain {
				if plain[i] != deep[i] {
					t.Fatalf("w=%d find=%q step %d:\n%s\n---\n%s", w, find, i, deep[i], plain[i])
				}
			}
		}
	}
}

// The readings run behind the screen while the files, the head and the terminal's number of
// colours change (-race): every one ends, and the file on the screen takes its colours.
func TestCodeColoursRace(t *testing.T) {
	var files []readmodel.DiffFile
	for i := range 4 {
		f := commentFile()
		f.Path = termsafe.Text(fmt.Sprintf("f%d.go", i))
		files = append(files, f)
	}
	m, q := deepModel(t, Colors{}, files...)
	q.fileText = func(ctx context.Context, _ app.DiffInput) (readmodel.FileText, error) {
		return readmodel.FileText{BaseOID: "b1", HeadOID: "h1", Base: sideOf(commentBase), Head: sideOf(commentHead)}, ctx.Err()
	}
	msgs := make(chan tea.Msg, 4096)
	var wg sync.WaitGroup
	start := func(cmd tea.Cmd) {
		if cmd != nil {
			wg.Go(func() { msgs <- cmd() })
		}
	}
	for i := range 200 {
		m.gotoFile((i * 3) % len(files))
		if i%7 == 0 {
			m.diff.HeadOID = fmt.Sprintf("h%d", i%2+1)
		}
		if i%11 == 0 {
			useColorDepth(tea.ColorProfileMsg{Profile: []colorprofile.Profile{colorprofile.ANSI256, colorprofile.TrueColor}[i/11%2]})
		}
		start(m.codeCmd())
		m.render()
		if i%3 == 0 {
			select {
			case msg := <-msgs:
				// (Not Update: it starts readings of its own, whose commands would be dropped.)
				m.gotCodeSpans(msg.(codeSpansMsg))
			default:
			}
		}
	}
	useColorDepth(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	m.diff.HeadOID = "h1"
	m.gotoFile(1)
	start(m.codeCmd())
	wg.Wait()
	for len(msgs) > 0 {
		m.gotCodeSpans((<-msgs).(codeSpansMsg))
	}
	// (A reading of the file on the screen ended just before may have left nothing to do.)
	if cmd := m.codeCmd(); cmd != nil {
		m.gotCodeSpans(cmd().(codeSpansMsg))
	}
	if k := m.codeKept(codeFileKey(m.diff, m.diffFile())); k == nil || k.spans == nil || m.code.busy.key != "" {
		t.Errorf("the file on the screen has no colours (busy %q)", m.code.busy.key)
	}
}

// Every screen gone into from the cross-repo view reads with one lexer.
func TestCodeLexerOneForTheCrossView(t *testing.T) {
	t.Parallel()
	c := NewCross(context.Background(), CrossOptions{})
	a, b := New(context.Background(), c.watchEditor(Options{Poll: -1})), New(context.Background(), c.watchEditor(Options{Poll: -1}))
	if a.lexer() != b.lexer() || a.lexer() != c.codeLexer {
		t.Error("the screens read with lexers of their own")
	}
}
