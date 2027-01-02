package tui

// The comments drawn whole, each in a box (#204): the comments' tab and the thread screen
// draw every comment of a thread as Markdown inside a frame whose heading says who wrote it
// (from the author column, never from the body) and when. A frame narrower than boxMin
// cells is not drawn: the heading goes on a line of its own and the body under it.

import (
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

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

// The tones of a frame, by who wrote the comment: made from the theme's table by setStyles
// (theme.go, #209), on the panel's ground. toneOther is another person's (the pull request's
// author's too, whose part the heading says); toneWarn is not a writer's: the frame of a
// draft that GitHub no longer has, or that an agent suggests to withdraw (#363).
var toneYou, toneAgent, toneOther, toneBot, toneWarn lipgloss.Style

// commentBlock is one comment of a thread to draw: its heading, its tone, and its body at
// a width after an indent.
type commentBlock struct {
	head string
	grey string // the words of head drawn grey ("" none)
	tone lipgloss.Style
	body func(indent string, width int) []string
	// src is the comment's text (its body depends on nothing else), so that its framed
	// lines are kept when keep is set; a block not kept (the draft to GitHub, a GitHub
	// comment drawn with its notes) leaves it unset.
	src  termsafe.Text
	keep bool
	// mdWhole: body draws all of the text on every screen (mdLinesWhole).
	mdWhole bool
}

// boxKey is a framed body kept: the text, the inner width, raw or drawn, and whether all of
// it is (a comment left out on a screen is not on another, nor in a draft of the same text).
type boxKey struct {
	src     termsafe.Text
	inner   int
	raw     bool
	mdWhole bool
	ascii   bool   // drawn in the ASCII set (#208)
	theme   *theme // on the ground of the theme in use (#209)
	widest  bool   // before the terminal says how it counts (hardwrapWidest)
}

// boxCache keeps the framed bodies of the comments drawn lately.
type boxCache struct {
	lines map[boxKey][]string
	size  int // lines kept
}

// boxCacheLines is how many lines boxCache keeps before it starts again.
const boxCacheLines = 200_000

// framedBody is b's body as the lines inside a box of w cells (panelRow: on the panel's
// ground, padded), from the cache when it was drawn (a body raw for want of the Markdown
// drawn yet is not kept).
func (m *Model) framedBody(b commentBlock, w int) []string {
	inner := boxInner(w)
	whole := b.mdWhole || !m.hides()
	// Until the terminal says how it counts a cluster, the text is broken and padded to its
	// room however that is: an end past the screen's would be cut with nothing to say so to
	// what reads a proposal (readIn).
	widest := !clustersWhole.Load()
	var key boxKey
	if b.keep {
		key = boxKey{src: b.src, inner: inner, raw: m.raw, mdWhole: whole, ascii: gl().ascii, theme: th(), widest: widest}
		if ls, ok := m.boxes.lines[key]; ok {
			return ls
		}
	}
	// Whether it is raw for want of its drawing is what the layout itself asked for: a
	// drawing may end behind it, so that asking after it would keep the raw lines (#422).
	var asked []mdJob
	record := m.md.record
	m.md.record = &asked
	body := b.body("", inner)
	if m.md.record = record; record != nil {
		*record = append(*record, asked...)
	}
	body = boxFit(body, inner)
	out := make([]string, len(body))
	for i, l := range body {
		if widestCells(l) > cellWidth(l) {
			out[i] = th().onPanel(" " + fitWidest(padCells(oneLine(l), inner), inner) + " ")
			continue
		}
		out[i] = panelRow(l, w, true)
	}
	if !b.keep || len(asked) > 0 {
		return out
	}
	if m.boxes.lines == nil || m.boxes.size+len(out) > boxCacheLines {
		m.boxes = boxCache{lines: map[boxKey][]string{}}
	}
	m.boxes.lines[key] = out
	m.boxes.size += len(out)
	return out
}

// boxFit is body, a text's lines, each in w cells as it is drawn (a tab one cell, oneLine) on
// any terminal: what is wider is broken, so that no end of it is cut.
func boxFit(body []string, w int) []string {
	return hardwrapWidest(tabsAsSpaces(body), w)
}

// tabsAsSpaces is lines with each tab as the one space it is drawn as (oneLine).
func tabsAsSpaces(lines []string) []string {
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "\t") }) {
		return lines
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.ReplaceAll(l, "\t", " ")
	}
	return out
}

// commentBlocks are th's comments in order, then its draft to GitHub when it has one.
func (m *Model) commentBlocks(th readmodel.Thread) []commentBlock {
	out := make([]commentBlock, 0, len(th.Comments)+1)
	for _, c := range th.Comments {
		// (the user's draft, not handed over yet: all of it)
		out = append(out, commentBlock{head: m.boxHead(c), tone: m.boxTone(c), src: c.Body, keep: true, mdWhole: c.Draft,
			body: func(indent string, width int) []string {
				return commentLinesOf(m, c.Body, indent, width, c.Draft || !m.hides())
			}})
	}
	// The draft to GitHub (a line draft of the review of another person's pull request,
	// written by the agent or the user): shown as not sent (#81). S sends it.
	if head := ghDraftHead(m.lang, th); head != "" {
		r := ghDraft(th)
		grey := ""
		if restoredDraft(r) {
			grey = tWdRestored.In(m.lang)
		}
		tone := toneYou
		switch {
		case th.Lost() != nil:
			tone = toneWarn
		case r.AuthorKind == "agent":
			tone = toneAgent
		}
		out = append(out, commentBlock{head: head, grey: grey, tone: tone, mdWhole: true, body: func(indent string, width int) []string {
			var b []string
			if parts := review.HiddenParts(r.Body.String()); len(parts) > 0 {
				b = append(b, stWarn.Render(cut(indent+hiddenPartsWarn(m.lang, parts), width)))
			}
			b = append(b, mdLinesWhole(m, r.Body, indent, width, m.raw)...)
			if th.Draft() != nil {
				b = append(b, stDim.Render(cut(indent+tBoxSendWithS.In(m.lang), width)))
			}
			return b
		}})
	}
	// What a line draft's thread sent, while GitHub's copy of it is not here
	// (openspec/changes/archive/2026-12-23-review-parity design.md 3.2).
	if r := lineSent(th); r != nil {
		tone := toneYou
		if r.AuthorKind == "agent" {
			tone = toneAgent
		}
		out = append(out, commentBlock{head: tLineSent.In(m.lang), tone: tone, body: func(indent string, width int) []string {
			return mdLines(m, r.Body, indent, width, m.raw)
		}})
	}
	return out
}

// commentCount is how many blocks commentBlocks gives for th.
func commentCount(th readmodel.Thread) int {
	n := len(th.Comments)
	if ghDraft(th) != nil || lineSent(th) != nil { // (ghDraftHead is not "")
		n++
	}
	return n
}

// wordCount is how many words a thread's heading counts: its blocks (commentCount) and, on
// a local thread of one's own change, its says (design-local.md 6.1: records and plans are
// not counted).
func wordCount(th readmodel.Thread) int {
	n := commentCount(th)
	if th.Talk != nil {
		n += th.Talk.Says
	}
	return n
}

// firstSay is the user's first say on a local thread that has no comment (nil: none, or
// the thread's first comment comes first): what a thread made by a say is about.
func firstSay(th readmodel.Thread) *readmodel.Message {
	if len(th.Comments) > 0 || th.Talk == nil {
		return nil
	}
	return th.Talk.First
}

// sayWriter is who said m, from its author column (never from its body).
func sayWriter(l i18n.Lang, m readmodel.Message) string {
	switch m.AuthorKind {
	case "user":
		if m.FromChrome() {
			return tRoleYouChrome.In(l)
		}
		return tRoleYou.In(l)
	case kindAuto:
		return tAutoWriter.In(l)
	}
	return oneLine(m.Author.String())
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
	if r := ghDraft(th); r != nil {
		add(len(r.Body))
	} else if r := lineSent(th); r != nil {
		add(len(r.Body))
	}
	return n
}

// boxLinesUpTo are th's first n comments drawn in w cells, the sel-th framed as selected
// (-1: none), with a line for the rest, and where each comment's lines are (start, end).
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
		return append([]string{" " + cut(b.head, w-2)}, boxFit(b.body("   ", w-1), w-1)...)
	}
	return m.drawBox(b, w, selected)
}

// drawBox is b framed in w cells (w >= boxMin) as a panel (frameLines, #209): the heading
// in the top border, the body one cell in from the sides on the panel's ground, the frame
// in the tone of who wrote it.
func (m *Model) drawBox(b commentBlock, w int, selected bool) []string {
	// The frame's border: rounded, or heavy for the comment selected.
	e, tone := gl().Round, b.tone
	if selected {
		e, tone = gl().Heavy, tone.Bold(true)
	}
	rows := m.framedBody(b, w)
	st, title := b.title(w)
	return frameRows(e, tone, st, title, rows, w, len(rows)+2, true)
}

// title is b's heading for a frame of w cells and its style: in the frame's tone, the words
// b.grey among them grey.
func (b commentBlock) title(w int) (lipgloss.Style, string) {
	st := stHeader.Inherit(b.tone)
	if b.grey != "" {
		if pre, post, ok := strings.Cut(cut(b.head, w-6), b.grey); ok {
			out := st.Render(pre) + stDim.Render(b.grey)
			if post != "" {
				out += st.Render(post)
			}
			return lipgloss.NewStyle(), out
		}
	}
	return st, b.head
}

// boxHead is a comment's heading: its writer's mark and name (@login for GitHub's) from the
// author column, their part (you, the pull request's author, a bot), the round, and how long
// ago with the time.
func (m *Model) boxHead(c readmodel.Comment) string {
	s := who(m.lang, c)
	if c.AuthorKind == "github" {
		s = gl().Other + " @" + oneLine(strings.TrimPrefix(c.Author.String(), "github:"))
	}
	if r := m.boxRole(c); r != "" {
		s += " (" + r + ")"
	}
	if c.Round != nil {
		s += tSep.In(m.lang) + tBoxRound.F(m.lang, *c.Round)
	}
	if t, err := time.Parse(time.RFC3339, c.CreatedAt); err == nil {
		s += tSep.In(m.lang) + ago(m.lang, m.opt.Now(), t) + " " + t.Local().Format("2006-01-02 15:04")
	}
	if c.GitHub != nil && c.GitHub.Edited {
		s += tSep.In(m.lang) + tBoxEdited.In(m.lang)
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
	case c.Draft || c.AuthorKind == "user" || (c.GitHub != nil && c.GitHub.Mine):
		return toneYou
	case c.AuthorKind == "agent":
		return toneAgent
	case c.GitHub != nil && c.GitHub.AuthorType == "Bot":
		return toneBot
	}
	return toneOther
}
