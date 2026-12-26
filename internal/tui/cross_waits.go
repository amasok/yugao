package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// ! (openspec/changes/archive/2026-12-26-send-all design-entry.md 6 章): what waits for the user, the
// dashboard's section 4, opened from any screen of a change, the list of changes and the
// repositories. esc and H there come back to the place it was pressed on: the repository's
// screen is closed on the way out, as on esc, so it is opened again and its screens put
// back as they were (screenPlace). In the dashboard ! is 4, with no place to come back to.
// Nothing is written to GitHub.

var (
	tWaitsKeyBack = i18n.New("esc 戻る", "esc back")
	tWaitsNoDash  = i18n.New("ここにはダッシュボードがありません", "there is no dashboard here")
)

// waitsPlaces are the places ! was pressed on that the view still goes by.
type waitsPlaces struct {
	// back is where esc and H on section 4 go (nil: nowhere): from showWaits till they do (its
	// prev then), or a repository is gone into from elsewhere (enter). Away from section 4 it
	// stays, unread (onWaits).
	back *waitsFrom
	// going is back to be, while the screen ! was pressed on is being left: from toWaits till
	// it is left (waitsDue), or is not.
	going *waitsFrom
}

// waitsFrom is where ! was pressed.
type waitsFrom struct {
	page crossPage
	sec  readmodel.DashSection // the dashboard's section left
	// repo is the repository gone into ("" none: R's page), by its worktree wt when it is
	// bare, and at its screens.
	repo, wt string
	at       *screenPlace
	// prev is where the ! before came from, when this one was pressed on a screen opened
	// from section 4: back on it, its esc goes there still.
	prev *waitsFrom
}

// canWaits reports whether ! goes to what waits from the screen on show: a tab of a change,
// a thread, the title and body, the artifacts, a preview, a list. Not from what to send, the
// confirmations and the inputs, where a key is an answer or a letter.
func (m *Model) canWaits() bool {
	if m.stopped(stopsScreen) || m.mo.typing() {
		return false
	}
	switch m.top().(type) {
	case *listView, *tabsView, *overviewView, *commentsTab, *openspecTab, *agentTab, *diffView, *threadView, *responseView,
		*bodyView, *artifactsView, *artifactView, *previewView, *filesView:
		return true
	}
	return false
}

// screenPlace is the screens of a repository as they were left with !, copied: the screen
// goes on (the repository started in) or is closed behind section 4.
type screenPlace struct {
	change string
	stack  []view // of the views that are put back, the list first
	home   bool   // Options.BackFromOverview
	nav    navStack
	diff   *diffView
	want   navPlace // where the diff is
	ov     overviewView
	prev   navPlace // where the preview is ("" file: none)
	pane   bool     // the conversation is beside the diff
	seen   struct{ change, oid string }
	// send is what to send left for its line on the diff, which S, H and esc there go back
	// to (nil: none).
	send *sendView
}

// unreadCopy is the screen v left for the diff to be opened again on another reading: where
// it was, with nothing read. What was put in and taken out is in SendPicks.
func (v *sendView) unreadCopy() *sendView {
	c := &sendView{root: v.root, gid: v.gid, sel: v.sel, at: v.at, memos: v.memos,
		from: v.from, hasFrom: v.hasFrom, jumped: v.jumped, home: v.home}
	c.unread = true // (y waits for the reading)
	for _, p := range v.parts {
		q := &sendPart{change: p.change}
		c.parts = append(c.parts, q)
		if p == v.sendPart {
			c.sendPart = q
		}
	}
	if v.over != nil {
		c.over = leftView(v.over)
	}
	return c
}

// place is the screens on show, to be put back by putBack.
func (m *Model) place() *screenPlace {
	m.syncNav()
	p := &screenPlace{change: m.changeID, home: m.opt.BackFromOverview, pane: m.convPane, seen: m.seenHead,
		nav: navStack{places: slices.Clone(m.nav.places), pos: m.nav.pos}}
	for _, v := range m.stack {
		if v = leftView(v); v == nil {
			continue
		}
		if t, ok := v.(*tabsView); ok && t.spec.again == nil && t.spec.sel != "" && t.spec.sel == m.spec.fileKey {
			t.spec.again = &specAgain{key: t.spec.sel, focus: t.spec.focus, coff: t.spec.coff}
		}
		p.stack = append(p.stack, v)
	}
	if d := m.dview; d != nil {
		p.want = d.place(m)
		if d.want == nil { // (else it is not read yet: want has them)
			p.want.onTree, p.want.treeCur = d.treeFocus, d.treeCur
		}
		// The range, w and what was opened and folded stay; what was read is read again.
		rng := rangeState{mode: d.rng.mode, thread: d.rng.thread, back: d.rng.back}
		p.diff = &diffView{fromSend: d.fromSend, diffState: diffState{rowList: rowList{anchor: -1}, tree: d.tree, open: d.open, folds: d.folds}, rng: rng, space: spaceState{on: d.space.on, open: d.space.open, gen: d.space.gen}}
	}
	if v := m.toSendKept; v != nil {
		p.send = v.unreadCopy()
	} else if p.diff != nil {
		p.diff.fromSend = nil // (nothing to go back to)
	}
	if o := m.oview; o != nil {
		p.ov = overviewView{off: o.off, sel: o.sel, selOn: o.selOn, side: o.side}
		if o.back != nil {
			p.ov.off, p.ov.selOn = o.back.off, o.back.selOn // (left again before it was read)
		}
	}
	if m.pview != nil && m.pview.path != "" {
		p.prev = m.pview.place(m)
	}
	return p
}

// leftView is v as it is put back: a copy of where its cursor is, without what it read (nil:
// not put back, as what to send, which is opened again with S). The diff, the overview and
// the preview are the Model's own, whose places are kept apart.
func leftView(v view) view {
	switch v := v.(type) {
	case *listView:
		l := *v
		return &l
	case *tabsView:
		com, spec := *v.com, *v.spec
		return &tabsView{cur: v.cur, com: &com, spec: &spec,
			agent: &agentTab{sel: v.agent.sel, back: v.agent.back, wdOpen: v.agent.wdOpen}}
	case *threadView:
		return &threadView{thread: v.thread, off: v.off, sel: v.sel}
	case *responseView:
		return &responseView{thread: v.thread, sec: v.sec, off: v.off, since: v.since, roff: v.roff}
	case *bodyView:
		b := newBodyView()
		b.cursor, b.off = v.cursor, v.off
		return b
	case *artifactsView:
		return &artifactsView{cur: v.cur, curID: v.curID, curName: v.curName, off: v.off, synced: v.synced}
	case *artifactView:
		return &artifactView{number: v.number, draft: v.draft, off: v.off}
	case *filesView:
		return &filesView{cur: v.cur}
	case *diffView, *previewView, *overviewView:
		return v
	}
	return nil
}

// putBack makes the stack show p again, on a screen just gone into: its change is read, and
// each screen finds its row once it is (as after H, nav.go).
func (m *Model) putBack(p *screenPlace) tea.Cmd {
	m.stack = m.stack[:1]
	m.changeID, m.ov, m.toSendKept = "", nil, p.send
	var cmds []tea.Cmd
	if p.change != "" {
		cmds = append(cmds, m.enter(p.change))
		m.touch(p.change)
		m.seenHead = p.seen
	}
	if p.diff != nil {
		// In place, as enter does: the tabs hold the Model's own.
		*m.dview = *p.diff
		if p.want.file != "" {
			want := p.want
			m.dview.want = &want
		}
	}
	m.oview.sel, m.oview.side, m.oview.back = p.ov.sel, p.ov.side, &ovBack{off: p.ov.off, selOn: p.ov.selOn}
	m.convPane = p.pane
	for i, v := range p.stack {
		switch v := v.(type) {
		case *listView:
			if i == 0 {
				m.stack[0] = v
			}
			continue
		case *tabsView:
			tabs := m.newTabs(v.cur)
			tabs.com, tabs.spec, tabs.agent = v.com, v.spec, v.agent
			m.pushView(tabs)
		case *overviewView:
			m.pushView(m.oview)
		case *diffView:
			m.pushView(m.dview)
		case *previewView:
			m.pview.clear()
			m.pview.path, m.pview.wantLine, m.pview.off = p.prev.file, p.prev.line, p.prev.scroll
			m.pushView(m.pview)
			cmds = append(cmds, m.loadPreview())
		case *responseView:
			since := v.since
			rv := m.newResponse(v.thread)
			rv.sec, rv.off, rv.since, rv.roff = v.sec, v.off, since, v.roff
			rv.waitOv = true // (its reads start once the overview is read)
			m.pushView(rv)
		default:
			m.pushView(v)
		}
	}
	m.nav = p.nav
	return tea.Batch(append(cmds, m.loadArtifacts())...)
}

// toWaits is ! on the screen gone into: out of it as esc goes, waiting as it does for what
// is on its way, then on section 4 (waitsDue).
func (c *CrossModel) toWaits() tea.Cmd {
	in := c.inner
	c.waits.going = &waitsFrom{page: c.page, sec: c.dash.sec, repo: c.into.repo, wt: c.into.wt, at: in.place(), prev: c.waits.back}
	cmd := c.backOut()
	if !c.into.leaving {
		c.waits.going = nil // (gone, or refused: something is being sent)
	}
	return cmd
}

// waitsDue shows section 4 once the screen ! was pressed on is left.
func (c *CrossModel) waitsDue() {
	if b := c.waits.going; b != nil {
		c.waits.going = nil
		c.showWaits(b)
	}
}

// showWaits shows section 4, whose esc and H go back to b.
func (c *CrossModel) showWaits(b *waitsFrom) {
	if c.page != pageDash {
		c.toPage(pageDash)
	}
	c.dashTo(readmodel.DashApprovals)
	c.waits.back = b
}

// waitsBack is esc and H on section 4 opened with !: back where it was pressed.
func (c *CrossModel) waitsBack() tea.Cmd {
	b := c.waits.back
	c.dashTo(b.sec)
	if b.page != c.page {
		c.toPage(b.page)
	}
	var cmd tea.Cmd
	if b.at != nil {
		cmd = c.enter(enterReq{name: b.repo, wt: b.wt, at: b.at})
	}
	c.waits.back = b.prev
	return cmd
}

// onWaits reports whether section 4 is on show with a place to go back to.
func (c *CrossModel) onWaits() bool {
	return c.waits.back != nil && c.page == pageDash && c.dash.sec == readmodel.DashApprovals
}
