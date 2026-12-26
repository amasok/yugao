package tui

// The changes of spaces alone hidden on the diff (w, #432, openspec/changes/archive/2026-12-26-diff-reading
// design-space.md): a removed line and the added one that is the same but for spaces are one
// row with ~, and a hunk with nothing else changed is one row that enter opens. The diff read
// (Model.diff, Model.shown) is never changed for it: only how its lines are put in rows. So a
// comment, a mark of seen and the lines' numbers are what they are without it. Which lines
// are pairs is told behind the screen (app.DiffSpaces) the first time w is pressed on a diff.

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// spaceKept is how many diffs' spaces are kept read.
const spaceKept = 8

// spaceState is whether the changes of spaces are hidden (diffView.space): off when the
// change is opened, kept nowhere.
type spaceState struct {
	on   bool
	say  bool // how many are hidden is to be said once they are read
	got  map[string]*readmodel.DiffSpaces
	busy string // the key being read
	// held: read while a range was being picked or a text was being typed. Nothing is hidden
	// until that ends (spacesDue), so that the lines picked stay those picked.
	held bool
	// open are the hunks opened though nothing but spaces changed in them; gen counts them,
	// so that the rows are made again.
	open map[spaceHunk]bool
	gen  int
}

// spaceHunk is a hunk of the diff that key is of.
type spaceHunk struct {
	key        string
	file, hunk int
}

type (
	spaceMsg  = late.Reply[keyTicket, spaceRead]
	spaceRead struct {
		spaces readmodel.DiffSpaces
		err    error
	}
)

// spaceKey is what the spaces of the diff on the screen are read for ("": it has no file).
func (m *Model) spaceKey() string {
	sd := m.shown()
	if sd == nil || len(sd.Files) == 0 {
		return ""
	}
	key := m.changeID + "/" + m.dview.rng.mode + "/" + sd.BaseOID + ".." + sd.HeadOID
	if m.dview.rng.mode == app.RangeThread {
		key += "/" + m.dview.rng.thread
	}
	return key
}

// spacesOn reports whether w hides the changes of spaces on the diff on the screen: never
// on the one opened from the screen to send, which shows all there is to send.
func (m *Model) spacesOn() bool { return m.dview.space.on && m.dview.fromSend == nil }

// spaces is what is hidden on the diff on the screen (nil: nothing is, or it is not read).
func (m *Model) spaces() *readmodel.DiffSpaces {
	if !m.spacesOn() || m.dview.space.held {
		return nil
	}
	sp := m.dview.space.got[m.spaceKey()]
	if sp == nil || len(sp.Files) != len(m.shown().Files) {
		return nil
	}
	return sp
}

// fileSpaces is what is hidden in file i of the diff on the screen (nil: nothing is told).
func (m *Model) fileSpaces(i int) *readmodel.FileSpaces {
	sp := m.spaces()
	if sp == nil || i < 0 || i >= len(sp.Files) {
		return nil
	}
	return &sp.Files[i]
}

// spacesReading reports whether what w hides is still being told.
func (m *Model) spacesReading() bool {
	return m.spacesOn() && m.spaceKey() != "" && m.spaces() == nil
}

// hidesLines reports whether a line of the diff on the screen, of any of its files, is not on
// it as it is, or may not be in a moment: what is to be sent is not seen by it then
// (markPushSeen).
func (m *Model) hidesLines() bool {
	sp := m.spaces()
	return sp != nil && sp.Hidden > 0 || m.spacesReading()
}

// toggleSpaces is w: the changes of spaces alone hidden, or all the lines shown again.
func (m *Model) toggleSpaces() tea.Cmd {
	d := m.dview
	s := &d.space
	switch {
	case d.fromSend != nil:
		m.setStatus(tSpaceSending.In(m.lang))
		return nil
	case d.anchor >= 0:
		m.setStatus(tSpaceInRange.In(m.lang))
		return nil
	case m.shown() == nil || m.opt.Query == nil:
		m.setStatus(tSeenReading.In(m.lang))
		return nil
	case !s.on && m.spaceKey() == "":
		m.setStatus(tSpaceNone.In(m.lang))
		return nil
	}
	s.on = !s.on
	s.say = s.on
	switch {
	case !s.on:
		m.setStatus(tSpaceOff.In(m.lang))
	case m.spaces() == nil:
		m.setStatus(tSpaceReading.In(m.lang)) // (spaceCmd reads them)
	default:
		m.saySpaces()
	}
	d.spacesMoved(m)
	return nil
}

// spaceCmd starts the read of what w hides on the diff on the screen, once a diff.
func (m *Model) spaceCmd() tea.Cmd {
	if m.dview == nil {
		return nil // (a test's model with no diff)
	}
	m.spacesDue()
	q, s := m.opt.Query, &m.dview.space
	if q == nil || !m.spacesOn() || !onTop[*diffView](m) && !onTop[*filesView](m) {
		return nil
	}
	key := m.spaceKey()
	if key == "" || s.got[key] != nil || s.busy == key {
		return nil
	}
	s.busy = key
	sd := m.shown()
	in := app.DiffSpacesInput{DiffInput: app.DiffInput{Change: m.changeID, Range: m.dview.rng.mode}, Base: sd.BaseOID, Head: sd.HeadOID}
	switch in.Range {
	case "":
		in.Range = app.RangeAll
	case app.RangeThread:
		in.Thread = m.dview.rng.thread
	}
	ctx := m.ctx
	return func() tea.Msg {
		sp, err := q.DiffSpaces(ctx, me, in)
		return late.Of(keyTicket(key), spaceRead{spaces: sp, err: err})
	}
}

// gotSpaces hides what was read, when it is of the diff on the screen now.
func (m *Model) gotSpaces(msg spaceMsg) tea.Cmd {
	s := &m.dview.space
	readEnded(&s.busy, msg)
	key := m.spaceKey()
	read, ok := msg.Take(keySlot(key))
	switch {
	case !ok:
		return nil // (spaceCmd reads those of the diff there is)
	case errors.Is(read.err, app.ErrChanged), read.err == nil && len(read.spaces.Files) != len(m.shown().Files):
		// Off, not asked for again by itself: read again, the diff may be the same one.
		if !s.on {
			return nil
		}
		s.on = false
		m.setStatus(tSpaceChanged.In(m.lang))
		return m.reload()
	case read.err != nil:
		if s.on {
			s.on = false
			m.setErr(read.err)
		}
		return nil
	}
	if s.got == nil || len(s.got) >= spaceKept {
		s.got, s.open = map[string]*readmodel.DiffSpaces{}, nil
	}
	s.got[key] = &read.spaces
	if s.held = m.spacesWait(); s.held {
		return nil
	}
	if s.on && s.say {
		m.saySpaces()
	}
	m.dview.spacesMoved(m)
	return nil
}

// spacesWait reports whether a range is being picked or a text typed: what is hidden does
// not change under them.
func (m *Model) spacesWait() bool { return m.dview.anchor >= 0 || m.input != nil }

// spacesDue hides what was read under a range or a text (spaceState.held) once it ended. What
// the end of it said stays said.
func (m *Model) spacesDue() {
	s := &m.dview.space
	if !s.held || m.spacesWait() {
		return
	}
	s.held = false
	if s.on && s.say {
		said, isErr := m.status, m.isErr
		m.saySpaces()
		if said != "" && said != tSpaceReading.In(m.lang) {
			m.status, m.isErr = said, isErr
		}
	}
	m.dview.spacesMoved(m)
}

// saySpaces says how much w hid; with nothing to hide and nothing to say of it on the
// files, w is off again.
func (m *Model) saySpaces() {
	l, s, sp := m.lang, &m.dview.space, m.spaces()
	s.say = false
	if sp == nil {
		return
	}
	kept, large := 0, false
	for _, f := range sp.Files {
		kept += f.Kept
		large = large || f.Large
	}
	here := 0
	if f := m.fileSpaces(m.dview.file); f != nil {
		here = f.Hidden
	}
	switch {
	case sp.Hidden > 0:
		// How to have them back stays, however narrow the line is.
		back := stDim.Render(tSpaceBackShort.In(l))
		forms := []string{tSpaceHidShort.F(l, here, sp.Hidden, back), tSpaceHidAll.F(l, sp.Hidden, back), tSpaceHidOnly.F(l, back)}
		if m.width >= seenAllWide {
			forms = append([]string{tSpaceHid.F(l, here, sp.Hidden, stDim.Render(tSpaceBack.In(l)))}, forms...)
		}
		m.setStatus(firstFit(m.statusRoom(), forms...))
	case kept > 0:
		m.setStatus(tSpaceOnlyKept.F(l, kept))
	case large:
		m.setStatus(tSpaceLarge.In(l))
	default:
		s.on = false
		m.setStatus(tSpaceNone.In(l))
	}
}

// spacesMoved makes the rows again after what is hidden changed, and has the match of the
// search gone to be the one nearest to the cursor.
func (d *diffView) spacesMoved(m *Model) {
	at := d.search.at
	d.build(m)
	hits := d.hits(m)
	if d.search.term == "" || at < 0 || len(hits) == 0 || d.cursor >= len(d.rows) {
		return
	}
	if i := d.search.at; i >= 0 && i < len(hits) && d.rows[d.cursor].kind == rowLine && cmpLine(hits[i], d.lineAt(d.cursor)) == 0 {
		return
	}
	// By the rows of the file on the screen; with no match in it, the next one after it.
	best, dist := -1, 0
	for i, r := range d.rows {
		if r.kind != rowLine {
			continue
		}
		away := max(i-d.cursor, d.cursor-i)
		if best >= 0 && away >= dist {
			continue
		}
		if lo, hi := hitsOn(hits, d.lineAt(i)); lo < hi {
			best, dist = lo, away
		}
	}
	if best < 0 {
		best = sort.Search(len(hits), func(i int) bool { return hits[i].file > d.file }) % len(hits)
	}
	d.search.at = best
}

// shownLine is a line of a hunk as a row shows it: the line itself, or a pair (del its removed
// line, -1 for none) as its added line with the numbers of both sides.
type shownLine struct {
	readmodel.DiffLine
	at, del int // numbers in the hunk's lines
}

// isPair reports whether l is a removed line and an added one shown as one (shownLines): an
// added line that has a number on the base's side too.
func isPair(l readmodel.DiffLine) bool { return l.Kind == "add" && l.Old > 0 }

// shownLines are the lines of h in the order they are shown, each once: the pairs hidden (hs
// nil: none) at one row, the other changed lines around them where they were.
func shownLines(h readmodel.DiffHunk, hs *readmodel.HunkSpaces) []shownLine {
	out := make([]shownLine, 0, len(h.Lines))
	var pairs [][2]int
	if hs != nil && pairsFit(h, hs.Pairs) {
		pairs = hs.Pairs
	}
	for from := 0; from < len(h.Lines); {
		if h.Lines[from].Kind == "context" {
			out = append(out, shownLine{h.Lines[from], from, -1})
			from++
			continue
		}
		to := from
		for to < len(h.Lines) && h.Lines[to].Kind != "context" {
			to++
		}
		if len(pairs) == 0 || pairs[0][1] >= to {
			for i := from; i < to; i++ {
				out = append(out, shownLine{h.Lines[i], i, -1})
			}
			from = to
			continue
		}
		// Before each pair, the removed lines then the added ones that come before it.
		del, add := from, from
		until := func(delTo, addTo int) {
			for ; del < delTo; del++ {
				if h.Lines[del].Kind == "del" {
					out = append(out, shownLine{h.Lines[del], del, -1})
				}
			}
			for ; add < addTo; add++ {
				if h.Lines[add].Kind != "del" {
					out = append(out, shownLine{h.Lines[add], add, -1})
				}
			}
		}
		for len(pairs) > 0 && pairs[0][1] < to {
			p := pairs[0]
			pairs = pairs[1:]
			until(p[0], p[1])
			l := h.Lines[p[1]]
			l.Old = h.Lines[p[0]].Old
			out = append(out, shownLine{l, p[1], p[0]})
			del, add = p[0]+1, p[1]+1
		}
		until(to, to)
		from = to
	}
	return out
}

// pairsFit reports whether pairs are of removed and added lines of h, in order.
func pairsFit(h readmodel.DiffHunk, pairs [][2]int) bool {
	last := [2]int{-1, -1}
	for _, p := range pairs {
		if p[0] <= last[0] || p[1] <= last[1] || p[0] >= len(h.Lines) || p[1] >= len(h.Lines) ||
			h.Lines[p[0]].Kind != "del" || h.Lines[p[1]].Kind != "add" {
			return false
		}
		last = p
	}
	return true
}

// spaceRowsKey is what the rows of the file on the screen depend on for the spaces hidden
// (diffState.build): what is hidden, the hunks opened, and what keeps one from being folded.
func (m *Model) spaceRowsKey() string {
	f := m.fileSpaces(m.dview.file)
	if f == nil {
		return ""
	}
	return fmt.Sprintf("%p/%d/%q/%v", f, m.dview.space.gen, m.dview.search.term, m.pointedHere())
}

// pointedHere are the lines of the file on the screen an agent pointed at, as diffView.lines
// shows them.
func (m *Model) pointedHere() map[int]bool {
	if m.inRange() {
		return nil // (the lines are the head's in the whole change's diff only)
	}
	return m.agentPointed(m.diffFile().Path)
}

// foldsHunk reports whether hunk hi of the file, its lines as they are shown, is one row: it
// has nothing but spaces changed, was not opened, and has no thread, no line an agent pointed
// at and no match of the search.
func (k *rowMaker) foldsHunk(hi int, lines []shownLine, lt *lineThreads, pointed map[int]bool) bool {
	m, d := k.m, k.m.dview
	sp := m.fileSpaces(d.file)
	if sp == nil || hi >= len(sp.Hunks) || !sp.Hunks[hi].Only || d.space.open[spaceHunk{m.spaceKey(), d.file, hi}] {
		return false
	}
	for _, l := range lines {
		if len(lt.under(l.DiffLine)) > 0 || l.Kind != "del" && pointed[l.New] {
			return false
		}
		if _, ranged := lt.ranged(l.DiffLine); ranged {
			return false
		}
	}
	hits := d.hits(m)
	at := sort.Search(len(hits), func(i int) bool { return cmpLine(hits[i], searchHit{file: d.file, hunk: hi}) >= 0 })
	return at == len(hits) || hits[at].file != d.file || hits[at].hunk != hi
}

// foldedHunk is the row in the place of hunk hi: the head's lines changed in it, and how many.
func (k *rowMaker) foldedHunk(hi int, lines []shownLine) row {
	from, to, n := 0, 0, 0
	for _, l := range lines {
		if !isPair(l.DiffLine) {
			continue
		}
		if n == 0 {
			from = l.New
		}
		to = l.New
		n++
	}
	text := tSpaceHunk.F(k.m.lang, from, to, n)
	if from == to {
		text = tSpaceHunkLine.F(k.m.lang, from, n)
	}
	return row{kind: rowSpace, hunk: hi, dim: true, block: "space:" + itoa(hi), text: text}
}

// spaceNotes are the rows at the top of the file on what w does not hide in it.
func (k *rowMaker) spaceNotes() []row {
	sp := k.m.fileSpaces(k.d.file)
	if sp == nil {
		return nil
	}
	var rows []row
	if sp.Kept > 0 {
		text := tSpaceKeptNote.F(k.m.lang, sp.Kept)
		if cellWidth(text) > k.w-2 {
			text = tSpaceKeptShort.F(k.m.lang, sp.Kept) // (how many is not cut off)
		}
		rows = append(rows, row{kind: rowInfo, warn: true, text: text})
	}
	if sp.Large {
		rows = append(rows, row{kind: rowInfo, warn: true, text: tSpaceLarge.In(k.m.lang)})
	}
	return rows
}

// shownCount is how many rows the lines of the file take: a pair hidden takes one, a hunk
// folded one in all.
func (k *rowMaker) shownCount(lt *lineThreads) int {
	n := lineCount(k.f)
	if n <= largeLines || k.m.fileSpaces(k.d.file) == nil {
		return n
	}
	n = 0
	pointed := k.m.pointedHere()
	for hi, h := range k.f.Hunks {
		if lines := k.m.hunkLines(k.d.file, hi, h); k.foldsHunk(hi, lines, lt, pointed) {
			n++
		} else {
			n += len(lines)
		}
	}
	return n
}

// heirOf is the row that has the place of the row id of f once its rows were made again with
// other lines hidden: id itself where it is still there, the pair a removed line is in, the
// row of a hunk folded, the first line changed of one opened.
func (d *diffState) heirOf(f *readmodel.DiffFile, id rowID) rowID {
	if id.kind != rowLine && id.kind != rowHunk && id.kind != rowSpace || d.find(id) >= 0 {
		return id
	}
	hunk := -1
	for hi, h := range f.Hunks {
		switch id.kind {
		case rowHunk:
			if hunkText(h) == id.text {
				hunk = hi
			}
		case rowSpace:
			if "space:"+itoa(hi) == id.block {
				hunk = hi
			}
		default:
			if slices.ContainsFunc(h.Lines, func(l readmodel.DiffLine) bool {
				return l.Kind == id.lineKind && (l.Kind == "del" || l.New == id.new) && (l.Kind == "add" || l.Old == id.old)
			}) {
				hunk = hi
			}
		}
	}
	if hunk < 0 {
		return id
	}
	for _, r := range d.rows {
		switch {
		case r.hunk != hunk:
		case r.kind == rowSpace,
			r.kind == rowLine && id.kind == rowSpace && r.line.Kind != "context",
			r.kind == rowLine && id.lineKind == "del" && isPair(r.line) && r.line.Old == id.old:
			return idOf(r)
		}
	}
	return id
}

// openHunk has hunk hi of the file on the screen shown whole though nothing but spaces
// changed in it.
func (d *diffView) openHunk(m *Model, hi int) {
	sp := m.fileSpaces(d.file)
	at := spaceHunk{m.spaceKey(), d.file, hi}
	if sp == nil || hi < 0 || hi >= len(sp.Hunks) || !sp.Hunks[hi].Only || d.space.open[at] {
		return
	}
	if d.space.open == nil {
		d.space.open = map[spaceHunk]bool{}
	}
	d.space.open[at] = true
	d.space.gen++
	d.openLarge(m) // (asked for: not folded again for its size)
	d.build(m)
}

// openAt opens the hunk with the line n of a side (left: the base's), or the one nearest to
// it, for the cursor to go to that line.
func (d *diffView) openAt(m *Model, left bool, n int) {
	f := m.diffFile()
	if f == nil || n <= 0 || m.fileSpaces(d.file) == nil {
		return
	}
	hunk, dist := -1, 0
	for hi, h := range f.Hunks {
		start, lines := h.NewStart, h.NewLines
		if left {
			start, lines = h.OldStart, h.OldLines
		}
		if lines == 0 {
			continue
		}
		if away := max(start-n, n-(start+lines-1), 0); hunk < 0 || away < dist {
			hunk, dist = hi, away
		}
	}
	d.openHunk(m, hunk)
}

// spaceTitle is what the title of the diff's panel says of what is hidden in its file ("":
// nothing is).
func (m *Model) spaceTitle() string {
	l := m.lang
	if m.spacesReading() {
		return tSep.In(l) + tSpaceReading.In(l)
	}
	f := m.fileSpaces(m.dview.file)
	switch {
	case f == nil || f.Hidden == 0:
		return ""
	case m.width < navWide:
		return tSep.In(l) + stWarn.Render(tSpaceTitleShort.F(l, f.Hidden))
	}
	return tSep.In(l) + stWarn.Render(tSpaceTitle.N(l, f.Hidden, f.Hidden))
}

// fitSpaceTitle is the title of the diff's panel in w cells with space (spaceTitle) at its
// end, which is never cut: what does not fit beside it goes first, from how many files are
// left and whether this one is seen to its number, then the start of its path.
func (m *Model) fitSpaceTitle(f *readmodel.DiffFile, space string, w int) string {
	l, name := m.lang, oneLine(f.Path)
	if m.width < navWide {
		name = path.Base(name)
	}
	num, left, seen := " ("+itoa(m.dview.file+1)+"/"+itoa(len(m.shown().Files))+")", "", ""
	if m.seenShown() {
		if _, n, _ := m.seenCount(); n > 0 && m.dview.treeW == 0 {
			left = tSep.In(l) + tPanelLeft.F(l, n)
		}
		switch s, _ := m.seenOf(f); s {
		case readmodel.FileSeen:
			seen = tSep.In(l) + tPanelSeen.In(l)
		case readmodel.FileChanged:
			seen = tSep.In(l) + tPanelChanged.In(l)
		}
	}
	least := min(cellWidth(name), 12)
	for _, part := range []*string{&left, &seen, &num} {
		if least+cellWidth(num+left+seen+space) > w {
			*part = ""
		}
	}
	tail := num + left + seen + space
	if room := w - cellWidth(tail); cellWidth(name) > room {
		name = cutFront(name, max(room, 1))
	}
	return name + tail
}

// withSpaceMark is marks, those of file i in the file tree, with spaceMark before them when
// it fits in room cells.
func (m *Model) withSpaceMark(sp *readmodel.DiffSpaces, i int, marks string, room int) string {
	s := m.spaceMark(sp, i)
	if s == "" {
		return marks
	}
	s = strings.TrimSpace(stDim.Render(s) + " " + marks)
	if cellWidth(s) > room {
		return marks
	}
	return s
}

// spaceFilesTitle is what the title of the list of files says while w hides spaces.
func (m *Model) spaceFilesTitle() string {
	switch sp := m.spaces(); {
	case m.spacesReading():
		return tSpaceReading.In(m.lang)
	case sp != nil && sp.Hidden > 0:
		return tSpaceFiles.In(m.lang)
	}
	return ""
}

// hiddenIn is how many lines w hides in the file key is of, on the diff on the screen.
func (m *Model) hiddenIn(key [32]byte) int {
	sp := m.spaces()
	if sp == nil {
		return 0
	}
	n := 0
	for i := range m.shown().Files {
		if m.shown().Files[i].PathKey == key {
			n += sp.Files[i].Hidden
		}
	}
	return n
}

// seenHiding is seenSaid of a file marked seen with n of its lines hidden: that they were
// is said in the place of the keys.
func (m *Model) seenHiding(msg fileSeenMsg, name string, all, left, n int) string {
	l := m.lang
	if left == 0 {
		said := tSpaceSeenAll.F(l, all)
		return firstFit(m.statusRoom(), tSpaceSeen.F(l, said, n), tSpaceSeenShort.F(l, said, n))
	}
	forms := []func(string) string{
		func(name string) string { return tSpaceSeen.F(l, tSeenOn.F(l, name, left), n) },
		func(name string) string { return tSpaceSeenShort.F(l, tSeenOn.F(l, name, left), n) },
		func(name string) string { return tSpaceSeenShort.F(l, tSeenOnAlone.F(l, name), n) },
		func(name string) string { return tSeenOnAlone.F(l, name) },
	}
	if keys := tSeenOnDiff; m.width >= seenAllWide && (m.inRange() || msg.onDiff) {
		if m.inRange() {
			keys = tSeenOnPart
		}
		forms = append([]func(string) string{func(name string) string { return tSpaceSeen.F(l, keys.F(l, name, left), n) }}, forms...)
	}
	return m.sayOf(name, forms...)
}

// hunkSpaces are the pairs of hunk hi of file fi in sp (nil: none).
func hunkSpaces(sp *readmodel.DiffSpaces, fi, hi int) *readmodel.HunkSpaces {
	if sp == nil || fi >= len(sp.Files) || hi >= len(sp.Files[fi].Hunks) {
		return nil
	}
	return &sp.Files[fi].Hunks[hi]
}

// hunkLines are the lines of h, hunk hi of file fi on the screen, as they are shown.
func (m *Model) hunkLines(fi, hi int, h readmodel.DiffHunk) []shownLine {
	return shownLines(h, hunkSpaces(m.spaces(), fi, hi))
}

// oldThread is k.thread of a thread on the removed line of a pair, whose heading says which
// line of the base it is on: the row over it is of both sides.
func (k *rowMaker) oldThread(th readmodel.Thread) []row {
	l, rows := k.m.lang, k.thread(th)
	cur := th.Anchor.Current
	at := tSpaceOldLine.F(l, cur.Line)
	if cur.StartLine > 0 && cur.StartLine != cur.Line {
		at = tSpaceOldLines.F(l, cur.StartLine, cur.Line)
	}
	if k.d.threadOpen(k.m, th) {
		rows[0].text = gl().Unfold + " " + threadHeadAt(l, th, at, k.cardW-2)
	} else {
		rows[0].text = gl().Folded + " " + cardFoldedAt(l, th, at, k.cardW-2)
	}
	return rows
}

// openIn opens the first hunk folded that has a head's line of from to to, unless one that
// is not folded has.
func (d *diffView) openIn(m *Model, from, to int) {
	f := m.diffFile()
	if f == nil {
		return
	}
	for hi, h := range f.Hunks {
		if h.NewLines > 0 && h.NewStart <= to && h.NewStart+h.NewLines-1 >= from {
			d.openHunk(m, hi)
			return
		}
	}
}

// spaceMark is said of file i in the lists of files, when nothing but spaces changed in it
// and they are hidden (sp: m.spaces, read once for all the files).
func (m *Model) spaceMark(sp *readmodel.DiffSpaces, i int) string {
	if sp != nil && sp.Files[i].Only {
		return tSpaceFile.In(m.lang)
	}
	return ""
}

var (
	tKeySpaceBack = i18n.New("w 空白を戻す", "w show spaces")
	tKeySpaceOpen = i18n.New("enter 開く", "enter open")

	tSpaceHid        = i18n.New("空白だけの変更を隠しました ・ このファイル %d 行 ・ 全体 %d 行 %s", "changes of spaces hidden · lines: %d in this file, %d in all %s")
	tSpaceBack       = i18n.New("(もう一度 w で戻す)", "(w again shows them)")
	tSpaceHidShort   = i18n.New("空白を隠しました ・ ここ %d 行 ・ 全体 %d 行 %s", "spaces hidden · lines: %d here, %d in all %s")
	tSpaceHidAll     = i18n.New("空白を隠しました ・ 全体 %d 行 %s", "spaces hidden · lines: %d in all %s")
	tSpaceHidOnly    = i18n.New("空白を隠しました %s", "spaces hidden %s")
	tSpaceBackShort  = i18n.New("(w で戻す)", "(w shows)")
	tSpaceChanged    = i18n.New("差分が変わりました。空白は隠していません (w でもう一度)", "the diff changed; no spaces are hidden (w tries again)")
	tSpaceOff        = i18n.New("空白だけの変更も全部出しました", "changes of spaces are shown again")
	tSpaceNone       = i18n.New("空白だけの変更はありません", "no line changed in spaces only")
	tSpaceOnlyKept   = i18n.New("隠した行はありません ・ 空白に意味があるかもしれない %d 行はそのままです", "nothing hidden · lines left whose spaces may matter: %d")
	tSpaceReading    = i18n.New("空白を調べています", "looking at the spaces")
	tSpaceInRange    = i18n.New("範囲を選んでいる途中です (esc で範囲をやめてから w)", "a range is being picked (esc drops it, then w)")
	tSpaceSending    = i18n.New("送るものから開いた差分では、いつも全部の行を出します", "the diff opened from sending always shows every line")
	tSpaceHunk       = i18n.New("⋯ %d〜%d 行目は空白だけの変更 (%d 行) ・ enter で開く", "⋯ lines %d-%d: only spaces changed (%d) · enter opens")
	tSpaceHunkLine   = i18n.New("⋯ %d 行目は空白だけの変更 (%d 行) ・ enter で開く", "⋯ line %d: only spaces changed (%d) · enter opens")
	tSpaceKeptNote   = i18n.New("空白に意味があるかもしれないファイルです ・ 空白だけが変わった %d 行は隠していません", "spaces may matter in this file · lines changed in spaces only, not hidden: %d")
	tSpaceKeptShort  = i18n.New("空白だけが変わった %d 行は隠していません", "changed in spaces only, not hidden: %d")
	tSpaceLarge      = i18n.New("大きいため、空白だけの変更を見分けていない所があります", "too large: some changes of spaces are not told apart")
	tSpaceTitle      = i18n.NewN("空白だけの %d 行を隠し中", "%d line of spaces hidden", "%d lines of spaces hidden")
	tSpaceTitleShort = i18n.New("空白 %d 行を隠し中", "%d hidden (spaces)")
	tSpaceFile       = i18n.New("空白", "spaces")
	tSpaceFiles      = i18n.New("空白を隠し中", "spaces hidden")
	tSpaceSeen       = i18n.New("%s ・ 空白だけの %d 行は隠れていました", "%s · hidden lines of spaces: %d")
	tSpaceSeenShort  = i18n.New("%s ・ 隠れた空白 %d 行", "%s · spaces hidden: %d")
	tSpaceSeenAll    = i18n.New("✓ 全部見ました (%d)", "✓ all seen (%d)")
	tSpaceOldLine    = i18n.New("元の %d 行目", "old line %d")
	tSpaceOldLines   = i18n.New("元の %d〜%d 行目", "old lines %d-%d")
)
