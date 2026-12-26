package tui

// The colours of the code the other screens show (#432, openspec/changes/archive/2026-12-26-diff-reading
// design-color.md 6 章): the fix's diff and a thread's lines, the lines the diff reads for its
// threads, and what a push sends. They are drawn as the diff's tab draws its lines
// (diff_color.go), but told from the pieces on the screen alone, hunk by hunk.
//
// A screen asks for the colours of a piece when it is laid out (codePiece) and is drawn
// without them until they are read behind it (codePieceCmd). They are kept by what the piece
// is, so that no drawing tells words apart.

import (
	"context"
	"crypto/sha256"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/codelex"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

const (
	// codePieceLines is the most lines of pieces whose colours are kept: past it, those the
	// screen does not use go, and the lines over it have none.
	codePieceLines = 50_000
	// codeBatchLines is how many lines the first reading of a screen's pieces takes; the next
	// ones take as many as are kept, so that a long push is drawn again a few times only.
	codeBatchLines = 2_000
)

// codePieces are the colours of the pieces (codeState.pieces).
type codePieces struct {
	kept  map[string]*codePiece
	lines int             // of the pieces kept with colours
	gen   int             // counts the readings ended: what is made of colours is made again
	tick  int             // counts the updates of the screen
	drew  int             // the tick at which a screen last looked for its pieces (all of them at one)
	asks  []codeAsk       // wanted by the screen on show, not read yet
	asked map[string]bool // the keys of asks and of the reading that runs
	busy  codeTicket      // the reading that runs (its key "": none)
	on    view            // the screen it runs for
	stop  context.CancelFunc
}

type codePiece struct {
	spans codeSpans
	lines int
	used  int // the tick it was last looked for at
}

// codeAsk is a piece to read, for the screen on.
type codeAsk struct {
	key  string
	file *readmodel.DiffFile
	on   view
}

type (
	codePiecesMsg  = late.Reply[codeTicket, codePiecesRead]
	codePiecesRead struct {
		pieces map[string]codeSpans
		asks   []codeAsk
	}
)

// at are the spans of line j of hunk i (nil: none known).
func (s codeSpans) at(i, j int) []codelex.Span {
	if i < 0 || i >= len(s) || j < 0 || j >= len(s[i]) {
		return nil
	}
	return s[i][j]
}

// look is what the code on the screen is drawn with (nil: as with fewer colours). The
// dashboard's preview has none: it changes at every row.
func (m *Model) look() *codeLook {
	if m.peeking {
		return nil
	}
	return th().code
}

// codeStamp is what lines made of coloured code are made for, besides their text.
type codeStamp struct {
	look *codeLook
	gen  int
}

func (m *Model) codeStamp() codeStamp { return codeStamp{m.look(), m.code.pieces.gen} }

// codePiece are the colours of f, kept by key; not read yet, they are asked for. key tells f
// from every other file shown, its contents too.
func (m *Model) codePiece(key string, f *readmodel.DiffFile) codeSpans {
	if m.look() == nil || len(m.stack) == 0 || f.Binary || len(f.Hunks) == 0 || !codelex.Knows(f.Path.String()) && !codelex.Knows(f.OldPath.String()) {
		return nil
	}
	st := &m.code.pieces
	st.drew = st.tick
	if k := st.kept[key]; k != nil {
		k.used = st.tick
		return k.spans
	}
	if !st.asked[key] && m.lexer().takes(key) {
		if st.asked == nil {
			st.asked = map[string]bool{}
		}
		st.asked[key] = true
		st.asks = append(st.asks, codeAsk{key: key, file: f, on: m.top()})
	}
	return nil
}

// codeFiles is codePiece for the i-th of files, a diff kept by key and shown up to maxLines
// lines and maxBytes bytes (0: no bound): what of a file is past them is not read.
func (m *Model) codeFiles(key string, files []readmodel.DiffFile, maxLines, maxBytes int) func(i int) codeSpans {
	return func(i int) codeSpans {
		f := files[i]
		f.Hunks = firstLines(f.Hunks, maxLines, maxBytes)
		return m.codePiece(key+"|"+itoa(i), &f)
	}
}

// firstLines are the hunks hs up to maxLines lines and maxBytes bytes of them (0: no bound).
func firstLines(hs []readmodel.DiffHunk, maxLines, maxBytes int) []readmodel.DiffHunk {
	if maxLines <= 0 && maxBytes <= 0 {
		return hs
	}
	lines, size := 0, 0
	for i, h := range hs {
		for j, l := range h.Lines {
			lines, size = lines+1, size+len(l.Text)
			if maxLines > 0 && lines > maxLines || maxBytes > 0 && size > maxBytes {
				h.Lines = h.Lines[:j]
				return append(hs[:i:i], h)
			}
		}
	}
	return hs
}

// pushCode is codeFiles for the diff d of a push.
func (m *Model) pushCode(d *readmodel.Diff) func(i int) codeSpans {
	return m.codeFiles("push|"+d.BaseOID+"|"+d.HeadOID, d.Files, 0, 0)
}

// fileCode are the colours of f, a file of the change's diff: those of the diff's tab when
// they are kept, else those told from its hunks.
func (m *Model) fileCode(f *readmodel.DiffFile) codeSpans {
	key := codeFileKey(m.diff, f)
	if m.look() == nil || key == "" {
		return nil
	}
	if k := m.codeKept(key); k != nil {
		return k.spans
	}
	return m.codePiece("file|"+key, f)
}

// linesCode are the colours of lines, one after the other in the file path at one commit: as
// one hunk, by their contents (they are few, and read again with every overview).
func (m *Model) linesCode(path termsafe.Text, lines []readmodel.OriginLine) codeSpans {
	if m.look() == nil || !codelex.Knows(path.String()) {
		return nil
	}
	h, sum := readmodel.DiffHunk{Lines: make([]readmodel.DiffLine, len(lines))}, sha256.New()
	for i, l := range lines {
		h.Lines[i] = readmodel.DiffLine{Kind: "context", Old: l.N, New: l.N, Text: l.Text}
		sum.Write([]byte(l.Text.String() + "\n"))
	}
	f := &readmodel.DiffFile{Path: path, Hunks: []readmodel.DiffHunk{h}}
	return m.codePiece("lines|"+path.String()+"|"+string(sum.Sum(nil)), f)
}

// codePieceCmd starts the reading of the pieces the screen on show asked for, when none
// runs, and stops the one of a screen left.
func (m *Model) codePieceCmd() tea.Cmd {
	if m.look() == nil || len(m.stack) == 0 {
		return nil
	}
	st, on := &m.code.pieces, m.top()
	defer func() { st.tick++ }()
	left := st.busy.key != "" && st.on != on
	if left {
		st.stop()
		st.busy = codeTicket{}
	}
	if st.busy.key == "" && !m.showsMD() && (onTop[*sendItemView](m) || onTop[*sendView](m) || onTop[*agentTab](m)) {
		m.render() // (mdCmd did not lay out these: what they ask for is known once they are)
	}
	asks := st.asks[:0]
	for _, a := range st.asks {
		if a.on == on {
			asks = append(asks, a)
		} else {
			left = true
		}
	}
	clear(st.asks[len(asks):])
	st.asks = asks
	if left {
		// What was asked for the screen left is asked again when it is made again.
		st.gen++
		st.asked = map[string]bool{}
		for _, a := range asks {
			st.asked[a.key] = true
		}
	}
	if st.busy.key != "" {
		return nil
	}
	var batch []codeAsk
	n, lines := 0, 0
	for _, a := range st.asks {
		if lines >= max(codeBatchLines, st.lines) {
			break
		}
		n++
		if !m.lexer().takes(a.key) {
			delete(st.asked, a.key)
			continue
		}
		batch, lines = append(batch, a), lines+lineCount(a.file)
	}
	st.asks = append([]codeAsk(nil), st.asks[n:]...)
	if len(batch) == 0 {
		return nil
	}
	m.code.n++
	st.busy, st.on = codeTicket{key: batch[0].key, n: m.code.n}, on
	ctx, stop := context.WithCancel(m.ctx)
	st.stop = stop
	x, busy := m.lexer(), st.busy
	return func() tea.Msg {
		read := codePiecesRead{pieces: map[string]codeSpans{}, asks: batch}
		for _, a := range batch {
			spans, end := x.run(ctx, a.key, func(ctx context.Context) codeSpans { return x.spansOf(ctx, a.file, readmodel.FileText{}) })
			if end == codeDone {
				read.pieces[a.key] = spans
			}
		}
		return late.Of(busy, read)
	}
}

// gotCodePieces keeps the colours read, unless the screen they are for was left. What took
// too long is not kept: the lexer does not take it again.
func (m *Model) gotCodePieces(msg codePiecesMsg) {
	st := &m.code.pieces
	read, ok := msg.Take(late.At(st.busy).If(st.busy.key != ""))
	if !ok {
		return
	}
	st.stop()
	st.busy = codeTicket{}
	lines := 0
	for _, a := range read.asks {
		delete(st.asked, a.key)
		lines += lineCount(a.file)
	}
	if len(read.pieces) == 0 {
		return
	}
	if st.kept == nil {
		st.kept = map[string]*codePiece{}
	}
	if st.lines+lines > codePieceLines {
		for key, k := range st.kept {
			if k.used < st.drew { // (not on the screen: a piece on it is never read twice)
				st.lines -= k.lines
				delete(st.kept, key)
			}
		}
	}
	coloured := false
	for _, a := range read.asks {
		spans, ok := read.pieces[a.key]
		if !ok {
			continue
		}
		k := &codePiece{used: st.tick}
		if n := lineCount(a.file); st.lines+n <= codePieceLines {
			k.spans, k.lines = spans, n
			st.lines += n
			coloured = true
		}
		st.kept[a.key] = k
	}
	if coloured { // (else nothing is drawn another way)
		st.gen++
	}
}

// line is a line of code of the kind of a diff's in w cells, as row draws the diff's: lead
// (its numbers) and sign in the colour of the kind, then text in the colours of spans.
func (l *codeLook) line(kind, lead, sign string, text termsafe.Text, spans []codelex.Span, w int) string {
	g, ink := onPanelGround, inkMuted
	switch kind {
	case "add":
		g, ink = onAddGround, inkAdd
	case "del":
		g, ink = onDelGround, inkDel
	}
	room := w - cellWidth(lead)
	if room <= cellWidth(sign) {
		return l.paint(g, ink, fit(lead+sign+expandTabs(text), max(w, 0)))
	}
	return l.paint(g, ink, lead) + l.code(g, ink, sign, text.String(), row{spans: spans}, room)
}

// origin is a line of a thread's lines where it was made, w cells of it: the number of one
// the thread points at (target) in the text's colour, those around it in grey.
func (l *codeLook) origin(o readmodel.OriginLine, gap string, spans []codelex.Span, w int) string {
	num := fmtNum(o.N)
	if !o.Target || w <= cellWidth(num) {
		return l.line("context", num, gap, o.Text, spans, w)
	}
	return num + l.line("context", "", gap, o.Text, spans, w-cellWidth(num))
}

// headLead is the number n of a line outside the hunks, in the columns of the diff's numbers
// numW wide. A number wider than the diff's (a line past 9999 outside 4-digit hunks) takes
// cells from the old numbers' column, so that the text stays in the text's.
func headLead(n, numW int) string {
	s := itoa(n)
	return strings.Repeat(" ", max(2*numW-len(s), 0)) + s
}
