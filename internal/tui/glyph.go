package tui

// The glyphs the screens draw with (#208): the frames, the rules, the marks and the
// ellipsis come from one table here. Most of them are of East Asian Width Ambiguous: a
// terminal (or a multiplexer) set for East Asian text draws them two cells wide, while
// the layout counts them one, and every frame and rule is pushed out of line. Such a
// terminal gets the ASCII set instead, which has no glyph of ambiguous width; the
// others keep the current set. Only yugao's own glyphs change: the text it shows from
// outside keeps its glyphs, and the widths count them two cells (cellWidth).
//
// Which set is decided once when the TUI starts: YUGAO_AMBIGUOUS_WIDTH (1 or 2) when it is
// set, otherwise the terminal is asked (glyphProbe): a glyph of ambiguous width is
// written and the cursor's position asked for (CSI 6n); two cells moved means the ASCII
// set. A terminal that does not answer in time keeps the current set.

import (
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
)

// Edge is a frame's border: its four corners and its four sides.
type Edge struct {
	TopLeft, Top, TopRight          string
	Left, Right                     string
	BottomLeft, Bottom, BottomRight string
}

// glyphSet is one set of the glyphs the screens draw with.
type glyphSet struct {
	ascii bool

	Round  Edge // a comment's frame
	Heavy  Edge // the frame of the comment selected
	Square Edge // a box of choices (the ask box)

	Rule     string // ─ a line across, and the line of a frame
	Sep      string // │ between two panes, between columns
	SepFocus string // ┃ the edge of the pane the keys are on; a draft's bar
	Bar      string // ▌ the row selected; a quoted line
	ThinBar  string // ▏ the cursor drawn at the end of a one-line input
	Block    string // █ the cursor as a block; a scroll bar's thumb

	New      string // ● a new reply; you
	Other    string // ○ another person (GitHub); pending
	Agent    string // ◆ the agent
	Here     string // ▶ the item picked
	More     string // ▼ more below
	Full     string // ■ a step done
	Empty    string // □ a step not done
	Dot      string // · between the parts of a line
	Ellipsis string // … what was cut off
	Waiting  string // … the mark of a thread awaiting the other side: one cell in both sets

	RightArrow, LeftArrow, UpArrow, DownArrow string // → ← ↑ ↓
}

// glyphASCII is the table: each glyph of the current set, and what the ASCII set draws for
// it. The ASCII set is made from it, and text holding the current set's glyphs (the
// i18n texts, the Markdown drawn) is put in the ASCII set with it.
var glyphASCII = map[string]string{
	"╭": ".", "╮": ".", "╰": "'", "╯": "'", "─": "-", "│": "|",
	"┏": "+", "┓": "+", "┗": "+", "┛": "+", "━": "=", "┃": "#",
	"┌": ".", "┐": ".", "└": "'", "┘": "'",
	"▌": ">", "▏": "|", "█": "#",
	"●": "*", "○": "o", "◆": "@", "▶": ">", "▼": "v", "■": "#", "□": "-", "·": "-",
	"…": "...",
	"→": ">", "←": "<", "↑": "^", "↓": "v",
	// Not drawn by the screens' code, but in their texts and in the Markdown drawn.
	"–": "-", "—": "-", "ⓘ": "i", "•": "*",
}

// makeGlyphs is the current set (ascii false) or the ASCII set.
func makeGlyphs(ascii bool) *glyphSet {
	g := func(s string) string {
		if !ascii {
			return s
		}
		return glyphASCII[s]
	}
	edge := func(tl, t, tr, l, r, bl, b, br string) Edge {
		return Edge{TopLeft: g(tl), Top: g(t), TopRight: g(tr), Left: g(l), Right: g(r),
			BottomLeft: g(bl), Bottom: g(b), BottomRight: g(br)}
	}
	s := &glyphSet{
		ascii:  ascii,
		Round:  edge("╭", "─", "╮", "│", "│", "╰", "─", "╯"),
		Heavy:  edge("┏", "━", "┓", "┃", "┃", "┗", "━", "┛"),
		Square: edge("┌", "─", "┐", "│", "│", "└", "─", "┘"),

		Rule: g("─"), Sep: g("│"), SepFocus: g("┃"), Bar: g("▌"), ThinBar: g("▏"), Block: g("█"),

		New: g("●"), Other: g("○"), Agent: g("◆"), Here: g("▶"), More: g("▼"),
		Full: g("■"), Empty: g("□"), Dot: g("·"), Ellipsis: g("…"), Waiting: "…",

		RightArrow: g("→"), LeftArrow: g("←"), UpArrow: g("↑"), DownArrow: g("↓"),
	}
	if ascii {
		s.Waiting = "~" // in a column of one cell, where "..." does not fit
	}
	return s
}

var (
	glyphsCurrent = makeGlyphs(false)
	glyphsASCII   = makeGlyphs(true)

	// glyphText puts a text of yugao's own in the ASCII set (… becomes "..."): the i18n
	// texts go through it (i18n.SetGlyphFilter) while the ASCII set is in use. What comes
	// from outside (a diff, a comment, a title, a path) never does.
	glyphText = newGlyphReplacer(glyphASCII)
)

// waitingNames are the texts that name the mark of a thread awaiting the other side (the
// legends, the filter's tags, the help): their … is that mark (Waiting), not "...".
var waitingNames = []string{"…相手の返事待ち", "…awaiting them"}

func newGlyphReplacer(table map[string]string) *strings.Replacer {
	pairs := make([]string, 0, 2*(len(table)+len(waitingNames)))
	// First: at one place, strings.Replacer takes the first pair that matches.
	for _, n := range waitingNames {
		pairs = append(pairs, n, makeGlyphs(true).Waiting+strings.TrimPrefix(n, "…"))
	}
	for k, v := range table {
		pairs = append(pairs, k, v)
	}
	return strings.NewReplacer(pairs...)
}

// glyphs is the set in use: the current set until the terminal or YUGAO_AMBIGUOUS_WIDTH
// says otherwise. It is the process's: there is one terminal.
var glyphs atomic.Pointer[glyphSet]

func init() { glyphs.Store(glyphsCurrent) }

// gl is the set in use.
func gl() *glyphSet { return glyphs.Load() }

// useASCIIGlyphs puts the ASCII set in use (true) or the current set (false): the set's
// glyphs, the i18n texts' glyphs (i18n.SetGlyphFilter) and the widths (cellWidth).
func useASCIIGlyphs(ascii bool) {
	if ascii {
		glyphs.Store(glyphsASCII)
		i18n.SetGlyphFilter(glyphText.Replace)
		return
	}
	glyphs.Store(glyphsCurrent)
	i18n.SetGlyphFilter(nil)
}

// The widths (#208). Only yugao's own glyphs are put in the ASCII set; what comes from
// outside (a diff, a comment, a title, a path) is shown as it is, its glyphs of ambiguous
// width (… → ● ─) too: a review shows the text it reviews. So while the ASCII set is in
// use (the terminal draws those glyphs two cells wide), the widths count them two cells,
// as the terminal does, and the lines are cut, padded and wrapped to that count. With the
// current set they are ansi's (one cell). Every width of the screens is counted here.

// ambiguousTwo is whether a glyph of ambiguous width counts two cells: the ASCII set is in
// use.
func ambiguousTwo() bool { return gl().ascii }

// cellTok is a piece of a text: one escape sequence or control character (w 0), or one
// grapheme cluster with the cells it takes.
type cellTok struct {
	s string
	w int
}

// cellToks cuts s into its pieces, a glyph of ambiguous width counted two cells.
func cellToks(s string) []cellTok {
	var out []cellTok
	var state byte
	for len(s) > 0 {
		seq, w, n, st := ansi.DecodeSequence(s, state, nil)
		state = st
		if n <= 0 {
			seq, w, n = s[:1], 0, 1
		}
		if w == 1 && seq[0] >= utf8.RuneSelf {
			if r, _ := utf8.DecodeRuneInString(seq); runewidth.IsAmbiguousWidth(r) {
				w = 2
			}
		}
		out = append(out, cellTok{s: seq, w: w})
		s = s[n:]
	}
	return out
}

// isEscape is whether a piece is an escape sequence (kept where a text is cut, so that its
// styles are closed).
func (t cellTok) isEscape() bool {
	return t.s[0] == ansi.ESC || (len(t.s) > 1 && t.s[0] >= 0x80 && t.s[0] < 0xC0)
}

// cellWidth is how many cells s takes on the terminal, its escape sequences not counted.
func cellWidth(s string) int {
	if !ambiguousTwo() {
		return ansi.StringWidth(s)
	}
	n := 0
	for _, t := range cellToks(s) {
		n += t.w
	}
	return n
}

// truncCells is s cut to w cells, tail (counted in w) where it was cut: ansi.Truncate,
// with cellWidth's count.
func truncCells(s string, w int, tail string) string {
	if !ambiguousTwo() {
		return ansi.Truncate(s, w, tail)
	}
	if cellWidth(s) <= w {
		return s
	}
	w -= cellWidth(tail)
	if w < 0 {
		return ""
	}
	var b strings.Builder
	cur, cutOff := 0, false
	for _, t := range cellToks(s) {
		if cutOff {
			if t.isEscape() {
				b.WriteString(t.s)
			}
			continue
		}
		if t.w > 0 && cur+t.w > w {
			cutOff = true
			b.WriteString(tail)
			continue
		}
		cur += t.w
		b.WriteString(t.s)
	}
	return b.String()
}

// hardwrapCells is s broken into lines of at most w cells, anywhere in a word:
// ansi.Hardwrap, with cellWidth's count.
func hardwrapCells(s string, w int, preserveSpace bool) string {
	if !ambiguousTwo() {
		return ansi.Hardwrap(s, w, preserveSpace)
	}
	if w < 1 {
		return s
	}
	var b strings.Builder
	cur, forced := 0, false
	for _, t := range cellToks(s) {
		if t.s == "\n" {
			b.WriteByte('\n')
			cur, forced = 0, false
			continue
		}
		if t.w > 0 && cur > 0 && cur+t.w > w {
			b.WriteByte('\n')
			cur, forced = 0, true
		}
		if t.w > 0 && cur == 0 && forced && !preserveSpace && strings.TrimSpace(t.s) == "" {
			continue
		}
		if t.w > 0 {
			forced = false
		}
		b.WriteString(t.s)
		cur += t.w
	}
	return b.String()
}

// wrapCells is s broken into lines of at most w cells, at the spaces where it can and
// anywhere in a word that is longer than a line (ansi.Wrap, then hardwrapCells).
func wrapCells(s string, w int) string {
	return hardwrapCells(ansi.Wrap(s, w, ""), w, true)
}

// fitLines is lines drawn by another (the Markdown, glamour, counting one cell for each
// glyph) kept to w cells: a line wider than w by its trailing spaces only loses them, any
// other is broken. With the current set the lines are as they are.
func fitLines(lines []string, w int) []string {
	if !ambiguousTwo() {
		return lines
	}
	var out []string
	for _, l := range lines {
		switch {
		case cellWidth(l) <= w:
			out = append(out, l)
		case cellWidth(strings.TrimRight(ansi.Strip(l), " ")) <= w:
			out = append(out, truncCells(l, w, ""))
		default:
			out = append(out, strings.Split(hardwrapCells(l, w, true), "\n")...)
		}
	}
	return out
}

// AmbiguousWidthEnv is the environment variable that says how wide the terminal draws a
// glyph of ambiguous width: 1 or 2 (anything else: ask the terminal).
const AmbiguousWidthEnv = "YUGAO_AMBIGUOUS_WIDTH"

// AmbiguousWidth is YUGAO_AMBIGUOUS_WIDTH read from e: 1 or 2, 0 when it is not set or is
// neither (the terminal is asked).
func AmbiguousWidth(e env.Env) int {
	if e == nil {
		return 0
	}
	v, _ := e.Lookup(AmbiguousWidthEnv)
	switch strings.TrimSpace(v) {
	case "1":
		return 1
	case "2":
		return 2
	}
	return 0
}

// The question to the terminal: the cursor saved, put at the start of the second line (on
// the first, the answer reads as a modified F3 too), a glyph of ambiguous width written,
// the cursor's position asked for, the cursor put back. The screen is drawn again once
// the answer comes (or does not).
const glyphProbeSeq = "\x1b7" + "\x1b[2;1H" + "─" + "\x1b[6n" + "\x1b8"

// glyphProbeDelay is how long after the start the terminal is asked: after the first frame
// is written, so that the glyph goes to the screen the TUI draws on (the alternate one),
// not to the shell's.
const glyphProbeDelay = 150 * time.Millisecond

// glyphProbeWait is how long the answer is waited for after the question.
const glyphProbeWait = 2 * time.Second

type (
	glyphAskMsg     struct{} // ask the terminal now
	glyphTimeoutMsg struct{} // the answer did not come in time
)

// glyphProbe runs a screen (the model it holds) with the set decided: by width (1 or 2),
// or by asking the terminal (0).
type glyphProbe struct {
	tea.Model
	width   int
	pending bool // the question was asked and its answer is waited for
	asked   bool // the question was asked (it is asked once)
}

// withGlyphs is m run with the set decided by width (AmbiguousWidth's value).
func withGlyphs(m tea.Model, width int) *glyphProbe {
	switch width {
	case 1:
		useASCIIGlyphs(false)
	case 2:
		useASCIIGlyphs(true)
	}
	return &glyphProbe{Model: m, width: width}
}

func (p *glyphProbe) Init() tea.Cmd {
	cmd := p.Model.Init()
	if p.width == 1 || p.width == 2 {
		return cmd
	}
	return tea.Batch(cmd, tea.Tick(glyphProbeDelay, func(time.Time) tea.Msg { return glyphAskMsg{} }))
}

func (p *glyphProbe) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case glyphAskMsg:
		if p.asked {
			return p, nil
		}
		p.asked, p.pending = true, true
		return p, tea.Batch(tea.Raw(glyphProbeSeq),
			tea.Tick(glyphProbeWait, func(time.Time) tea.Msg { return glyphTimeoutMsg{} }))
	case glyphTimeoutMsg:
		if p.pending {
			p.pending = false
			return p, tea.ClearScreen // the glyph written is drawn over
		}
		return p, nil
	case tea.CursorPositionMsg:
		// The answer is on the second line (Y 1): a modified F3 pressed meanwhile reads
		// as a report on the first, and is not taken for it.
		if p.pending && msg.Y == 1 {
			p.pending = false
			useASCIIGlyphs(ambiguousWide(msg))
			return p, tea.ClearScreen
		}
	}
	m, cmd := p.Model.Update(msg)
	p.Model = m
	return p, cmd
}

// ambiguousWide is whether the answer to glyphProbeSeq says the glyph took two cells: it
// was written at the first column (X 0), so the cursor is at X 2 after it.
func ambiguousWide(pos tea.CursorPositionMsg) bool { return pos.X >= 2 }
