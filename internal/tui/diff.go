package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// largeLines is how many lines of a file's diff are shown without asking: a bigger one
// is folded (design.md 3.3).
const largeLines = 5000

// diffState is the diff screen's place.
type diffState struct {
	rowList
	file int
	tree bool // t: the file tree shown under a width of 100 (diff_tree.go)
	// treeFocus: the keys go to the file tree left of the diff (h, ctrl+w h; #205), where
	// treeCur is the file under its cursor. treeW is the tree's width when the diff was last
	// drawn (0: not shown), so that h and f go to it only when it is on the screen.
	treeFocus bool
	treeCur   int
	treeW     int
	open      map[string]bool // big files opened
	// folds are the threads the user opened (true) or folded (false) with z or Z, by change
	// and thread (foldKey): kept when the file changes and over a read again (ovGen), for the
	// process only. A thread not in it has its first way (defaultOpen). foldGen counts the
	// changes, so that the rows are made again.
	folds   map[string]bool
	foldGen int
	// codes are the lines read for the threads (diff_code.go) by codeKey, codeWants the
	// reads the rows last made asked for, and codeGen counts the reads ended, so that the
	// rows are made again.
	codes     map[string]*codeRead
	codeWants []codeWant
	codeGen   int
	rowsPath  string // the file rows were made of
	rowsDiff  *readmodel.Diff
	sideCol   int      // how wide each side is, side by side (side_view.go)
	crossed   crossing // the side changed by the key before
}

// diffView is the diff screen (a view, an underView and an agentView, view.go): its place and the
// range it shows. The Model keeps the open change's one (Model.dview), so that d opens it
// where it was left, and F from a thread screen puts it on top again.
type diffView struct {
	diffState
	rng rangeState
	// want is the place the history went back to, put on once the diff is read
	// (Model.applyDiffWant; nil: none).
	want *navPlace
	// made is the question only thread just made with i, whose heading the cursor goes on
	// once the change read again has it (placeMade; "": none).
	made string
	// fromSend: the diff opened from the screen to send (R6-2): its threads sent are marked
	// and } / { go over them only.
	fromSend *sendJump
	search   diffSearch // the search that is on (/, diff_search.go)
	// marks are the marks of a layer's diff read for its files, came the line J or K put
	// the cursor on (diff_stack.go).
	marks marksState
	came  *cameFrom
	space spaceState // the changes of spaces hidden (w, diff_space.go)
}

func newDiffView() *diffView {
	return &diffView{diffState: diffState{rowList: rowList{anchor: -1, side: sideRight}}}
}

func (*diffView) asksAgent() {}

func (d *diffView) list() *rowList { return &d.rowList }

// showsMD: the threads' frames under the lines draw their comments as Markdown
// (openspec/changes/archive/2026-12-22-review-layout design-diff.md 5 章).
func (d *diffView) showsMD(m *Model) bool {
	d.build(m) // (made only when what they show changed)
	return d.cards
}

func (*diffView) hidesMD(*Model) bool { return true }

func (d *diffState) clamp(m *Model) {
	sd := m.shown()
	if sd == nil {
		return
	}
	d.file = max(min(d.file, len(sd.Files)-1), 0)
	d.build(m)
	d.cursor = max(min(d.cursor, len(d.rows)-1), 0)
	if d.anchor >= len(d.rows) {
		d.anchor = -1
	}
}

// file is the file on the screen, in the range it shows (nil before the diff is read or
// when it has none).
func (m *Model) diffFile() *readmodel.DiffFile {
	sd := m.shown()
	if sd == nil || len(sd.Files) == 0 {
		return nil
	}
	return &sd.Files[max(min(m.dview.file, len(sd.Files)-1), 0)]
}

// rowsKey is fileKey with the fix commits' diff told apart from the other ranges: its
// lines are of other commits, so the cursor does not stay on "the same line" when going
// to it or back (esc goes back to the place before), and a large file opened in one is
// not opened in the other.
func (m *Model) rowsKey(f *readmodel.DiffFile) string {
	if m.dview.rng.mode == app.RangeThread {
		return "fix:" + fileKey(f)
	}
	return fileKey(f)
}

// threadPath is the path a thread points at now.
func threadPath(th readmodel.Thread) termsafe.Text {
	if th.Anchor.Current != nil {
		return th.Anchor.Current.Path
	}
	return th.Anchor.Path
}

// cardsKey is what the threads' frames put between a screen's lines are made for: the rows
// are made again when it changes.
func (m *Model) cardsKey() string {
	// The conversation read (the words said on the threads, design-thread.md 2.2) comes after
	// the overview; whether an agent watches is said under the accepted plans (planNotes), and
	// that one replies at the end of the threads awaiting it: how long ago is drawn with the
	// row (drawnRow), so that the clock does not make the rows again.
	took := int64(0) // (when its wait ended: it moves only when another wait ends)
	if x := m.replying(); x != nil {
		took = x.Ended.UnixNano()
	}
	unread := 0 // (marked read in place, with no overview read again: gotRead)
	if m.ov != nil {
		for _, t := range m.ov.Threads {
			unread += t.Unread
		}
	}
	return fmt.Sprintf("%d/%d/%v/%v/%v/%p/%s/%d/%v/%d/%d", m.ovGen, m.dview.foldGen, m.raw, m.hides(), gl().ascii, th(),
		m.conv.key, len(m.conv.msgs), m.unwatched(), took, unread)
}

// build makes the rows of the file on the screen, when what they show changed.
func (d *diffState) build(m *Model) {
	f := m.diffFile()
	if f == nil {
		d.rows, d.built, d.cards, d.mdJobs, d.sides, d.lineFolds, d.wasFolds = nil, "", false, nil, nil, nil, nil
		return
	}
	defer d.settle()
	// The rows are made for the width the diff is drawn in, without the conversation's pane: a
	// frame wider than that is cut at the right, and a proposal in it would pass for read
	// (readIn).
	w, col := m.diffWidth(m.diffAreaW()), d.sideCols(m, f)
	sd := m.shown()
	// The frames are drawn in the rows: made again when the threads fold, the Markdown is
	// drawn or raw, or the glyphs and the theme change (not when the cursor moves).
	mdGen := -1 // (every frame drawn: a drawing of another screen ending changes nothing)
	if len(d.mdJobs) > 0 {
		mdGen = m.md.gen
	}
	room := 0 // (side by side, a long line is folded to the height too)
	if col > 0 {
		room = m.dview.fullRows(m)
	}
	key := fmt.Sprintf("%p/%s/%d/%v/%d/%d/%d/%d/%s/%s/%p/%d/%d/%d/%v", sd, m.dview.rng.mode, d.file, d.open[m.rowsKey(f)], w, mdGen, d.codeGen, m.dview.marks.gen, m.cardsKey(), m.spaceRowsKey(),
		m.look(), m.code.pieces.gen, col, room, clustersWhole.Load())
	if key == d.built {
		return
	}
	d.built = key
	d.codeWants = nil
	var jobs []mdJob
	record := m.md.record
	m.md.record = &jobs
	// The cursor and the range's start stay on the same line when the rows are made
	// again (a thread added above them, z, a new width), not on the same row number.
	var cur, anc rowID
	keep := d.rowsPath == m.rowsKey(f) && d.cursor < len(d.rows)
	if keep {
		cur = idOf(d.rows[d.cursor])
		if d.anchor >= 0 && d.anchor < len(d.rows) {
			anc = idOf(d.rows[d.anchor])
		}
	}
	sameDiff := d.rowsDiff == sd
	wasSides, high := d.sides != nil, d.cursor-d.off
	d.rows, d.sides, d.lineFolds, d.wasFolds = nil, nil, nil, nil // (the rows before are not read while the new ones are made)
	k := newRowMaker(d, m, f, w)
	if col > 0 {
		k.inSides(col)
	}
	d.rows = k.rows()
	if d.sideCol, d.sideRoom = col, room; col > 0 {
		d.lineFolds = foldRows(m.ctx, d.rows, col, sideMost(room))
		d.wasFolds = foldWas(m.ctx, d.rows, col, sideMost(room))
		d.sides = d.putSides()
	}
	turned := wasSides != (d.sides != nil) // from one column to side by side, or back
	d.rowsPath, d.rowsDiff = m.rowsKey(f), sd
	m.md.record, d.mdJobs = record, jobs
	d.cards = false
	for _, r := range d.rows {
		if r.kind == rowCard {
			d.cards = true
			break
		}
	}
	if !keep {
		// Another file: a range on the file before means nothing here.
		if d.anchor >= 0 {
			d.anchor = -1
			m.setStatus(tDiffRangeDropped.In(m.lang))
		}
		return
	}
	if turned {
		cur = d.cardHeir(cur) // (the frames are of another width)
	}
	d.keepCursor(d.heirOf(f, cur))
	if turned && wasSides {
		d.off = max(d.cursor-high, 0) // as high on the screen as it was (sideLines)
	}
	if d.anchor < 0 {
		return
	}
	d.anchor = -1
	if i := d.find(d.heirOf(f, anc)); sameDiff && !turned && i >= 0 && d.rows[i].kind == rowLine {
		d.anchor = i
	} else {
		m.setStatus(tDiffRangeDropped.In(m.lang))
	}
}

// lineCount is how many lines f's diff has.
func lineCount(f *readmodel.DiffFile) int {
	n := 0
	for _, h := range f.Hunks {
		n += len(h.Lines)
	}
	return n
}

// openLarge opens the file on the screen when it is big enough to be folded.
func (d *diffState) openLarge(m *Model) {
	f := m.diffFile()
	if f == nil || lineCount(f) <= largeLines {
		return
	}
	if d.open == nil {
		d.open = map[string]bool{}
	}
	d.open[m.rowsKey(f)] = true
}

// fileThread reports whether th is GitHub's thread on a whole file (no line).
func fileThread(th readmodel.Thread) bool {
	return th.Anchor == nil && th.GitHub != nil && th.GitHub.Subject == string(review.SubjectFile)
}

// numWidth is the cells of f's line numbers: 4, more for a file of 10000 lines and more.
func numWidth(f *readmodel.DiffFile) int {
	most := 0
	for _, h := range f.Hunks {
		most = max(most, h.OldStart+h.OldLines, h.NewStart+h.NewLines)
	}
	return max(len(itoa(most)), 4)
}

// band is a title with a rule after it to w cells: the line above a group of threads.
func band(title string, w int) string {
	s := gl().Rule + gl().Rule + " " + title + " "
	return s + strings.Repeat(gl().Rule, max(w-2-cellWidth(s), 0))
}

// foldKey is the key of th's fold in diffState.folds: the change and the thread.
func (m *Model) foldKey(id string) string {
	if m.ov == nil {
		return "/" + id
	}
	return m.ov.ID + "/" + id
}

// defaultOpen is how a thread is shown at first (design-diff.md 3 章, Q1): open, but
// resolved, outdated and gone ones are folded, unless a proposal waits on them.
func defaultOpen(th readmodel.Thread) bool {
	switch {
	case waitingProposal(th):
		return true
	case isOutdated(th), th.State == "resolved", th.GitHub != nil && (th.GitHub.Gone || th.GitHub.Resolved):
		return false
	}
	return true
}

// threadOpen reports whether th is open in the diff: as z or Z left it, or as at first.
func (d *diffState) threadOpen(m *Model, th readmodel.Thread) bool {
	if v, ok := d.folds[m.foldKey(th.ID)]; ok {
		return v
	}
	return defaultOpen(th)
}

// setOpen opens or folds the thread id, and has the rows made again.
func (d *diffState) setOpen(m *Model, id string, open bool) {
	if d.folds == nil {
		d.folds = map[string]bool{}
	}
	d.folds[m.foldKey(id)] = open
	d.foldGen++
}

// threadCard is th's rows in the diff: its heading (▾ open, ▸ folded) and, open, its frames
// (threadcard.go) col cells in, cardW wide, and its fix commits. The heading is headCol cells
// in: as the frames in the diff, one more on the title and body's screen (bodyview.go).
func (d *diffState) threadCard(m *Model, th readmodel.Thread, headCol, col, cardW int) []row {
	rows := d.cardRows(m, th, headCol, col, cardW)
	// What the two sides need to know (side_view.go): which one it is on, and the proposals
	// that wait.
	left := th.Anchor != nil && th.Anchor.Side == "LEFT"
	waits := map[string]bool{}
	for _, p := range threadProposals(th) {
		if p.Proposal == "waiting" {
			waits[propBlock(p)] = true
		}
	}
	for i := range rows {
		rows[i].left = left
		rows[i].prop = rows[i].kind == rowCard && waits[rows[i].block]
	}
	return rows
}

// cardRows is threadCard without what only the two sides need.
func (d *diffState) cardRows(m *Model, th readmodel.Thread, headCol, col, cardW int) []row {
	open := d.threadOpen(m, th)
	shape := threadShape(th)
	headW := cardW - 2 - (headCol - col)
	head := gl().Folded + " " + cardFolded(m.lang, th, headW)
	if open {
		head = gl().Unfold + " " + threadHead(m.lang, th, headW)
	}
	rows := []row{{kind: rowThread, thread: th.ID, head: true, shape: shape, indent: headCol, text: head}}
	if !open {
		return rows
	}
	pad := strings.Repeat(" ", col)
	if a := th.About; a != nil && a.Changed {
		// The text it was made on, rewritten since (body-threads design-screens.md 1.2).
		rows = append(rows, row{kind: rowCard, thread: th.ID, block: "origin",
			text: strings.Repeat(" ", headCol) + stDim.Render(cut(tBodyWas.F(m.lang, oneLine(a.Quote)), headW+2))})
	}
	if isOutdated(th) {
		// Where it was made, before its frames (design-diff.md 2.6).
		rows = append(rows, d.originRows(m, th, col, cardW)...)
	}
	// The proposal tab picked is marked when the rows are drawn (drawnRow), not here: the
	// rows are not made again for it.
	flow := flowOf(m, th, true)
	picks := map[string]string{}
	if m.pickedBlock(th) != "" {
		for _, it := range flow {
			if it.tail || it.keep {
				picks[it.id] = pad + m.pickedLine(it, cardW)
			}
		}
	}
	for _, l := range cardLines(m, th, flow, cardOpt{width: cardW, cut: true, fixKey: true}) {
		r := row{kind: rowCard, thread: th.ID, block: l.block, nth: l.nth, text: pad + l.text, cut: l.cut}
		if l.nth == 0 {
			r.picked = picks[l.block]
		}
		rows = append(rows, r)
	}
	for _, fc := range th.OtherFixes() { // (those linked after its plan are under the plan)
		rows = append(rows, row{kind: rowCard, thread: th.ID, block: "fix:" + fc.OID,
			text: pad + stDim.Render(cut(" + "+fixLine(m.lang, fc)+tFixLineKey.In(m.lang), cardW))})
	}
	if s := m.replyingLine(th, cardW); s != "" {
		rows = append(rows, row{kind: rowCard, thread: th.ID, block: noteReplying, text: pad + s, indent: col, cardW: cardW})
	}
	return rows
}

// groupRows is a title and ths folded to one row each: the Markdown preview's (preview.go;
// the diff draws its threads with threadCard).
func groupRows(l i18n.Lang, title i18n.Text, ths []readmodel.Thread, w int) []row {
	if len(ths) == 0 {
		return nil
	}
	rows := []row{{kind: rowInfo, text: title.F(l, len(ths))}}
	for _, th := range ths {
		rows = append(rows, threadRows(l, th, true, w)...)
	}
	return rows
}

// threadRows are the rows of a thread under a block of the Markdown preview (preview.go;
// the diff draws its threads framed, threadCard): every comment with its writer's
// mark (from the author column) on a line of its own and the body indented below it, or
// one row when folded. Each comment's rows have its line's shape (diff_tree.go): a draft
// ┃ and "未送信", a sent one │, the agent's draft ◆. The first row names who started the
// thread and its state (threadHead).
func threadRows(l i18n.Lang, th readmodel.Thread, fold bool, w int) []row {
	right := threadHeadShort(l, th)
	draft := ghDraftHead(l, th)
	add := func(rows []row, shape lineShape, head bool, text string) []row {
		return append(rows, row{kind: rowThread, thread: th.ID, head: head, shape: shape, text: text})
	}
	if fold || (len(th.Comments) == 0 && draft == "") {
		shape := threadShape(th)
		bar := threadIndent + shape.bar()
		n := len(th.Comments)
		if th.Talk != nil {
			n += th.Talk.Says // (a talk's words are in its flow too)
		}
		what := tFoldCount.N(l, n, n)
		if onlyGHDraft(th) {
			what = tFoldUnsent.In(l)
			if th.Lost() != nil {
				what = tFoldLost.In(l)
			}
		}
		text := bar + threadMark(th) + " " + where(l, th) + "  " + firstLine(th) + what
		return add(nil, shape, true, spread(cut(text, w-cellWidth(right)-2), right, w-1))
	}
	var rows []row
	for i, c := range th.Comments {
		shape := shapeSent
		if c.Draft {
			shape = shapeDraft
		}
		bar := threadIndent + shape.bar()
		head := bar + who(l, c)
		if c.Round != nil {
			head += tRoundParen.F(l, *c.Round)
		}
		if c.Draft {
			head += tSep.In(l) + tUnsent.In(l)
		}
		if i == 0 {
			head = spread(head, right, w-1)
		}
		rows = add(rows, shape, i == 0, head)
		for _, line := range wrap(c.Body, bar+"  ", w-1) {
			rows = add(rows, shape, false, line)
		}
	}
	if draft != "" {
		// The draft to GitHub, under the comments, marked as not sent (#81); the agent's is
		// its proposal.
		r := ghDraft(th)
		shape := draftShape(r)
		bar := threadIndent + shape.bar()
		head := bar + draft
		if len(rows) == 0 {
			// The thread's id and state on the right give way to the mark of the draft
			// (who wrote it, not sent) when both do not fit (#209: the diff's panel is
			// narrower than the screen).
			r := right
			if cellWidth(head)+cellWidth(right)+2 > w-1 {
				r = ""
			}
			head = spread(cut(head, w-cellWidth(r)-2), r, w-1)
		}
		rows = add(rows, shape, len(rows) == 0, head)
		for _, line := range wrap(r.Body, bar+"  ", w-1) {
			rows = add(rows, shape, false, line)
		}
	}
	for _, fc := range th.FixCommits {
		rows = add(rows, shapeSent, false, threadIndent+shapeSent.bar()+fixLine(l, fc)+tFixLineKey.In(l))
	}
	return rows
}

func (d *diffView) keys(m *Model) string {
	if m.mo.slash {
		return hintJoin(m.lang, tSearchKeyType, tSearchKeyGo, tKeyCancel)
	}
	items := d.hintItems(m)
	if d.search.term != "" && !d.treeFocus && d.anchor < 0 {
		// n, N and esc are the search's now: what they did before is not shown.
		out := []i18n.Text{tSearchKeyNext, tSearchKeyEnd}
		for _, t := range items {
			if t != tKeyFiles && t != tKeyFixBack && t != tKeySendBack {
				out = append(out, t)
			}
		}
		items = out
	}
	items = d.sideKeys(m, items)
	if len(items) > 0 && items[len(items)-1] == tKeySpaceBack {
		return m.hintJoinLast(items)
	}
	return hintJoin(m.lang, items...)
}

func (*diffView) help(m *Model) []string { return helpOf(m, tDiffHelp) }

// hintItems are the keys' line of the diff by where the cursor is and the state (openspec
// key-hints design-screens.md 1.1〜1.4), the most used first.
func (d *diffView) hintItems(m *Model) []i18n.Text {
	switch {
	case d.treeFocus && m.seenTakes():
		return []i18n.Text{tKeyToFile, tKeySeeOrNot, tKeyTreeDiff}
	case d.treeFocus:
		return []i18n.Text{tKeyToFile, tKeyTreeBack}
	case d.rng.mode == app.RangeThread:
		return []i18n.Text{tKeyFixBack, tKeyFiles}
	case d.anchor >= 0:
		out := []i18n.Text{tKeyWiden}
		switch {
		case !m.canLineComment():
		case m.asksOnLines():
			out = append(out, tKeyDraftToSend)
		default:
			out = append(out, tKeyRangeComment)
		}
		if m.canAskOnLine() {
			out = append(out, tKeyAskOnly)
		}
		return append(out, tKeyCancel)
	case d.fromSend != nil:
		return []i18n.Text{tKeySendComments, tKeyThread, tKeySendBack}
	}
	var r *row
	if d.cursor >= 0 && d.cursor < len(d.rows) {
		r = &d.rows[d.cursor]
	}
	if r != nil && r.inThread() {
		if th := m.findThread(r.thread); th != nil {
			if !d.threadOpen(m, *th) {
				return []i18n.Text{tKeyUnfold, tKeyReadAll, tKeyThreads}
			}
			// After review-layout's stage 3 (design-screens.md 1.4): what is written on it
			// first; F, }/{, Z and m wait in ?.
			return m.threadHints(*th)
		}
	}
	f := m.diffFile()
	line := r != nil && r.kind == rowLine
	// R: since the last review, since the last sending and back; none when there is neither
	// (it is refused).
	var rk []i18n.Text
	switch next := m.nextRange(); {
	case next == app.RangeSinceReview:
		rk = []i18n.Text{tKeySince}
	case next == app.RangeSent:
		rk = []i18n.Text{tKeySent}
	case next == app.RangeTrunk:
		rk = []i18n.Text{tKeyTrunk}
	case m.inRange() && m.stackShown() != nil:
		rk = []i18n.Text{tKeyLayerOnly}
	case m.inRange():
		rk = []i18n.Text{tKeyWholeRange}
	}
	if m.spacesOn() {
		rk = []i18n.Text{tKeySpaceBack} // (R waits in ?)
		if r != nil && r.kind == rowSpace {
			out := []i18n.Text{tKeySpaceOpen}
			if m.seenTakes() {
				out = append(out, m.seenKeyHint())
			}
			return append(out, tKeyFiles, tKeySpaceBack)
		}
	}
	comment := line && m.canLineComment()
	// p works on any row of a Markdown file: it takes n/N's place.
	files := tKeyFiles
	if f != nil && !m.inRange() && isMarkdown(f.Path) && f.Status != "deleted" && !f.PathAltered {
		files = tDiffKeyPreview
	}
	// Another person's pull request (openspec/changes/archive/2026-12-25-tui-ask-thread design.md 2.1): c is
	// the draft to send and i asks on the line, said so side by side.
	theirs := m.asksOnLines()
	ask := line && m.canAskOnLine()
	keyC := tKeyComment
	if theirs {
		keyC = tKeyDraftToSend
	}
	if m.convPane {
		var out []i18n.Text
		switch {
		case ask:
			out = append(out, tKeyAskOnly)
		case !theirs || !line: // (a closed pull request's line takes no i)
			out = append(out, tKeyOnLine)
		}
		if _, ok := m.paneProposal(); ok {
			out = append(out, tKeyAccept, tKeyEditIt, tKeyDropProposal)
			if comment {
				out = append(out, keyC)
			}
			return out
		}
		if comment {
			out = append(out, keyC)
		}
		if comment || ask {
			out = append(out, tKeyRange)
		}
		return append(out, tKeyThreads, tKeyFiles)
	}
	if m.seenTakes() {
		// v in the place of }/{, which waits in ?, but where R does nothing
		// (openspec/changes/archive/2026-12-26-diff-reading design.md 2 章).
		v, last := m.seenKeyHint(), rk
		if len(last) == 0 {
			last = []i18n.Text{tKeyThreads}
		}
		switch {
		case r != nil && r.kind == rowLarge:
			return []i18n.Text{tKeyOpenLarge, v, files}
		case f != nil && f.Binary:
			return []i18n.Text{v, tKeyFiles}
		case !line:
			return append([]i18n.Text{v, tKeyThreads, files}, rk...)
		case ask && comment:
			return append([]i18n.Text{keyC, tKeyAskOnly, tKeyRange, v}, last...)
		case ask:
			return append([]i18n.Text{tKeyAskOnly, tKeyRange, v, files}, last...)
		case comment:
			return append([]i18n.Text{keyC, tKeyRange, v, files}, last...)
		}
		return append([]i18n.Text{v, files}, last...)
	}
	switch {
	case r != nil && r.kind == rowLarge:
		return []i18n.Text{tKeyOpenLarge, files}
	case f != nil && f.Binary:
		return []i18n.Text{tKeyFiles}
	case !line:
		return append([]i18n.Text{tKeyThreads, files}, rk...)
	}
	var out []i18n.Text
	if ask {
		// Six with "?": with R that works n/N (or p) waits in ?, without it C does.
		if comment {
			out = append(out, keyC)
		}
		out = append(out, tKeyAskOnly, tKeyRange, tKeyThreads)
		switch {
		case comment && len(rk) > 0:
			return append(out, rk...)
		case comment:
			return append(out, files)
		}
		return append(append(out, files), rk...)
	}
	if comment {
		out = append(out, keyC, tKeyRange)
	}
	out = append(out, tKeyThreads, files)
	if len(rk) == 0 && m.canWholeComment() {
		// No last review: R is refused, so the comment on the whole takes its place.
		return append(out, tKeyWholeComment)
	}
	return append(out, rk...)
}

// canLineComment reports whether c may put a comment on a line of the open change (the
// way c goes, key): an open change, or one's own published pull request's local memo. A
// draft for a pull request (theirs, or one's own published) takes the whole diff only, so
// it is refused in a range (openLineDraft).
func (m *Model) canLineComment() bool {
	if m.ov == nil {
		return false
	}
	theirs := isTheirs(m.ov.BoardItem)
	if !theirs && m.ov.State != "published" {
		return m.ov.State == "open"
	}
	if theirs && m.ov.State != "open" {
		return false
	}
	// The diff from the trunk has the head's lines too: the layer's own take a draft.
	return !m.inRange() || m.dview.rng.mode == app.RangeTrunk
}

// hintJoin is items in l as a keys' line (two spaces between).
func hintJoin(l i18n.Lang, items ...i18n.Text) string {
	parts := make([]string, 0, len(items))
	for _, t := range items {
		parts = append(parts, t.In(l))
	}
	return strings.Join(parts, "  ")
}

// title is the change's branches and the range, with the file and its number when there
// is one.
func (d *diffView) title(m *Model) string {
	head := ""
	if m.ov != nil {
		head = oneLine(m.ov.Head) + " " + gl().RightArrow + " " + oneLine(m.ov.Base) + "  "
	}
	if j := d.fromSend; j != nil {
		head = tToSendBack.F(m.lang, j.nth, j.of) + "  " + head
	}
	w := max(m.width, 20) - 1
	f, right := m.diffFile(), ""
	if f != nil {
		right = oneLine(f.Path) + " (" + itoa(d.file+1) + "/" + itoa(len(m.shown().Files)) + ")"
	}
	free := w - cellWidth(head) - cellWidth(right)
	if c := m.opt.Crumb; c != "" {
		free -= cellWidth(c) + 1
	}
	if m.ov != nil {
		s := m.rangeTitle(free - 1) // (a space before the file)
		head += s
		free -= cellWidth(s)
	}
	if f == nil {
		return head
	}
	// Who watches, when there is much room between the two (local-canvas design-review.md
	// 2.4): whole or not at all.
	if free >= diffWatchRoom {
		if s := m.watchShort(free - 4); s != "" {
			right = s + "  " + right
		}
	}
	return spread(head, right, w)
}

// diffWatchRoom is the least room between the diff's heading and its file for who watches.
const diffWatchRoom = 30

func (d *diffView) lines(m *Model, w, room int) []string {
	if m.diffFile() == nil {
		msg := tDiffLoading.In(m.lang)
		sd := m.shown()
		switch {
		case m.gitErr != "":
			msg = tOvGitErr.F(m.lang, m.gitErr)
		case m.inRange() && d.rng.err != "":
			msg = tDiffReadErr.F(m.lang, d.rng.err)
		case sd != nil && sd.Note != "":
			msg = " " + sd.Note.String()
		case sd != nil && d.rng.mode == app.RangeSinceReview:
			msg = tDiffNoChangeSince.In(m.lang)
		case sd != nil && d.rng.mode == app.RangeSent:
			msg = tDiffNoChangeSent.In(m.lang)
		case sd != nil:
			msg = tDiffEmpty.In(m.lang)
		}
		d.noteTree(m.treeWidth(w))
		return m.diffPanels([]string{msg}, w, room)
	}
	d.noteTree(m.treeWidth(w))
	rows := room               // all the lines: the panels' and the notes' around them
	room = m.diffRoom(w, room) // the rows inside the diff's panel (#209)
	d.build(m)
	d.askMD(m)
	g, dw := d.drawing(m), m.diffWidth(w)
	if d.sides != nil {
		return m.diffPanels(d.sideLines(m, g, dw, room), w, rows)
	}
	d.off = d.shownFrom(room)[0]
	var body []string
	for i := d.off; i < len(d.rows) && i < d.off+room; i++ {
		body = append(body, d.drawRow(m, g, i, onBoth, dw))
	}
	return m.diffPanels(body, w, rows)
}

// diffDrawing is what the rows of one drawing of the diff go by.
type diffDrawing struct {
	lo, hi  int          // the range V started, the cursor alone without one
	pointed map[int]bool // the head's lines an agent pointed at
	// cur is the row under the cursor: the rows of the frame it is in are marked when they
	// are drawn, so that j and k do not make the rows again (design-diff.md 5 章).
	cur row
}

func (d *diffView) drawing(m *Model) diffDrawing {
	g := diffDrawing{lo: d.cursor, hi: d.cursor}
	if d.anchor >= 0 {
		g.lo, g.hi = min(d.anchor, d.cursor), max(d.anchor, d.cursor)
	}
	if !m.inRange() { // (the lines are the head's in the whole change's diff only)
		g.pointed = m.agentPointed(m.diffFile().Path)
	}
	if d.cursor < len(d.rows) {
		g.cur = d.rows[d.cursor]
	}
	return g
}

// drawRow is row i in w cells: whole (half onBoth), or the first cell of the side half of it.
func (d *diffView) drawRow(m *Model, g diffDrawing, i int, half sideOn, w int) string {
	return d.drawCell(m, g, i, 0, half, w)
}

// drawCell is drawRow of the cell part of row i on the side half.
func (d *diffView) drawCell(m *Model, g diffDrawing, i, part int, half sideOn, w int) string {
	r := d.searchRowOn(m, i, half)
	sel := d.anchor >= 0 && i >= g.lo && i <= g.hi && (half == onBoth || half.has(d.side)) // (on the side picked on)
	// With the keys on the file tree, its cursor is the one shown (#205).
	cursor := i == d.cursor && !d.treeFocus
	if half != onBoth {
		r = r.onSide(half)
		if f := d.foldOn(i, half); f != nil {
			r = r.foldedAt(f, part)
		}
		cursor = cursor && half.has(d.side)
	}
	// A line an agent pointed at (design-agent.md): on a purple ground, on the head's side.
	r.pointed = r.kind == rowLine && !sel && r.line.Kind != "del" && r.line.New > 0 && half != onLeft && g.pointed[r.line.New]
	inCard := !d.treeFocus && g.cur.kind == rowCard && g.cur.block != "" && !strings.HasPrefix(g.cur.block, cardGap) &&
		r.kind == rowCard && r.thread == g.cur.thread && r.block == g.cur.block
	s := renderRowIn(r, cursor, inCard, sel, w)
	if r.pointed && len(r.found) == 0 && !r.coded { // (with matches or the code's colours, renderRowIn puts the ground around them)
		s = stAgentLine.Render(fitStyled(ansi.Strip(s), w))
	}
	if d.sentRow(d.rows[i]) {
		// A comment the screen to send had selected (R6-2): on a blue ground.
		s = stSendMark.Render(fitStyled(ansi.Strip(s), w))
	}
	return s
}

// under are the rows around the cursor, shown above the input of c or C.
func (d *diffView) under(m *Model, w, room int) []string {
	if m.diffFile() == nil {
		return nil
	}
	d.build(m)
	var out []string
	off := scrollSpan(d.off, d.cursor, d.cursor+1, room, len(d.rows))
	for i := off; i < len(d.rows) && i < off+room; i++ {
		out = append(out, renderRow(d.searchRow(m, i), i == d.cursor, false, w))
	}
	return out
}

// underAt is the diff around the input written under the cursor's line (c, design-send.md
// 1.3): the rows to the cursor's (above the input) and a few after it (below), room in all.
func (d *diffView) underAt(m *Model, w, room int) (above, below []string) {
	if m.diffFile() == nil {
		return nil, nil
	}
	d.build(m)
	return d.around(m, room, func(i int, cursor bool) string { return renderRow(d.searchRow(m, i), cursor, false, w) })
}

// sentRow reports whether r is a row of a thread the screen to send had selected, the
// diff opened from it (R6-2).
func (d *diffView) sentRow(r row) bool {
	return d.fromSend != nil && r.inThread() && d.fromSend.threads[r.thread]
}

// lineNums are the numbers of the line r on both sides, in their columns, and its sign; on
// one of the two sides, its number there alone, or the mark of the rest of a line folded.
func lineNums(r row) (nums, sign string) {
	nw := max(r.numW, 4)
	num := func(n int) string {
		if r.cont {
			return strings.Repeat(" ", nw-1) + gl().Cont
		}
		if n == 0 {
			return strings.Repeat(" ", nw)
		}
		return fmt.Sprintf("%*d", nw, n)
	}
	sign = " "
	switch r.line.Kind {
	case "add":
		sign = "+"
		if isPair(r.line) {
			sign = "~"
		}
	case "del":
		sign = "-"
	}
	switch r.half {
	case onLeft:
		return num(r.line.Old), sign
	case onRight:
		return num(r.line.New), sign
	}
	return num(r.line.Old) + " " + num(r.line.New), sign
}

func renderRow(r row, cursor, selected bool, w int) string {
	return renderRowIn(r, cursor, false, selected, w)
}

// renderRowIn is renderRow with the mark of the frame the cursor is in (inCard): its rows
// have the cursor's bar, dim, in the mark's column (design-diff.md 2.1).
func renderRowIn(r row, cursor, inCard, selected bool, w int) string {
	if look := th().code; look != nil && r.coded {
		return look.row(r, cursor, selected, w) // (diff_color.go)
	}
	mark := " "
	if cursor || inCard {
		mark = gl().Bar
	}
	var s, tail string
	switch r.kind {
	case rowLine:
		nums, sign := lineNums(r)
		style := func(t string) string {
			switch {
			case selected:
				return stSelect.Render(t)
			case r.pointed:
				return stAgentLine.Render(t)
			case isPair(r.line): // (changed in spaces only: no color)
				return t
			case r.line.Kind == "add":
				return stAdd.Render(t)
			case r.line.Kind == "del":
				return stDel.Render(t)
			}
			return t
		}
		rest := sign + " " + expandTabs(r.code())
		// A layer's mark at the right end: the line's text is cut for it, never the mark
		// (design-tui.md 5 章), unless the row is too narrow for both.
		if mw := r.markCells(cellWidth(nums), w); mw > 0 {
			tail = " " + stDim.Render(r.mark)
			w -= mw
		}
		words := wordsOn(r, groundOf(r, selected))
		if (len(r.found) > 0 || len(words) > 0) && w-1 > cellWidth(nums)+1 {
			sep := style(" ")
			if r.ranged {
				sep = r.rangeShape.style().Render(gl().RangeBar)
			}
			lead, text, room := sign+" ", r.code(), w-2-cellWidth(nums)
			s = style(nums) + sep
			if len(words) > 0 { // (on a line added or removed alone, wordsOn)
				st := stAdd
				if r.line.Kind == "del" {
					st = stDel
				}
				s += paintFoundAt(lead, text, r.found, r.foundAt, room, underWords(lead, text, words, st))
			} else {
				s += paintFound(lead, text, r.found, r.foundAt, room, style)
			}
		} else if r.ranged && w-1 > cellWidth(nums)+1 {
			// A range thread's line: its bar between the numbers and the sign (design-diff.md 2.3).
			s = style(nums) + r.rangeShape.style().Render(gl().RangeBar) + style(fit(rest, w-2-cellWidth(nums)))
		} else {
			s = style(fit(nums+" "+rest, w-1))
		}
	case rowHunk:
		text := " " + r.text
		if r.half != onBoth {
			text = r.text // (beside the lines' numbers, as the design comps have it)
		}
		s = stHunk.Render(cut(text, w-1))
	case rowThread:
		s = threadRowText(r, w)
	case rowCard:
		s = r.text // drawn when the rows were made, w-1 cells
	default:
		t := cut(" "+r.text, w-1)
		if r.half != onBoth && r.line.New > 0 { // (a line outside the hunks)
			t = cut(r.outsideLead()+"  "+expandTabs(r.code()), w-1)
		}
		switch {
		case r.warn:
			t = stWarn.Render(t)
		case r.dim:
			t = stDim.Render(t)
		}
		s = t
	}
	s += tail
	switch {
	case cursor:
		return stCursor.Render(mark) + s
	case inCard:
		return stDim.Render(mark) + s
	}
	return mark + s
}

// moveTo is the next row from the cursor by step that the cursor may stop at: with a
// range started, only the lines of the same hunk. Side by side it goes over the rows of the
// side it is on, step counted in the lines of the screen.
func (d *diffState) moveTo(step int) int {
	i := d.cursor + step
	if d.sides != nil {
		i = d.sides.walk(d.cursor, d.side, step)
	}
	if d.anchor < 0 {
		return max(min(i, len(d.rows)-1), 0)
	}
	h := d.rows[d.anchor].hunk
	dir := 1
	if step < 0 {
		dir = -1
	}
	best := d.cursor
	for j := d.cursor + dir; j >= 0 && j < len(d.rows); j += dir {
		r := d.rows[j]
		if r.kind == rowHunk || (r.kind == rowLine && r.hunk != h) {
			break
		}
		if r.kind == rowLine && d.onSide(j) {
			best = j
			if (dir > 0 && j >= i) || (dir < 0 && j <= i) {
				break
			}
		}
	}
	return best
}

// length is how far moveTo may go at most: the rows, or the lines of the screen that the side
// the cursor is on takes.
func (d *diffState) length() int {
	if d.sides != nil {
		return len(d.sides.cells[d.side])
	}
	return len(d.rows)
}

// shownRows is how many of the diff's rows show on the screen, as they are drawn: in the
// review screen, under the tabs' heading and with the conversation's pane when it is open
// (tabsView.lines), or on its own (#270).
func (d *diffView) shownRows(m *Model) int { return d.rowsIn(m, m.frameRoom(d.keys(m))) }

// fullRows is shownRows as if no question were asked: one of several lines takes them from
// under the diff, and nothing of it moves for that (design-fold.md 5 章).
func (d *diffView) fullRows(m *Model) int {
	return d.rowsIn(m, m.frameRoom("")+max(len(m.questionLines()), 1)-1)
}

// rowsIn is how many of the diff's rows show in room lines of a screen's body.
func (d *diffView) rowsIn(m *Model, room int) int {
	w, tabbed := max(m.width, 20), false
	for _, v := range slices.Backward(m.stack) { // (another screen may be over the diff's)
		if _, tabbed = v.(*tabsView); tabbed {
			break
		}
		if _, ok := v.(*diffView); ok {
			break
		}
	}
	if tabbed {
		room = m.tabRoom(room)
		if m.convPane {
			w, room = besideConvPane(w, room)
		}
	}
	return m.diffRoom(w, room)
}

func (d *diffView) key(m *Model, s string) tea.Cmd {
	d.settle() // (moved by what is no key of the diff's, a search's enter, and not drawn since)
	views := len(m.stack)
	defer func() {
		d.settle()
		if len(m.stack) == views && m.input == nil { // (still on the diff)
			d.tellRange(m)
		}
	}()
	sd := m.shown()
	switch s { // vim's moves between windows (#205), given by Model.motion
	case "ctrl+w h":
		s = "h"
	case "ctrl+w l":
		s = "l"
	}
	if cmd, took := d.treeKey(m, s); took {
		return cmd
	}
	last := d.crossed
	d.crossed = crossing{}
	if d.search.term != "" {
		switch {
		case s == "esc" && d.anchor < 0: // (a range begun ends first)
			d.search = diffSearch{}
			return nil
		case s == "n":
			d.searchStep(m, 1)
			return nil
		case s == "N":
			d.searchStep(m, -1)
			return nil
		}
	}
	if d.rng.mode == app.RangeThread && (s == "q" || s == "esc") {
		return m.leaveFixes()
	}
	if s == "R" {
		return m.cycleRange()
	}
	switch s {
	case "v": // the file seen or not (file_seen.go), wherever the cursor is in it
		if d.anchor >= 0 {
			m.setStatus(tSeenInRange.In(m.lang))
			return nil
		}
		return m.toggleSeen(d.file, true)
	case "w": // the changes of spaces hidden or not (diff_space.go)
		return m.toggleSpaces()
	case "|": // one column or side by side (side_view.go)
		return d.toggleSides(m)
	case "@": // the agent asked about the thread or the line at the cursor (ask_question.go)
		return m.openAskOn("", m.spotInDiff())
	case "]v", "[v":
		if i := m.stepUnseen(d.file, s); i >= 0 {
			m.gotoFile(i)
		}
		return nil
	}
	if s == "A" {
		return m.askFromDiff()
	}
	if s == "b" {
		return m.baseKey() // (restack.go: what the diff's warning of a lower layer changed says)
	}
	if s == "m" {
		toggleRaw(m) // the frames' Markdown drawn or raw
		return nil
	}
	if sd != nil {
		d.build(m)
	}
	// The keys of the thread the cursor is in come first; the conversation's pane takes its
	// keys outside the threads only (design-diff.md 4 章).
	var at *readmodel.Thread
	if sd != nil && d.anchor < 0 && d.cursor < len(d.rows) && d.rows[d.cursor].inThread() && d.rng.mode != app.RangeThread {
		at = m.findThread(d.rows[d.cursor].thread)
	}
	if at != nil {
		switch s {
		case "a", "e", "x":
			if m.unfoldFirst(*at) {
				return nil
			}
			if p, ok := m.threadProposal(*at); ok && s == "a" && m.readFirst(*at, p) {
				return nil
			}
		}
		if cmd, took := m.threadKey(*at, s); took {
			return cmd
		}
	} else if cmd, took := m.paneKey(s); took {
		return cmd
	}
	if sd == nil {
		if s == "q" || s == "esc" {
			m.pop()
		}
		return nil
	}
	if s == "i" && at == nil && m.asksOnLines() {
		// Off the threads of another person's pull request: a question only thread on the
		// line (openspec/changes/archive/2026-12-25-tui-ask-thread design.md 3.1).
		return m.openLineQuestion()
	}
	switch s {
	case "r", "i", "a", "e", "x", "X", "tab":
		if d.anchor < 0 && d.rng.mode != app.RangeThread {
			m.setStatus(tThreadKeysOn.In(m.lang))
			return nil
		}
	}
	room := d.shownRows(m)
	switch s {
	case "q":
		m.pop()
	case "esc":
		if d.anchor >= 0 {
			d.anchor = -1
			return nil
		}
		if d.fromSend != nil {
			return m.navBack() // back to the screen to send (R6-2)
		}
		m.pop()
	case "F":
		if d.cursor < len(d.rows) && d.rows[d.cursor].inThread() {
			return m.showFixes(d.rows[d.cursor].thread, false)
		}
		if d.rng.mode == app.RangeThread {
			m.setStatus(tDiffShowingFixes.In(m.lang))
			return nil
		}
		m.setStatus(tDiffFOnThread.In(m.lang))
	case "j", "down":
		d.cursor = d.moveTo(1)
	case "k", "up":
		d.cursor = d.moveTo(-1)
	case "ctrl+d", "pgdown":
		d.cursor = d.moveTo(pageStep(room, "ctrl+d"))
	case "ctrl+u", "pgup":
		d.cursor = d.moveTo(pageStep(room, "ctrl+u"))
	case "ctrl+f", "ctrl+b":
		d.cursor = d.moveTo(pageStep(room, s))
	case "home":
		d.cursor = d.moveTo(-d.length())
	case "G", "end":
		d.cursor = d.moveTo(d.length())
	case "n", "N":
		step := 1
		if s == "N" {
			step = -1
		}
		next := d.file + step
		if next < 0 || next >= len(sd.Files) {
			m.setStatus(tDiffNoMoreFiles.In(m.lang))
			return nil
		}
		m.gotoFile(next)
	case "}", "{":
		step := 1
		if s == "{" {
			step = -1
		}
		for i := d.cursor + step; i >= 0 && i < len(d.rows); i += step {
			// From the screen to send, only the comments it sends (R6-2).
			if d.rows[i].kind == rowThread && d.rows[i].head && (d.fromSend == nil || d.sentRow(d.rows[i])) {
				d.cursor, d.anchor = i, -1
				return nil
			}
		}
		if d.fromSend != nil {
			m.setStatus(tSendNoMore.In(m.lang))
			return nil
		}
		m.setStatus(tDiffNoMoreThreads.In(m.lang))
	case "z":
		// The thread at the cursor, or under the diff's line it is on (design-diff.md 3 章).
		id := d.threadAt()
		th := m.findThread(id)
		if th == nil {
			m.setStatus(tDiffNoThreadHere.In(m.lang))
			return nil
		}
		d.setOpen(m, id, !d.threadOpen(m, *th))
		d.anchor = -1
		d.build(m)
	case "Z":
		// Fold every thread when one is open, open them all when none is.
		if m.ov == nil {
			return nil
		}
		// Judged on the threads this file shows (the whole PR's comments, other files' and
		// the hidden ones do not count); set on every thread the diff shows somewhere.
		anyOpen := false
		for _, r := range d.rows {
			if r.kind == rowThread {
				if th := m.findThread(r.thread); th != nil && d.threadOpen(m, *th) {
					anyOpen = true
					break
				}
			}
		}
		for _, th := range m.ov.Threads {
			if th.Anchor != nil || fileThread(th) {
				d.setOpen(m, th.ID, !anyOpen)
			}
		}
		d.anchor = -1
		d.build(m)
	case "h":
		if d.sides != nil && d.anchor >= 0 {
			m.setStatus(tSideRangeMove.In(m.lang))
			return nil
		}
		// Side by side, from the side after to the one before first.
		if d.sides != nil && d.side == sideRight {
			d.cross(sideLeft, last)
			return nil
		}
		// To the file tree left of the diff (#205); with none beside it, f's list.
		if !d.focusTree(len(sd.Files)) {
			if m.sideChosen() && m.diffAreaW() >= sideLeastW {
				m.setStatus(tSideTree.In(m.lang))
				return nil
			}
			m.setStatus(tTreeNotShown.In(m.lang))
		}
	case "l":
		if d.sides != nil && d.anchor >= 0 {
			m.setStatus(tSideRangeMove.In(m.lang))
			return nil
		}
		// From the side before to the one after; in one column, already on the diff.
		if d.sides != nil && d.side == sideLeft {
			d.cross(sideRight, last)
		}
	case "f":
		// The file tree when it is beside the diff (#205), the full list when it is not.
		if !d.focusTree(len(sd.Files)) {
			m.pushView(&filesView{cur: d.file})
		}
	case "t":
		// The file tree (diff_tree.go): always from a width of 100, shown or hidden under it.
		if w := m.diffAreaW(); m.sideChosen() && w >= sideLeastW {
			if w >= sideTreeW {
				m.setStatus(tSideTreeOn.In(m.lang))
				return nil
			}
			m.setStatus(tSideTree.In(m.lang))
			return nil
		}
		if max(m.width, 20) >= navWide {
			m.setStatus(tTreeWide.In(m.lang))
			return nil
		}
		d.tree = !d.tree
		if !d.tree {
			d.treeFocus, d.treeW = false, 0
		}
		if d.tree && m.diffAreaW() < diffLeastW+1+treeLeastW {
			m.setStatus(tTreeNarrow.In(m.lang))
		} else if d.tree {
			m.setStatus(tTreeShown.In(m.lang))
		} else {
			m.setStatus(tTreeHidden.In(m.lang))
		}
	case "V":
		if d.anchor >= 0 {
			d.anchor = -1
			return nil
		}
		if d.rng.mode == app.RangeThread {
			m.setStatus(tDiffNoCommentFix.In(m.lang))
			return nil
		}
		if d.cursor < len(d.rows) && d.rows[d.cursor].kind == rowLine {
			d.anchor = d.cursor
			if d.sides == nil { // (side by side, the lines picked are told: tellRange)
				m.setStatus(tDiffRangeStarted.In(m.lang))
			}
		} else {
			m.setStatus(tDiffVOnLine.In(m.lang))
		}
	case "c":
		// A pull request's line comment is a draft (design-send.md 1.2): another person's
		// goes with the review, one's own's is a local memo. Before the pull request it is a
		// local comment for the agent.
		if m.ov != nil && (isTheirs(m.ov.BoardItem) || m.ov.State == "published") {
			return m.openLineDraft()
		}
		return m.openLineComment()
	case "C":
		return m.openWholeComment()
	case "p":
		return m.openPreview()
	case "enter":
		if d.cursor >= len(d.rows) {
			return nil
		}
		r := d.rows[d.cursor]
		switch r.kind {
		case rowThread, rowCard:
			return m.openThread(r.thread)
		case rowLarge:
			d.openLarge(m)
			d.build(m)
		case rowSpace:
			d.openHunk(m, r.hunk)
		}
	}
	return nil
}

// placeMade puts the cursor on the heading of the thread just made (made), once the change
// as it is read now has it: a reading begun before it was made leaves it waiting.
func (d *diffView) placeMade(m *Model) {
	if d.made == "" || m.findThread(d.made) == nil {
		return
	}
	id := d.made
	d.made = ""
	// What the user began meanwhile stays where it is: an input open, a range being picked.
	if m.shown() == nil || m.input != nil || d.anchor >= 0 {
		return
	}
	d.build(m)
	if i := d.find(rowID{kind: rowThread, thread: id}); i >= 0 {
		d.cursor = i
	}
}

// threadAt is the thread the cursor is in (its heading or its frames), or, on a diff's line,
// the first thread under that line ("" for none).
func (d *diffState) threadAt() string {
	if d.cursor >= len(d.rows) {
		return ""
	}
	if r := d.rows[d.cursor]; r.inThread() {
		return r.thread
	} else if r.kind != rowLine {
		return ""
	}
	for i := d.cursor + 1; i < len(d.rows) && d.rows[i].inThread(); i++ {
		if d.rows[i].kind == rowThread {
			return d.rows[i].thread
		}
	}
	return ""
}

// gotoFile shows file i of the diff from its top.
func (m *Model) gotoFile(i int) {
	m.dview.file, m.dview.cursor, m.dview.off, m.dview.anchor, m.dview.want = i, 0, 0, -1, nil
	m.dview.build(m)
}

// lineTarget is where c on the diff puts a comment: the line under the cursor, or the
// range V started. A range is in one hunk; it is on the head's side (RIGHT) unless it
// has removed lines and no added one (design.md 3.4).
func (m *Model) lineTarget() (path, side string, start, line int, err string) {
	d := m.dview
	f := m.diffFile()
	if f == nil || d.cursor >= len(d.rows) || d.rows[d.cursor].kind != rowLine {
		return "", "", 0, 0, tDiffCOnLine.In(m.lang)
	}
	if f.PathAltered {
		return "", "", 0, 0, tDiffNoCommentName.In(m.lang)
	}
	if m.dview.rng.mode == app.RangeThread {
		return "", "", 0, 0, tDiffNoCommentFix.In(m.lang)
	}
	side, start, line = m.pickLines()
	left := side == "LEFT"
	if left && (d.rng.mode == app.RangeTrunk || m.sinceNarrowed()) && d.addedBetween() {
		return "", "", 0, 0, tSideBetween.In(m.lang) // (no line removed in it, as the ones below say)
	}
	// Since the last hand-off, the base's side is the head handed off; a comment goes on
	// the change's diff (base…head), so the lines must be in one of its hunks too.
	if m.dview.rng.mode == app.RangeTrunk {
		// From the trunk: only the lines of the open layer's own diff, and no removed line
		// (design-local.md 1 章; the base's side is the trunk's, not the layer's base).
		if bad := m.trunkRefusal(f.Path, left, start, line); bad != "" {
			return "", "", 0, 0, bad
		}
	} else if m.sinceNarrowed() {
		if left {
			return "", "", 0, 0, tDiffNoCommentRemoved.In(m.lang)
		}
		if !m.inWholeDiff(f.Path, start, line) {
			return "", "", 0, 0, tDiffNoCommentOutside.In(m.lang)
		}
	}
	return f.Path.String(), side, start, line, "" // the comment's path, for the use case
}

// pickLines are the lines the diff's cursor picks (c's and A's): the line under the
// cursor, or the range V started, on rows of lines. A range is in one hunk; it is on the
// head's side (RIGHT) unless it has removed lines and no added one (design.md 3.4). Side by
// side, they are the lines of the side the cursor is on (openspec/changes/archive/2027-01-02-side-diff design.md
// 4 章): on the one before, a range is on the base's with a removed line in it, or with added
// lines between its own, which the head's numbers would take in.
func (m *Model) pickLines() (side string, start, line int) {
	d := m.dview
	lines, between := d.picked()
	// With an added line the range is on the head's side; with removed lines and no added
	// one, on the base's, where the context lines are too; context lines alone, the head's.
	hasAdd, hasDel := false, false
	for _, l := range lines {
		hasAdd = hasAdd || l.Kind == "add"
		hasDel = hasDel || l.Kind == "del"
	}
	left := hasDel && !hasAdd
	if d.sides != nil {
		left = hasDel || between // (a line changed in spaces only, an added one, is on both sides)
	}
	side = "RIGHT"
	if left {
		side = "LEFT"
	}
	for _, l := range lines {
		n := l.New
		if left {
			n = l.Old
		} else if l.Kind == "del" {
			continue
		}
		if start == 0 || n < start {
			start = n
		}
		line = max(line, n)
	}
	return side, start, line
}

// inWholeDiff reports whether the head's lines start to line of path are in one hunk of
// the change's whole diff (anchor.Validate).
func (m *Model) inWholeDiff(path termsafe.Text, start, line int) bool {
	if m.diff == nil {
		return false
	}
	for _, f := range m.diff.Files {
		if f.Path != path {
			continue
		}
		for _, h := range f.Hunks {
			if h.NewLines > 0 && start >= h.NewStart && line <= h.NewStart+h.NewLines-1 {
				return true
			}
		}
	}
	return false
}
