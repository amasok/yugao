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
	"slices"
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
	Tee      string // ├ a row of a stack between two others (dash_stack.go); a bracket (side_gutter.go)
	TeeLeft  string // ┤ in the gutter between the sides of the diff (side_gutter.go), as the next four
	TeeDown  string // ┬
	TeeUp    string // ┴
	Under    string // ▁ the lower edge of a row
	Over     string // ▔ the upper edge of a row
	Cont     string // » in the place of the number, the rest of a line folded
	Loose    string // ┆ a stack's joint that is only a base naming the lower head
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
	Unfold   string // ▾ a thread open under a diff's line
	Folded   string // ▸ a thread folded to one line
	RangeBar string // ▍ the lines of a range thread, beside their numbers
	Unread   string // ✉ the agents' words not read (agent-watch design-status.md 11.3)
	Awaiting string // ⏳ waiting for the agent's answer
	Draft    string // ✎ a proposal of an artifact, not on GitHub yet (artifacts.go)

	RightArrow, LeftArrow, UpArrow, DownArrow string // → ← ↑ ↓
}

// glyphASCII is the table: each glyph of the current set, and what the ASCII set draws for
// it. The ASCII set is made from it, and text holding the current set's glyphs (the
// i18n texts, the Markdown drawn) is put in the ASCII set with it.
var glyphASCII = map[string]string{
	"╭": ".", "╮": ".", "╰": "'", "╯": "'", "─": "-", "│": "|",
	"┏": "+", "┓": "+", "┗": "+", "┛": "+", "━": "=", "┃": "#",
	"┌": ".", "┐": ".", "└": "'", "┘": "'", "├": "+", "┆": ":",
	"┤": "+", "┬": "+", "┴": "+", "▁": "_", "▔": "'", "»": ">",
	"▌": ">", "▏": "|", "█": "#",
	"●": "*", "○": "o", "◆": "@", "▶": ">", "▼": "v", "■": "#", "□": "-", "·": "-",
	"…": "...", "⋯": "...",
	"▾": "v", "▸": ">", "▍": "|",
	"→": ">", "←": "<", "↑": "^", "↓": "v",
	"✉": "m", "⏳": "w", "✎": "+",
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

		Rule: g("─"), Sep: g("│"), Tee: g("├"), Loose: g("┆"), SepFocus: g("┃"), Bar: g("▌"), ThinBar: g("▏"), Block: g("█"),
		TeeLeft: g("┤"), TeeDown: g("┬"), TeeUp: g("┴"), Under: g("▁"), Over: g("▔"), Cont: g("»"),

		New: g("●"), Other: g("○"), Agent: g("◆"), Here: g("▶"), More: g("▼"),
		Full: g("■"), Empty: g("□"), Dot: g("·"), Ellipsis: g("…"), Waiting: "…",
		Unfold: g("▾"), Folded: g("▸"), RangeBar: g("▍"), Unread: g("✉"), Awaiting: g("⏳"), Draft: g("✎"),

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
// Read when the package starts, before any glyph filter is set: the texts as written.
var waitingNames = []string{tMarkWaiting.In(i18n.Ja), tMarkWaiting.In(i18n.En),
	tMarkAgentWaiting.In(i18n.Ja), tMarkAgentWaiting.In(i18n.En),
	tShortWaiting.In(i18n.Ja), tShortWaiting.In(i18n.En), tShortAgentWaiting.In(i18n.Ja), tShortAgentWaiting.In(i18n.En)}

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

// own is s, a text of yugao's own written in the code (one not moved to i18n yet), with its
// glyphs in the set in use: never pass it a text from outside. TestNoGlyphLiterals finds
// a glyph of ambiguous width written in the code without it.
func own(s string) string {
	if !gl().ascii {
		return s
	}
	return glyphText.Replace(s)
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

// nextCell is the first piece of s: one escape sequence or control character (w 0), or one
// grapheme cluster with the cells it takes, a glyph of ambiguous width two. n is its
// length in bytes (at least 1). Nothing is allocated: a screen's lines go through here at
// every frame.
func nextCell(s string, state byte) (seq string, w, n int, next byte) {
	if state == 0 && len(s) > 1 && s[0] >= ' ' && s[0] < 0x7f && s[1] >= utf8.RuneSelf {
		// (What follows may make a wide one of it, as in a keycap 1️⃣: DecodeSequence
		// takes the letter alone, one cell, and StringWidth the whole.)
		if seq, w = ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth); w > 1 {
			return seq, w, len(seq), 0
		}
	}
	seq, w, n, next = ansi.DecodeSequence(s, state, nil)
	if n <= 0 {
		return s[:1], 0, 1, 0
	}
	if w == 1 && seq[0] >= utf8.RuneSelf {
		if r, _ := utf8.DecodeRuneInString(seq); runewidth.IsAmbiguousWidth(r) {
			w = 2
		}
	}
	return seq, w, n, next
}

// nextDrawn is nextCell with the cells cellWidth counts: a glyph of ambiguous width is two
// with the ASCII set alone.
func nextDrawn(s string, state byte) (w, n int, next byte) {
	seq, w, n, next := nextCell(s, state)
	if w > 1 && !ambiguousTwo() {
		w = ansi.StringWidth(seq)
	}
	return w, n, next
}

// clustersWhole is whether the terminal said it draws a cluster of several runes (👍🏽, a
// family) as one (mode 2027), as cellWidth counts. Until then such a cluster may be drawn as
// wide as its runes put together, which is how Bubble Tea then counts it too.
var clustersWhole atomic.Bool

// useClusters takes the terminal's answer on mode 2027, as Bubble Tea does. Called where the
// screens are updated (glyphProbe).
func useClusters(msg tea.ModeReportMsg) {
	if msg.Mode == ansi.ModeUnicodeCore &&
		(msg.Value == ansi.ModeReset || msg.Value == ansi.ModeSet || msg.Value == ansi.ModePermanentlySet) {
		clustersWhole.Store(true)
	}
}

// clusterMost is the most cells the runes of a cluster take for it to be one letter to a
// reader (a family is 8, a couple of two skin tones 11). One of more is text run together: it
// is counted by its runes on every terminal, and broken between them (hardwrapBy).
const clusterMost = 16

// nextWidest is nextCell with the most cells the terminal may draw: what has something to
// its right that must not be pushed off the screen is counted with it.
func nextWidest(s string, state byte) (w, n int, next byte) {
	w, n, next = nextDrawn(s, state)
	if _, first := utf8.DecodeRuneInString(s); n > first && s[0] != ansi.ESC {
		if runes := runesCells(s[:n]); runes > clusterMost || !clustersWhole.Load() {
			w = max(w, runes)
		}
	}
	return w, n, next
}

// runesCells is how many cells the runes of cluster s take, each drawn alone.
func runesCells(s string) int {
	total := ansi.StringWidthWc(s)
	if !ambiguousTwo() {
		return total
	}
	each := 0
	for _, r := range s {
		each += runeCells(r)
	}
	return max(total, each)
}

// runeCells is how many cells r takes, drawn alone.
func runeCells(r rune) int {
	if ambiguousTwo() && runewidth.IsAmbiguousWidth(r) && ansi.StringWidthWc(string(r)) == 1 {
		return 2
	}
	return ansi.StringWidthWc(string(r))
}

// fitWidest is s, as drawn in w cells (fitStyled), in no more than them however the terminal
// counts: it loses the spaces at its end first, and is cut with … when they are not enough.
func fitWidest(s string, w int) string {
	total, text := 0, 0 // (text: without the spaces at the end)
	var state byte
	for i := 0; i < len(s); {
		cw, n, st := nextWidest(s[i:], state)
		if total += cw; cw > 0 && s[i:i+n] != " " {
			text = total
		}
		i, state = i+n, st
	}
	if total <= w {
		return s
	}
	room, tail := w, ""
	if text > w {
		tail = gl().Ellipsis
		room = max(w-cellWidth(tail), 0)
	}
	var b strings.Builder
	at, cut := 0, false
	state = 0
	for i := 0; i < len(s); {
		cw, n, st := nextWidest(s[i:], state)
		if !cut && at+cw > room {
			cut = true
			b.WriteString(tail)
			at += cellWidth(tail)
		}
		if !cut || s[i] == ansi.ESC {
			b.WriteString(s[i : i+n]) // (past the cut, what ends the styles)
			if !cut {
				at += cw
			}
		}
		i, state = i+n, st
	}
	return b.String() + strings.Repeat(" ", max(w-at, 0))
}

// plainASCII is whether s has no byte outside ASCII: no glyph of ambiguous width, so ansi
// counts it as the terminal does.
func plainASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// cellWidth is how many cells s takes on the terminal, its escape sequences not counted.
func cellWidth(s string) int {
	if !ambiguousTwo() || plainASCII(s) {
		return ansi.StringWidth(s)
	}
	total := 0
	var state byte
	for len(s) > 0 {
		_, w, n, st := nextCell(s, state)
		state, total, s = st, total+w, s[n:]
	}
	return total
}

// fitStyled is s (which may carry styles) cut or padded to w cells.
func fitStyled(s string, w int) string {
	if cellWidth(s) > w {
		return truncCells(s, w, gl().Ellipsis)
	}
	return s + strings.Repeat(" ", w-cellWidth(s))
}

// truncCells is s cut to w cells, tail (counted in w) where it was cut: ansi.Truncate,
// with cellWidth's count. It reads s only as far as w cells, and past the cut it only looks
// for the escape sequences to keep (the styles closed).
func truncCells(s string, w int, tail string) string {
	if !ambiguousTwo() || (plainASCII(s) && plainASCII(tail)) {
		// (It counts a keycap, 1️⃣, one cell, and leaves what is then too wide.)
		if cut := ansi.Truncate(s, w, tail); plainASCII(s) || cellWidth(cut) <= max(w, 0) {
			return cut
		}
	}
	if s == "" {
		return s
	}
	room := w - cellWidth(tail)
	cut, cur := -1, 0 // cut: where the text kept ends, once it is known to be cut
	var state byte
	for i := 0; i < len(s); {
		cw, n, st := nextDrawn(s[i:], state)
		state = st
		if cur+cw > w {
			if cut < 0 {
				cut = i
			}
			break
		}
		cur += cw
		if cur > room && cut < 0 {
			cut = i // the piece fits in w but not with the tail
		}
		i += n
		if i == len(s) {
			return s // all of it fits in w
		}
	}
	if room < 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(s[:cut])
	b.WriteString(tail)
	for rest := s[cut:]; ; {
		j := strings.IndexByte(rest, ansi.ESC)
		if j < 0 {
			break
		}
		seq, _, n, _ := ansi.DecodeSequence(rest[j:], 0, nil)
		if n <= 0 {
			break
		}
		b.WriteString(seq)
		rest = rest[j+n:]
	}
	return b.String()
}

// hardwrapCells is s broken into lines of at most w cells, anywhere in a word:
// ansi.Hardwrap, with cellWidth's count.
func hardwrapCells(s string, w int, preserveSpace bool) string {
	if !ambiguousTwo() || plainASCII(s) {
		// (It counts a keycap, 1️⃣, one cell, and leaves lines that are then too wide.)
		if !hasKeycap(s) {
			return ansi.Hardwrap(s, w, preserveSpace)
		}
	}
	return hardwrapBy(s, w, preserveSpace, nextDrawn)
}

// hasKeycap reports whether a letter of ASCII in s is made two cells wide by what follows it
// (1️⃣): the one thing ansi cuts and breaks by another count than StringWidth's.
func hasKeycap(s string) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i] < utf8.RuneSelf && s[i+1] >= utf8.RuneSelf {
			if _, w, _, _ := nextCell(s[i:], 0); w > 1 {
				return true
			}
		}
	}
	return false
}

// hardwrapWidest is lines each broken to w cells however the terminal counts (nextWidest):
// the spaces at the end of one are left out first.
func hardwrapWidest(lines []string, w int) []string {
	if w < 1 || !slices.ContainsFunc(lines, func(l string) bool { return widestCells(l) > w }) {
		return lines
	}
	var out []string
	for _, l := range lines {
		if widestCells(strings.TrimRight(ansi.Strip(l), " ")) <= w {
			out = append(out, fitWidest(l, w))
			continue
		}
		out = append(out, keepStyle(strings.Split(hardwrapBy(l, w, true, nextWidest), "\n"))...)
	}
	return out
}

// widestCells is cellWidth with nextWidest's count.
func widestCells(s string) int {
	if plainASCII(s) {
		return ansi.StringWidth(s)
	}
	total := 0
	var state byte
	for len(s) > 0 {
		w, n, st := nextWidest(s, state)
		state, total, s = st, total+w, s[n:]
	}
	return total
}

// hardwrapBy is hardwrapCells with the count of next. A cluster wider than a line is broken
// between its runes, one that fits never is.
func hardwrapBy(s string, w int, preserveSpace bool, next func(string, byte) (int, int, byte)) string {
	if w < 1 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + len(s)/max(w, 1) + 1)
	cur, forced := 0, false
	var state byte
	for len(s) > 0 {
		cw, n, st := next(s, state)
		seq := s[:n]
		state, s = st, s[n:]
		if seq == "\n" {
			b.WriteByte('\n')
			cur, forced = 0, false
			continue
		}
		if _, first := utf8.DecodeRuneInString(seq); cw > w && n > first {
			for _, r := range seq {
				rw := runeCells(r)
				if rw > 0 && cur > 0 && cur+rw > w {
					b.WriteByte('\n')
					cur = 0
				}
				b.WriteRune(r)
				cur += rw
			}
			forced = false
			continue
		}
		if cw > 0 && cur > 0 && cur+cw > w {
			b.WriteByte('\n')
			cur, forced = 0, true
		}
		if cw > 0 && cur == 0 && forced && !preserveSpace && strings.TrimSpace(seq) == "" {
			continue
		}
		if cw > 0 {
			forced = false
		}
		b.WriteString(seq)
		cur += cw
	}
	return b.String()
}

// wrapCells is s broken into lines of at most w cells, at the spaces where it can and
// anywhere in a word that is longer than a line (ansi.Wrap, then hardwrapCells).
func wrapCells(s string, w int) string {
	wrapped := ansi.Wrap(s, w, "")
	if strings.Contains(wrapped, "\n\ufe0f") || strings.Contains(wrapped, "\n\u20e3") {
		// (It counts a keycap, 1️⃣, by its letter and the rest apart, and broke it there.)
		wrapped = wrapKeycaps(s, w)
	}
	return hardwrapCells(wrapped, w, true)
}

// wrapKeycaps is ansi.Wrap of s with each letter of ASCII that what follows it makes wide
// (1️⃣) as one letter of its width.
func wrapKeycaps(s string, w int) string {
	in := map[rune]bool{}
	for _, r := range s {
		in[r] = true
	}
	stand := '一' // (a wide letter that is not in s)
	for in[stand] {
		stand++
	}
	var b strings.Builder
	var caps []string
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf && i+1 < len(s) && s[i+1] >= utf8.RuneSelf {
			if seq, cw, n, _ := nextCell(s[i:], 0); cw > 1 {
				caps = append(caps, seq)
				b.WriteRune(stand)
				i += n
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	var out strings.Builder
	for _, r := range ansi.Wrap(b.String(), w, "") {
		if r == stand && len(caps) > 0 {
			out.WriteString(caps[0])
			caps = caps[1:]
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

// fitLines is lines drawn by another (the Markdown, glamour, counting one cell for each
// glyph) kept to w cells: a line wider than w by its trailing spaces only loses them, any
// other is broken. With the current set the lines are as they are but for a keycap (1️⃣),
// which the other counts one cell too.
func fitLines(lines []string, w int) []string {
	if !ambiguousTwo() && !slices.ContainsFunc(lines, hasKeycap) {
		return lines
	}
	var out []string
	for _, l := range lines {
		switch {
		case cellWidth(l) <= w, !ambiguousTwo() && !hasKeycap(l):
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
	case tea.ColorProfileMsg:
		useColorDepth(msg) // (here for both screens there are to run, diff_color.go)
	case tea.ModeReportMsg:
		useClusters(msg)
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
