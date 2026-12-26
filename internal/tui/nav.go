package tui

// The history of the places moved to (openspec/changes/archive/2026-12-17-tui-redesign design.md 3.1): H goes
// back (ctrl+o goes to a place given, tui-open), L goes forward, gh lists them (history.go). A place is recorded when the
// screen, the change, the file or the thread on show changes, and when a key jumps in the
// diff's file (jumpKeys, :<line>, the search: noteJump); j/k and the scroll only rewrite the
// place's cursor. The history lives in the process: it is not saved.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/termsafe"
)

// navMax is how many places the history keeps (the oldest go first).
const navMax = 100

// navKind is the kind of screen a place is on.
type navKind int

const (
	navList     navKind = iota // the list of changes (the bottom of the stack)
	navOverview                // a change's overview
	navThreads                 // a change's list of threads
	navThread                  // a thread (a local one, or a GitHub one's response screen)
	navDiff                    // a change's diff, on a file
	navPreview                 // a Markdown file's preview
	navSpec                    // a change's openspec tab, on a file
	navSend                    // the screen to send (sendall.go), kept as Model.sendKept when left
	navAgent                   // a change's agent tab (agent.go), on a proposal
	navBody                    // a change's title and body (bodyview.go)
)

// navPlace is a place in the history: the screen, what it shows, and where its cursor and
// scroll were.
type navPlace struct {
	kind    navKind
	change  string        // the change ("" on the list)
	file    termsafe.Text // the diff's or the preview's file
	fileIdx int           // the file's number in the diff (when the path is not found)
	thread  string        // the thread
	github  bool          // the thread is a GitHub one (its response screen)
	line    int           // the preview's head line under the cursor
	cursor  int           // the row under the cursor (the list, the threads, the diff), or the overview's thread
	scroll  int
	sel     string // the list's change under the cursor
	filter  string // the list's filter
	// The diff's: what the row under the cursor is, so that it is found again when rows were
	// put in or taken out above it, and the line it is on (the row's or the one above it, 0:
	// none; left: a removed line, by its old number).
	row  rowID
	num  int
	left bool
	// J and K on the diff (stackDiffWant): the layer left (stackFrom, "" for no such
	// move) and its line (stackFromLine), and the line to put the cursor on (stackLine,
	// 0: none): going up (stackUp) the line whose old number it is, going down the head's.
	stackFrom     string
	stackFromLine int
	stackLine     int
	stackUp       bool
	// The keys were on the file tree, on file treeCur of it (cross_waits.go).
	onTree  bool
	treeCur int
}

// sameSpot reports whether a and b are the same place, apart from the cursor and the scroll.
func sameSpot(a, b navPlace) bool {
	return a.kind == b.kind && a.change == b.change && a.file == b.file && a.thread == b.thread
}

// samePlace reports whether p is the place cur recorded: the same spot, or the diff cur
// recorded before it was read (no file yet, as F's range is read after the key) now on a
// file. Without it, H once the diff is read would record the file as a new place and go
// back to the same diff.
func samePlace(cur, p navPlace) bool {
	if sameSpot(cur, p) {
		return true
	}
	return cur.kind == navDiff && p.kind == navDiff && cur.file == "" &&
		cur.change == p.change && cur.thread == p.thread
}

// navStack is the history: the places, and the one on show.
type navStack struct {
	places []navPlace
	pos    int
}

// visit records p as the place on show: a new place drops the ones gone back over (as a
// browser does), the same place only rewrites the cursor and the scroll.
func (n *navStack) visit(p navPlace) {
	if len(n.places) > 0 && samePlace(n.places[n.pos], p) {
		n.places[n.pos] = p
		return
	}
	n.push(p)
}

// push records p as a new place after the one on show, the ones gone back over dropped.
func (n *navStack) push(p navPlace) {
	if len(n.places) > 0 {
		n.places = n.places[:n.pos+1]
	}
	n.places = append(n.places, p)
	if over := len(n.places) - navMax; over > 0 {
		n.places = append(n.places[:0], n.places[over:]...)
	}
	n.pos = len(n.places) - 1
}

// keep rewrites the cursor and the scroll of the place on show, when p is it.
func (n *navStack) keep(p navPlace) {
	if len(n.places) > 0 && samePlace(n.places[n.pos], p) {
		n.places[n.pos] = p
	}
}

// here is the place on show: the topmost screen on the stack that is a place (the dialogs
// on it are not), false when there is none.
func (m *Model) here() (navPlace, bool) {
	for i := len(m.stack) - 1; i >= 0; i-- {
		at := m.stack[i]
		if t, ok := at.(*tabsView); ok {
			at = t.inner() // the review screen is the place of its tab
		}
		switch v := at.(type) {
		case *listView:
			return navPlace{kind: navList, cursor: v.cursor, scroll: v.off, sel: v.sel, filter: v.filter}, true
		case *overviewView:
			return navPlace{kind: navOverview, change: m.changeID, cursor: v.sel, scroll: v.off}, true
		case *commentsTab:
			return navPlace{kind: navThreads, change: m.changeID, cursor: v.cur, sel: v.sel}, true
		case *openspecTab:
			return navPlace{kind: navSpec, change: m.changeID, cursor: v.cur, sel: v.sel, scroll: v.coff}, true
		case *agentTab:
			return navPlace{kind: navAgent, change: m.changeID, sel: v.sel, scroll: v.back}, true
		case *sendAllView:
			return navPlace{kind: navSend, change: m.changeID, cursor: v.sel, scroll: v.toff}, true
		case *sendView: // (or its contents, over it)
			return navPlace{kind: navSend, change: m.changeID}, true
		case *threadView:
			return navPlace{kind: navThread, change: m.changeID, thread: v.thread, scroll: v.off}, true
		case *responseView:
			return navPlace{kind: navThread, change: m.changeID, thread: v.thread, github: true, scroll: v.off}, true
		case *bodyView:
			return navPlace{kind: navBody, change: m.changeID, cursor: v.cursor, scroll: v.off}, true
		case *diffView:
			return v.place(m), true
		case *previewView:
			return v.place(m), true
		}
	}
	return navPlace{}, false
}

// place is where the diff is: its file, and the row under its cursor.
func (d *diffView) place(m *Model) navPlace {
	if d.want != nil {
		// Gone back to, the diff not read yet: the place is the one it will show.
		return *d.want
	}
	p := navPlace{kind: navDiff, change: m.changeID, fileIdx: d.file, cursor: d.cursor, scroll: d.off}
	if f := m.diffFile(); f != nil {
		p.file = f.Path
	}
	if d.cursor < len(d.rows) {
		p.row = idOf(d.rows[d.cursor])
		for i := d.cursor; i >= 0; i-- {
			if r := d.rows[i]; r.kind == rowLine {
				p.num, p.left = r.line.New, r.line.New == 0
				if p.left {
					p.num = r.line.Old
				}
				break
			}
		}
	}
	return p
}

// place is where the preview is: its file, and the line its cursor is on.
func (p *previewView) place(m *Model) navPlace {
	at := navPlace{kind: navPreview, change: m.changeID, file: p.path, scroll: p.off, line: p.wantLine}
	if p.doc != nil && p.block < len(p.doc.Blocks) {
		at.line = p.doc.Blocks[p.block].StartLine
	}
	return at
}

// noteNav records the place on show after a key: before is the place before it (its cursor
// and scroll are kept, as the screen may be gone now).
func (m *Model) noteNav(before navPlace, hadBefore bool) {
	if hadBefore {
		if len(m.nav.places) == 0 {
			m.nav.visit(before)
		}
		m.nav.keep(before)
	}
	if after, ok := m.here(); ok {
		m.nav.visit(after)
	}
}

// jumpKeys are the keys of the diff that jump: the place before one is kept when the cursor
// moved, even in the same file. (n and N are the search's here; on files, the file changes.
// ]u, [u, ]r and [r do nothing on the diff now; they are here for when they do.)
var jumpKeys = map[string]bool{"home": true, "G": true, "end": true, "}": true, "{": true,
	"]u": true, "[u": true, "]r": true, "[r": true, "n": true, "N": true, "]v": true, "[v": true}

// noteJump is noteNav after a jump on the diff: before is a place of its own when the
// cursor moved in the same file. On the diff opened from the screen to send it is not: H and
// esc go back to that screen (R6-2), however many of its comments were gone over.
func (m *Model) noteJump(before navPlace, hadBefore bool) {
	after, ok := m.here()
	if !ok || !hadBefore || m.dview.fromSend != nil || after.kind != navDiff || !sameSpot(before, after) || before.cursor == after.cursor {
		m.noteNav(before, hadBefore)
		return
	}
	m.nav.visit(before)
	m.nav.push(after)
}

// syncNav makes the place on show the history's own before moving in it: its cursor and
// scroll, or the place itself when it was reached without a key (a read that opened it).
func (m *Model) syncNav() {
	if p, ok := m.here(); ok {
		m.nav.visit(p)
	}
}

// canGo reports whether p can be gone back to: its change is still in the list and not
// closed (before the list is read, any is).
func (m *Model) canGo(p navPlace) bool {
	if p.change == "" || !m.boardOK {
		return true
	}
	for _, it := range m.board {
		if it.ID == p.change {
			return it.State != "closed"
		}
	}
	return false
}

// navOutMsg asks the cross-repo view to go back to its dashboard (H with no place before
// on a screen gone into from the dashboard's row): it does as esc there does.
type navOutMsg struct{}

// navBack goes back to the place before (H), over the places that cannot be
// opened any more.
func (m *Model) navBack() tea.Cmd { return m.navStep(-1) }

// navForward goes forward to the place gone back from (L).
func (m *Model) navForward() tea.Cmd { return m.navStep(1) }

func (m *Model) navStep(dir int) tea.Cmd {
	m.syncNav()
	n := &m.nav
	skipped := false
	for i := n.pos + dir; i >= 0 && i < len(n.places); i += dir {
		if !m.canGo(n.places[i]) {
			skipped = true
			continue
		}
		n.pos = i
		cmd := m.restore(n.places[i])
		if skipped {
			m.setStatus(tNavGone.In(m.lang))
		}
		return cmd
	}
	switch {
	case dir < 0 && m.opt.BackFromOverview:
		// Gone into from the dashboard's row: the place before is the dashboard, on that
		// row (external-tools design-tui.md 1.2); the cross-repo view goes back to it.
		return func() tea.Msg { return navOutMsg{} }
	case skipped:
		m.setStatus(tNavGone.In(m.lang))
	case dir < 0:
		m.setStatus(tNavFirst.In(m.lang))
	default:
		m.setStatus(tNavLatest.In(m.lang))
	}
	return nil
}

// navTo goes to the history's place i (enter on gh's list), staying when its change cannot
// be opened any more.
func (m *Model) navTo(i int) tea.Cmd {
	n := &m.nav
	if i < 0 || i >= len(n.places) {
		return nil
	}
	if !m.canGo(n.places[i]) {
		m.setStatus(tNavGone.In(m.lang))
		return nil
	}
	n.pos = i
	return m.restore(n.places[i])
}

// restore makes the stack show p again: the list at the bottom, then the change's review
// screen (tabs.go) on the overview's tab (the Model's oview) or the diff's (its dview), then
// the screen p is on (the Model's pview for the preview), with the cursor and the scroll it
// had. A row gone since is the screen's
// first.
func (m *Model) restore(p navPlace) tea.Cmd {
	m.stack = m.stack[:1]
	m.dview.fromSend = nil // the marks of the screen to send are its jump's only (sendall.go)
	if p.kind == navList {
		m.changeID, m.ov = "", nil
		if l, ok := m.stack[0].(*listView); ok {
			l.filter, l.filtering, l.sel, l.off = p.filter, false, p.sel, p.scroll
			l.cursor = 0
			l.clamp(m)
			if rows := l.rows(m); l.cursor >= len(rows) || rows[l.cursor].item == nil || rows[l.cursor].item.ID != p.sel {
				l.cursor, l.sel = 0, ""
				l.clamp(m)
			}
		}
		return nil
	}
	var cmds []tea.Cmd
	switch {
	case m.changeID != p.change:
		cmds = append(cmds, m.enter(p.change))
		m.touch(p.change)
	case m.ov == nil:
		cmds = append(cmds, m.loadOverview())
	}
	tabs := m.newTabs(tabOverview)
	m.pushView(tabs)
	switch p.kind {
	case navOverview:
		m.oview.off, m.oview.sel, m.oview.selMoved, m.oview.selOn = p.scroll, p.cursor, false, true
		m.oview.kept, m.oview.back = nil, nil
	case navSend:
		// The screen left for the diff (R6-2) comes back as it was: its choices, the row
		// and the text's scroll; it is read again for the drafts written meanwhile, keeping
		// them (sendAllView.carry). So does the list of what to send (send.go).
		if v := m.toSendKept; v != nil && v.has(p.change) {
			cmds = append(cmds, v.restored(m))
		} else if ss := m.sendKept; ss != nil && ss.changeID() == p.change {
			ss.sel, ss.toff = p.cursor, p.scroll
			m.pushView(ss)
			cmds = append(cmds, ss.again(m, ""))
		}
	case navThreads:
		tabs.cur = tabComments
		tabs.com.cur, tabs.com.sel = p.cursor, p.sel
	case navSpec:
		tabs.cur = tabSpec
		tabs.spec.cur, tabs.spec.sel, tabs.spec.coff = p.cursor, p.sel, p.scroll
		cmds = append(cmds, m.loadSpec())
	case navAgent:
		tabs.cur = tabAgent
		tabs.agent.sel, tabs.agent.back = p.sel, p.scroll
		cmds = append(cmds, m.loadConv())
	case navThread:
		if p.github {
			rv := m.newResponse(p.thread)
			rv.off = p.scroll
			m.pushView(rv)
			if m.ov == nil {
				// Another change: its thread is known once the overview is read
				// (responseReads).
				rv.waitOv = true
			} else {
				cmds = append(cmds, rv.reads(m))
			}
		} else {
			m.pushView(&threadView{thread: p.thread, off: p.scroll})
		}
	case navBody:
		b := newBodyView()
		b.cursor, b.off = p.cursor, p.scroll
		m.pushView(b)
	case navDiff, navPreview:
		tabs.cur = tabDiff
		d := m.dview
		if p.kind == navDiff {
			d.want = &p
			m.applyDiffWant()
		}
		cmds = append(cmds, m.loadGit(false), m.loadRange(false))
		if p.kind == navPreview {
			pv := m.pview
			if pv.path != p.file {
				pv.clear()
				pv.path = p.file
				pv.wantLine = p.line
				cmds = append(cmds, m.loadPreview())
			} else if pv.doc != nil && p.line > 0 {
				pv.block, pv.thread = max(blockAt(pv.doc.Blocks, p.line), 0), ""
			}
			pv.off = p.scroll
			m.pushView(pv)
		}
	}
	return tea.Batch(cmds...)
}

// responseReads starts, once the overview is read, the reads of the response screens gone
// back to before it was (their fix's diff, the code the thread was made on, the seen mark).
func (m *Model) responseReads() tea.Cmd {
	var cmds []tea.Cmd
	for _, v := range m.stack {
		if rv, ok := v.(*responseView); ok && rv.waitOv && m.findThread(rv.thread) != nil {
			rv.waitOv = false
			rv.since = m.newResponse(rv.thread).since
			cmds = append(cmds, rv.reads(m))
		} else if ok && !rv.waitOv {
			// The thread read again: its fix's diff and the commit that changed its lines
			// when they moved (each is read once for what it is read for).
			// The versions kept of its proposals too: an agent may have rewritten one.
			cmds = append(cmds, rv.loadFix(m), rv.loadTouched(m), m.readVersions(rv.thread))
		}
	}
	return tea.Batch(cmds...)
}

// applyDiffWant puts the diff on the file, the row and the scroll restore asked for, once
// the diff is read: the file by its path (the first when it is gone), the row by its number
// (the file's first when it is gone).
func (m *Model) applyDiffWant() {
	d := m.dview
	p := d.want
	sd := m.shown()
	if p == nil || sd == nil {
		return
	}
	d.want = nil
	file := 0
	found := false
	// Going up a stack, the file left is the one the layer over starts from: the file it
	// renamed, before a new file of that name.
	for i := range sd.Files {
		if p.stackFrom != "" && p.stackUp && sd.Files[i].OldPath == p.file {
			file, found = i, true
			break
		}
	}
	for i := 0; i < len(sd.Files) && !found; i++ {
		if sd.Files[i].Path == p.file {
			file, found = i, true
		}
	}
	m.gotoFile(file)
	if p.onTree {
		d.treeFocus, d.treeCur = true, p.treeCur
	}
	if p.stackFrom != "" {
		m.stackLanding(*p, found)
		return
	}
	if !found {
		return
	}
	if p.thread != "" {
		// A thread (the agent tab's enter, agent.go): the cursor on its heading.
		if i := d.find(rowID{kind: rowThread, thread: p.thread}); i >= 0 {
			d.cursor = i
		}
		return
	}
	if p.line > 0 {
		// A thread's line (the comments' tab's d, comments.go): the head's line, or the
		// nearest the diff shows.
		d.gotoLine(m, p.line)
		return
	}
	if p.row.kind == rowLine {
		d.openLarge(m) // (the change opened again since: its big files are folded)
		d.build(m)
	}
	d.cursor, d.off = 0, p.scroll
	p.row = d.heirOf(&sd.Files[file], p.row)
	if i := d.placeRow(*p); i >= 0 {
		d.cursor, d.off = i, max(p.scroll+i-p.cursor, 0)
	}
}

// placeRow is where the row p was on is now: found by what it is, where it was first (two
// commits of a fix's diff may have the same line); a line whose kind changed (another range)
// by its number, a frame gone by its thread's heading, else the row of that number (-1: none).
func (d *diffView) placeRow(p navPlace) int {
	in := p.cursor < len(d.rows)
	if p.row != (rowID{}) {
		if in && idOf(d.rows[p.cursor]) == p.row {
			return p.cursor
		}
		if i := d.find(p.row); i >= 0 {
			return i
		}
		for i, r := range d.rows {
			if p.row.kind == rowLine && p.row.new > 0 && r.kind == rowLine && r.line.New == p.row.new ||
				p.row.kind == rowCard && r.kind == rowThread && r.thread == p.row.thread {
				return i
			}
		}
	}
	if in {
		return p.cursor
	}
	return -1
}

// navLabel is how a place is named in the footer and in gh's list: brief is the kind
// alone.
func (m *Model) navLabel(p navPlace, brief bool) string {
	word := ""
	switch p.kind {
	case navList:
		word = tPlaceList.In(m.lang)
		if !brief && p.filter != "" {
			return word + " /" + oneLine(p.filter)
		}
		return word
	case navOverview:
		word = tPlaceOverview.In(m.lang)
	case navThreads:
		word = tPlaceThreads.In(m.lang)
	case navThread:
		word = tPlaceThread.In(m.lang)
		if !brief {
			return word + " " + short(p.thread)
		}
	case navDiff:
		word = tPlaceDiff.In(m.lang)
		if !brief && p.file != "" {
			word += " " + oneLine(p.file)
			if p.num > 0 { // (two places of a file are told apart by the line)
				word += ":" + itoa(p.num)
			}
			if p.left {
				word += " (LEFT)"
			}
			return word
		}
	case navPreview:
		word = tPlacePreview.In(m.lang)
		if !brief && p.file != "" {
			return word + " " + oneLine(p.file)
		}
	case navBody:
		word = tPlaceBody.In(m.lang)
	case navSend:
		word = tPlaceSend.In(m.lang)
	case navAgent:
		word = tTabAgent.In(m.lang)
	case navSpec:
		word = tTabSpec.In(m.lang)
		if !brief && p.sel != "" {
			return word + " " + oneLine(p.sel)
		}
	}
	if brief {
		return word
	}
	for _, it := range m.board {
		if it.ID == p.change {
			return word + " " + oneLine(it.Head)
		}
	}
	return word
}

// navWide is the width from which the footer names the places in full.
const navWide = 100

// navHint is the footer's right side: where H and L go ("" when neither goes anywhere).
func (m *Model) navHint(w int) string {
	if w >= navWide {
		if h := m.navHintOf(false); cellWidth(h) <= w/2 {
			return h
		}
	}
	return m.navHintOf(true)
}

func (m *Model) navHintOf(brief bool) string {
	n := &m.nav
	var back, fwd string
	for i := n.pos - 1; i >= 0 && i < len(n.places); i-- {
		if m.canGo(n.places[i]) {
			back = "H " + gl().LeftArrow + " " + m.navLabel(n.places[i], brief)
			break
		}
	}
	if back == "" && m.opt.BackFromOverview {
		back = "H " + gl().LeftArrow + " " + tPlaceDash.In(m.lang)
	}
	for i := n.pos + 1; i < len(n.places); i++ {
		if m.canGo(n.places[i]) {
			fwd = "L " + gl().RightArrow + " " + m.navLabel(n.places[i], brief)
			break
		}
	}
	switch {
	case back != "" && fwd != "":
		return back + tSep.In(m.lang) + fwd
	case back != "":
		return back
	}
	return fwd
}
