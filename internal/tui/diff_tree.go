package tui

// The diff's tab (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 6 章): the file tree left of
// the diff (always from a width of 100, t under it), and the shapes of the lines of the
// comments put in the diff: a draft's thick yellow ┃ ("未送信"), a sent comment's thin grey
// │, the agent's proposal's purple ◆ (until stage 9 the agent's drafts are its proposals,
// tasks.md 6.2). A thread's first row names who started it and its state.

import (
	"path"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The diff's styles, made from the theme's table by setStyles (theme.go, #209).
var (
	// stProposal is the agent's proposal's color.
	stProposal lipgloss.Style
	// stTreeFocus is the file tree's edge while the keys are on it (#205).
	stTreeFocus lipgloss.Style
	// stAgentLine is the ground of a diff's line an agent pointed at (design-agent.md).
	stAgentLine lipgloss.Style
)

// lineShape is the shape of a comment's line in the diff.
type lineShape int

const (
	shapeDraft    lineShape = iota // the user's draft, not sent: ┃ yellow
	shapeSent                      // sent, here or on GitHub: │ grey
	shapeProposal                  // the agent's draft: ◆ purple
)

// threadIndent is how far a thread's rows are put in from the diff's lines.
const threadIndent = "    "

// bar is the shape's line, with the space after it.
func (s lineShape) bar() string {
	switch s {
	case shapeSent:
		return gl().Sep + " "
	case shapeProposal:
		return gl().Agent + " "
	}
	return gl().SepFocus + " "
}

// style is the shape's color.
func (s lineShape) style() lipgloss.Style {
	switch s {
	case shapeSent:
		return stDim
	case shapeProposal:
		return stProposal
	}
	return stThread
}

// draftShape is the shape of a draft to GitHub: the agent's waiting for the user is its
// proposal (accepted, it is a draft like the user's).
func draftShape(r *readmodel.ReplyDraft) lineShape {
	if r != nil && r.Proposal == "waiting" {
		return shapeProposal
	}
	return shapeDraft
}

// threadShape is the shape of a thread folded to one row: a draft when it has only drafts.
func threadShape(th readmodel.Thread) lineShape {
	switch {
	case onlyGHDraft(th):
		return draftShape(ghDraft(th))
	case onlyDrafts(th):
		return shapeDraft
	}
	return shapeSent
}

// threadRowText is a thread's heading row of w cells (▾ open, ▸ folded) put in by its
// indent, in the shape's color (openspec/changes/archive/2026-12-22-review-layout design-diff.md 2.1). A row
// of the older form (the preview's threadRows) has the shape's line before its text: the
// line in the shape's color, the text after it in the draft's and the proposal's color.
func threadRowText(r row, w int) string {
	if !strings.HasPrefix(r.text, threadIndent+r.shape.bar()) {
		pad := strings.Repeat(" ", r.indent)
		return pad + r.shape.style().Bold(r.shape != shapeSent).Render(cut(r.text, w-1-r.indent))
	}
	s := cut(r.text, w-1)
	pre := threadIndent + r.shape.bar()
	rest, ok := strings.CutPrefix(s, pre)
	if !ok {
		return r.shape.style().Render(s)
	}
	text := rest
	if r.shape != shapeSent {
		text = r.shape.style().Render(rest)
	}
	return threadIndent + r.shape.style().Bold(r.shape == shapeDraft).Render(r.shape.bar()) + text
}

// statusMarks are the marks of a thread's state as the user sees it (design-review.md 3.1):
// ● a new reply, ! awaiting you, … awaiting the other, + fixed, ✓ resolved.
func statusMarks(th readmodel.Thread) string {
	if th.Talk != nil {
		// A local thread of one's own change: the mark of its state of four, never ! (no
		// turn of its own, design-local.md 6.1). A thread of drafts alone is a draft (its
		// state's word says so), no state yet.
		if onlyDrafts(th) && th.Talk.Says == 0 {
			return ""
		}
		switch th.Talk.State {
		case "resolved":
			return "✓"
		case "awaiting_agent":
			return gl().Waiting
		case "plan_waiting":
			return gl().Agent
		}
		return gl().New
	}
	var b strings.Builder
	for _, s := range th.Status {
		switch s {
		case "new":
			b.WriteString(gl().New)
		case "unreplied":
			b.WriteString("!")
		case "waiting":
			b.WriteString(gl().Waiting)
		case "fixed":
			b.WriteString("+")
		case "resolved":
			b.WriteString("✓")
		}
	}
	return b.String()
}

// roleWord is the part of who started a thread, in words ("" for none).
func roleWord(l i18n.Lang, role string) string {
	switch role {
	case "author":
		return tRoleAuthor.In(l)
	case "you":
		return tRoleYou.In(l)
	case "reviewer":
		return tRoleReviewer.In(l)
	case "bot":
		return tRoleBot.In(l)
	case "agent":
		return tRoleAgent.In(l)
	}
	return ""
}

// threadHeadShort is the right of a thread's first row in the Markdown preview (threadRows):
// its id, who started it, its marks and its state.
func threadHeadShort(l i18n.Lang, th readmodel.Thread) string {
	parts := []string{short(th.ID)}
	if r := roleWord(l, th.Role); r != "" {
		parts = append(parts, r)
	}
	if s := statusMarks(th); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(append(parts, threadState(l, th)), " ")
}

// threadHead is the heading of an open thread under a diff's line (openspec/changes/
// archive/2026-12-22-review-layout design-diff.md 2.1), read from the left: its id, its line, who started it
// (not on a local thread of one's own change: its frames say it, local-canvas
// design-review.md 2.2), its marks and state, how many comments.
func threadHead(l i18n.Lang, th readmodel.Thread) string {
	parts := []string{short(th.ID), cardWhere(l, th)}
	if r := roleWord(l, th.Role); r != "" && th.Talk == nil {
		parts = append(parts, r)
	}
	n := wordCount(th)
	return strings.Join(append(parts, headState(l, th), tCardCount.N(l, n, n)), tSep.In(l))
}

// headState is th's state in its heading: its marks, its state in words, and on a local
// thread of one's own change not resolved that a fix commit is linked (its state is one of
// four, which does not tell it).
func headState(l i18n.Lang, th readmodel.Thread) string {
	s := threadState(l, th)
	if marks := statusMarks(th); marks != "" {
		s = marks + " " + s
	}
	if saysFixed(th) {
		s += tSep.In(l) + tCardFixed.In(l)
	}
	return s
}

// saysFixed reports whether th's heading says that a fix commit is linked (headState).
func saysFixed(th readmodel.Thread) bool {
	return th.Talk != nil && th.State != "resolved" && anyFix(th.FixCommits)
}

// anyFix reports whether fcs has a fix commit that is not lost.
func anyFix(fcs []readmodel.FixCommit) bool {
	return slices.ContainsFunc(fcs, func(fc readmodel.FixCommit) bool { return !fc.Lost })
}

// treeShown reports whether the file tree is beside the diff of w cells: always from a
// width of 100, under it when t showed it.
func (m *Model) treeShown(w int) bool { return w >= navWide || m.dview.tree }

// treeWidth is the file tree's width beside the diff of w cells (0: not shown).
func (m *Model) treeWidth(w int) int {
	if !m.treeShown(w) || m.shown() == nil {
		return 0
	}
	if w >= navWide {
		return min(max(w/4, 24), 40)
	}
	return max(w/3, 16)
}

// diffWidth is the diff's own width on a screen of w cells, beside the tree: inside its
// panel (#209) when it is framed.
func (m *Model) diffWidth(w int) int {
	tw := m.treeWidth(w)
	if diffFramed(w, tw) {
		return panelInner(w - tw)
	}
	if tw > 0 {
		return max(w-tw-1, 20)
	}
	return w
}

// diffFramed reports whether the diff of a screen of w cells, beside a tree of tw cells
// (0: none), is drawn in a panel, and the tree in one: not when it would be too narrow.
func diffFramed(w, tw int) bool { return w-tw >= panelLeastW }

// diffRoom is how many of the diff's rows show in room lines of a screen of w cells: the
// panel's frame takes 2 of them.
func (m *Model) diffRoom(w, room int) int {
	if diffFramed(w, m.treeWidth(w)) && room >= panelLeastH {
		return room - 2
	}
	return room
}

// diffPanels is the diff's rows (body) in its panel, titled with the file and its number,
// and the file tree in a panel of the tree's width left of it when it is shown (#209): the
// frame of the part the keys are on in the accent. Too narrow or too low for frames: the
// tree beside the rows as before.
func (m *Model) diffPanels(body []string, w, room int) []string {
	tw := m.dview.treeW
	if !diffFramed(w, tw) || room < panelLeastH {
		if tw > 0 {
			return m.besideTree(body, tw, room)
		}
		return body
	}
	h := room
	title := ""
	if f := m.diffFile(); f != nil {
		title = oneLine(f.Path) + " (" + itoa(m.dview.file+1) + "/" + itoa(len(m.shown().Files)) + ")"
	}
	diff := panel(title, body, w-tw, h, !m.dview.treeFocus)
	if tw == 0 {
		return diff
	}
	return besides(panel(m.treeTitle(), m.treeRows(panelInner(tw), h-2, false), tw, h, m.dview.treeFocus), diff)
}

// treeTitle is the file tree's title: its files' number, marked while the keys are on it.
func (m *Model) treeTitle() string {
	n := 0
	if sd := m.shown(); sd != nil {
		n = len(sd.Files)
	}
	if m.dview.treeFocus {
		return tTreeFocused.F(m.lang, n)
	}
	return tTreeTitle.F(m.lang, n)
}

// fileMarks are the marks of the threads on a file: ✎ the user's drafts, ● GitHub's
// threads and the local ones not resolved, ◆ the agent's proposals (a reply proposal, a
// plan waiting). A local thread whose plan waits is counted in ◆ only, as its state's mark
// is ◆ (statusMarks); one of drafts alone in ✎ only.
func (m *Model) fileMarks(f readmodel.DiffFile) string {
	if m.ov == nil {
		return ""
	}
	drafts, talks, props := 0, 0, 0
	for _, th := range m.ov.Threads {
		if th.Anchor == nil || threadPath(th) != f.Path {
			continue
		}
		planWaits := th.Plan != nil && th.Plan.State == "waiting"
		if th.IsGitHub() || !planWaits && openTalk(th) {
			talks++
		}
		r := ghDraft(th)
		reply := r != nil && draftShape(r) == shapeProposal
		if reply {
			props++
		}
		if planWaits {
			props++
		}
		if !reply && (r != nil || hasDraft(th)) {
			drafts++
		}
	}
	var parts []string
	if drafts > 0 {
		parts = append(parts, "✎"+itoa(drafts))
	}
	if talks > 0 {
		parts = append(parts, gl().New+itoa(talks))
	}
	if props > 0 {
		parts = append(parts, gl().Agent+itoa(props))
	}
	return strings.Join(parts, " ")
}

// openTalk reports whether th is a local thread not resolved with something said on it
// (not of drafts alone).
func openTalk(th readmodel.Thread) bool {
	if th.IsGitHub() || th.State == "resolved" {
		return false
	}
	return !onlyDrafts(th) && !onlyGHDraft(th) || th.Talk != nil && th.Talk.Says > 0
}

// treeLines are the file tree of w cells and room lines: the folders, and under each the
// files with their marks, the file on show marked.
func (m *Model) treeLines(w, room int) []string { return m.treeRows(w, room, true) }

// treeRows is treeLines, its first line the title when titled (the tree not in a panel,
// whose top line has it).
func (m *Model) treeRows(w, room int, titled bool) []string {
	sd := m.shown()
	if sd == nil {
		return nil
	}
	type treeRow struct {
		text string
		file int // -1 for a folder
	}
	// With the keys on the tree (#205) its title says so, its cursor is the cursor, and the
	// file on the diff is marked on a grey ground.
	focus := m.dview.treeFocus
	title := " " + tTreeTitle.F(m.lang, len(sd.Files))
	if focus {
		title = " " + tTreeFocused.F(m.lang, len(sd.Files))
	}
	var rows []treeRow
	if titled {
		rows = append(rows, treeRow{text: title, file: -1})
	}
	at := m.dview.file
	if focus {
		at = m.dview.treeCur
	}
	dir := ""
	cur := 0
	for i, f := range sd.Files {
		d, base := path.Split(oneLine(f.Path))
		if d != dir {
			rows = append(rows, treeRow{text: " " + d, file: -1})
			dir = d
		}
		indent := " "
		if d != "" {
			indent = "   "
		}
		if i == at {
			cur = len(rows)
		}
		rows = append(rows, treeRow{text: spread(indent+statusLetter(f.Status)+" "+base, m.fileMarks(f), w), file: i})
	}
	if len(rows) == 0 {
		return nil
	}
	// The tree keeps 1 line a row; the cursor's is marked as in the other lists (#206).
	off := 0
	return uniformView(len(rows), 1, &off, cur, room, w, rows[cur].file == at, func(i int) []string {
		r := rows[i]
		switch {
		case i == cur && r.file == at:
			return []string{r.text}
		case focus && r.file == m.dview.file:
			return []string{stSelect.Render(fit(ansi.Strip(r.text), w))}
		case titled && focus && i == 0:
			return []string{stTreeFocus.Render(fit(r.text, w))}
		case r.file < 0:
			return []string{stDim.Render(fit(r.text, w))}
		}
		return []string{fit(r.text, w)}
	})
}

// noteTree keeps the width of the file tree drawn beside the diff (0: none), and gives the
// keys back to the diff when the tree is gone (t hid it, the screen narrowed; #205).
func (d *diffState) noteTree(tw int) {
	d.treeW = tw
	if tw == 0 {
		d.treeFocus = false
	}
}

// focusTree gives the keys to the file tree, its cursor on the file shown, when the tree
// is beside the diff and has files (h, ctrl+w h and f; #205). It reports whether it did.
func (d *diffState) focusTree(files int) bool {
	if d.treeW == 0 || files == 0 {
		return false
	}
	d.treeFocus, d.treeCur = true, max(min(d.file, files-1), 0)
	return true
}

// treeKey takes the keys while they are on the file tree (#205): j/k move its cursor,
// enter shows the file under it on the diff, l and esc go back to the diff without
// choosing. q, t, R and A are the diff's as before; the others do nothing here, so that
// a key meant for the diff's lines (c, V…) does not act on a line out of sight.
func (d *diffView) treeKey(m *Model, s string) (tea.Cmd, bool) {
	if !d.treeFocus {
		return nil, false
	}
	sd := m.shown()
	if sd == nil || len(sd.Files) == 0 || d.treeW == 0 {
		d.treeFocus = false
		return nil, false
	}
	n := len(sd.Files)
	switch s {
	case "q", "t", "R", "A":
		// The diff's own keys: the keys go back to it first, so that the diff left (q) and
		// opened again does not come back with them on the tree.
		d.treeFocus = false
		return nil, false
	case "j", "down":
		d.treeCur = min(d.treeCur+1, n-1)
	case "k", "up":
		d.treeCur = max(d.treeCur-1, 0)
	case "home":
		d.treeCur = 0
	case "G", "end":
		d.treeCur = n - 1
	case "enter":
		d.treeFocus = false
		if i := max(min(d.treeCur, n-1), 0); i != d.file {
			m.gotoFile(i)
		}
	case "l", "esc":
		d.treeFocus = false
	}
	return nil, true
}

// besideTree is body with the file tree of tw cells left of it.
func (m *Model) besideTree(body []string, tw, room int) []string {
	tree := m.treeLines(tw, room)
	n := min(max(len(tree), len(body)), room)
	out := make([]string, 0, n)
	sep := stDim.Render(gl().Sep)
	if m.dview.treeFocus {
		sep = stTreeFocus.Render(gl().SepFocus) // the tree's edge stands out while the keys are on it (#205)
	}
	for i := range n {
		var l, r string
		if i < len(tree) {
			l = tree[i]
		}
		if i < len(body) {
			r = body[i]
		}
		out = append(out, fit(l, tw)+sep+r)
	}
	return out
}
