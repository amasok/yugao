package tui

// The colours of the diff's code (#432, openspec/changes/archive/2026-12-26-diff-reading design-color.md), on a
// terminal of 24 bits of colour alone: a line added or removed is told by its ground, its
// letters by what they are in the code. On every other terminal a line is drawn as
// renderRowIn always did, to the byte, but for the words that changed in it (diff_words.go):
// they are underlined there, and on a ground of their own here.
//
// The diff is on the screen at once, with the grounds; the file on it is read and its code
// told apart behind it (code_lexer.go), and the letters take their colours when that is done.
// Nothing moves then: the colours are put on when a row is drawn, on the text it already has.

import (
	"context"
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/codelex"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// codeKeep is how many files' colours are kept.
const codeKeep = 8

// codeState are the colours read of the diffs' files (Model.code).
type codeState struct {
	kept []codeKept // the one read last at the end
	busy codeTicket // the reading that runs (its key "": none)
	n    int64      // counts the readings
	stop context.CancelFunc

	pieces codePieces // those of the other screens (code_piece.go)
}

// codeKept are the colours of the file key (spans nil: it took too long).
type codeKept struct {
	key   string
	spans codeSpans
}

// codeTicket is a reading: its file, and its number (a file left and come back to is read
// again).
type codeTicket struct {
	key string
	n   int64
}

type (
	codeSpansMsg  = late.Reply[codeTicket, codeSpansRead]
	codeSpansRead struct {
		spans codeSpans
		end   codeEnd
	}
)

// codeFileKey is what the colours of f, a file of the diff sd, are kept by: its two sides
// ("": it has none to read).
func codeFileKey(sd *readmodel.Diff, f *readmodel.DiffFile) string {
	if sd == nil || f == nil || f.PathAltered || f.Binary || len(f.Hunks) == 0 || !codelex.Knows(f.Path.String()) && !codelex.Knows(f.OldPath.String()) {
		return ""
	}
	return strings.Join([]string{sd.BaseOID, sd.HeadOID, f.Status, f.OldPath.String(), f.Path.String()}, "\x00")
}

// lexer is what tells the code apart (one for the whole TUI, given by the cross-repo view).
func (m *Model) lexer() *codeLexer {
	if m.opt.codeLexer == nil {
		m.opt.codeLexer = newCodeLexer()
	}
	return m.opt.codeLexer
}

// codeCmd starts the reading of the colours of the file on the diff's screen, when they are
// not kept, and stops the one of a file left.
func (m *Model) codeCmd() tea.Cmd {
	if th().code == nil {
		return nil
	}
	st, f := &m.code, m.diffFile()
	key := codeFileKey(m.shown(), f)
	if st.busy.key != "" {
		if st.busy.key == key {
			return nil
		}
		st.stop()
		st.busy = codeTicket{}
	}
	if key == "" || !onTop[*diffView](m) || m.codeKept(key) != nil || !m.lexer().takes(key) {
		return nil
	}
	if lineCount(f) > largeLines && !m.dview.open[m.rowsKey(f)] {
		return nil // (its lines are not on the screen)
	}
	st.n++
	st.busy = codeTicket{key: key, n: st.n}
	ctx, stop := context.WithCancel(m.ctx)
	st.stop = stop
	in := app.DiffInput{Change: m.changeID, Range: m.dview.rng.mode, Path: f.Path.String()}
	if in.Range == app.RangeThread {
		in.Thread = m.dview.rng.thread
	}
	q, x, busy, file := m.opt.Query, m.lexer(), st.busy, *f
	base, head := m.shown().BaseOID, m.shown().HeadOID
	return func() tea.Msg {
		var text readmodel.FileText
		if q != nil {
			// Not read, or of other commits than the diff on the screen: told from the hunks.
			if got, err := q.FileText(ctx, me, in); err == nil && got.BaseOID == base && got.HeadOID == head {
				text = got
			}
		}
		spans, end := x.run(ctx, key, func(ctx context.Context) codeSpans { return x.spansOf(ctx, &file, text) })
		return late.Of(busy, codeSpansRead{spans: spans, end: end})
	}
}

// gotCodeSpans keeps the colours read, unless another reading was started since.
func (m *Model) gotCodeSpans(msg codeSpansMsg) {
	st := &m.code
	read, ok := msg.Take(late.At(st.busy).If(st.busy.key != ""))
	if !ok {
		return
	}
	key := st.busy.key
	st.stop()
	st.busy = codeTicket{}
	if read.end != codeDone && read.end != codeLate {
		return
	}
	st.kept = append(st.kept, codeKept{key: key, spans: read.spans})
	if n := len(st.kept) - codeKeep; n > 0 {
		st.kept = slices.Delete(st.kept, 0, n)
	}
}

// codeKept are the colours kept of the file key (nil: none).
func (m *Model) codeKept(key string) *codeKept {
	for i := range m.code.kept {
		if m.code.kept[i].key == key {
			return &m.code.kept[i]
		}
	}
	return nil
}

// codeRowOf is r, a line of the diff on the screen, with what its colours are drawn from.
func (m *Model) codeRowOf(r row) row {
	if th().code == nil {
		return r
	}
	r.coded = true
	k := m.codeKept(codeFileKey(m.shown(), m.diffFile()))
	if k != nil && r.hunk >= 0 && r.hunk < len(k.spans) && r.codeAt >= 0 && r.codeAt < len(k.spans[r.hunk]) {
		r.spans = k.spans[r.hunk][r.codeAt]
	}
	return r
}

// codeGround is the ground of a line: one of them, the first that holds in the order of
// design.md 4 章 (the matches of a search are drawn over it).
type codeGround int

const (
	onPanelGround codeGround = iota
	onAddGround
	onDelGround
	onSelectGround // the range of V
	onLineGround   // a line an agent pointed at
	// Under the words that changed in a line added or removed, its other letters on the
	// line's own; the letters on these are in the text's colour alone.
	onAddWordGround
	onDelWordGround
	codeGrounds
)

func groundOf(r row, selected bool) codeGround {
	switch {
	case selected:
		return onSelectGround
	case r.pointed:
		return onLineGround
	case isPair(r.line): // (changed in spaces only: as a line that did not change)
		return onPanelGround
	case r.line.Kind == "add":
		return onAddGround
	case r.line.Kind == "del":
		return onDelGround
	}
	return onPanelGround
}

// codeInk is the colour of letters: a codelex.Kind, or one of those here.
type codeInk int

const (
	inkText codeInk = 0
	inkAdd  codeInk = iota + codeInk(codelex.Name)
	inkDel
	inkMuted
	codeInks
)

// codeLook is the escape sequences the code is drawn with (theme.code).
type codeLook struct {
	seq    [codeGrounds][codeInks]string // "" the terminal's as it is (the panel's own)
	bold   [codeGrounds][codeInks]string
	ground [codeGrounds]color.Color // nil: the panel's
	fg     color.Color              // the letters' on the panel
}

func newCodeLook(p palette) *codeLook {
	l := &codeLook{fg: p.Fg, ground: [codeGrounds]color.Color{nil, p.AddBg, p.DelBg, p.Select, p.Line, p.AddWord, p.DelWord}}
	inks := [codeInks]color.Color{inkText: p.Fg, codeInk(codelex.Keyword): p.Keyword, codeInk(codelex.String): p.String,
		codeInk(codelex.Number): p.Number, codeInk(codelex.Comment): p.Comment, codeInk(codelex.Name): p.Name,
		inkAdd: p.Add, inkDel: p.Del, inkMuted: p.Muted}
	for g, bg := range l.ground {
		for i, fg := range inks {
			s := ansi.Style{}
			if bg != nil {
				s = s.BackgroundColor(bg)
			}
			if bg != nil || codeInk(i) != inkText {
				s = s.ForegroundColor(fg)
				l.seq[g][i] = s.String()
			}
			l.bold[g][i] = s.Bold().String()
		}
	}
	return l
}

// paint is s in the ink on the ground g.
func (l *codeLook) paint(g codeGround, ink codeInk, s string) string {
	on := l.seq[g][ink]
	if on == "" || s == "" {
		return s
	}
	return on + s + "\x1b[m"
}

// row is the line r in w cells, as renderRowIn puts it, letter by letter.
func (l *codeLook) row(r row, cursor, selected bool, w int) string {
	g := groundOf(r, selected)
	mark := l.paint(g, inkText, " ")
	if cursor {
		on := stCursor
		if c := l.ground[g]; c != nil {
			on = on.Foreground(l.fg).Background(c)
		}
		mark = on.Render(gl().Bar)
	}
	if r.kind == rowInfo { // (a line outside the hunks, diff_code.go: in the cells it has with no colours)
		if r.half != onBoth {
			lead := r.outsideLead()
			return mark + l.paint(onPanelGround, inkMuted, lead) +
				l.code(onPanelGround, inkMuted, "  ", r.code(), row{spans: r.spans}, w-1-cellWidth(lead))
		}
		return mark + l.line("context", " "+headLead(r.line.New, r.numW)+" ", "  ", r.line.Text, r.spans, w-1)
	}
	nums, sign := lineNums(r)
	ink := inkText // the numbers' and the sign's
	switch {
	case r.line.Kind == "add" && !isPair(r.line):
		ink = inkAdd
	case r.line.Kind == "del":
		ink = inkDel
	case g != onPanelGround:
		ink = codeInk(codelex.Comment) // (Muted is not read on these grounds)
	default:
		ink = inkMuted
	}
	tail := ""
	if mw := r.markCells(cellWidth(nums), w); mw > 0 {
		if tail = " " + stDim.Render(r.mark); g != onPanelGround {
			tail = l.paint(g, codeInk(codelex.Comment), " "+r.mark)
		}
		w -= mw
	}
	room := w - 2 - cellWidth(nums) // the sign's and the text's
	if room <= 0 {
		return mark + l.paint(g, ink, fit(nums+" "+sign+" "+expandTabs(r.code()), w-1)) + tail
	}
	sep := l.paint(g, inkText, " ")
	if r.ranged {
		bar := r.rangeShape.style()
		if c := l.ground[g]; c != nil {
			bar = bar.Background(c)
		}
		sep = bar.Render(gl().RangeBar)
	}
	return mark + l.paint(g, ink, nums) + sep + l.code(g, ink, sign+" ", r.code(), r, room) + tail
}

// code is the sign lead in ink and the text in the colours of r's spans, those of its words
// that changed on a ground of their own, w cells of them.
func (l *codeLook) code(g codeGround, ink codeInk, lead, text string, r row, w int) string {
	inWord, wordGround := wordsIn(lead, text, wordsOn(r, g)), onAddWordGround
	if g == onDelGround {
		wordGround = onDelWordGround
	}
	place := placeIn(lead, text)
	type span struct {
		from, to int
		ink      codeInk
	}
	spans := make([]span, 0, len(r.spans))
	for _, s := range r.spans {
		if s.From < 0 || s.To <= s.From || s.To > len(text) || s.Kind > codelex.Name {
			break // (not of this text)
		}
		from := place(s.From)
		spans = append(spans, span{from, place(s.To), codeInk(s.Kind)})
	}
	return paintFoundAt(lead, text, r.found, r.foundAt, w, func(seg string, at, kept int) string {
		var out strings.Builder
		if n := min(min(len(lead), kept)-at, len(seg)); n > 0 {
			out.WriteString(l.bold[g][ink] + seg[:n] + "\x1b[m")
			seg, at = seg[n:], at+n
		}
		start, now, on := 0, inkText, g
		var state byte
		for i := 0; i < len(seg); {
			n := 1
			if seg[i] >= 0x80 || i+1 < len(seg) && seg[i+1] >= 0x80 {
				_, _, n, state = nextCell(seg[i:], state)
			}
			// A letter with its accents is of the kind it begins as.
			for len(spans) > 0 && spans[0].to <= at+i {
				spans = spans[1:]
			}
			next, ground := inkText, g
			if at+i < kept && inWord(at+i) {
				ground = wordGround
			} else if len(spans) > 0 && spans[0].from <= at+i && at+i < kept {
				next = spans[0].ink
			}
			if next != now || ground != on {
				out.WriteString(l.paint(on, now, seg[start:i]))
				start, now, on = i, next, ground
			}
			i += n
		}
		out.WriteString(l.paint(on, now, seg[start:]))
		return out.String()
	})
}

// commonPrefix is how many bytes a and b begin with in common.
func commonPrefix(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

// useColorDepth takes the terminal's number of colours, told once it is known and again when
// it is known better: the code's colours are for 24 bits alone. Called where the screens are
// updated (glyphProbe), so never while one is drawn.
func useColorDepth(msg tea.ColorProfileMsg) {
	c := th().from
	if deep := msg.Profile == colorprofile.TrueColor; c.TrueColor != deep {
		c.TrueColor = deep
		useColors(c)
	}
}
