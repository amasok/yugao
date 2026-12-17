package tui

// The glyphs the screens draw with (#208): the frames, the rules, the marks and the
// ellipsis come from one table here. Most of them are of East Asian Width Ambiguous: a
// terminal (or a multiplexer) set for East Asian text draws them two cells wide, while
// the layout counts them one, and every frame and rule is pushed out of line. Such a
// terminal gets the ASCII set instead, which has no glyph of ambiguous width; the
// others keep the current set.
//
// Which set is decided once when the TUI starts: YUGAO_AMBIGUOUS_WIDTH (1 or 2) when it is
// set, otherwise the terminal is asked (glyphProbe): a glyph of ambiguous width is
// written and the cursor's position asked for (CSI 6n); two cells moved means the ASCII
// set. A terminal that does not answer in time keeps the current set.

import (
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/env"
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

	// glyphText puts a text in the ASCII set (… becomes "...").
	glyphText = newGlyphReplacer(glyphASCII, "")
	// glyphCells puts a text in the ASCII set keeping every glyph one cell (… becomes "."):
	// for a screen already laid out, where nothing may get wider (screenView).
	glyphCells = newGlyphReplacer(glyphASCII, ".")
)

// waitingNames are the texts that name the mark of a thread awaiting the other side (the
// legends, the filter's tags, the help): their … is that mark (Waiting), not "...".
var waitingNames = []string{"…相手の返事待ち", "…awaiting them"}

func newGlyphReplacer(table map[string]string, ellipsis string) *strings.Replacer {
	pairs := make([]string, 0, 2*(len(table)+len(waitingNames)))
	// First: at one place, strings.Replacer takes the first pair that matches.
	for _, n := range waitingNames {
		pairs = append(pairs, n, makeGlyphs(true).Waiting+strings.TrimPrefix(n, "…"))
	}
	for k, v := range table {
		if k == "…" && ellipsis != "" {
			v = ellipsis
		}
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

// useASCIIGlyphs puts the ASCII set in use (true) or the current set (false).
func useASCIIGlyphs(ascii bool) {
	if ascii {
		glyphs.Store(glyphsASCII)
		return
	}
	glyphs.Store(glyphsCurrent)
}

// inGlyphs is s with the glyphs of the current set put in the set in use: the ASCII set's
// when it is in use (… becomes "..."), s as it is otherwise. A text is put through it
// before its width is counted (fit, cut, padCells).
func inGlyphs(s string) string {
	if !gl().ascii {
		return s
	}
	return glyphText.Replace(s)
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
