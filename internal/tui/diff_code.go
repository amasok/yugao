package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The lines the diff reads for its threads (openspec/changes/archive/2026-12-22-review-layout design-diff.md
// 2.5・2.6): an outdated thread's lines where it was made (Query.OriginCode, when it is
// opened), and the head's lines of a thread outside the hunks (Query.HeadCode, under its
// band). Each is read once a thread and an overview read (ovGen), in the background.

// codeKind is which of the reads: the thread's first lines, or the head's.
type codeKind string

const (
	codeOrigin codeKind = "origin"
	codeHead   codeKind = "head"
)

// codeRead is a thread's lines read, or being read.
type codeRead struct {
	gen  int                   // the ovGen the lines are of (-1: none read yet)
	busy int                   // the ovGen a read runs for (-1: none runs)
	code *readmodel.OriginCode // the lines last read (nil until a read ends)
}

// codeWant is a read build asked for.
type codeWant struct {
	kind codeKind
	id   string // the thread
	key  string // codeKey
}

type codeMsg struct {
	key  string
	kind codeKind
	gen  int
	code readmodel.OriginCode
	err  error
}

// codeKey is the key of a read in diffState.codes: the kind, the change and the thread.
func (m *Model) codeKey(kind codeKind, id string) string {
	return string(kind) + "/" + m.foldKey(id)
}

// codeOf is the lines read of the thread id (nil while they are first read): asked for again
// when they are not of this ovGen, kept shown meanwhile.
func (d *diffState) codeOf(m *Model, kind codeKind, id string) *readmodel.OriginCode {
	k := m.codeKey(kind, id)
	c := d.codes[k]
	if c == nil || c.gen != m.ovGen {
		d.codeWants = append(d.codeWants, codeWant{kind: kind, id: id, key: k})
	}
	if c == nil {
		return nil
	}
	return c.code
}

// diffCodeCmd starts the reads the diff on the screen wants and are not running.
func (m *Model) diffCodeCmd() tea.Cmd {
	q := m.opt.Query
	// The agent tab reads an outdated thread's lines for its flow too (agent_list.go).
	agent := onTop[*agentTab](m)
	if q == nil || (!onTop[*diffView](m) && !agent) {
		return nil
	}
	d := m.dview
	if agent {
		defer func() { d.codeWants = nil }() // (asked again each time the tab is drawn)
	} else {
		d.build(m)
	}
	var cmds []tea.Cmd
	for _, w := range d.codeWants {
		if d.codes == nil {
			d.codes = map[string]*codeRead{}
		}
		c := d.codes[w.key]
		if c == nil {
			c = &codeRead{gen: -1, busy: -1}
			d.codes[w.key] = c
		}
		if c.gen == m.ovGen || c.busy == m.ovGen {
			continue
		}
		c.busy = m.ovGen
		w, gen, ctx := w, m.ovGen, m.ctx
		cmds = append(cmds, func() tea.Msg {
			read := q.OriginCode
			if w.kind == codeHead {
				read = q.HeadCode
			}
			code, err := read(ctx, me, w.id)
			return codeMsg{key: w.key, kind: w.kind, gen: gen, code: code, err: err}
		})
	}
	return tea.Batch(cmds...)
}

func (msg codeMsg) apply(m *Model) tea.Cmd { m.dview.gotCode(m, msg); return nil }

// gotCode keeps the lines read, and has the rows made again. A read of a change closed since
// (its reads were dropped) or older than the lines kept is dropped.
func (d *diffState) gotCode(m *Model, msg codeMsg) {
	c := d.codes[msg.key]
	if c == nil || msg.gen < c.gen {
		return
	}
	if c.busy == msg.gen {
		c.busy = -1
	}
	code := msg.code
	if msg.err != nil {
		code = readmodel.OriginCode{Missing: termsafe.ErrorText(msg.err).String()}
	}
	c.gen, c.code = msg.gen, &code
	d.codeGen++
}

// originRows are an open outdated thread's lines where it was made, under its heading:
// a title naming the commit and the file, then the lines (the thread's marked), col cells in.
func (d *diffState) originRows(m *Model, th readmodel.Thread, col, cardW int) []row {
	a := th.Anchor
	if m.opt.Query == nil { // (nothing to read with)
		return nil
	}
	pad := strings.Repeat(" ", col)
	card := func(nth int, text string) row {
		return row{kind: rowCard, thread: th.ID, block: "origin", nth: nth, text: pad + text}
	}
	rows := []row{card(0, stDim.Render(cut(tDiffOriginTitle.F(m.lang, shortOID(a.CommitOID), oneLine(a.Path)), cardW)))}
	code := d.codeOf(m, codeOrigin, th.ID)
	switch {
	case code == nil:
		return append(rows, card(1, stDim.Render(cut(tDiffOriginReading.In(m.lang), cardW))))
	case code.Missing != "":
		return append(rows, card(1, stDim.Render(cut(tDiffOriginMissing.F(m.lang, code.Missing), cardW))))
	}
	bar := threadShape(th).style().Render(gl().RangeBar)
	look, spans := m.look(), m.linesCode(a.Path, code.Lines)
	for i, l := range code.Lines {
		if look != nil {
			mark := " "
			if l.Target {
				mark = bar
			}
			rows = append(rows, card(i+1, mark+look.origin(l, "   ", spans.at(0, i), max(cardW-1, 1))))
			continue
		}
		text := cut(fmtNum(l.N)+"   "+expandTabs(l.Text), max(cardW-1, 1))
		if l.Target {
			rows = append(rows, card(i+1, bar+text))
		} else {
			rows = append(rows, card(i+1, " "+stDim.Render(text)))
		}
	}
	return rows
}

// headRows are the head's lines of a thread outside the hunks, under its band (block the
// band's id), in the columns of the diff's lines and in grey, or in the code's colours.
func (d *diffState) headRows(m *Model, th readmodel.Thread, block string, numW int) []row {
	if m.opt.Query == nil { // (nothing to read with)
		return nil
	}
	info := func(nth int, text string) row {
		return row{kind: rowInfo, dim: true, block: block + ":code:" + itoa(nth), text: text}
	}
	pad := strings.Repeat(" ", numW)
	code := d.codeOf(m, codeHead, th.ID)
	switch {
	case code == nil:
		return []row{info(0, pad+"  "+tDiffHeadReading.In(m.lang))}
	case code.Missing != "":
		return []row{info(0, pad+"  "+tDiffHeadMissing.F(m.lang, code.Missing))}
	}
	var rows []row
	spans := m.linesCode(threadPath(th), code.Lines)
	for i, l := range code.Lines {
		// The cells of a line of the diff (renderRowIn): the old number's, the new one, the
		// sign's, and the text.
		r := info(i, headLead(l.N, numW)+"   "+expandTabs(l.Text))
		// With 24 bits of colour, the line as the diff's are (codeLook.row).
		r.coded, r.line, r.numW, r.spans = m.look() != nil, readmodel.DiffLine{New: l.N, Text: l.Text}, numW, spans.at(0, i)
		rows = append(rows, r)
	}
	return rows
}
