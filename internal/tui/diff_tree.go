package tui

// The diff's tab (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 6 章): the file tree left of
// the diff (always from a width of 100, t under it), and the shapes of the lines of the
// comments put in the diff: a draft's thick ┃ ("未送信"), a sent comment's thin grey │, the
// agent's proposal's ◆, a draft and a proposal in their writer's color (#363).
// A thread's first row names who started it and its state.

import (
	"path"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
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
	shapeDraft    lineShape = iota // the user's draft, not sent: ┃ in the user's color
	shapeSent                      // sent, here or on GitHub: │ grey
	shapeProposal                  // the agent's draft waiting for the user: ◆ in the agent's color
	shapeTaken                     // the agent's draft the user took, not sent: ┃ in the agent's color
	shapeLost                      // a draft GitHub no longer has: ┃ yellow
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
	case shapeProposal, shapeTaken:
		return stProposal
	case shapeLost:
		return stThread
	}
	return stYou
}

// draftShape is the shape of a draft to GitHub: the agent's waiting for the user is its
// proposal (accepted, it is a draft as the user's but for its writer's color).
func draftShape(r *readmodel.ReplyDraft) lineShape {
	switch {
	case r == nil:
	case r.Proposal == "waiting":
		return shapeProposal
	case r.PendingGone:
		return shapeLost
	case r.AuthorKind == "agent":
		return shapeTaken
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
	return threadIndent + r.shape.style().Bold(r.shape != shapeSent && r.shape != shapeProposal).Render(r.shape.bar()) + text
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
	return strings.Join(append(parts, threadState(l, th)), " ") + questionMark(l, th, false)
}

// tQuestionOnly is in the headings of a question only thread (openspec/changes/archive/2026-12-24-chrome-ask
// design.md 3.5): a talk with the agent on another person's pull request, never sent.
var (
	tQuestionOnly      = i18n.New("質問だけ (送りません)", "question only (never sent)")
	tQuestionOnlyShort = i18n.New("質問だけ", "question only")
)

// questionMark is what follows a heading's state on a question only thread, whole or in
// short ("" on any other).
func questionMark(l i18n.Lang, th readmodel.Thread, whole bool) string {
	switch {
	case !th.Question:
		return ""
	case whole:
		return tSep.In(l) + tQuestionOnly.In(l)
	}
	return tSep.In(l) + tQuestionOnlyShort.In(l)
}

// threadHead is the heading of an open thread under a diff's line (openspec/changes/
// archive/2026-12-22-review-layout design-diff.md 2.1), read from the left: its id, its line, who started it
// (not on a local thread of one's own change: its frames say it, local-canvas
// design-review.md 2.2), its marks and state, how many comments. In w cells, what matters
// least goes first until it fits: its line (it is right under it, unless it is outdated), the
// words of its fix (the + stays), how many comments, and the end of the words that tell a
// question only thread.
func threadHead(l i18n.Lang, th readmodel.Thread, w int) string {
	return threadHeadAt(l, th, "", w)
}

// threadHeadAt is threadHead with at for its line, which then stays however narrow ("": its
// own words of it).
func threadHeadAt(l i18n.Lang, th readmodel.Thread, at string, w int) string {
	n := wordCount(th)
	form := func(where, count bool, state string) string {
		parts := []string{short(th.ID)}
		if at != "" {
			parts = append(parts, at)
		} else if where || isOutdated(th) {
			parts = append(parts, cardWhere(l, th))
		}
		if r := roleWord(l, th.Role); r != "" && th.Talk == nil {
			parts = append(parts, r)
		}
		if parts = append(parts, state); count {
			parts = append(parts, tCardCount.N(l, n, n))
		}
		return strings.Join(parts, tSep.In(l))
	}
	mark := questionMark(l, th, true)
	whole, brief := headState(l, th)+mark, headStateShort(l, th)+mark
	least := headStateShort(l, th) + questionMark(l, th, false)
	out := ""
	for _, s := range []string{form(true, true, whole), form(false, true, whole), form(false, true, brief), form(false, false, brief), form(false, false, least)} {
		if out = s; cellWidth(out) <= w {
			break
		}
	}
	return out
}

// headState is th's state in its heading: its marks, its state in words, and on a local
// thread of one's own change not resolved that a fix commit is linked (its state is one of
// four, which does not tell it).
func headState(l i18n.Lang, th readmodel.Thread) string {
	return headStateFixed(l, th, tCardFixed.In(l))
}

// headStateShort is headState with the mark of the fix alone, for a narrow heading.
func headStateShort(l i18n.Lang, th readmodel.Thread) string { return headStateFixed(l, th, "+") }

// headStateFixed is headState saying fixed of a fix linked.
func headStateFixed(l i18n.Lang, th readmodel.Thread, fixed string) string {
	s := threadState(l, th)
	if marks := statusMarks(th); marks != "" {
		s = marks + " " + s
	}
	if saysFixed(th) {
		s += tSep.In(l) + fixed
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
// width of 100, under it when t showed it. With side by side chosen the two sides come first:
// from the width they need, it is there only with room for them too, whatever the file.
func (m *Model) treeShown(w int) bool {
	if m.sideChosen() && w >= sideLeastW {
		return w >= sideTreeW
	}
	return w >= navWide || m.dview.tree
}

// treeWidth is the file tree's width beside the diff of w cells (0: not shown).
func (m *Model) treeWidth(w int) int {
	if !m.treeShown(w) || m.shown() == nil {
		return 0
	}
	if w >= navWide {
		return min(max(w/4, 24), 40)
	}
	// The diff keeps the least it is drawn in, or it would be cut at its right; with no room
	// for names beside it the tree is not shown.
	tw := min(max(w/3, 16), w-diffLeastW-1)
	if tw < treeLeastW {
		return 0
	}
	return tw
}

const (
	diffLeastW = 20 // the least width of the diff beside the tree
	treeLeastW = 6  // the least width of the tree
)

// diffWidth is the diff's own width on a screen of w cells, beside the tree: inside its
// panel (#209) when it is framed.
func (m *Model) diffWidth(w int) int {
	tw := m.treeWidth(w)
	if diffFramed(w, tw) {
		return panelInner(w - tw)
	}
	if tw > 0 {
		return w - tw - 1
	}
	return w
}

// diffFramed reports whether the diff of a screen of w cells, beside a tree of tw cells
// (0: none), is drawn in a panel, and the tree in one: not when it would be too narrow.
func diffFramed(w, tw int) bool { return w-tw >= panelLeastW }

// diffRoom is how many of the diff's rows show in room lines of a screen of w cells: the
// range's notes and the panel's frame take some of them.
func (m *Model) diffRoom(w, room int) int {
	above, under := m.rangeNotes(w, room)
	room -= noteLines(above, under)
	if diffFramed(w, m.treeWidth(w)) && room >= panelLeastH {
		return room - 2
	}
	return room
}

// noteLines is how many lines the range's notes take (rangeNotes).
func noteLines(notes ...string) int {
	n := 0
	for _, s := range notes {
		if s != "" {
			n++
		}
	}
	return n
}

// diffPanels is the diff's rows (body) in its panels (framedDiff), the range's notes above
// and under them.
func (m *Model) diffPanels(body []string, w, room int) []string {
	above, under := m.rangeNotes(w, room)
	out := m.framedDiff(body, w, room-noteLines(above, under))
	if above != "" {
		out = append([]string{above}, out...)
	}
	if under != "" {
		out = append(out, under)
	}
	return out
}

// diffPanelTitle is the title of the diff's panel in w cells: the file and its number, and
// the commit that last changed it in the range: with its subject when all of it, or 20
// cells of it, fit, else its id alone, else not at all (openspec/changes/local-canvas
// design-review.md 4 章).
func (m *Model) diffPanelTitle(w int) string {
	f := m.diffFile()
	if f == nil {
		return ""
	}
	name, tail := oneLine(f.Path), " ("+itoa(m.dview.file+1)+"/"+itoa(len(m.shown().Files))+")"
	if m.width < navWide {
		name = path.Base(name) // (the screen's heading has the whole path)
	}
	if m.seenShown() {
		// How many are left where no tree says it, and whether this one is seen: before the
		// commit, and the path cut for them (openspec/changes/archive/2026-12-26-diff-reading design.md 2 章).
		if _, left, _ := m.seenCount(); left > 0 && m.dview.treeW == 0 {
			tail += tSep.In(m.lang) + tPanelLeft.F(m.lang, left)
		}
		switch s, _ := m.seenOf(f); s {
		case readmodel.FileSeen:
			tail += tSep.In(m.lang) + tPanelSeen.In(m.lang)
		case readmodel.FileChanged:
			tail += tSep.In(m.lang) + tPanelChanged.In(m.lang)
		}
		if room := w - cellWidth(tail); cellWidth(name) > room {
			name = cutFront(name, max(room, 1))
		}
	}
	title := name + tail
	if s := m.spaceTitle(); s != "" {
		title = m.fitSpaceTitle(f, s, w)
	}
	if s := m.sideNote(f); s != "" {
		// Why it is in one column: the first to go when there is no room for all.
		if s = tSep.In(m.lang) + s; cellWidth(title+s) <= w {
			title += s
		}
	}
	if f.Commit == nil {
		return title
	}
	withID := title + tSep.In(m.lang) + shortOID(f.Commit.OID)
	subject := oneLine(f.Commit.Subject)
	room := w - cellWidth(withID) - 1
	switch {
	case room < 0:
		if room == -1 {
			return withID
		}
		return title
	case subject != "" && (room >= 20 || cellWidth(subject) <= room):
		return withID + " " + cut(subject, room)
	}
	return withID
}

// framedDiff is the diff's rows (body) in its panel, titled with the file, and the file
// tree in a panel of the tree's width left of it when it is shown (#209): the frame of the
// part the keys are on in the accent. Too narrow or too low for frames: the tree beside the
// rows as before.
func (m *Model) framedDiff(body []string, w, room int) []string {
	tw := m.dview.treeW
	if !diffFramed(w, tw) || room < panelLeastH {
		if tw > 0 {
			return m.besideTree(body, tw, room)
		}
		return body
	}
	h := room
	diff := panel(m.diffPanelTitle(w-tw-6), body, w-tw, h, !m.dview.treeFocus) // (6: what frameRows leaves of the edge)
	if tw == 0 {
		return diff
	}
	tree := panel(m.treeTitle(tw-6), m.treeRows(panelInner(tw), h-2, false), tw, h, m.dview.treeFocus)
	return besides(tree, tw, diff)
}

// treeTitle is the file tree's title in w cells: its files' number and those left to see
// (file_seen.go), marked while the keys are on it.
func (m *Model) treeTitle(w int) string {
	n := 0
	if sd := m.shown(); sd != nil {
		n = len(sd.Files)
	}
	return m.seenTitle(n, w)
}

// fileMarks are the marks of the threads on a file: ✎ the user's drafts, ● GitHub's
// threads and the local ones not resolved, ◆ the agent's proposals (a reply proposal, a
// plan waiting). A local thread whose plan waits is counted in ◆ only, as its state's mark
// is ◆ (statusMarks); one of drafts alone in ✎ only. ● has no color: the resolved threads
// of GitHub are counted too, so it is not the user's turn (#363).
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
		parts = append(parts, stYou.Render("✎"+itoa(drafts)))
	}
	if talks > 0 {
		parts = append(parts, gl().New+itoa(talks))
	}
	if props > 0 {
		parts = append(parts, stProposal.Render(gl().Agent+itoa(props)))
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
	marked := m.seenShown()
	var rows []treeRow
	if titled {
		rows = append(rows, treeRow{text: " " + m.treeTitle(w-1), file: -1})
	}
	at := m.dview.file
	if focus {
		at = m.dview.treeCur
	}
	dir := ""
	cur := 0
	// The fix commits' diff has no threads: its files have the lines added and removed.
	fixes, sp := m.ownFixRange(), m.spaces()
	var stats []string
	if fixes {
		stats = m.fixStats()
	}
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
		name := indent + statusLetter(f.Status) + " " + base
		if fixes {
			// The name is cut, never the numbers.
			rows = append(rows, treeRow{text: spreadCut(name, stats[i], w), file: i})
			continue
		}
		if marked {
			// The mark of seen at the left end, the letters in one column (file_seen.go).
			name = " " + m.seenMark(&f) + " " + m.seenName(&f, statusLetter(f.Status)+" "+base)
		}
		marks := m.fileMarks(f)
		// A layer's mark after them (diff_stack.go): ↑, or the layer under that changed it.
		if sm := m.fileStackMark(&sd.Files[i]); sm != "" {
			marks = strings.TrimSpace(marks + " " + sm)
		}
		marks = m.withSpaceMark(sp, i, marks, w-cellWidth(name)-2)
		rows = append(rows, treeRow{text: spread(name, marks, w), file: i})
	}
	// The change's other files, which the range does not have, after them (openspec/changes/
	// archive/2026-12-23-pr-followup design-respond.md 7 章): to read, not to open.
	if same := m.unchangedSinceSent(); len(same) > 0 {
		for _, s := range wrap(tTreeUnchanged.In(m.lang), " ", w) {
			rows = append(rows, treeRow{text: s, file: -1})
		}
		for _, p := range same {
			rows = append(rows, treeRow{text: "   " + cutFront(oneLine(p), max(w-3, 1)), file: -1})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	// The tree keeps 1 line a row; the cursor's is marked as in the other lists (#206).
	off := 0
	out := uniformView(len(rows), 1, &off, cur, room, w, rows[cur].file == at, func(i int) []string {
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
	if fixes {
		out = append(out, m.fixSideLines(w, room-len(rows))...)
	}
	return out
}

// fixStats are the lines added and removed of each file of the fix commits' diff, a side
// with none left out, all as wide as the widest.
func (m *Model) fixStats() []string {
	sd := m.shown()
	out := make([]string, len(sd.Files))
	widest := 0
	for i, f := range sd.Files {
		var add, del int
		if st := m.dview.rng.stats; len(st) == len(sd.Files) {
			add, del = st[i][0], st[i][1]
		} else {
			add, del = fileStats(f)
		}
		var parts []string
		if f.Binary {
			parts = append(parts, tBinary.In(m.lang))
		}
		if add > 0 {
			parts = append(parts, "+"+itoa(add))
		}
		if del > 0 {
			parts = append(parts, "−"+itoa(del))
		}
		out[i] = strings.Join(parts, " ")
		widest = max(widest, cellWidth(out[i]))
	}
	for i, s := range out {
		out[i] = padCells(s, widest)
	}
	return out
}

const (
	// fixSideLeast is the least room under the file tree fixSideLines are shown in.
	fixSideLeast = 6
	// fixSideCommits is the most commits they have.
	fixSideCommits = 3
)

// fixSideLines are what is under the file tree of the fix commits' diff, in w cells and
// room lines (openspec/changes/local-canvas design-review.md 5 章): the thread fixed, its
// plan accepted, and the commits, the newest first. None under fixSideLeast lines. They are
// no rows: the keys do not stop on them.
func (m *Model) fixSideLines(w, room int) []string {
	sd := m.shown()
	if sd == nil || room < fixSideLeast {
		return nil
	}
	l := m.lang
	var top []string
	source := map[string]string{}
	if th := m.findThread(m.dview.rng.thread); th != nil {
		top = append(top, stDim.Render(cut(" "+tFixSideThread.In(l), w)))
		id := " " + short(th.ID) + " "
		top = append(top, id+cutFront(where(l, *th), w-cellWidth(id)))
		if p := th.Plan; p != nil && p.State == "accepted" {
			top = append(top, cut(" "+gl().Agent+" "+proposalWord(l, readmodel.DraftItem{Kind: kindPlan, Version: p.Version})+" ✓", w))
		}
		for _, fc := range th.FixCommits {
			source[fc.OID] = fc.Source
		}
	}
	oids := slices.Clone(sd.FixCommits)
	slices.Reverse(oids)
	if len(oids) == 0 {
		return append([]string{""}, top...)
	}
	top = append(top, stDim.Render(cut(" "+tFixSideCommits.In(l), w)))
	left := room - len(top)
	commits := m.fixSideCommits(oids, source, w, left-1, true)
	if commits == nil {
		commits = m.fixSideCommits(oids, source, w, left-1, false)
	}
	if commits == nil { // no room for the blank line
		return append(top, m.fixSideCommits(oids, source, w, left, false)...)
	}
	return append(append([]string{""}, top...), commits...)
}

// fixSideCommits are the lines of the fix commits oids in room lines: at most
// fixSideCommits of them, with when each was made and (trailers) those linked by their
// trailer marked, then how many more there are. It is nil when not one commit fits, or with
// trailers not all it would show.
func (m *Model) fixSideCommits(oids []string, source map[string]string, w, room int, trailers bool) []string {
	l, now := m.lang, m.opt.Now()
	at := map[string]string{}
	for _, c := range m.commits {
		at[c.OID] = ago(l, now, c.At)
	}
	want := min(len(oids), fixSideCommits)
	var out, best []string
	for i, oid := range oids[:want] {
		s := strings.TrimRight(" "+shortOID(oid)+" "+at[oid], " ")
		switch one := s + " " + review.TrailerKey; {
		case !trailers || source[oid] != string(review.LinkTrailer):
			out = append(out, cut(s, w))
		case cellWidth(one) <= w:
			out = append(out, one)
		default:
			out = append(out, cut(s, w), cut("   "+review.TrailerKey, w))
		}
		shown := slices.Clone(out)
		if n := len(oids) - i - 1; n > 0 {
			shown = append(shown, cut(" "+tOvMoreCommits.F(l, n), w))
		}
		// The most commits that fit, with the line of how many more there are.
		if len(shown) <= room && (!trailers || i == want-1) {
			best = shown
		}
	}
	return best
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
// enter shows the file under it on the diff, v marks it seen, ]v and [v go over those not
// seen (file_seen.go), l and esc go back to the diff without choosing. q, t, R and A are the
// diff's as before; the others do nothing here, so that a key meant for the diff's lines
// (c, V…) does not act on a line out of sight.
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
	case "v":
		return m.toggleSeen(min(d.treeCur, n-1), false), true
	case "w":
		return m.toggleSpaces(), true
	case "|":
		return d.toggleSides(m), true
	case "@":
		return m.openAskOn("", askSpot{}), true // (on a file, no line: the whole change)
	case "]v", "[v":
		if i := m.stepUnseen(d.treeCur, s); i >= 0 {
			d.treeCur = i
		}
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
		out = append(out, fitWidest(fit(l, tw), tw)+sep+r)
	}
	return out
}
