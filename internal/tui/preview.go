package tui

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/mdrender"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The Markdown preview (design.md 3.10, ADR 0107): the head's side of a Markdown file under
// review, drawn block by block. The cursor moves over the blocks; c puts a comment on the
// part of the block that overlaps a hunk of the whole diff, at the same kind of place the
// diff screen writes (side RIGHT, lines of the head), so a thread shows on both screens.

// The marks, drawn after the set's SepFocus (┃+ ┃~ ┃).
const (
	markAdd     = "+" // the block has an added line
	markChanged = "~" // the block has an added line next to a removed one
	markNear    = " " // only context lines of a hunk overlap the block
)

// previewView is the preview screen (a view, an mdView and an underView, view.go): its
// file and place. The Model keeps the open change's one (Model.pview), so that p opens it
// where it was left when it shows the same file; another file, or another change, clears it
// in place (the pointer stays, so that every preview screen on the stack is this one).
type previewView struct {
	path        termsafe.Text // the file ("" before a preview is opened)
	pathAltered bool          // the path is shown other than it is (readmodel)
	seq         int           // numbers the reads, so that an older one is dropped
	loading     bool          // a read runs
	loadedFor   string        // the diff's head when the last read started
	retries     int           // reads again because the head moved while reading
	wantLine    int           // the head's line to put the cursor on once the file is read

	headOID string // the head the file was read at
	doc     *mdrender.Doc
	err     string // why there is no preview

	// What the blocks show, made only for the blocks near the screen: a block's source
	// carries the link definitions it mentions, so all of them could be large.
	src     map[int]string    // what to draw for a block (Doc.Source)
	text    map[int]blockText // a block's lines, drawn or raw
	textKey string            // what text was made for
	textVer int               // counts the changes of text, so that rows are made again

	// The cursor: a block, or a thread (then block is the block above it).
	block  int
	thread string
	off    int

	built string // what rows were made for
	rows  []prow
	marks []blockMark
	bw    int // the width blocks are drawn at
}

// showsMD: the preview draws its blocks as Markdown, under an input too.
func (*previewView) showsMD(*Model) bool { return true }

// clear forgets the file and the place, keeping the count of the reads so that one still on
// its way is dropped.
func (p *previewView) clear() { *p = previewView{seq: p.seq} }

// blockText is a block's lines; done when nothing more is to be drawn for it.
type blockText struct {
	lines []string
	done  bool
}

// maxSrcs is how many blocks' sources are kept.
const maxSrcs = 512

type prowKind int

const (
	prInfo    prowKind = iota // a note, a group's title, the space between blocks
	prBlock                   // a line of a block
	prThread                  // a line of a thread
	prDeleted                 // "消えた n 行"
)

// prow is one line of the preview.
type prow struct {
	kind   prowKind
	block  int
	thread string
	head   bool // the first row of a thread
	text   string
	mark   string
	warn   bool
}

// blockMark is a block's mark and where c puts a comment on it (line 0: nowhere).
type blockMark struct {
	mark        string
	start, line int
}

// delRun is lines removed with nothing added in their place.
type delRun struct {
	after int // the head's line they were removed after (0: before the first)
	n     int
}

// leftPlace is where a thread on the base's side shows: under a removed run, or under the
// block of a head's line.
type leftPlace struct {
	run     int // index into the runs (-1: none)
	newLine int
}

type (
	previewMsg = late.Reply[previewTicket, previewRead]
	// previewTicket is the read of the file path numbered seq.
	previewTicket struct {
		seq  int
		path termsafe.Text
	}
	previewRead struct {
		head string
		doc  *mdrender.Doc
		err  error
	}
)

func (p *previewView) ticket() previewTicket { return previewTicket{seq: p.seq, path: p.path} }

// slot takes the last read of the file open (none: shut).
func (p *previewView) slot() late.Slot[previewTicket] {
	return late.At(p.ticket()).If(p.path != "")
}

// isMarkdown reports whether p is a Markdown file by its name.
func isMarkdown(p termsafe.Text) bool {
	switch strings.ToLower(path.Ext(p.String())) {
	case ".md", ".markdown":
		return true
	}
	return false
}

// openPreview opens the preview of the diff's file (p on the diff).
func (m *Model) openPreview() tea.Cmd {
	f := m.diffFile()
	if f == nil {
		return nil
	}
	switch {
	case m.inRange():
		// The preview's marks are the whole change's hunks.
		m.setStatus(tPrevWholeOnly.In(m.lang))
		return nil
	case !isMarkdown(f.Path):
		m.setStatus(tPrevMarkdownOnly.In(m.lang))
		return nil
	case f.Status == "deleted":
		m.setStatus(tPrevDeleted.In(m.lang))
		return nil
	case f.PathAltered:
		m.setStatus(tPrevBadName.In(m.lang))
		return nil
	}
	line := 0
	if d := m.dview; d.cursor < len(d.rows) {
		switch r := d.rows[d.cursor]; r.kind {
		case rowLine:
			line = r.line.New
		case rowSpace:
			line = f.Hunks[r.hunk].NewStart
		}
	}
	var cmd tea.Cmd
	p := m.pview
	if p.path != f.Path || (p.err != "" && !p.loading) ||
		(!p.loading && m.diff != nil && p.loadedFor != m.diff.HeadOID) {
		p.clear()
		p.path, p.pathAltered = f.Path, f.PathAltered
		cmd = m.loadPreview()
	}
	p.thread = ""
	if line > 0 {
		if p.doc != nil {
			p.block = max(blockAt(p.doc.Blocks, line), 0)
		} else {
			p.wantLine = line
		}
	}
	m.pushView(p)
	return cmd
}

// loadPreview reads the file and splits it into blocks off the UI's goroutine.
func (m *Model) loadPreview() tea.Cmd {
	p := m.pview
	p.seq++
	p.loading = true
	p.loadedFor = ""
	if m.diff != nil {
		p.loadedFor = m.diff.HeadOID
	}
	at, id, q, ctx := p.ticket(), m.changeID, m.opt.Query, m.ctx
	return func() tea.Msg {
		fc, err := q.File(ctx, id, at.path.String(), mdrender.MaxFileBytes)
		if err != nil {
			return late.Of(at, previewRead{err: err})
		}
		doc, err := mdrender.NewDoc(fc.Data)
		if err != nil {
			return late.Of(at, previewRead{err: err})
		}
		return late.Of(at, previewRead{head: fc.HeadOID, doc: doc})
	}
}

func previewErr(l i18n.Lang, err error) string {
	switch {
	case errors.Is(err, app.ErrFileTooLarge), errors.Is(err, mdrender.ErrTooLarge):
		return tPrevTooLarge.In(l)
	case errors.Is(err, mdrender.ErrTooDeep):
		return tPrevTooDeep.In(l)
	}
	return tPrevReadErr.F(l, termsafe.String(i18n.Message(l, err)))
}

// gotPreview keeps a read file.
func (m *Model) gotPreview(msg previewMsg) tea.Cmd {
	p := m.pview
	read, ok := msg.Take(p.slot())
	if !ok {
		return nil
	}
	p.loading, p.built = false, ""
	if read.err != nil {
		p.doc, p.headOID, p.err = nil, "", previewErr(m.lang, read.err)
		return nil
	}
	// Read again (the head moved): stay on the block at the same line, not the same number.
	if p.doc != nil && p.wantLine == 0 && p.block < len(p.doc.Blocks) {
		p.wantLine = p.doc.Blocks[p.block].StartLine
	}
	p.err, p.doc, p.headOID = "", read.doc, read.head
	p.src, p.text, p.textKey = nil, nil, ""
	if p.wantLine > 0 {
		p.block, p.thread, p.wantLine = blockAt(p.doc.Blocks, p.wantLine), "", 0
	}
	p.block = max(min(p.block, len(p.doc.Blocks)-1), 0)
	// The head moved while the file was read: read the new one.
	if m.diff != nil && read.head != m.diff.HeadOID && p.retries < 2 {
		p.retries++
		return m.loadPreview()
	}
	return nil
}

// previewHeadMoved reads the file again when a new diff came for another head.
func (m *Model) previewHeadMoved() tea.Cmd {
	p := m.pview
	if p.path == "" || p.loading || m.diff == nil || p.loadedFor == m.diff.HeadOID {
		return nil
	}
	p.retries = 0
	return m.loadPreview()
}

// blockAt is the block line is in, or the one before it when line is between blocks (-1
// before the first).
func blockAt(blocks []mdrender.Block, line int) int {
	return sort.Search(len(blocks), func(i int) bool { return blocks[i].StartLine > line }) - 1
}

// previewMarks are the blocks' marks and comment places from the whole diff of the file,
// the runs of removed lines, and where the base's lines show.
func previewMarks(blocks []mdrender.Block, f *readmodel.DiffFile) ([]blockMark, []delRun, map[int]leftPlace) {
	marks := make([]blockMark, len(blocks))
	if f == nil {
		return marks, nil, nil
	}
	type lineInfo struct {
		hunk         int
		add, changed bool
	}
	info := map[int]lineInfo{}
	left := map[int]leftPlace{}
	var runs []delRun
	for hi, h := range f.Hunks {
		prev := h.NewStart - 1
		if h.NewLines == 0 {
			prev = h.NewStart
		}
		ls := h.Lines
		for i := 0; i < len(ls); {
			if ls[i].Kind != "add" && ls[i].Kind != "del" {
				info[ls[i].New] = lineInfo{hunk: hi}
				left[ls[i].Old] = leftPlace{run: -1, newLine: ls[i].New}
				prev = ls[i].New
				i++
				continue
			}
			j, hasAdd, hasDel, firstAdd := i, false, false, 0
			for ; j < len(ls) && (ls[j].Kind == "add" || ls[j].Kind == "del"); j++ {
				if ls[j].Kind == "add" {
					if !hasAdd {
						firstAdd = ls[j].New
					}
					hasAdd = true
				} else {
					hasDel = true
				}
			}
			run := -1
			if !hasAdd {
				run = len(runs)
				runs = append(runs, delRun{after: prev, n: j - i})
			}
			for k := i; k < j; k++ {
				if ls[k].Kind == "add" {
					info[ls[k].New] = lineInfo{hunk: hi, add: true, changed: hasDel}
					prev = ls[k].New
				} else {
					left[ls[k].Old] = leftPlace{run: run, newLine: firstAdd}
				}
			}
			i = j
		}
	}
	type acc struct{ hunk, adds, lo, hi int }
	for bi, b := range blocks {
		var hs []acc
		add, changed := false, false
		for n := b.StartLine; n <= b.EndLine; n++ {
			li, ok := info[n]
			if !ok {
				continue
			}
			if len(hs) == 0 || hs[len(hs)-1].hunk != li.hunk {
				hs = append(hs, acc{hunk: li.hunk, lo: n})
			}
			a := &hs[len(hs)-1]
			a.hi = n
			if li.add {
				a.adds++
				add = true
				changed = changed || li.changed
			}
		}
		if len(hs) == 0 {
			continue
		}
		best := hs[0]
		for _, a := range hs[1:] {
			if a.adds > best.adds {
				best = a
			}
		}
		marks[bi] = blockMark{mark: markNear, start: best.lo, line: best.hi}
		switch {
		case changed:
			marks[bi].mark = markChanged
		case add:
			marks[bi].mark = markAdd
		}
	}
	return marks, runs, left
}

// previewFile is the diff's file the preview shows (nil when the diff has it not).
func (m *Model) previewFile() *readmodel.DiffFile {
	if m.diff == nil || m.pview.path == "" {
		return nil
	}
	for i := range m.diff.Files {
		if m.diff.Files[i].Path == m.pview.path {
			return &m.diff.Files[i]
		}
	}
	return nil
}

// srcOf is what to draw for block i, kept for the blocks asked for lately.
func (p *previewView) srcOf(i int) string {
	if s, ok := p.src[i]; ok {
		return s
	}
	if p.src == nil || len(p.src) >= maxSrcs {
		p.src = map[int]string{}
	}
	s := p.doc.Source(i)
	p.src[i] = s
	return s
}

// blockLines are block i's lines as last made: drawn when they were, raw otherwise. They
// never ask the renderer, so laying out the whole file costs no drawing and no source.
func (p *previewView) blockLines(i int, raw bool) []string {
	if t, ok := p.text[i]; ok {
		return t.lines
	}
	src := strings.Join(p.doc.Raw(i), "\n")
	var lines []string
	if raw {
		// The raw text (m): its marks grey (rawStyle).
		lines = rawStyle(termsafe.TextOf(src), "", p.bw)
	} else {
		lines = wrap(src, "", p.bw)
	}
	p.text[i] = blockText{lines: lines, done: raw}
	return lines
}

// refresh takes block i's drawing when the renderer has it, and asks for it when it has
// not. It reports whether the block's lines changed.
func (p *previewView) refresh(m *Model, i int) bool {
	t, ok := p.text[i]
	if ok && t.done {
		return false
	}
	// All of it: the file is what is reviewed (overview-reading design.md 3).
	j := mdJob{body: p.srcOf(i), width: p.bw, whole: true, own: p.doc.OwnBytes(i)}
	res, drawn := m.mdr.Cached(j.body, j.width, j.theme(m.mdTheme(true)))
	if !drawn {
		m.mdWant(j)
		return false
	}
	if res.Raw() {
		p.text[i] = blockText{lines: p.blockLines(i, true), done: true}
		return false
	}
	// glamour counts a glyph of ambiguous width one cell: kept to the width as the screen
	// counts it, broken rather than cut (#208).
	p.text[i] = blockText{lines: fitLines(trimBlank(strings.Split(res.Text, "\n")), p.bw), done: true}
	return true
}

// build makes the preview's rows when what they show changed.
func (p *previewView) build(m *Model) {
	if p.doc == nil {
		p.rows = nil
		return
	}
	w := panelInner(max(m.width, 20)) // the preview is drawn in a panel (#209)
	raw := m.raw
	p.bw = max(w-5, 10)
	if tk := fmt.Sprintf("%p/%v/%d/%d", p.doc, raw, p.bw, m.mdTheme(true)); tk != p.textKey || p.text == nil {
		p.textKey, p.text = tk, map[int]blockText{}
		p.textVer++
	}
	key := fmt.Sprintf("%p/%p/%d/%d/%v/%d", p.doc, m.diff, m.ovGen, p.textVer, raw, w)
	if key == p.built {
		return
	}
	p.built = key
	blocks := p.doc.Blocks
	marks, runs, left := previewMarks(blocks, m.previewFile())
	p.marks = marks

	// Where the threads show.
	underBlock := map[int][]readmodel.Thread{}
	underRun := map[int][]readmodel.Thread{}
	var outdated, lost []readmodel.Thread
	if m.ov != nil {
		for _, th := range m.ov.Threads {
			if th.Anchor == nil || threadPath(th) != p.path {
				continue
			}
			a := th.Anchor
			if a.Outdated || a.Current == nil {
				outdated = append(outdated, th)
				continue
			}
			line := a.Current.Line
			if a.Side == "LEFT" {
				lp, ok := left[line]
				switch {
				case !ok:
					lost = append(lost, th)
					continue
				case lp.run >= 0:
					underRun[lp.run] = append(underRun[lp.run], th)
					continue
				}
				line = lp.newLine
			}
			b := blockAt(blocks, line)
			if b < 0 || line > p.doc.Lines() {
				lost = append(lost, th)
				continue
			}
			underBlock[b] = append(underBlock[b], th)
		}
	}

	var rows []prow
	add := func(rs []row) {
		for _, r := range rs {
			rows = append(rows, prow{kind: prThread, block: -1, thread: r.thread, head: r.head, text: r.text})
		}
	}
	addRun := func(i int) {
		rows = append(rows, prow{kind: prDeleted, block: -1, text: strings.Repeat(gl().Rule, 3) + " " + tPrevGone.F(m.lang, runs[i].n) + " " + strings.Repeat(gl().Rule, 3)})
		for _, th := range underRun[i] {
			add(threadRows(m.lang, th, false, w))
		}
	}
	if m.diff != nil && p.headOID != m.diff.HeadOID {
		rows = append(rows, prow{kind: prInfo, block: -1, warn: true, text: tPrevRereading.In(m.lang)})
	}
	if m.previewFile() == nil {
		rows = append(rows, prow{kind: prInfo, block: -1, warn: true, text: tPrevNotInDiff.In(m.lang)})
	}
	for _, g := range [][]row{groupRows(m.lang, tGroupOutdated, outdated, w), groupRows(m.lang, tGroupLost, lost, w)} {
		for _, r := range g {
			k := prThread
			if r.kind != rowThread {
				k = prInfo
			}
			rows = append(rows, prow{kind: k, block: -1, thread: r.thread, head: r.head, text: r.text})
		}
	}
	if len(blocks) == 0 {
		rows = append(rows, prow{kind: prInfo, block: -1, text: tPrevEmpty.In(m.lang)})
	}
	ri := 0
	for ri < len(runs) && (len(blocks) == 0 || runs[ri].after < blocks[0].StartLine) {
		addRun(ri)
		ri++
	}
	for bi := range blocks {
		if bi > 0 {
			rows = append(rows, prow{kind: prInfo, block: -1})
		}
		lines := p.blockLines(bi, raw)
		if len(lines) == 0 {
			lines = []string{""}
		}
		for _, l := range lines {
			rows = append(rows, prow{kind: prBlock, block: bi, text: l, mark: marks[bi].mark})
		}
		for _, th := range underBlock[bi] {
			add(threadRows(m.lang, th, false, w))
		}
		for ri < len(runs) && (bi == len(blocks)-1 || runs[ri].after < blocks[bi+1].StartLine) {
			addRun(ri)
			ri++
		}
	}
	p.rows = rows
}

// cursorRows are the first and last rows of what the cursor is on.
func (p *previewView) cursorRows() (lo, hi int) {
	if p.thread != "" {
		for i, r := range p.rows {
			if r.kind == prThread && r.head && r.thread == p.thread {
				return i, i
			}
		}
		p.thread = "" // gone: back to its block
	}
	lo, hi = -1, -1
	for i, r := range p.rows {
		if r.kind == prBlock && r.block == p.block {
			if lo < 0 {
				lo = i
			}
			hi = i
		}
	}
	if lo < 0 {
		return 0, 0
	}
	return lo, hi
}

// keys: design-screens.md 1.3 (C is in ?).
func (*previewView) keys(m *Model) string {
	if !m.canLineComment() {
		return hintJoin(m.lang, tKeyThreads, tKeyThread, tKeyPrevBack, tKeyRaw)
	}
	return hintJoin(m.lang, tKeyComment, tKeyThreads, tKeyThread, tKeyPrevBack, tKeyRaw)
}

func (*previewView) help(m *Model) []string { return helpOf(m, tPreviewHelp) }

// title is the change's branches, and the file with the head it was read at.
func (p *previewView) title(m *Model) string {
	if p.path == "" {
		return tPrevTitle.In(m.lang)
	}
	w := max(m.width, 20)
	head := ""
	if m.ov != nil {
		head = oneLine(m.ov.Head) + own(" → ") + oneLine(m.ov.Base)
	}
	right := oneLine(p.path) + "  " + tPrevTitle.In(m.lang)
	if p.headOID != "" {
		right += " (head " + shortOID(p.headOID) + ")"
	}
	return spread(head, right, w-1)
}

func (p *previewView) lines(m *Model, w, room int) []string {
	switch {
	case p.path == "":
		return nil
	case p.err != "":
		return []string{" " + p.err}
	case p.doc == nil:
		return []string{tListLoading.In(m.lang)}
	}
	return p.body(m, w, room)
}

// under are the blocks around the cursor, shown above the input of c or C.
func (p *previewView) under(m *Model, w, room int) []string {
	if p.doc == nil {
		return nil
	}
	return p.body(m, w, room)
}

// body is the rows in room lines of w cells with the cursor shown, and asks for the blocks
// near them to be drawn (those on the screen first, then a screen before and after).
func (p *previewView) body(m *Model, w, room int) []string {
	var lo, hi int
	// The blocks near the screen take what the renderer drew for them; their new heights
	// move the rows, so lay out once more (what is left waits for the next time).
	for pass := 0; pass < 2; pass++ {
		p.build(m)
		lo, hi = p.cursorRows()
		p.off = scrollSpan(p.off, hi, hi+1, room, len(p.rows))
		p.off = scrollSpan(p.off, lo, lo+1, room, len(p.rows))
		if !p.refreshNear(m, room) {
			break
		}
		p.textVer++
	}
	var body []string
	for i := p.off; i < len(p.rows) && i < p.off+room; i++ {
		body = append(body, renderPRow(p.rows[i], i >= lo && i <= hi, w))
	}
	return body
}

// refreshNear refreshes the blocks on the screen, then a screen after and before it. It
// reports whether any block's lines changed.
func (p *previewView) refreshNear(m *Model, room int) bool {
	seen := map[int]bool{}
	changed := false
	near := func(from, to int) {
		for i := max(from, 0); i < min(to, len(p.rows)); i++ {
			if b := p.rows[i].block; p.rows[i].kind == prBlock && !seen[b] {
				seen[b] = true
				if p.refresh(m, b) {
					changed = true
				}
			}
		}
	}
	near(p.off, p.off+room)
	near(p.off+room, p.off+2*room)
	near(p.off-room, p.off)
	return changed
}

func renderPRow(r prow, cursor bool, w int) string {
	mark := " "
	if cursor {
		mark = stCursor.Render(gl().Bar)
	}
	// The block's mark drawn: its bar from the set in use.
	drawn := func(mk string) string { return gl().SepFocus + mk + " " }
	var s string
	switch r.kind {
	case prBlock:
		var g string
		switch r.mark {
		case markAdd:
			g = stAdd.Render(drawn(markAdd))
		case markChanged:
			g = stWarn.Render(drawn(markChanged))
		case markNear:
			g = stDim.Render(drawn(markNear))
		default:
			g = "   "
		}
		s = g + cut(r.text, w-4)
	case prThread:
		s = stThread.Render(cut(r.text, w-1))
	case prDeleted:
		s = stDel.Render(cut(" "+r.text, w-1))
	default:
		t := cut(" "+r.text, w-1)
		if r.warn {
			t = stWarn.Render(t)
		}
		s = t
	}
	return mark + s
}

func (p *previewView) key(m *Model, s string) tea.Cmd {
	switch s {
	case "q", "esc", "p":
		p.backToDiff(m)
		return nil
	case "m":
		toggleRaw(m)
		return nil
	case "C":
		return m.openWholeComment()
	case "@":
		return m.openAskOn("", spotOn(m.findThread(p.thread)))
	}
	if p.doc == nil {
		return nil
	}
	p.build(m)
	lo, hi := p.cursorRows()
	room := m.room(p.keys(m))
	blockFrom := func(i, dir int) bool {
		for ; i >= 0 && i < len(p.rows); i += dir {
			if p.rows[i].kind == prBlock {
				p.block, p.thread = p.rows[i].block, ""
				return true
			}
		}
		return false
	}
	switch s {
	case "j", "down":
		blockFrom(hi+1, 1)
	case "k", "up":
		if !blockFrom(lo-1, -1) && p.thread != "" {
			p.thread = ""
		}
	case "ctrl+d", "pgdown":
		// (from past the block on show at least: a block longer than the step still moves)
		if !blockFrom(max(lo+room/2, hi+1), 1) {
			blockFrom(len(p.rows)-1, -1)
		}
	case "ctrl+u", "pgup":
		if !blockFrom(max(lo-room/2, 0), -1) {
			blockFrom(0, 1)
		}
	case "ctrl+f":
		if !blockFrom(max(lo+room, hi+1), 1) {
			blockFrom(len(p.rows)-1, -1)
		}
	case "ctrl+b":
		if !blockFrom(max(lo-room, 0), -1) {
			blockFrom(0, 1)
		}
	case "home":
		blockFrom(0, 1)
	case "G", "end":
		blockFrom(len(p.rows)-1, -1)
	case "}", "{":
		from, dir := hi+1, 1
		if s == "{" {
			from, dir = lo-1, -1
		}
		for i := from; i >= 0 && i < len(p.rows); i += dir {
			if r := p.rows[i]; r.kind == prThread && r.head {
				p.thread = r.thread
				for j := i; j >= 0; j-- {
					if p.rows[j].kind == prBlock {
						p.block = p.rows[j].block
						break
					}
				}
				return nil
			}
		}
		m.setStatus(tDiffNoMoreThreads.In(m.lang))
	case "enter":
		if p.thread != "" {
			return m.openThread(p.thread)
		}
		for i := hi + 1; i < len(p.rows) && p.rows[i].kind != prBlock; i++ {
			if r := p.rows[i]; r.kind == prThread && r.head {
				return m.openThread(r.thread)
			}
		}
		m.setStatus(tPrevNoThread.In(m.lang))
	case "c":
		return p.openComment(m)
	}
	return nil
}

// backToDiff goes back to the diff, on the file of the preview and the first line of the
// block (or the thread) under the cursor.
func (p *previewView) backToDiff(m *Model) {
	m.pop()
	if !onTop[*diffView](m) || p.doc == nil || m.diff == nil {
		return
	}
	for i, f := range m.diff.Files {
		if f.Path == p.path && i != m.dview.file {
			m.gotoFile(i)
			break
		}
	}
	d := m.dview
	d.build(m)
	if p.thread != "" {
		if i := d.find(rowID{kind: rowThread, thread: p.thread}); i >= 0 {
			d.cursor, d.anchor = i, -1
			return
		}
	}
	if p.block >= len(p.doc.Blocks) {
		return
	}
	b := p.doc.Blocks[p.block]
	d.openIn(m, b.StartLine, b.EndLine)
	for i, r := range d.rows {
		if r.kind == rowLine && r.line.Kind != "del" && r.line.New >= b.StartLine && r.line.New <= b.EndLine {
			d.cursor, d.anchor = i, -1
			return
		}
	}
}

// openComment opens the textarea for the block under the cursor: on the lines of the block
// that overlap a hunk of the whole diff (ADR 0107).
func (p *previewView) openComment(m *Model) tea.Cmd {
	if m.ov == nil || m.ov.State != "open" {
		m.setStatus(tPrevNotOpen.In(m.lang))
		return nil
	}
	if p.doc == nil {
		m.setStatus(tPrevLoading.In(m.lang))
		return nil
	}
	if m.diff == nil || m.diff.HeadOID != m.ov.HeadOID || p.headOID != m.diff.HeadOID {
		m.setStatus(tPrevWait.In(m.lang))
		return nil
	}
	p.build(m)
	if p.thread != "" || p.block >= len(p.marks) {
		m.setStatus(tPrevCOnBlock.In(m.lang))
		return nil
	}
	if p.pathAltered {
		m.setStatus(tDiffNoCommentName.In(m.lang))
		return nil
	}
	bm := p.marks[p.block]
	if bm.line == 0 {
		m.setStatus(tPrevNoLineComment.In(m.lang))
		return nil
	}
	title := tPrevPutLine.F(m.lang, oneLine(p.path), bm.line)
	if bm.start != bm.line {
		title = tPrevPutLines.F(m.lang, oneLine(p.path), bm.start, bm.line)
	}
	return m.openInput(inputState{kind: inLine, title: title,
		target: app.CommentInput{Change: m.ov.ID, Path: p.path.String(), Side: "RIGHT", StartLine: bm.start, Line: bm.line, HeadOID: m.diff.HeadOID}})
}
