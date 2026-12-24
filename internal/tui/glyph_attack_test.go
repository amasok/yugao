package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the ASCII glyph set (#208): the screens the first tests do not look at, narrow
// widths, the frames' right edges, and the terminal's question and its answers.

// checkASCIIScreen is checkEastAsian plus: no line wider than w counted the plain way too.
func checkASCIIScreen(t *testing.T, name, screen string, w int) {
	t.Helper()
	for i, l := range strings.Split(ansi.Strip(screen), "\n") {
		if n := ansi.StringWidth(l); n > w {
			t.Errorf("%s: line %d is %d cells wide in the plain count (> %d): %q", name, i, n, w, l)
		}
	}
	for i, l := range strings.Split(ansi.Strip(screen), "\n") {
		if n := eastAsian.StringWidth(l); n > w {
			t.Errorf("%s: line %d is %d cells wide counted East Asian (> %d): %q", name, i, n, w, l)
		}
		for _, r := range l {
			// Combining marks come from the data (the hostile text), not from a glyph of
			// ours; so do the glyphs of glyphData.
			if r > 0x7f && !unicode.IsMark(r) && runewidth.IsAmbiguousWidth(r) && !strings.ContainsRune(glyphData, r) {
				t.Errorf("%s: line %d has %q (U+%04X) of ambiguous width: %q", name, i, r, r, l)
				break
			}
		}
	}
}

func TestASCIIGlyphsMoreScreens(t *testing.T) {
	inASCII(t)
	for _, w := range []int{40, 80, 120} {
		h := 30
		for _, tab := range []tabKind{tabOverview, tabComments, tabDiff, tabSpec, tabAgent} {
			name := fmt.Sprintf("tab %d w%d", tab, w)
			m, c := viewModel(t, nil)
			c.msgs = []readmodel.Message{
				{ID: "msg_1", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say", Body: "● 見ました → 直す… ─", Path: "a.go", Line: 3},
				{ID: "msg_3", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "discarded", Body: "要らない"},
			}
			m.width, m.height = w, h
			m.stack[len(m.stack)-1] = m.newTabs(tab)
			navPump(m, m.loadConv())
			checkASCIIScreen(t, name, m.render(), w)
		}

		// Agent tab with proposals.
		m, _ := agentTabModel(t)
		m.width, m.height = w, h
		checkASCIIScreen(t, fmt.Sprintf("agent proposals w%d", w), m.render(), w)

		// Help.
		hm, _ := viewModel(t, nil)
		hm.width, hm.height = w, h
		press(hm, "?")
		if !hm.help {
			t.Fatal("? did not open the help")
		}
		checkASCIIScreen(t, fmt.Sprintf("help w%d", w), hm.render(), w)

		// The thread's screen.
		tm, _, _ := comModel(t, w, 40, glyphThreads()...)
		tm.pushView(&threadView{thread: "th_glyph000001"})
		checkASCIIScreen(t, fmt.Sprintf("thread w%d", w), tm.render(), w)
		tm.pushView(&threadView{thread: "th_glyph000002"})
		checkASCIIScreen(t, fmt.Sprintf("thread2 w%d", w), tm.render(), w)

		// The screens to send: the replies and the review, as drawn and as text.
		for _, drawn := range []bool{false, true} {
			for _, text := range []bool{false, true} {
				sm, _ := viewModel(t, nil)
				ss := reviewSend(sendHostilePV())
				sm.pushView(ss)
				ss.drawn, ss.text = drawn, text
				for sel := 0; sel < 4; sel++ {
					ss.sel = sel
					checkASCIIScreen(t, fmt.Sprintf("send review w%d drawn=%v text=%v sel=%d", w, drawn, text, sel), sendScreenAt(sm, w, h), w)
				}
				rm, _ := viewModel(t, nil)
				rs := respSend(respPV("chg_x"))
				rm.pushView(rs)
				rs.drawn, rs.text = drawn, text
				checkASCIIScreen(t, fmt.Sprintf("send respond w%d drawn=%v text=%v", w, drawn, text), sendScreenAt(rm, w, h), w)
			}
		}

		// The send screen of the plain one (another person's, the first test's data).
		rv := reviewModel(sendAllPV("c1"))
		rv.width, rv.height = w, h
		checkASCIIScreen(t, fmt.Sprintf("send plain w%d", w), rv.render(), w)

		// The dashboard's filter picker (f), the preview (p), help (?).
		for _, keys := range [][]string{{"f"}, {"p"}, {"?"}, {"/"}, {"2"}, {"3"}, {"f", "esc"}} {
			c := dashModel(t, w, h)
			rpress(c, keys...)
			checkASCIIScreen(t, fmt.Sprintf("dash %v w%d", keys, w), c.View().Content, w)
		}
		pc, _, _ := peekDash(t, w, 40)
		peekPress(pc, "p")
		checkASCIIScreen(t, fmt.Sprintf("dash peek w%d", w), pc.View().Content, w)
		peekPress(pc, "g", "t")
		checkASCIIScreen(t, fmt.Sprintf("dash peek comments w%d", w), pc.View().Content, w)
	}
}

// Every frame line of a comment has the same width, in the ASCII set and in the current one,
// selected or not, wide text (全角) or not, at each width.
func TestASCIIGlyphsFrameEdgesAlign(t *testing.T) {
	for _, ascii := range []bool{true, false} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{30, 40, 80, 120} {
			m, _, _ := comModel(t, w, 60, glyphThreads()...)
			th := *m.findThread("th_glyph000001")
			th2 := *m.findThread("th_glyph000002")
			for _, raw := range []bool{true, false} {
				m.raw = raw
				for _, sel := range []int{0, 1} {
					for _, tt := range []readmodel.Thread{th, th2} {
						out, _ := m.boxLinesUpTo(tt, w-4, sel, commentCount(tt))
						// As the terminal counts: a glyph of ambiguous width (the data's,
						// kept) is two cells on a terminal that gets the ASCII set.
						width := func(l string) int {
							if ascii {
								return eastAsian.StringWidth(ansi.Strip(l))
							}
							return ansi.StringWidth(l)
						}
						for i, l := range out {
							if n := width(l); n > w-4 {
								t.Errorf("ascii=%v w=%d raw=%v sel=%d line %d is %d wide (> %d): %q", ascii, w, raw, sel, i, n, w-4, ansi.Strip(l))
							}
						}
						// The frames' lines: each is as wide as its frame's top line.
						var top int
						for _, l := range out {
							p := ansi.Strip(l)
							switch {
							case strings.HasPrefix(p, "╭") || strings.HasPrefix(p, "┏") || strings.HasPrefix(p, ".-") || strings.HasPrefix(p, "+="):
								top = width(l)
							case top > 0 && width(l) != top:
								t.Errorf("ascii=%v w=%d raw=%v sel=%d: line of %d cells in a frame of %d: %q", ascii, w, raw, sel, width(l), top, p)
							}
						}
					}
				}
			}
		}
	}
	useASCIIGlyphs(false)
}

// A text with every glyph of the table, cut at every width, never exceeds it counted East
// Asian; fit and padCells give exactly the width. The glyphs that are kept are the text's.
func TestASCIIGlyphsEveryGlyphEveryWidth(t *testing.T) {
	inASCII(t)
	var all strings.Builder
	for k := range glyphASCII {
		all.WriteString(k)
		all.WriteString("a")
	}
	s := all.String() + "日本語…"
	for w := 0; w <= 60; w++ {
		for name, got := range map[string]string{"cut": cut(s, w), "fit": fit(s, w), "pad": padCells(s, w)} {
			if n := eastAsian.StringWidth(got); n > w {
				t.Errorf("%s(w=%d) is %d wide counted East Asian: %q", name, w, n, got)
			}
			if name != "cut" && eastAsian.StringWidth(got) != w {
				t.Errorf("%s(w=%d) is %d wide, want w: %q", name, w, eastAsian.StringWidth(got), got)
			}
			if p := strings.TrimRight(strings.TrimSuffix(strings.TrimRight(got, " "), "..."), " "); !strings.HasPrefix(s, p) {
				t.Errorf("%s(w=%d) changed the text: %q", name, w, got)
			}
		}
		if got := fitStyled(s, w); eastAsian.StringWidth(got) > w {
			t.Errorf("fitStyled(w=%d) is %d wide: %q", w, eastAsian.StringWidth(got), got)
		}
	}
	if v := screenView(s).Content; v != s {
		t.Errorf("screenView changed the screen: %q", v)
	}
}

// fitStyled keeps the text's glyphs and counts them two cells: a short text is as wide as
// asked, as the terminal counts.
func TestASCIIGlyphsFitStyledKeeps(t *testing.T) {
	inASCII(t)
	got := fitStyled("a→b…●", 12)
	if !strings.HasPrefix(got, "a→b…●") || eastAsian.StringWidth(got) != 12 {
		t.Errorf("fitStyled = %q (%d wide)", got, eastAsian.StringWidth(got))
	}
}

// The current set is untouched by the table: the ASCII state does not leak out of a test.
func TestASCIIGlyphsDefaultIsCurrent(t *testing.T) {
	useASCIIGlyphs(false)
	if gl().ascii || gl().Round.TopLeft != "╭" || gl().Ellipsis != "…" || gl().Waiting != "…" {
		t.Errorf("the default set is not the current one: %+v", *gl())
	}
	if got := tMarkWaiting.In(i18n.Ja); !strings.HasPrefix(got, "…") {
		t.Errorf("an i18n text changed in the current set: %q", got)
	}
	if got := cut("abcdefghij", 6); got != "abcde…" {
		t.Errorf("cut = %q", got)
	}
	if n := cellWidth("a…─"); n != 3 {
		t.Errorf("cellWidth in the current set = %d", n)
	}
	useASCIIGlyphs(true)
	if got := tMarkWaiting.In(i18n.Ja); !strings.HasPrefix(got, "~") {
		t.Errorf("an i18n text in the ASCII set: %q", got)
	}
	if n := cellWidth("a…─"); n != 5 {
		t.Errorf("cellWidth in the ASCII set = %d", n)
	}
	useASCIIGlyphs(false)
	if got := tMarkWaiting.In(i18n.Ja); !strings.HasPrefix(got, "…") {
		t.Errorf("the i18n filter stayed: %q", got)
	}
}

// The probe: the answer's X at its edges, a late answer after the time is up, the question
// once more after the answer, the answer's other kinds, the env case not asking.
func TestGlyphProbeAttack(t *testing.T) {
	t.Cleanup(func() { useASCIIGlyphs(false) })
	for _, tc := range []struct {
		x     int
		ascii bool
	}{{0, false}, {1, false}, {2, true}, {3, true}, {80, true}, {-1, false}} {
		useASCIIGlyphs(false)
		p := withGlyphs(&probeModel{}, 0)
		p.Update(glyphAskMsg{})
		p.Update(tea.CursorPositionMsg{X: tc.x, Y: 1})
		if gl().ascii != tc.ascii {
			t.Errorf("X %d: ascii %v, want %v", tc.x, gl().ascii, tc.ascii)
		}
	}

	t.Run("answer before the question is the screen's", func(t *testing.T) {
		useASCIIGlyphs(false)
		inner := &probeModel{}
		p := withGlyphs(inner, 0)
		p.Update(tea.CursorPositionMsg{X: 2, Y: 1})
		if gl().ascii || len(inner.got) != 1 {
			t.Errorf("ascii %v, inner got %v", gl().ascii, inner.got)
		}
	})
	t.Run("late answer after timeout, then a second question is not asked", func(t *testing.T) {
		useASCIIGlyphs(false)
		inner := &probeModel{}
		p := withGlyphs(inner, 0)
		p.Update(glyphAskMsg{})
		_, cmd := p.Update(glyphTimeoutMsg{})
		if cmd == nil {
			t.Error("the screen is not drawn again after the time is up")
		}
		if _, cmd := p.Update(glyphAskMsg{}); cmd != nil {
			t.Error("asked again after the time was up")
		}
		p.Update(tea.CursorPositionMsg{X: 2, Y: 1})
		if gl().ascii {
			t.Error("a late answer changed the set")
		}
		if _, cmd := p.Update(glyphTimeoutMsg{}); cmd != nil {
			t.Error("a second timeout does something")
		}
	})
	t.Run("answer then second question and second answer", func(t *testing.T) {
		useASCIIGlyphs(false)
		inner := &probeModel{}
		p := withGlyphs(inner, 0)
		p.Update(glyphAskMsg{})
		p.Update(tea.CursorPositionMsg{X: 2, Y: 1})
		if !gl().ascii {
			t.Fatal("not ASCII after the first answer")
		}
		if _, cmd := p.Update(glyphAskMsg{}); cmd != nil {
			t.Error("asked a second time")
		}
		p.Update(tea.CursorPositionMsg{X: 1, Y: 1})
		if !gl().ascii {
			t.Error("a second answer changed the set back")
		}
		// The timeout after the answer is nothing.
		if _, cmd := p.Update(glyphTimeoutMsg{}); cmd != nil {
			t.Error("the timeout after the answer does something")
		}
	})
	t.Run("other messages go to the screen", func(t *testing.T) {
		inner := &probeModel{}
		p := withGlyphs(inner, 0)
		p.Update(glyphAskMsg{})
		p.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
		if len(inner.got) != 1 {
			t.Errorf("a key while the answer is awaited: %v", inner.got)
		}
	})
	t.Run("env: never asks, a stray ask is still not asked for width 1 or 2 by Init", func(t *testing.T) {
		for _, w := range []int{1, 2} {
			p := withGlyphs(&probeModel{}, w)
			if msgs := msgsOf(p.Init()); len(msgs) != 0 {
				t.Errorf("width %d: Init gave %v", w, msgs)
			}
		}
	})
	t.Run("env 1 forces the current set over an ASCII one", func(t *testing.T) {
		useASCIIGlyphs(true)
		withGlyphs(&probeModel{}, 1)
		if gl().ascii {
			t.Error("YUGAO_AMBIGUOUS_WIDTH=1 left the ASCII set")
		}
	})
	t.Run("env 0 leaves the set alone", func(t *testing.T) {
		useASCIIGlyphs(true)
		withGlyphs(&probeModel{}, 0)
		if !gl().ascii {
			t.Error("asking changed the set before the answer")
		}
	})
	t.Run("the question's timing", func(t *testing.T) {
		if glyphProbeWait <= 0 || glyphProbeDelay <= 0 || glyphProbeWait < glyphProbeDelay || glyphProbeWait > 10*time.Second {
			t.Errorf("delay %v wait %v", glyphProbeDelay, glyphProbeWait)
		}
	})
}
