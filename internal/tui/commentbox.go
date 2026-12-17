package tui

// The comments drawn whole, each in a box (#204): the comments' tab and the thread screen
// draw every comment of a thread as Markdown inside a frame whose heading says who wrote it
// (from the author column, never from the body) and when. A frame narrower than boxMin
// cells is not drawn: the heading goes on a line of its own and the body under it.

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

var (
	tBoxRound  = i18n.New("ラウンド %d", "round %d")
	tBoxEdited = i18n.New("編集済み", "edited")
	// The keys that move from comment to comment (the thread screen and the comments' tab).
	tThreadCommentKeys = i18n.New("n/p 次・前のコメント", "n/p next/previous comment")
)

// boxMin is the narrowest frame drawn: below it the comments go without one.
const boxMin = 24

// The tones of a frame, by who wrote the comment.
var (
	toneYou    = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	toneAuthor = lipgloss.NewStyle().Foreground(lipgloss.Color("5"))
	toneAgent  = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	toneDraft  = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	toneBot    = lipgloss.NewStyle().Faint(true)
	toneOther  = lipgloss.NewStyle()
)

// boxEdge is a frame's border: rounded, or heavy for the comment selected.
type boxEdge struct{ tl, tr, bl, br, h, v string }

var (
	edgeRound = boxEdge{"╭", "╮", "╰", "╯", "─", "│"}
	edgeHeavy = boxEdge{"┏", "┓", "┗", "┛", "━", "┃"}
)

// commentBlock is one comment of a thread to draw: its heading, its tone, and its body at
// a width after an indent.
type commentBlock struct {
	head string
	tone lipgloss.Style
	body func(indent string, width int) []string
	// src is the comment's text (its body depends on nothing else), so that its framed
	// lines are kept when keep is set; a block not kept (the draft to GitHub, a GitHub
	// comment drawn with its notes) leaves it unset.
	src  termsafe.Text
	keep bool
}

// boxKey is a framed body kept: the text, the inner width, raw or drawn.
type boxKey struct {
	src   termsafe.Text
	inner int
	raw   bool
}

// boxCache keeps the framed bodies of the comments drawn lately.
type boxCache struct {
	lines map[boxKey][]string
	size  int // lines kept
}

// boxCacheLines is how many lines boxCache keeps before it starts again.
const boxCacheLines = 200_000

// framedBody is b's body padded to inner cells, from the cache when it was drawn (a body
// raw for want of the Markdown drawn yet is not kept).
func (m *Model) framedBody(b commentBlock, inner int) []string {
	var key boxKey
	if b.keep {
		key = boxKey{src: b.src, inner: inner, raw: m.raw}
		if ls, ok := m.boxes.lines[key]; ok {
			return ls
		}
	}
	body := b.body("", inner)
	out := make([]string, len(body))
	for i, l := range body {
		out[i] = padCells(l, inner)
	}
	if !b.keep {
		return out
	}
	if !m.raw {
		head, _ := b.src.CutBytes(maxCommentDraw)
		if _, drawn := mdText(m, head, max(inner, 10), false); !drawn {
			return out
		}
	}
	if m.boxes.lines == nil || m.boxes.size+len(out) > boxCacheLines {
		m.boxes = boxCache{lines: map[boxKey][]string{}}
	}
	m.boxes.lines[key] = out
	m.boxes.size += len(out)
	return out
}

// commentBlocks are th's comments in order, then its draft to GitHub when it has one.
func (m *Model) commentBlocks(th readmodel.Thread) []commentBlock {
	out := make([]commentBlock, 0, len(th.Comments)+1)
	for _, c := range th.Comments {
		out = append(out, commentBlock{head: m.boxHead(c), tone: m.boxTone(c), src: c.Body, keep: true,
			body: func(indent string, width int) []string { return commentLines(m, c.Body, indent, width) }})
	}
	// The draft to GitHub (a line draft of the review of another person's pull request,
	// written by the agent or the user): shown as not sent (#81). S sends it.
	if head := ghDraftHead(th); head != "" {
		r := ghDraft(th)
		out = append(out, commentBlock{head: head, tone: toneDraft, body: func(indent string, width int) []string {
			var b []string
			if parts := review.HiddenParts(r.Body.String()); len(parts) > 0 {
				b = append(b, stWarn.Render(cut(indent+hiddenPartsWarn(parts), width)))
			}
			b = append(b, mdLines(m, r.Body, indent, width, m.raw)...)
			if th.Draft() != nil {
				b = append(b, stDim.Render(cut(indent+"(S のレビューの確認の画面で、送るに入れて送ります)", width)))
			}
			return b
		}})
	}
	return out
}

// commentCount is how many blocks commentBlocks gives for th.
func commentCount(th readmodel.Thread) int {
	n := len(th.Comments)
	if ghDraftHead(th) != "" {
		n++
	}
	return n
}

// boxLines are th's comments drawn in w cells, the sel-th framed as selected (-1: none),
// and where each comment's lines are (start, end).
func (m *Model) boxLines(th readmodel.Thread, w, sel int) (out []string, spans [][2]int) {
	return m.boxLinesUpTo(th, w, sel, commentCount(th))
}

// tabThreadBytes is how much of one thread's comments the comments' tab draws: a thread of
// hundreds of comments of 64 KiB is not drawn whole each time a key is pressed (the thread
// screen, opened with enter, has it all).
const tabThreadBytes = 256 << 10

var tBoxMore = i18n.NewN("… ほか %d 件 (enter で開くと全部読めます)", "… %d more comment (enter opens them all)", "… %d more comments (enter opens them all)")

// tabCommentCount is how many of th's comments the comments' tab draws: the first ones up
// to tabThreadBytes of text (each counted up to maxCommentDraw), one at least.
func tabCommentCount(th readmodel.Thread) int {
	n, sum := 0, 0
	add := func(b int) bool {
		sum += min(b, maxCommentDraw)
		if n > 0 && sum > tabThreadBytes {
			return false
		}
		n++
		return true
	}
	for _, c := range th.Comments {
		if !add(len(c.Body)) {
			return n
		}
	}
	if r := ghDraft(th); r != nil && ghDraftHead(th) != "" {
		add(len(r.Body))
	}
	return n
}

// boxLinesUpTo is boxLines with th's first n comments only, and a line for the rest.
func (m *Model) boxLinesUpTo(th readmodel.Thread, w, sel, n int) (out []string, spans [][2]int) {
	blocks := m.commentBlocks(th)
	if rest := len(blocks) - n; rest > 0 {
		blocks = blocks[:n]
		defer func() { out = append(out, stDim.Render(cut(" "+tBoxMore.N(m.lang, rest, rest), w))) }()
	}
	spans = make([][2]int, 0, len(blocks))
	for i, b := range blocks {
		start := len(out)
		out = append(out, m.blockLines(b, w, i == sel)...)
		spans = append(spans, [2]int{start, len(out)})
	}
	return out, spans
}

// blockLines is b drawn in w cells: framed (selected: as the comment selected), or below
// boxMin its heading on a line of its own and the body under it.
func (m *Model) blockLines(b commentBlock, w int, selected bool) []string {
	if w < boxMin {
		return append([]string{" " + cut(b.head, w-2)}, b.body("   ", w-1)...)
	}
	return m.drawBox(b, w, selected)
}

// drawBox is b framed in w cells (w >= boxMin): the heading in the top border, the body
// one cell in from the sides.
func (m *Model) drawBox(b commentBlock, w int, selected bool) []string {
	e, tone := edgeRound, b.tone
	if selected {
		e, tone = edgeHeavy, tone.Bold(true)
	}
	inner := w - 4
	head := " " + cut(b.head, w-6) + " "
	top := tone.Render(e.tl+e.h) + stHeader.Inherit(b.tone).Render(head) +
		tone.Render(strings.Repeat(e.h, max(w-3-ansi.StringWidth(head), 0))+e.tr)
	body := m.framedBody(b, inner)
	out := make([]string, 0, len(body)+2)
	out = append(out, top)
	side := tone.Render(e.v)
	for _, l := range body {
		out = append(out, side+" "+l+" "+side)
	}
	return append(out, tone.Render(e.bl+strings.Repeat(e.h, w-2)+e.br))
}

// boxHead is a comment's heading: its writer's mark and name (@login for GitHub's) from the
// author column, their part (you, the pull request's author, a bot), the round, and how long
// ago with the time.
func (m *Model) boxHead(c readmodel.Comment) string {
	s := who(c)
	if c.AuthorKind == "github" {
		s = "○ @" + oneLine(strings.TrimPrefix(c.Author.String(), "github:"))
	}
	if r := m.boxRole(c); r != "" {
		s += " (" + r + ")"
	}
	if c.Round != nil {
		s += " ・ " + tBoxRound.F(m.lang, *c.Round)
	}
	if t, err := time.Parse(time.RFC3339, c.CreatedAt); err == nil {
		s += " ・ " + ago(m.opt.Now(), t) + " " + t.Local().Format("2006-01-02 15:04")
	}
	if c.GitHub != nil && c.GitHub.Edited {
		s += " ・ " + tBoxEdited.In(m.lang)
	}
	return s
}

// boxRole is the part of a GitHub comment's writer: you, a bot, the pull request's author
// ("" for anyone else and for the comments not from GitHub, whose mark says it already).
func (m *Model) boxRole(c readmodel.Comment) string {
	g := c.GitHub
	switch {
	case g == nil || c.AuthorKind != "github":
		return ""
	case g.Mine:
		return tRoleYou.In(m.lang)
	case g.AuthorType == "Bot":
		return tRoleBot.In(m.lang)
	case m.isPRAuthor(c):
		return tRoleAuthor.In(m.lang)
	}
	return ""
}

// isPRAuthor reports whether c was written on GitHub by the open pull request's author.
func (m *Model) isPRAuthor(c readmodel.Comment) bool {
	if c.AuthorKind != "github" || m.ov == nil || m.ov.PR == nil || m.ov.PR.Author == nil || m.ov.PR.Author.Login == "" {
		return false
	}
	return strings.EqualFold(strings.TrimPrefix(c.Author.String(), "github:"), m.ov.PR.Author.Login.String())
}

// boxTone is the colour of c's frame, from who wrote it.
func (m *Model) boxTone(c readmodel.Comment) lipgloss.Style {
	switch {
	case c.Draft:
		return toneDraft
	case c.AuthorKind == "user" || (c.GitHub != nil && c.GitHub.Mine):
		return toneYou
	case c.AuthorKind == "agent":
		return toneAgent
	case c.GitHub != nil && c.GitHub.AuthorType == "Bot":
		return toneBot
	case m.isPRAuthor(c):
		return toneAuthor
	}
	return toneOther
}
