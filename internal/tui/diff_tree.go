package tui

// The diff's tab (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 6 章): the file tree left of
// the diff (always from a width of 100, t under it), and the shapes of the lines of the
// comments put in the diff: a draft's thick yellow ┃ ("未送信"), a sent comment's thin grey
// │, the agent's proposal's purple ◆ (until stage 9 the agent's drafts are its proposals,
// tasks.md 6.2). A thread's first row names who started it and its state.

import (
	"path"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// stProposal is the agent's proposal's color.
var stProposal = lipgloss.NewStyle().Foreground(lipgloss.Color("5"))

// stAgentLine is the ground of a diff's line an agent pointed at (design-agent.md).
var stAgentLine = lipgloss.NewStyle().Background(lipgloss.Color("5")).Foreground(lipgloss.Color("15"))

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
		return "│ "
	case shapeProposal:
		return "◆ "
	}
	return "┃ "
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

// threadRowText is a thread's row of w cells: its line in the shape's color, the text after
// it in the draft's and the proposal's color (a sent comment's text stays plain).
func threadRowText(r row, w int) string {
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
	var b strings.Builder
	for _, s := range th.Status {
		switch s {
		case "new":
			b.WriteString("●")
		case "unreplied":
			b.WriteString("!")
		case "waiting":
			b.WriteString("…")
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

// threadHead is the right of a thread's first row: its id, who started it, its marks and
// its state.
func threadHead(l i18n.Lang, th readmodel.Thread) string {
	parts := []string{short(th.ID)}
	if r := roleWord(l, th.Role); r != "" {
		parts = append(parts, r)
	}
	if s := statusMarks(th); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(append(parts, threadState(th)), " ")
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

// diffWidth is the diff's own width on a screen of w cells, beside the tree.
func (m *Model) diffWidth(w int) int {
	if tw := m.treeWidth(w); tw > 0 {
		return max(w-tw-1, 20)
	}
	return w
}

// fileMarks are the marks of the threads on a file: ✎ the user's drafts, ● GitHub's
// threads, ◆ the agent's proposals.
func (m *Model) fileMarks(f readmodel.DiffFile) string {
	if m.ov == nil {
		return ""
	}
	drafts, gh, props := 0, 0, 0
	for _, th := range m.ov.Threads {
		if th.Anchor == nil || threadPath(th) != f.Path {
			continue
		}
		if th.IsGitHub() {
			gh++
		}
		r := ghDraft(th)
		switch {
		case r != nil && draftShape(r) == shapeProposal:
			props++
		case r != nil || hasDraft(th):
			drafts++
		}
	}
	var parts []string
	if drafts > 0 {
		parts = append(parts, "✎"+itoa(drafts))
	}
	if gh > 0 {
		parts = append(parts, "●"+itoa(gh))
	}
	if props > 0 {
		parts = append(parts, "◆"+itoa(props))
	}
	return strings.Join(parts, " ")
}

// treeLines are the file tree of w cells and room lines: the folders, and under each the
// files with their marks, the file on show marked.
func (m *Model) treeLines(w, room int) []string {
	sd := m.shown()
	if sd == nil {
		return nil
	}
	type treeRow struct {
		text string
		file int // -1 for a folder
	}
	rows := []treeRow{{text: " " + tTreeTitle.F(m.lang, len(sd.Files)), file: -1}}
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
		if i == m.dview.file {
			cur = len(rows)
		}
		rows = append(rows, treeRow{text: spread(indent+statusLetter(f.Status)+" "+base, m.fileMarks(f), w), file: i})
	}
	off := scrollTo(0, cur, room, len(rows))
	var out []string
	for i := off; i < len(rows) && i < off+room; i++ {
		r := rows[i]
		switch {
		case r.file == m.dview.file:
			out = append(out, cursorLine(r.text, w))
		case r.file < 0:
			out = append(out, stDim.Render(fit(r.text, w)))
		default:
			out = append(out, fit(r.text, w))
		}
	}
	return out
}

// besideTree is body with the file tree of tw cells left of it.
func (m *Model) besideTree(body []string, tw, room int) []string {
	tree := m.treeLines(tw, room)
	n := min(max(len(tree), len(body)), room)
	out := make([]string, 0, n)
	for i := range n {
		var l, r string
		if i < len(tree) {
			l = tree[i]
		}
		if i < len(body) {
			r = body[i]
		}
		out = append(out, fit(l, tw)+stDim.Render("│")+r)
	}
	return out
}
