package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The diff of a layer of a stack (openspec/changes/archive/2026-12-25-stacked-prs design-local.md 1 章,
// design-tui.md 5 章): its range in the heading ("this layer only", and "from the trunk"
// that R goes to), the marks right of its lines (↑ #n: the layer over changes the line
// again; #n: the layer that put the line, from the trunk) read behind the screen for the
// file open, the line under the diff that says what the cursor's line is, and where J and
// K put the cursor in the other layer's diff.

var (
	tRangeLayer           = i18n.New("範囲: この段だけ (下の %s から)", "range: this layer only (from %s below)")
	tRangeLayerBottom     = i18n.New("範囲: この段だけ (%s から)", "range: this layer only (from %s)")
	tRangeLayerShort      = i18n.New("範囲: この段だけ", "range: this layer only")
	tRangeLayerStale      = i18n.New("範囲: この段だけ ・ ⚠ 下の %s が変わったので、下の変更が混ざることがあります ・ b", "range: this layer only · ⚠ %s below changed, so its changes may be mixed in · b")
	tRangeLayerStaleShort = i18n.New("範囲: この段だけ ・ ⚠ 下の %s が変わった ・ b", "range: this layer only · ⚠ %s below changed · b")
	tRangeTrunkFull       = i18n.New("範囲: [%s から全部] %s ・ 上の %s は入らない", "range: [all from %s] %s · %s above is not in it")
	tRangeTrunkMid        = i18n.New("範囲: [%s から全部] %s", "range: [all from %s] %s")
	tRangeTrunkShort      = i18n.New("範囲: [%s から全部]", "range: [all from %s]")
	tRangeTrunk           = i18n.New("範囲: %s から全部", "range: all from %s")
	tKeyTrunk             = i18n.New("R 土台から全部", "R all from trunk")
	tKeyLayerOnly         = i18n.New("R この段だけ", "R this layer only")

	tDiffLayerStale   = i18n.New("⚠ 下の %s が変わったので、下の変更が混ざることがあります ・ b で積み直す", "⚠ %s below changed, so its changes may be mixed in · b stacks it again")
	tDiffTrunkNote    = i18n.New("下の %s の分も入っています ・ コメントは %s の行にだけ書けます", "the changes of %s below are in it too · comments go on the lines of %s only")
	tDiffTrunkShifted = i18n.New("⚠ 段がずれているので、行を入れた段の印は出しません", "⚠ the layers moved against each other, so the layer of a line is not marked")

	tLineAt       = i18n.New("%d 行目", "line %d")
	tLineAtOld    = i18n.New("元の %d 行目", "old line %d")
	tLineAbove    = i18n.New("この行は上の %s でまた変わる ・ K で %s の同じ行へ", "%s above changes this line again · K goes to the same line of %s")
	tLineLayer    = i18n.New("%s で入った行", "put by %s")
	tLineCameUp   = i18n.New("%s の %d 行目から来た ・ J か H で戻る", "came from line %[2]d of %[1]s · J or H goes back")
	tLineCameDown = i18n.New("%s の %d 行目から来た ・ K か H で戻る", "came from line %[2]d of %[1]s · K or H goes back")

	tDiffTrunkNoRemoved = i18n.New("消えた行へのコメントは「この段だけ」の範囲で (R)", "a removed line takes a comment in the range \"this layer only\" (R)")
	tDiffTrunkOther     = i18n.New("この行は %s のものです ・ J で %s へ", "this line is of %s · J goes to %s")
	tDiffTrunkOtherFar  = i18n.New("この行は %s のものです ・ J で下の段へ", "this line is of %s · J goes to the layer below")
	tDiffTrunkOutside   = i18n.New("この行は %s の差分にないので、コメントを付けられません", "this line is not in the diff of %s, so it takes no comment")

	tStackNoLine   = i18n.New("%s に対応する行がありません ・ ファイルの先頭です", "%s has no line for it · this is the top of the file")
	tStackNearLine = i18n.New("その行は %s の差分の外です ・ 前のいちばん近い行です", "that line is outside the diff of %s · this is the nearest line before it")
	tStackNoFile   = i18n.New("%s に %s の変更はありません", "%s does not change %s")
)

// marksState are the marks read for the diff's files (diffView.marks).
type marksState struct {
	got   map[string]*readmodel.StackMarks // by marksKey: the files read, kept for the tree
	busy  string                           // the key being read
	gen   int                              // counts the reads ended, so that the rows are made again
	epoch int                              // counts the reloads by hand: the marks before are read again
	// seen counts the times the store changed under the screen, at the value of it each
	// file's marks were read at: a layer over the open one may have a new head, which
	// the key does not have, so the marks are read again then. Those shown stay until
	// the new ones come.
	seen int
	at   map[string]int
}

type (
	marksMsg  = late.Reply[keyTicket, marksRead]
	marksRead struct {
		marks readmodel.StackMarks
		err   error
		seen  int // marksState.seen when the read was started
	}
)

// layerHere is the layer the open change is in its stack (nil: in none).
func (m *Model) layerHere() *readmodel.StackLayer {
	s := m.stackShown()
	if s == nil {
		return nil
	}
	return stackLayerAt(s, s.Position)
}

// layerShifted reports whether layer x does not sit on the one under it as it was last
// seen (a trunk gone ahead moves no layer against another).
func layerShifted(x *readmodel.StackLayer) bool {
	return x != nil && x.Stale != "" && x.Stale != review.StaleTrunkMoved
}

// layerBelow is the layer under the open change that is a change here (nil: none).
func (m *Model) layerBelow() *readmodel.StackLayer {
	s := m.stackShown()
	if s == nil {
		return nil
	}
	if x := stackLayerAt(s, s.Position-1); x != nil && x.ChangeID != "" && x.State != readmodel.StackMerged && x.State != readmodel.StackClosed {
		return x
	}
	return nil
}

// trunkName is what the diff from the trunk of d starts at, by name: the trunk when it
// has the bottom layer, else the layer under the lowest one it has.
func (m *Model) trunkName(d *readmodel.Diff) string {
	s := m.stackShown()
	if s == nil {
		return ""
	}
	if d != nil && d.FromLayer > 1 {
		if x := stackLayerAt(s, d.FromLayer-1); x != nil {
			return stackLayerRef(x)
		}
	}
	return cut(oneLine(s.Trunk), 24)
}

// trunkLayers names the layers the diff from the trunk d has under the open change (the
// lowest first), and those with the open change itself.
func (m *Model) trunkLayers(d *readmodel.Diff) (lower, all []string) {
	s := m.stackShown()
	if s == nil {
		return nil, nil
	}
	from := max(s.Position-1, 1)
	if d != nil && d.FromLayer > 0 {
		from = d.FromLayer
	}
	for pos := from; pos <= s.Position; pos++ {
		x := stackLayerAt(s, pos)
		if x == nil {
			continue
		}
		all = append(all, stackLayerRef(x))
		if pos < s.Position {
			lower = append(lower, stackLayerRef(x))
		}
	}
	return lower, all
}

// stackRangeTitles are the forms of the range's title of a layer's diff, the longest
// first (nil: the change is in no stack, or the range is not a layer's).
func (m *Model) stackRangeTitles() []string {
	s, here := m.stackShown(), m.layerHere()
	if s == nil || here == nil {
		return nil
	}
	l := m.lang
	switch m.dview.rng.mode {
	case "", app.RangeAll:
		below := stackLayerAt(s, s.Position-1)
		switch {
		case below == nil:
			return []string{tRangeLayerBottom.F(l, cut(oneLine(s.Trunk), 24)), tRangeLayerShort.In(l)}
		case layerShifted(here):
			ref := stackLayerRef(below)
			return []string{tRangeLayerStale.F(l, ref), tRangeLayerStaleShort.F(l, ref), tRangeLayerShort.In(l)}
		}
		return []string{tRangeLayer.F(l, stackLayerRef(below)), tRangeLayerShort.In(l)}
	case app.RangeTrunk:
		d := m.dview.rng.diff
		name := m.trunkName(d)
		_, all := m.trunkLayers(d)
		forms := []string{tRangeTrunkMid.F(l, name, strings.Join(all, " + ")), tRangeTrunkShort.F(l, name)}
		if above := stackLayerAt(s, s.Position+1); above != nil {
			forms = append([]string{tRangeTrunkFull.F(l, name, strings.Join(all, " + "), stackLayerRef(above))}, forms...)
		}
		return forms
	}
	return nil
}

// canTrunk reports whether R goes to the diff from the trunk: the open change has a layer
// under it that is a change here.
func (m *Model) canTrunk() bool { return m.layerBelow() != nil }

// stackNotes are the rows at the top of a layer's diff: that the lower layer changed (the
// layer's own diff), and what the diff from the trunk has and takes comments on.
func (m *Model) stackNotes() []row {
	s, here := m.stackShown(), m.layerHere()
	if s == nil || here == nil {
		return nil
	}
	l := m.lang
	switch m.dview.rng.mode {
	case "", app.RangeAll:
		if below := stackLayerAt(s, s.Position-1); below != nil && layerShifted(here) {
			return []row{{kind: rowInfo, warn: true, text: tDiffLayerStale.F(l, stackLayerRef(below))}}
		}
	case app.RangeTrunk:
		lower, _ := m.trunkLayers(m.dview.rng.diff)
		if len(lower) == 0 {
			return nil
		}
		rows := []row{{kind: rowInfo, dim: true, text: tDiffTrunkNote.F(l, strings.Join(lower, " + "), stackLayerRef(here))}}
		if mk := m.marksOf(m.diffFile()); mk != nil && mk.Shifted {
			rows = append(rows, row{kind: rowInfo, warn: true, text: tDiffTrunkShifted.In(l)})
		}
		return rows
	}
	return nil
}

// marksKey is what the marks of file f depend on, as far as the screen knows ("": the
// diff on show has no marks): the change and its head, the range, the layers of the stack
// and the file.
func (m *Model) marksKey(f *readmodel.DiffFile) string {
	s, sd := m.stackShown(), m.shown()
	if s == nil || sd == nil || f == nil || f.PathAltered || f.Binary || sd.HeadOID != m.ov.HeadOID {
		return ""
	}
	mode := m.dview.rng.mode
	switch mode {
	case "", app.RangeAll:
		mode = app.RangeAll
		if x := stackLayerAt(s, s.Position+1); x == nil || x.ChangeID == "" {
			return ""
		}
	case app.RangeTrunk:
		if sd.FromLayer <= 0 || sd.FromLayer >= s.Position {
			return ""
		}
	default:
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s/%s/%s/%d/%d", m.changeID, mode, sd.HeadOID, m.dview.marks.epoch, s.Position)
	for _, x := range s.Layers {
		fmt.Fprintf(&b, "/%d:%s:%s:%s", x.Position, x.ChangeID, x.State, x.Stale)
	}
	return b.String() + "//" + fileKey(f)
}

// marksOf are the marks read of file f (nil: none, or not read yet).
func (m *Model) marksOf(f *readmodel.DiffFile) *readmodel.StackMarks {
	key := m.marksKey(f)
	if key == "" {
		return nil
	}
	return m.dview.marks.got[key]
}

// marksCmd starts the read of the marks of the file on the diff's screen, when it is not
// read and not being read. Only the file open is read (design-local.md 1 章).
func (m *Model) marksCmd() tea.Cmd {
	q := m.opt.Query
	if q == nil || !onTop[*diffView](m) {
		return nil
	}
	f := m.diffFile()
	key := m.marksKey(f)
	st := &m.dview.marks
	if key == "" || st.got[key] != nil && st.at[key] == st.seen || st.busy == key {
		return nil
	}
	st.busy = key
	seen := st.seen
	in := app.StackMarksInput{Change: m.changeID, Range: m.dview.rng.mode, Path: f.Path.String()}
	if in.Range == "" {
		in.Range = app.RangeAll
	}
	ctx := m.ctx
	return func() tea.Msg {
		marks, err := q.StackMarks(ctx, me, in)
		return late.Of(keyTicket(key), marksRead{marks: marks, err: err, seen: seen})
	}
}

// gotMarks keeps the marks read when they are of the file on the screen now, and has the
// rows made again: the cursor stays on its line (diffState.build). A read that failed
// leaves the file without marks (it is read again after r).
func (m *Model) gotMarks(msg marksMsg) {
	st := &m.dview.marks
	readEnded(&st.busy, msg)
	key := m.marksKey(m.diffFile())
	read, ok := msg.Take(keySlot(key))
	if !ok {
		return
	}
	if read.err != nil {
		read.marks = readmodel.StackMarks{}
	}
	if st.got == nil || len(st.got) > 256 {
		st.got, st.at = map[string]*readmodel.StackMarks{}, map[string]int{}
	}
	mk := read.marks
	st.got[key], st.at[key] = &mk, read.seen
	st.gen++
}

// lineMark is what is written right of the diff's line ln of file f ("" nothing): ↑ #n on
// a line the layer over changes again, #n the layer that put an added line of the diff
// from the trunk.
func (m *Model) lineMark(mk *readmodel.StackMarks, ln readmodel.DiffLine) string {
	s := m.stackShown()
	if mk == nil || s == nil || ln.Kind == "del" || ln.New <= 0 {
		return ""
	}
	x := stackLayerAt(s, mk.Lines[ln.New])
	if x == nil {
		return ""
	}
	if mk.Range == app.RangeTrunk {
		if ln.Kind != "add" {
			return ""
		}
		return stackLayerRef(x)
	}
	return gl().UpArrow + " " + stackLayerRef(x)
}

// ownFile is the file at path in the open change's own diff (base…head), whatever the
// range shown (nil: none, or the diff is not read: R works before it is, and its read
// may have failed).
func (m *Model) ownFile(path termsafe.Text) *readmodel.DiffFile {
	if m.diff == nil {
		return nil
	}
	for i := range m.diff.Files {
		if m.diff.Files[i].Path == path {
			return &m.diff.Files[i]
		}
	}
	return nil
}

// fileStackMark is the mark of file f in the file tree ("" none): ↑ once its marks are
// read and the layer over changes a line of it; in the diff from the trunk, the layer
// that changed it last when that is a layer under the open change.
func (m *Model) fileStackMark(f *readmodel.DiffFile) string {
	s := m.stackShown()
	if s == nil {
		return ""
	}
	if m.dview.rng.mode == app.RangeTrunk {
		x := stackLayerAt(s, f.Layer)
		if x == nil || f.Layer >= s.Position {
			return ""
		}
		// (A file the open layer changes too is not the lower layer's alone, even when
		// its last commit is of the lower layer: a merge of it into this one. Before the
		// layer's own diff is read, that is not known: no mark.)
		if m.diff == nil || m.ownFile(f.Path) != nil {
			return ""
		}
		return stDim.Render(stackLayerRef(x))
	}
	if mk := m.marksOf(f); mk != nil && mk.Range == app.RangeAll && len(mk.Lines) > 0 {
		return stDim.Render(gl().UpArrow)
	}
	return ""
}

// cameFrom is the line J or K put the cursor on, and what is said under the diff while
// the cursor is on it.
type cameFrom struct {
	file string // fileKey
	id   rowID
	text string
}

// stackLineNote is the line under a layer's diff, w cells wide (ok false: the diff has no
// such line): what the line under the cursor is — its number, that the layer over changes
// it again, which layer put it, or where J or K came from. It is there, empty, on a row
// that is no line, so that the diff does not move up and down with the cursor.
func (m *Model) stackLineNote(w int) (string, bool) {
	if m.stackShown() == nil || m.diffFile() == nil {
		return "", false
	}
	switch m.dview.rng.mode {
	case "", app.RangeAll, app.RangeTrunk:
	default:
		return "", false
	}
	d := m.dview
	if d.cursor < 0 || d.cursor >= len(d.rows) || d.rows[d.cursor].kind != rowLine {
		return " ", true
	}
	l, r := m.lang, d.rows[d.cursor]
	at := tLineAt.F(l, r.line.New)
	if r.line.Kind == "del" {
		at = tLineAtOld.F(l, r.line.Old)
	}
	parts := []string{at}
	f := m.diffFile()
	if c := d.came; c != nil && c.file == fileKey(f) && c.id == idOf(r) {
		parts = append(parts, c.text)
	} else if mk := m.marksOf(f); mk != nil && r.line.Kind != "del" {
		if x := stackLayerAt(m.stackShown(), mk.Lines[r.line.New]); x != nil {
			ref := stackLayerRef(x)
			switch {
			case mk.Range == app.RangeTrunk && r.line.Kind == "add":
				parts = append(parts, tLineLayer.F(l, ref))
			case mk.Range == app.RangeAll:
				parts = append(parts, tLineAbove.F(l, ref, ref))
			}
		}
	}
	return stDim.Render(cut(" "+strings.Join(parts, tSep.In(l)), w)), true
}

// trunkRefusal is why c puts no comment on the lines start to line of path in the diff
// from the trunk ("" it may): a removed line, or a line that is not in the open layer's
// own diff (it is another layer's, or older than the stack).
func (m *Model) trunkRefusal(path termsafe.Text, left bool, start, line int) string {
	l := m.lang
	if left {
		return tDiffTrunkNoRemoved.In(l)
	}
	if m.inWholeDiff(path, start, line) {
		return ""
	}
	s, here := m.stackShown(), m.layerHere()
	if s == nil || here == nil {
		return tDiffNoCommentOutside.In(l)
	}
	if mk := m.marksOf(m.diffFile()); mk != nil {
		// (The first line of the range that a layer under put says why.)
		if start <= 0 || start > line {
			start = line
		}
		for n := start; n <= line; n++ {
			x := stackLayerAt(s, mk.Lines[n])
			if x == nil || x.Position >= s.Position {
				continue
			}
			if x.Position == s.Position-1 {
				return tDiffTrunkOther.F(l, stackLayerRef(x), stackLayerRef(x))
			}
			return tDiffTrunkOtherFar.F(l, stackLayerRef(x))
		}
	}
	return tDiffTrunkOutside.F(l, stackLayerRef(here))
}

// headLine is the head's line of the diff's row i: the row's own, or for a removed line
// the nearest line of its hunk that the head has (0: none).
func (d *diffState) headLine(i int) int {
	if i < 0 || i >= len(d.rows) || d.rows[i].kind != rowLine {
		return 0
	}
	r := d.rows[i]
	if r.line.Kind != "del" && r.line.New > 0 {
		return r.line.New
	}
	for _, step := range []int{1, -1} {
		for j := i + step; j >= 0 && j < len(d.rows); j += step {
			x := d.rows[j]
			if x.kind == rowHunk || (x.kind == rowLine && x.hunk != r.hunk) {
				break
			}
			if x.kind == rowLine && x.line.Kind != "del" && x.line.New > 0 {
				return x.line.New
			}
		}
	}
	return 0
}

// baseLine is the line of the open change's base (the lower layer's head) that the
// head's line n of file path is: through the change's whole diff, a line outside its
// hunks moved by what the hunks before it add and remove, an added line the line of the
// base nearest before it (0: the base has none).
func (m *Model) baseLine(path termsafe.Text, n int) int {
	if m.diff == nil || n <= 0 {
		return 0
	}
	for _, f := range m.diff.Files {
		if f.Path != path {
			continue
		}
		if f.Status == "added" || f.Binary {
			return 0
		}
		shift := 0
		for _, h := range f.Hunks {
			// A hunk that only removes is after the head's line NewStart.
			if h.NewLines > 0 && n < h.NewStart || h.NewLines == 0 && n <= h.NewStart {
				break
			}
			if h.NewLines > 0 && n <= h.NewStart+h.NewLines-1 {
				return hunkBaseLine(h, n)
			}
			shift += h.NewLines - h.OldLines
		}
		return n - shift
	}
	return n // the change does not touch the file: its lines are the base's
}

// hunkBaseLine is the base's line of the head's line n in hunk h: a context line's own, an
// added line's the base's line nearest before it in the hunk, else the first after it (0:
// the hunk has no line of the base).
func hunkBaseLine(h readmodel.DiffHunk, n int) int {
	before, after, passed := 0, 0, false
	for _, ln := range h.Lines {
		switch {
		case ln.Kind != "del" && ln.New == n:
			if ln.Kind == "context" {
				return ln.Old
			}
			passed = true
		case ln.Kind == "add" || ln.Old <= 0:
		case !passed:
			before = ln.Old
		case after == 0:
			after = ln.Old
		}
	}
	if before > 0 {
		return before
	}
	return after
}

// stackDiffWant makes p, the place J (dir -1) or K (dir 1) goes to on the diff of layer x,
// the same line of the same file (design-local.md 1 章): the line of the layer over whose
// old number is this layer's line, or the line of the layer under that this layer's old
// line is. Layers that moved against each other have no such line: the file's top.
func (m *Model) stackDiffWant(p *navPlace, dir int, x *readmodel.StackLayer) {
	d := m.dview
	f, here := m.diffFile(), m.layerHere()
	if f == nil || here == nil || f.PathAltered || d.rng.mode == app.RangeThread {
		return
	}
	d.build(m)
	p.file, p.stackFrom, p.stackUp = f.Path, stackLayerRef(here), dir > 0
	if dir < 0 {
		// The file as the layer under names it: the old name in the layer's own diff
		// (the diff of a range has the range's old name).
		old := f.OldPath
		if m.inRange() {
			old = ""
			if own := m.ownFile(f.Path); own != nil {
				old = own.OldPath
			}
		}
		if old != "" {
			p.file = old
		}
	}
	if dir > 0 && layerShifted(x) || dir < 0 && layerShifted(here) {
		return
	}
	if d.cursor < 0 || d.cursor >= len(d.rows) || d.rows[d.cursor].kind != rowLine {
		return
	}
	r := d.rows[d.cursor]
	if dir < 0 && !m.inRange() && r.line.Kind == "del" {
		// A line this layer removes is the lower layer's line of that number.
		p.stackLine, p.stackFromLine = r.line.Old, r.line.Old
		return
	}
	n := d.headLine(d.cursor)
	if n == 0 {
		return
	}
	p.stackFromLine = n
	if dir > 0 {
		p.stackLine = n
		return
	}
	if p.stackLine = m.baseLine(f.Path, n); !m.inRange() && isPair(r.line) {
		p.stackLine = r.line.Old // (w: the row is the line removed too)
	}
}

// stackLanding puts the cursor where J or K asked for (p, on file number file of the
// diff, found whether the diff has the file), and says where it came from.
func (m *Model) stackLanding(p navPlace, found bool) {
	d := m.dview
	if !found {
		m.setStatus(tStackNoFile.F(m.lang, m.stackHereRef(), oneLine(p.file)))
		// The keys go to the file tree when it is beside the diff (not drawn yet for this
		// change: its width is the one it will be drawn with).
		if sd := m.shown(); sd != nil {
			d.noteTree(m.treeWidth(max(m.width, 20)))
			d.focusTree(len(sd.Files))
		}
		return
	}
	d.openLarge(m)
	d.build(m)
	d.openAt(m, p.stackUp, p.stackLine)
	at := -1
	for i, r := range d.rows {
		if r.kind != rowLine || p.stackLine <= 0 {
			continue
		}
		// Going up, this layer's old lines are the lower layer's lines; going down, its
		// lines are the upper layer's old ones.
		if p.stackUp && (r.line.Kind != "add" || isPair(r.line)) && r.line.Old == p.stackLine ||
			!p.stackUp && r.line.Kind != "del" && r.line.New == p.stackLine {
			at = i
			break
		}
	}
	if at < 0 && p.stackLine > 0 {
		// Outside this layer's diff: the nearest line of the diff before it.
		for i, r := range d.rows {
			if r.kind != rowLine {
				continue
			}
			if p.stackUp && (r.line.Kind != "add" || isPair(r.line)) && r.line.Old < p.stackLine ||
				!p.stackUp && r.line.Kind != "del" && r.line.New < p.stackLine {
				at = i
			}
		}
		if at >= 0 {
			d.cursor, d.anchor = at, -1
			m.setStatus(tStackNearLine.F(m.lang, m.stackHereRef()))
			return
		}
	}
	if at < 0 {
		m.setStatus(tStackNoLine.F(m.lang, m.stackHereRef()))
		return
	}
	d.cursor, d.anchor = at, -1
	text := tLineCameDown.F(m.lang, p.stackFrom, p.stackFromLine)
	if p.stackUp {
		text = tLineCameUp.F(m.lang, p.stackFrom, p.stackFromLine)
	}
	d.came = &cameFrom{file: fileKey(m.diffFile()), id: idOf(d.rows[at]), text: text}
}

// stackHereRef names the open change as a layer ("" in no stack).
func (m *Model) stackHereRef() string {
	if x := m.layerHere(); x != nil {
		return stackLayerRef(x)
	}
	return ""
}
