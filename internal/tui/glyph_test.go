package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// #208: a terminal that draws the glyphs of ambiguous width two cells wide gets the ASCII
// set: no line is wider than the screen when those glyphs are counted two, and none of
// them is drawn.

// eastAsian counts as such a terminal does: a glyph of ambiguous width is two cells.
var eastAsian = func() *runewidth.Condition {
	c := runewidth.NewCondition()
	c.EastAsianWidth = true
	return c
}()

// inASCII runs the test with the ASCII set in use. It changes the process's set, so the
// tests that call it do not run in parallel (the parallel ones start after them).
func inASCII(t *testing.T) {
	t.Helper()
	useASCIIGlyphs(true)
	t.Cleanup(func() { useASCIIGlyphs(false) })
}

// checkEastAsian fails on a line of the screen wider than w when the glyphs of ambiguous
// width are two cells, and on any such glyph that is not in the data shown (glyphData):
// yugao's own glyphs are in the ASCII set, the data's are as they are.
func checkEastAsian(t *testing.T, screen string, w int) {
	t.Helper()
	for i, l := range strings.Split(ansi.Strip(screen), "\n") {
		if n := eastAsian.StringWidth(l); n > w {
			t.Errorf("line %d is %d cells wide (> %d): %q", i, n, w, l)
		}
		for _, r := range l {
			if r > 0x7f && runewidth.IsAmbiguousWidth(r) && !strings.ContainsRune(glyphData, r) {
				t.Errorf("line %d has %q (U+%04X) of ambiguous width: %q", i, r, r, l)
				break
			}
		}
	}
}

// noAmbiguous fails on any glyph of ambiguous width on a screen whose data has none.
func noAmbiguous(t *testing.T, screen string) {
	t.Helper()
	for i, l := range strings.Split(ansi.Strip(screen), "\n") {
		for _, r := range l {
			if r > 0x7f && runewidth.IsAmbiguousWidth(r) {
				t.Errorf("line %d has %q (U+%04X) of ambiguous width: %q", i, r, r, l)
				break
			}
		}
	}
}

// glyphData are the glyphs of ambiguous width the data of these tests carries (a comment,
// a message, a diff): they are shown as they are.
const glyphData = "●→…─│◆○▶▼·←↑↓"

// glyphThreads are threads with every mark: a new reply, one awaiting the other side, a
// fix, the agent's and GitHub's comments, a body with the current set's glyphs in it.
func glyphThreads() []readmodel.Thread {
	at := time.Now().Add(-2 * time.Hour)
	a := comThread("th_glyph000001", 3, actor.Actor("agent:cli"),
		"● 新しい点 → 直す… ─ 罫線 │ と ◆\n- 一つ目\n- 二つ目 "+strings.Repeat("長い行 ", 30), at, "new", "fixed")
	b := comThread("th_glyph000002", 4, actor.UserTUI, "返事を待つ…", at, "waiting")
	b.Comments = append(b.Comments, ghComment("cm_gh", "octocat", "GitHub から ○ ▶ ▼ · ←↑↓", at, readmodel.CommentGitHub{}))
	return []readmodel.Thread{a, b}
}

// The screens are checked as drawn (render), before screenView puts what is left in the
// set: a glyph of the current set drawn by a screen's own code is found.
func TestASCIIGlyphsMainScreens(t *testing.T) {
	inASCII(t)
	for _, w := range []int{80, 120} {
		t.Run(fmt.Sprintf("dashboard %d", w), func(t *testing.T) {
			c := dashModel(t, w, 30)
			checkEastAsian(t, c.render(), w)
			noAmbiguous(t, c.render()) // its data has no such glyph: all are yugao's
		})
		t.Run(fmt.Sprintf("list %d", w), func(t *testing.T) {
			m := listModelOf(w, 30, 12)
			checkEastAsian(t, m.render(), w)
			noAmbiguous(t, m.render())
		})
		t.Run(fmt.Sprintf("diff and tree %d", w), func(t *testing.T) {
			m := diffModel(treeFiles(), glyphThreads()...)
			m.width, m.height = w, 30
			checkEastAsian(t, m.render(), w)
			press(m, "h") // the tree's edge while the keys are on it
			checkEastAsian(t, m.render(), w)
		})
		t.Run(fmt.Sprintf("comments %d", w), func(t *testing.T) {
			m, _, _ := comModel(t, w, 40, glyphThreads()...)
			for _, raw := range []bool{true, false} {
				m.raw = raw
				s := m.render()
				checkEastAsian(t, s, w)
				// The frames are drawn, and their right edges are in line.
				plain := ansi.Strip(s)
				if !strings.Contains(plain, "+= @ agent:cli") || !strings.Contains(plain, ".- o @octocat") {
					t.Errorf("raw %v: the ASCII frames are not drawn:\n%s", raw, plain)
				}
			}
		})
	}
}

// noCurrentGlyph fails when s has a glyph of the current set: the parts below are looked at
// as they come out, before the frame's cut or screenView would put them in the set.
func noCurrentGlyph(t *testing.T, name string, s string) {
	t.Helper()
	for u := range glyphASCII {
		if strings.Contains(s, u) {
			t.Errorf("%s has %q: %q", name, u, ansi.Strip(s))
		}
	}
}

// The parts that draw the frames, the rules, the bars and the marks take them from the set
// in use.
func TestASCIIGlyphsParts(t *testing.T) {
	inASCII(t)
	ths := glyphThreads()
	m, _, _ := comModel(t, 80, 40, ths...)
	m.raw = true
	b := m.commentBlocks(ths[0])[0]
	heavy := strings.Join(m.drawBox(b, 60, true), "\n")
	round := strings.Join(m.drawBox(b, 60, false), "\n")
	if !strings.HasPrefix(ansi.Strip(heavy), "+=") || !strings.HasPrefix(ansi.Strip(round), ".-") {
		t.Errorf("frames:\n%s\n%s", ansi.Strip(heavy), ansi.Strip(round))
	}
	// The body's glyphs are the data's: they stay, the frame's are the set's.
	body := "● 新しい点 → 直す… ─ 罫線 │ と ◆"
	if !strings.Contains(ansi.Strip(heavy), body) || !strings.Contains(ansi.Strip(round), body) {
		t.Errorf("the body is not as it is:\n%s\n%s", ansi.Strip(heavy), ansi.Strip(round))
	}
	noCurrentGlyph(t, "the selected frame", strings.ReplaceAll(ansi.Strip(heavy), body, ""))
	noCurrentGlyph(t, "a frame", strings.ReplaceAll(ansi.Strip(round), body, ""))

	d := diffModel(treeFiles(), ths...)
	noCurrentGlyph(t, "the tree's edge", strings.Join(d.besideTree([]string{"x", "y"}, 20, 4), "\n"))
	d.dview.treeFocus = true
	noCurrentGlyph(t, "the tree's edge with the keys", strings.Join(d.besideTree([]string{"x"}, 20, 4), "\n"))

	// The helpers that lay out a text keep its glyphs (it may come from outside) and put
	// only theirs (the … where it is cut, a rule) in the set.
	text := "a … → ● ─ │ ◆"
	for name, s := range map[string]string{
		"fit":        fit(text, 40),
		"cut":        cut(text, 40),
		"padCells":   padCells(text, 40),
		"fitStyled":  fitStyled(text, 40),
		"spread":     spread(text, text, 60),
		"rule":       rule(text, 40),
		"selLine":    selLine("  "+text, 40, true),
		"sideBySide": strings.Join(sideBySide([]string{text}, []string{text}, 30, 30, 2), "\n"),
		"wrap":       strings.Join(wrap(text, "  ", 40), "\n"),
		"renderRow":  renderRow(row{kind: rowInfo, text: text}, true, false, 40),
		"renderPRow": renderPRow(prow{kind: prBlock, mark: markAdd, text: text}, true, 40),
	} {
		if !strings.Contains(ansi.Strip(s), text) {
			t.Errorf("%s did not keep the text as it is: %q", name, ansi.Strip(s))
		}
		noCurrentGlyph(t, name, strings.Replace(s, text, "", -1))
	}
	for name, s := range map[string]string{
		"fit cut":       fit(text, 6),
		"cut cut":       cut(text, 6),
		"padCells cut":  padCells(text, 6),
		"fitStyled cut": fitStyled(text, 6),
	} {
		// "a … " is 5 cells counted two for …, then the set's "..." does not fit: "a " and
		// the "...".
		if p := ansi.Strip(s); !strings.HasPrefix(p, "a") || !strings.Contains(p, "...") || eastAsian.StringWidth(p) > 6 {
			t.Errorf("%s = %q", name, p)
		}
	}
	for name, s := range map[string]string{
		"statusMarks": statusMarks(readmodel.Thread{Status: []string{"new", "waiting", "fixed"}}),
		"dashTalk":    dashTalk(i18n.Ja, readmodel.DashRow{Kind: readmodel.DashTheirs, ChangeID: "chg_x", States: readmodel.ThreadStateCounts{New: 1, Waiting: 2}, Proposals: 1}),
		"bars":        shapeDraft.bar() + shapeSent.bar() + shapeProposal.bar(),
		"bar":         bar(1, 3, 6),
		"askPicked":   askPicked(),
		"who":         who(i18n.Ja, ths[0].Comments[0]) + who(i18n.Ja, ths[1].Comments[0]) + who(i18n.Ja, ths[1].Comments[1]),
	} {
		noCurrentGlyph(t, name, s)
	}
}

// Text that is cut keeps its glyphs, counted two cells each in the ASCII set; the … put
// where it is cut is the set's "...".
func TestASCIIGlyphsCut(t *testing.T) {
	inASCII(t)
	for _, tc := range []struct {
		in   string
		w    int
		want string
	}{
		{"読み込み中…", 20, "読み込み中…"},
		{"a → b ─ c", 20, "a → b ─ c"},
		{"abcdefghij", 6, "abc..."},
		{"● …", 5, "● …"},
		{"● … x", 6, "● ..."},
		{"●●●●", 7, "●●..."},
	} {
		if got := cut(tc.in, tc.w); got != tc.want {
			t.Errorf("cut(%q, %d) = %q, want %q", tc.in, tc.w, got, tc.want)
		}
		if got := fit(tc.in, tc.w); eastAsian.StringWidth(got) != tc.w {
			t.Errorf("fit(%q, %d) is %d wide: %q", tc.in, tc.w, eastAsian.StringWidth(got), got)
		}
		if got := padCells(tc.in, tc.w); eastAsian.StringWidth(got) != tc.w {
			t.Errorf("padCells(%q, %d) is %d wide: %q", tc.in, tc.w, eastAsian.StringWidth(got), got)
		}
	}
	// The names of the mark awaiting the other side show the mark the rows show.
	for _, tc := range []struct{ in, want string }{
		{tMarkWaiting.In(i18n.Ja), gl().Waiting + "相手の返事待ち"},
		{tMarkWaiting.In(i18n.En), gl().Waiting + "awaiting them"},
		{tDashLegend.In(i18n.Ja), " " + gl().Waiting + "相手の返事待ち "},
	} {
		if got := cut(tc.in, 200); !strings.Contains(got, tc.want) {
			t.Errorf("cut(%q) = %q, want %q in it", tc.in, got, tc.want)
		}
	}
	// The screen is written as it was drawn: the data's glyphs stay.
	if v := screenView("…│●"); v.Content != "…│●" {
		t.Errorf("screenView = %q", v.Content)
	}
	// The i18n texts are in the set, their arguments (the data) are not.
	if got := tMarkWaiting.In(i18n.Ja); strings.Contains(got, "…") {
		t.Errorf("an i18n text keeps its …: %q", got)
	}
	if got := tRowUser.F(i18n.En, "● …"); got != "* ● …" {
		t.Errorf("an i18n text's argument was changed: %q", got)
	}
}

// Every glyph of the table has an ASCII one, and the ASCII set has no glyph of ambiguous
// width.
func TestGlyphTable(t *testing.T) {
	t.Parallel()
	for u, a := range glyphASCII {
		if a == "" {
			t.Errorf("%q has no ASCII glyph", u)
		}
		for _, r := range a {
			if r > 0x7f {
				t.Errorf("%q's glyph %q is not ASCII", u, a)
			}
		}
	}
	for _, s := range []*glyphSet{glyphsASCII} {
		all := fmt.Sprintf("%+v", *s)
		for _, r := range all {
			if r > 0x7f {
				t.Errorf("the ASCII set has %q", r)
			}
		}
	}
}

func TestAmbiguousWidthEnv(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		val  string
		set  bool
		want int
	}{
		{"", false, 0}, {"1", true, 1}, {"2", true, 2}, {" 2 ", true, 2},
		{"0", true, 0}, {"3", true, 0}, {"wide", true, 0}, {"", true, 0},
	} {
		m := map[string]string{}
		if tc.set {
			m[AmbiguousWidthEnv] = tc.val
		}
		if got := AmbiguousWidth(env.Map(m)); got != tc.want {
			t.Errorf("%q (set %v): %d, want %d", tc.val, tc.set, got, tc.want)
		}
	}
	if got := AmbiguousWidth(nil); got != 0 {
		t.Errorf("nil env: %d", got)
	}
}

// probeModel is a model that records the messages it is given.
type probeModel struct{ got []tea.Msg }

func (p *probeModel) Init() tea.Cmd { return nil }
func (p *probeModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	p.got = append(p.got, msg)
	return p, nil
}
func (p *probeModel) View() tea.View { return tea.NewView("") }

// msgsOf runs cmd and the batches in it, the messages they give.
func msgsOf(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range b {
			out = append(out, msgsOf(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// The terminal is asked once; its answer decides the set and redraws the screen, a late
// one (after the time is up) or one not asked for goes to the screen as any message.
func TestGlyphProbe(t *testing.T) {
	t.Cleanup(func() { useASCIIGlyphs(false) })
	for _, tc := range []struct {
		name  string
		x     int
		ascii bool
	}{{"narrow", 1, false}, {"wide", 2, true}} {
		t.Run(tc.name, func(t *testing.T) {
			useASCIIGlyphs(false)
			inner := &probeModel{}
			p := withGlyphs(inner, 0)
			// Init asks after a while: the question is not written at once.
			for _, msg := range msgsOf(p.Init()) {
				if _, ok := msg.(glyphAskMsg); !ok {
					t.Fatalf("Init gave %T", msg)
				}
			}
			_, cmd := p.Update(glyphAskMsg{})
			var raw string
			for _, msg := range msgsOf(cmd) {
				if r, ok := msg.(tea.RawMsg); ok {
					raw = fmt.Sprint(r.Msg)
				}
			}
			if raw != glyphProbeSeq || !strings.Contains(raw, "\x1b[6n") || !strings.Contains(raw, "─") {
				t.Fatalf("the question: %q", raw)
			}
			// Asked once only.
			if _, cmd := p.Update(glyphAskMsg{}); cmd != nil {
				t.Error("asked twice")
			}
			_, cmd = p.Update(tea.CursorPositionMsg{X: tc.x, Y: 1})
			if gl().ascii != tc.ascii {
				t.Errorf("X %d: ascii %v", tc.x, gl().ascii)
			}
			if cmd == nil {
				t.Error("the screen is not drawn again")
			}
			if len(inner.got) != 0 {
				t.Errorf("the answer went to the screen: %v", inner.got)
			}
			// Another position report (not asked for) is the screen's.
			p.Update(tea.CursorPositionMsg{X: 2, Y: 1})
			if len(inner.got) != 1 {
				t.Errorf("a report not asked for: %v", inner.got)
			}
		})
	}
	t.Run("F3 on the first line", func(t *testing.T) {
		useASCIIGlyphs(false)
		inner := &probeModel{}
		p := withGlyphs(inner, 0)
		p.Update(glyphAskMsg{})
		p.Update(tea.CursorPositionMsg{X: 4, Y: 0}) // ctrl+F3 reads as a report on line 1
		if gl().ascii || !p.pending || len(inner.got) != 1 {
			t.Errorf("a report on the first line was taken: ascii %v, pending %v, %v", gl().ascii, p.pending, inner.got)
		}
		p.Update(tea.CursorPositionMsg{X: 2, Y: 1})
		if !gl().ascii {
			t.Error("the answer after it was not taken")
		}
	})
	t.Run("time up", func(t *testing.T) {
		useASCIIGlyphs(false)
		p := withGlyphs(&probeModel{}, 0)
		p.Update(glyphAskMsg{})
		p.Update(glyphTimeoutMsg{})
		p.Update(tea.CursorPositionMsg{X: 2, Y: 1}) // too late
		if gl().ascii {
			t.Error("a late answer changed the set")
		}
	})
	t.Run("env", func(t *testing.T) {
		for _, tc := range []struct {
			width int
			ascii bool
		}{{1, false}, {2, true}} {
			useASCIIGlyphs(!tc.ascii)
			p := withGlyphs(&probeModel{}, tc.width)
			if gl().ascii != tc.ascii {
				t.Errorf("width %d: ascii %v", tc.width, gl().ascii)
			}
			if msgs := msgsOf(p.Init()); len(msgs) != 0 {
				t.Errorf("width %d: the terminal is asked: %v", tc.width, msgs)
			}
		}
	})
}
